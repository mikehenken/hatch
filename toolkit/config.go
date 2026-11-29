package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

// Layered configuration (platform-design §3a), lowest first:
//   1 defaults (kit core defaults.toml, module defaults.toml)
//   2 device profile (state/facts-derived profile.toml)
//   3 main config (config/kit.toml)
//   4 feature config (config/features/<id>.toml)
//   5 drop-ins (config/features/<id>.d/*.toml, sorted)
//   6 session (KIT__a__b=value env vars)

type Value struct {
	V     any    `json:"value"`
	Layer string `json:"layer"`
	File  string `json:"file,omitempty"`
}

type Layered map[string]Value // dotted key -> value with provenance

func flatten(prefix string, m map[string]any, out map[string]any) {
	for k, v := range m {
		key := k
		if prefix != "" {
			key = prefix + "." + k
		}
		if sub, ok := v.(map[string]any); ok {
			flatten(key, sub, out)
		} else {
			out[key] = v
		}
	}
}

func readTOML(path string) (map[string]any, error) {
	m := map[string]any{}
	if _, err := os.Stat(path); err != nil {
		return nil, nil // missing is fine
	}
	if _, err := toml.DecodeFile(path, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	flat := map[string]any{}
	flatten("", m, flat)
	return flat, nil
}

func (l Layered) apply(layer, file string, flat map[string]any, filter func(string) bool) {
	for k, v := range flat {
		if filter != nil && !filter(k) {
			continue
		}
		l[k] = Value{V: v, Layer: layer, File: file}
	}
}

func sessionVars() map[string]any {
	out := map[string]any{}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "KIT__") {
			continue
		}
		kv := strings.SplitN(strings.TrimPrefix(e, "KIT__"), "=", 2)
		if len(kv) == 2 {
			out[strings.ReplaceAll(kv[0], "__", ".")] = parseScalar(kv[1])
		}
	}
	return out
}

func parseScalar(s string) any {
	if b, err := strconv.ParseBool(s); err == nil {
		return b
	}
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return i
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return f
	}
	return s
}

type Errs []string

// MainConfig returns the effective main config.
func MainConfig(p Paths) (Layered, Errs) {
	var errs Errs
	l := Layered{}
	for _, layer := range []struct{ name, file string }{
		{"defaults", filepath.Join(p.Core, "defaults.toml")},
		{"device profile", filepath.Join(p.State, "profile.toml")},
		{"main config", filepath.Join(p.Config, "kit.toml")},
	} {
		flat, err := readTOML(layer.file)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		l.apply(layer.name, layer.file, flat, nil)
	}
	l.apply("session", "", sessionVars(), func(k string) bool { return !strings.Contains(k, "/") })
	return l, errs
}

func lockedKeys(main Layered) []string {
	v, ok := main["security.locked"]
	if !ok {
		return nil
	}
	var out []string
	if arr, ok := v.V.([]any); ok {
		for _, x := range arr {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

func isLocked(key string, locked []string) bool {
	for _, l := range locked {
		if key == l || strings.HasPrefix(key, l+".") {
			return true
		}
	}
	return false
}

// FeatureConfig returns the effective config for one module, plus warnings
// (e.g. attempts to override locked keys).
func FeatureConfig(p Paths, m *Module) (Layered, Errs) {
	main, errs := MainConfig(p)
	locked := lockedKeys(main)
	inherits := func(k string) bool {
		for _, pre := range m.Config.Inherits {
			if k == pre || strings.HasPrefix(k, pre+".") {
				return true
			}
		}
		return false
	}
	l := Layered{}
	// 1. module defaults
	if flat, err := readTOML(filepath.Join(m.Dir, "defaults.toml")); err != nil {
		errs = append(errs, err.Error())
	} else {
		l.apply("module defaults", filepath.Join(m.Dir, "defaults.toml"), flat, nil)
	}
	// 2-3. inherited main keys (defaults, profile, main) win over module defaults
	for k, v := range main {
		if inherits(k) {
			l[k] = Value{V: v.V, Layer: "inherited: " + v.Layer, File: v.File}
		}
	}
	guard := func(layer string) func(string) bool {
		return func(k string) bool {
			if isLocked(k, locked) {
				errs = append(errs, fmt.Sprintf("%s: %s is locked by security.locked; ignored", layer, k))
				return false
			}
			return true
		}
	}
	// 4. feature file
	ff := filepath.Join(p.Config, "features", m.ID+".toml")
	if flat, err := readTOML(ff); err != nil {
		errs = append(errs, err.Error())
	} else {
		l.apply("feature config", ff, flat, guard("feature config"))
	}
	// 5. drop-ins
	dd := filepath.Join(p.Config, "features", m.ID+".d")
	files, _ := filepath.Glob(filepath.Join(dd, "*.toml"))
	sort.Strings(files)
	for _, f := range files {
		if flat, err := readTOML(f); err != nil {
			errs = append(errs, err.Error())
		} else {
			l.apply("drop-in "+filepath.Base(f), f, flat, guard("drop-in"))
		}
	}
	return l, errs
}

func (l Layered) Keys() []string {
	ks := make([]string, 0, len(l))
	for k := range l {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func (l Layered) Plain() map[string]any {
	out := map[string]any{}
	for k, v := range l {
		out[k] = v.V
	}
	return out
}

// SetKey edits a TOML file in place, keeping comments and order. Supports
// dotted keys "section.key" (one level of table) and "key" (top level).
func SetKey(path, key, raw string) error {
	section, name := "", key
	if i := strings.LastIndex(key, "."); i >= 0 {
		section, name = key[:i], key[i+1:]
	}
	val := tomlLiteral(raw)
	data, _ := os.ReadFile(path)
	lines := strings.Split(string(data), "\n")
	if len(data) == 0 {
		lines = nil
	}
	cur := ""
	insertAt := -1
	if section == "" {
		insertAt = 0
	}
	keyRe := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(name) + `\s*=`)
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !strings.HasPrefix(t, "[[") {
			if cur == section && insertAt >= 0 && section != "" {
				break
			}
			cur = strings.Trim(t, "[] ")
			if cur == section {
				insertAt = i + 1
			}
			continue
		}
		if cur == section && keyRe.MatchString(ln) {
			comment := ""
			if j := strings.Index(ln, " #"); j > 0 {
				comment = "  " + strings.TrimSpace(ln[j:])
			}
			lines[i] = name + " = " + val + comment
			return writeFile(path, strings.Join(lines, "\n"))
		}
		if cur == section && t != "" && section != "" {
			insertAt = i + 1
		}
	}
	newLine := name + " = " + val
	if insertAt < 0 {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "["+section+"]", newLine)
	} else {
		lines = append(lines[:insertAt], append([]string{newLine}, lines[insertAt:]...)...)
	}
	return writeFile(path, strings.Join(lines, "\n"))
}

func tomlLiteral(raw string) string {
	if raw == "true" || raw == "false" {
		return raw
	}
	if _, err := strconv.ParseFloat(raw, 64); err == nil {
		return raw
	}
	if strings.HasPrefix(raw, "[") || strings.HasPrefix(raw, "\"") {
		return raw
	}
	return strconv.Quote(raw)
}

func writeFile(path, s string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	// validate before replacing
	var tmp map[string]any
	if _, err := toml.Decode(s, &tmp); err != nil {
		return fmt.Errorf("refusing to write invalid TOML: %w", err)
	}
	t := path + ".tmp"
	if err := os.WriteFile(t, []byte(s), 0o600); err != nil {
		return err
	}
	return os.Rename(t, path)
}
