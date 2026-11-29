package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

var categories = map[string]bool{"runtime": true, "display": true, "desktop-app": true, "editor": true, "agent": true,
	"inference-provider": true, "local-model": true, "model-store": true, "media": true, "cloud": true,
	"security": true, "observability": true, "device": true, "remote-access": true}

// Lint checks every module the way registry CI would (§9): manifest contract,
// category, scripts present, executable and syntactically valid, declared commands, and bundles.
func Lint(p Paths, dirs []string) int {
	if len(dirs) == 0 {
		a, _ := filepath.Glob(filepath.Join(p.Core, "modules", "*"))
		b, _ := filepath.Glob(filepath.Join(p.Local, "*"))
		dirs = append(a, b...)
	}
	sort.Strings(dirs)
	bad := 0
	for _, d := range dirs {
		var probs []string
		mf := filepath.Join(d, "module.toml")
		m := &Module{}
		if _, err := os.Stat(mf); err != nil {
			continue
		}
		if err := decodeModule(mf, m); err != nil {
			probs = append(probs, err.Error())
		} else {
			if err := checkContract(m); err != nil {
				probs = append(probs, err.Error())
			}
			if filepath.Base(d) != m.ID {
				probs = append(probs, fmt.Sprintf("folder %q must match id %q", filepath.Base(d), m.ID))
			}
			if !categories[m.Category] {
				probs = append(probs, fmt.Sprintf("unknown category %q", m.Category))
			}
			if m.Summary == "" || m.Name == "" || m.Version == "" {
				probs = append(probs, "name, version and summary are required")
			}
			if m.Risk.Network == "" {
				probs = append(probs, "risk.network not declared")
			}
			for _, s := range []string{"install", "remove", "doctor"} {
				probs = append(probs, checkScript(d, s, true)...)
			}
			if len(m.Services) > 0 {
				for _, s := range []string{"start", "stop"} {
					probs = append(probs, checkScript(d, s, true)...)
				}
			}
			for _, o := range m.Open {
				switch o.Kind {
				case "url", "app", "termux":
				case "script":
					probs = append(probs, checkScript(d, "open", true)...)
				default:
					probs = append(probs, "open "+o.Label+": kind must be url, app, termux or script")
				}
			}
			for _, c := range m.Commands {
				script := c.Script
				if script == "" {
					script = c.Name
				}
				if script == "" || script == "." || strings.Contains(script, "/") || strings.Contains(script, "..") {
					probs = append(probs, "command "+c.Name+": script name must be a file in the module")
					continue
				}
				probs = append(probs, checkScript(d, script, true)...)
			}
			for name, c := range m.Provides {
				if c.Version < 1 {
					probs = append(probs, "provides "+name+": version must be >= 1")
				}
			}
		}
		if len(probs) == 0 {
			fmt.Printf("ok   %s\n", filepath.Base(d))
		} else {
			bad++
			fmt.Printf("FAIL %s\n     %s\n", filepath.Base(d), strings.Join(probs, "\n     "))
		}
	}
	return bad + lintBundles(p)
}

func checkScript(dir, name string, required bool) []string {
	f := filepath.Join(dir, name)
	st, err := os.Stat(f)
	if err != nil {
		if required {
			return []string{"missing " + name + " script"}
		}
		return nil
	}
	var out []string
	if st.Mode()&0o111 == 0 {
		out = append(out, name+" is not executable")
	}
	if o, err := exec.Command("bash", "-n", f).CombinedOutput(); err != nil {
		out = append(out, name+": "+strings.TrimSpace(string(o)))
	}
	return out
}

// Report: an anonymous compatibility summary the user may choose to share (§9).
func Report(p Paths) string {
	facts, _ := readTOML(filepath.Join(p.State, "facts.toml"))
	e := LoadEngine(p)
	var b strings.Builder
	b.WriteString("# kit device report (anonymous; no names, paths or keys)\n")
	for _, k := range []string{"device.maker", "device.model", "android.release", "android.sdk", "android.skin", "soc.model", "gpu.vendor", "memory.total_gb", "avf.protected_vm", "avf.vm", "termux.build"} {
		b.WriteString(fmt.Sprintf("%-18s %v\n", k, facts[k]))
	}
	b.WriteString(fmt.Sprintf("%-18s %d (go %s)\n\n", "kit_api", KitAPI, runtime.Version()))
	inst := e.Installed()
	ids := make([]string, 0, len(e.Modules))
	for id := range e.Modules {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		m := e.Modules[id]
		if m.Source != "core" {
			continue // local modules are private
		}
		st := "not installed"
		if _, ok := inst[id]; ok {
			if _, err := e.Run(m, "doctor"); err == nil {
				st = "doctor ok"
			} else {
				st = "doctor FAIL"
			}
		} else if why := e.Check(m, id); len(why) > 0 {
			st = "blocked: " + strings.Join(why, "; ")
		}
		b.WriteString(fmt.Sprintf("%-16s %-8s %s\n", id, m.Version, st))
	}
	return b.String()
}
