package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Bundle is an install-order list of modules. It is not a second plugin runtime.
type Bundle struct {
	ID      string   `toml:"id"`
	Name    string   `toml:"name"`
	Modules []string `toml:"modules"`
	Dir     string   `toml:"-"`
}

func bundleRoots(p Paths) []string {
	return []string{
		filepath.Join(p.Core, "bundles"),
		filepath.Join(filepath.Dir(p.Local), "bundles"),
	}
}

func LoadBundles(p Paths) []Bundle {
	var out []Bundle
	for _, root := range bundleRoots(p) {
		files, _ := filepath.Glob(filepath.Join(root, "*", "bundle.toml"))
		for _, f := range files {
			var b Bundle
			if _, err := toml.DecodeFile(f, &b); err != nil || b.ID == "" {
				continue
			}
			b.Dir = filepath.Dir(f)
			out = append(out, b)
		}
	}
	return out
}

func findBundle(p Paths, id string) *Bundle {
	for _, b := range LoadBundles(p) {
		if b.ID == id {
			cp := b
			return &cp
		}
	}
	return nil
}

// BundleInstall installs each module in order and stops at the first failure.
func BundleInstall(p Paths, id string) (string, error) {
	b := findBundle(p, id)
	if b == nil {
		return "", fmt.Errorf("no bundle %s", id)
	}
	if len(b.Modules) == 0 {
		return "", fmt.Errorf("bundle %s lists no modules", id)
	}
	var lines []string
	e := LoadEngine(p)
	for _, mid := range b.Modules {
		if e.Modules[mid] == nil {
			return strings.Join(lines, "\n"), fmt.Errorf("bundle %s: no module %s", id, mid)
		}
		out, err := e.Install(mid)
		lines = append(lines, mid+": "+out)
		if err != nil {
			return strings.Join(lines, "\n"), err
		}
		e = LoadEngine(p)
	}
	if err := rememberBundle(p, id); err != nil {
		return strings.Join(lines, "\n"), err
	}
	Journal(p, "cli", "bundle.install", id, strings.Join(b.Modules, ","), true)
	return strings.Join(lines, "\n"), nil
}

func rememberBundle(p Paths, id string) error {
	path := filepath.Join(p.State, "bundles.json")
	var ids []string
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &ids)
	}
	for _, have := range ids {
		if have == id {
			return nil
		}
	}
	ids = append(ids, id)
	raw, _ := json.MarshalIndent(ids, "", "  ")
	return os.WriteFile(path, raw, 0o600)
}

func lintBundles(p Paths) int {
	bad := 0
	e := LoadEngine(p)
	for _, b := range LoadBundles(p) {
		var probs []string
		if b.Name == "" {
			probs = append(probs, "name is required")
		}
		if len(b.Modules) == 0 {
			probs = append(probs, "modules list is empty")
		}
		for _, id := range b.Modules {
			if e.Modules[id] == nil {
				probs = append(probs, "missing module "+id)
			}
		}
		if len(probs) == 0 {
			fmt.Printf("ok   bundle %s\n", b.ID)
			continue
		}
		bad++
		fmt.Printf("FAIL bundle %s\n     %s\n", b.ID, strings.Join(probs, "\n     "))
	}
	return bad
}
