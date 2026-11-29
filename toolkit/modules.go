package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const KitAPI = 1 // contract version this kit implements

type Cap struct {
	Version  int    `toml:"version" json:"version"`
	Endpoint string `toml:"endpoint" json:"endpoint,omitempty"`
	Optional bool   `toml:"optional" json:"optional,omitempty"`
}

type Service struct {
	Name      string `toml:"name" json:"name"`
	Match     string `toml:"match" json:"match"`
	Port      int    `toml:"port" json:"port,omitempty"`
	Bind      string `toml:"bind" json:"bind,omitempty"`
	Autostart bool   `toml:"autostart" json:"autostart"`
}

type Module struct {
	Schema   int    `toml:"schema" json:"schema"`
	KitAPI   string `toml:"kit_api" json:"kit_api"`
	ID       string `toml:"id" json:"id"`
	Name     string `toml:"name" json:"name"`
	Version  string `toml:"version" json:"version"`
	Category string `toml:"category" json:"category"`
	Side     string `toml:"side" json:"side"`
	Summary  string `toml:"summary" json:"summary"`
	Requires struct {
		Android int      `toml:"android" json:"android,omitempty"` // min SDK
		Arch    string   `toml:"arch" json:"arch,omitempty"`
		RAMGB   float64  `toml:"ram_gb" json:"ram_gb,omitempty"`
		GPU     string   `toml:"gpu" json:"gpu,omitempty"` // substring of facts gpu
		Modules []string `toml:"modules" json:"modules,omitempty"`
		Paths   []string `toml:"paths" json:"paths,omitempty"` // must exist (installed already)
	} `toml:"requires" json:"requires"`
	Conflicts struct {
		Running []string `toml:"running" json:"running,omitempty"`
	} `toml:"conflicts" json:"conflicts"`
	Provides map[string]Cap `toml:"provides" json:"provides,omitempty"`
	Consumes map[string]Cap `toml:"consumes" json:"consumes,omitempty"`
	Config   struct {
		Inherits []string `toml:"inherits" json:"inherits,omitempty"`
	} `toml:"config" json:"config"`
	Services []Service `toml:"services" json:"services,omitempty"`
	// Ways to open what this module provides, shown as buttons in the app (kind: url | app | termux | script).
	Open []OpenEntry `toml:"open" json:"open,omitempty"`
	Risk struct {
		Network    string   `toml:"network" json:"network,omitempty"`
		Downloads  []string `toml:"downloads" json:"downloads,omitempty"`
		Privileges []string `toml:"privileges" json:"privileges,omitempty"`
	} `toml:"risk" json:"risk"`
	Extends string `toml:"extends" json:"extends,omitempty"` // overlay on an official module
	// Optional. When empty, install/remove/doctor/start/stop still run as files of the same name.
	Commands []Command `toml:"commands" json:"commands,omitempty"`

	Dir    string `toml:"-" json:"dir"`
	Source string `toml:"-" json:"source"` // core | local
}

// Command is one thing a module can run. Reserved names are the lifecycle
// (install, update, start, stop, doctor, remove). kind "kit" adds a command
// people can run as `kit run MODULE NAME`.
type Command struct {
	Name     string   `toml:"name" json:"name"`
	Kind     string   `toml:"kind" json:"kind,omitempty"`
	Script   string   `toml:"script" json:"script,omitempty"`
	Summary  string   `toml:"summary" json:"summary,omitempty"`
	Inherits []string `toml:"inherits" json:"inherits,omitempty"`
}

type OpenEntry struct {
	Label  string `toml:"label" json:"label"`
	Kind   string `toml:"kind" json:"kind"`             // url: browser; app: Android package; termux: command in a Termux session; script: module's open script
	Target string `toml:"target" json:"target"`         // URL, package name, shell command, or argument for the open script
	Store  string `toml:"store" json:"store,omitempty"` // Play Store id to offer when an app is missing
}

type InstallRec struct {
	Version     string `json:"version"`
	Source      string `json:"source"`
	InstalledAt int64  `json:"installed_at"`
}

type Engine struct {
	P       Paths
	Modules map[string]*Module
	Errors  map[string]string // module dir -> load/contract error
	Facts   map[string]any
}

func LoadEngine(p Paths) *Engine {
	e := &Engine{P: p, Modules: map[string]*Module{}, Errors: map[string]string{}}
	e.Facts, _ = readTOML(filepath.Join(p.State, "facts.toml"))
	for _, src := range []struct{ name, dir string }{
		{"core", filepath.Join(p.Core, "modules")},
		{"local", p.Local},
	} {
		dirs, _ := filepath.Glob(filepath.Join(src.dir, "*", "module.toml"))
		sort.Strings(dirs)
		for _, mf := range dirs {
			m := &Module{}
			if err := decodeModule(mf, m); err != nil {
				e.Errors[filepath.Dir(mf)] = err.Error()
				continue
			}
			m.Dir, m.Source = filepath.Dir(mf), src.name
			if err := checkContract(m); err != nil {
				e.Errors[m.Dir] = err.Error()
				continue
			}
			if _, dup := e.Modules[m.ID]; dup && src.name == "local" && m.Extends == "" {
				e.Errors[m.Dir] = "duplicate id " + m.ID + " (use extends = \"" + m.ID + "\" for an overlay)"
				continue
			}
			e.Modules[m.ID] = m
		}
	}
	e.loadRegistryModules()
	return e
}

// checkContract refuses modules this kit cannot run, with a reason (§9a).
func checkContract(m *Module) error {
	if m.ID == "" {
		return fmt.Errorf("missing id")
	}
	if m.Schema != 1 {
		return fmt.Errorf("%s: manifest schema %d not supported (this kit reads schema 1)", m.ID, m.Schema)
	}
	if m.KitAPI != "" && !apiOK(m.KitAPI, KitAPI) {
		return fmt.Errorf("%s: needs kit_api %q, this kit is %d", m.ID, m.KitAPI, KitAPI)
	}
	return nil
}

func apiOK(spec string, v int) bool {
	for _, part := range strings.Fields(spec) {
		op := strings.TrimRight(part, "0123456789")
		n, err := strconv.Atoi(strings.TrimPrefix(part, op))
		if err != nil {
			return false
		}
		switch op {
		case ">=":
			if v < n {
				return false
			}
		case ">":
			if v <= n {
				return false
			}
		case "<":
			if v >= n {
				return false
			}
		case "<=":
			if v > n {
				return false
			}
		case "=", "==", "":
			if v != n {
				return false
			}
		}
	}
	return true
}

func (e *Engine) installedPath() string { return filepath.Join(e.P.State, "installed.json") }

func (e *Engine) Installed() map[string]InstallRec {
	out := map[string]InstallRec{}
	b, err := os.ReadFile(e.installedPath())
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (e *Engine) saveInstalled(m map[string]InstallRec) error {
	b, _ := json.MarshalIndent(m, "", "  ")
	return os.WriteFile(e.installedPath(), b, 0o600)
}

// Capabilities: who provides what, among installed modules.
type CapProvider struct {
	Module   string `json:"module"`
	Version  int    `json:"version"`
	Endpoint string `json:"endpoint,omitempty"`
}

func (e *Engine) Capabilities() map[string][]CapProvider {
	inst := e.Installed()
	out := map[string][]CapProvider{}
	for id, m := range e.Modules {
		if _, ok := inst[id]; !ok {
			continue
		}
		for name, c := range m.Provides {
			out[name] = append(out[name], CapProvider{id, c.Version, c.Endpoint})
		}
	}
	for k := range out {
		sort.Slice(out[k], func(i, j int) bool { return out[k][i].Module < out[k][j].Module })
	}
	return out
}

// resolve picks the provider for a capability: main config agents.provider."<cap>"
// or providers."<cap>", else the only/first installed provider.
func (e *Engine) resolve(capName string, cfg Layered) *CapProvider {
	provs := e.Capabilities()[capName]
	for _, key := range []string{"providers." + capName, "agents.provider." + capName} {
		if v, ok := cfg[key]; ok {
			for i := range provs {
				if provs[i].Module == fmt.Sprint(v.V) {
					return &provs[i]
				}
			}
		}
	}
	if len(provs) > 0 {
		return &provs[0]
	}
	return nil
}

// Check returns why a module cannot be installed here (empty = ok).
func (e *Engine) Check(m *Module, assumeInstalled ...string) []string {
	var why []string
	if m.Requires.Android > 0 {
		if sdk, ok := e.Facts["android.sdk"]; ok {
			if n, _ := strconv.Atoi(fmt.Sprint(sdk)); n < m.Requires.Android {
				why = append(why, fmt.Sprintf("needs Android SDK %d, this phone has %d", m.Requires.Android, n))
			}
		}
	}
	if m.Requires.Arch != "" {
		if a, ok := e.Facts["cpu.arch"]; ok && fmt.Sprint(a) != m.Requires.Arch {
			why = append(why, "needs "+m.Requires.Arch+", this phone is "+fmt.Sprint(a))
		}
	}
	if m.Requires.RAMGB > 0 {
		if have, ok := reportedRAM(e.Facts); ok && have+0.5 < m.Requires.RAMGB {
			why = append(why, fmt.Sprintf("needs %.0f GB RAM, this phone has %.1f", m.Requires.RAMGB, have))
		}
	}
	if m.Requires.GPU != "" {
		g := strings.ToLower(fmt.Sprint(e.Facts["gpu.vendor"]))
		if !strings.Contains(g, strings.ToLower(m.Requires.GPU)) {
			why = append(why, "needs a "+m.Requires.GPU+" GPU")
		}
	}
	inst := e.Installed()
	for _, a := range assumeInstalled {
		inst[a] = InstallRec{}
	}
	for _, dep := range m.Requires.Modules {
		if _, ok := inst[dep]; !ok {
			why = append(why, "needs module "+dep)
		}
	}
	caps := e.Capabilities()
	for name, c := range m.Consumes {
		if c.Optional {
			continue
		}
		ok := false
		for _, pv := range caps[name] {
			if pv.Version == c.Version {
				ok = true
			}
		}
		for _, a := range assumeInstalled {
			if mm := e.Modules[a]; mm != nil {
				if pc, has := mm.Provides[name]; has && pc.Version == c.Version {
					ok = true
				}
			}
		}
		if !ok {
			why = append(why, fmt.Sprintf("needs capability %s@%d (install a module that provides it)", name, c.Version))
		}
	}
	for _, p := range m.Requires.Paths {
		if _, err := os.Stat(expand(p)); err != nil {
			why = append(why, "missing "+p)
		}
	}
	return why
}

// reportedRAM is the higher of measured memory.total_gb and profile memory.sku_gb.
// The measured total is unchanged; the SKU only fills the gap Linux does not report.
func reportedRAM(facts map[string]any) (float64, bool) {
	parse := func(v any) (float64, bool) {
		if v == nil {
			return 0, false
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(fmt.Sprint(v)), 64)
		return f, err == nil
	}
	have, ok := parse(facts["memory.total_gb"])
	sku, okSKU := parse(facts["memory.sku_gb"])
	if !okSKU {
		if p := profileForModel(fmt.Sprint(facts["device.model"])); p != nil && p.SKURamGB > 0 {
			sku, okSKU = p.SKURamGB, true
		}
	}
	if okSKU && (!ok || sku > have) {
		return sku, true
	}
	return have, ok
}

func expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home(), p[2:])
	}
	return p
}

// commandScript resolves a declared command to its script file. Undeclared
// actions keep using a file of the same name.
func commandScript(m *Module, action string) (string, []string) {
	for _, c := range m.Commands {
		if c.Name != action {
			continue
		}
		script := c.Script
		if script == "" {
			script = c.Name
		}
		return script, c.Inherits
	}
	return action, nil
}

func kitCommand(m *Module, name string) bool {
	if m == nil || name == "" {
		return false
	}
	for _, c := range m.Commands {
		if c.Name == name && c.Kind == "kit" {
			return true
		}
	}
	return false
}

func inheritsKey(key string, prefixes []string) bool {
	for _, pre := range prefixes {
		if key == pre || strings.HasPrefix(key, pre+".") {
			return true
		}
	}
	return false
}

// narrowConfig keeps a command's own settings plus the inherited keys it asked for.
// A nil or empty inherits list means the module list, which FeatureConfig already applied.
func narrowConfig(cfg Layered, moduleInherits, commandInherits []string) Layered {
	if len(commandInherits) == 0 {
		return cfg
	}
	out := Layered{}
	for k, v := range cfg {
		if !inheritsKey(k, moduleInherits) || inheritsKey(k, commandInherits) {
			out[k] = v
		}
	}
	return out
}

// Run executes a lifecycle script with the module's effective config in its env.
func (e *Engine) Run(m *Module, action string, args ...string) (string, error) {
	scriptName, inherits := commandScript(m, action)
	if scriptName == "" || strings.Contains(scriptName, "/") || strings.Contains(scriptName, "..") {
		return "", fmt.Errorf("%s: bad script name", m.ID)
	}
	script := filepath.Join(m.Dir, scriptName)
	if st, err := os.Stat(script); err != nil || st.IsDir() {
		return "", fmt.Errorf("%s has no %s script", m.ID, action)
	}
	cfg, _ := FeatureConfig(e.P, m)
	cfg = narrowConfig(cfg, m.Config.Inherits, inherits)
	main, _ := MainConfig(e.P)
	cfgJSON, _ := json.Marshal(cfg.Plain())
	envv := append(os.Environ(),
		"KIT_MODULE_ID="+m.ID,
		"KIT_MODULE_DIR="+m.Dir,
		"KIT_CONFIG_JSON="+string(cfgJSON),
	)
	for k, v := range cfg {
		if strings.HasPrefix(k, "env.") {
			envv = append(envv, strings.TrimPrefix(k, "env.")+"="+fmt.Sprint(v.V))
		}
	}
	for name := range m.Consumes {
		if pv := e.resolve(name, main); pv != nil {
			envv = append(envv, "KIT_CAP_"+strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(name))+"="+pv.Endpoint)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "bash", append([]string{script}, args...)...)
	cmd.Dir = m.Dir
	cmd.Env = envv
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	err := cmd.Run()
	return strings.TrimSpace(buf.String()), err
}

func (e *Engine) Install(id string) (string, error) {
	m := e.Modules[id]
	if m == nil {
		return "", fmt.Errorf("no module %q", id)
	}
	if why := e.Check(m, id); len(why) > 0 {
		return "", fmt.Errorf("cannot install %s: %s", id, strings.Join(why, "; "))
	}
	out, err := e.Run(m, "install")
	if err != nil {
		return out, err
	}
	inst := e.Installed()
	inst[id] = InstallRec{Version: m.Version, Source: m.Source, InstalledAt: time.Now().Unix()}
	return out, e.saveInstalled(inst)
}

func (e *Engine) Remove(id string, purge bool) (string, error) {
	m := e.Modules[id]
	if m == nil {
		return "", fmt.Errorf("no module %q", id)
	}
	inst := e.Installed()
	if _, ok := inst[id]; !ok {
		return "", fmt.Errorf("%s is not installed", id)
	}
	// refuse if another installed module needs it
	for oid, om := range e.Modules {
		if _, ok := inst[oid]; !ok || oid == id {
			continue
		}
		for _, d := range om.Requires.Modules {
			if d == id {
				return "", fmt.Errorf("%s is needed by %s", id, oid)
			}
		}
	}
	args := []string{}
	if purge {
		args = append(args, "--purge")
	}
	out, err := e.Run(m, "remove", args...)
	if err != nil {
		return out, err
	}
	delete(inst, id)
	return out, e.saveInstalled(inst)
}

func decodeModule(path string, m *Module) error {
	_, err := toml.DecodeFile(path, m)
	return err
}
