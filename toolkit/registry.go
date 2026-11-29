package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Community registries (platform-design §9): plain git repositories with
// modules/<id>/module.toml. Each is pinned to a commit; module ids must start
// with "<registry>-" so registries cannot shadow core or each other.

type Registry struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Commit string `json:"commit"`
}

func registriesDir(p Paths) string  { return filepath.Join(filepath.Dir(p.Local), "registries") }
func registriesFile(p Paths) string { return filepath.Join(p.State, "registries.json") }

func Registries(p Paths) []Registry {
	var rs []Registry
	if b, err := os.ReadFile(registriesFile(p)); err == nil {
		_ = json.Unmarshal(b, &rs)
	}
	return rs
}

func saveRegistries(p Paths, rs []Registry) error {
	b, _ := json.MarshalIndent(rs, "", "  ")
	return os.WriteFile(registriesFile(p), b, 0o600)
}

var regName = regexp.MustCompile(`^[a-z][a-z0-9]{1,20}$`)

func RegistryAdd(p Paths, name, url string) (string, error) {
	if !regName.MatchString(name) {
		return "", fmt.Errorf("registry name must be 2-21 lowercase letters/digits")
	}
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "/") {
		return "", fmt.Errorf("use an https:// git URL (or a local path for testing)")
	}
	for _, r := range Registries(p) {
		if r.Name == name {
			return "", fmt.Errorf("registry %s already added", name)
		}
	}
	dir := filepath.Join(registriesDir(p), name)
	if out, err := exec.Command("git", "clone", "--depth", "1", url, dir).CombinedOutput(); err != nil {
		return "", fmt.Errorf("clone failed: %s", out)
	}
	commit := gitHead(dir)
	rs := append(Registries(p), Registry{name, url, commit})
	if err := saveRegistries(p, rs); err != nil {
		return "", err
	}
	Journal(p, "cli", "registry.add", name, url+" @ "+commit, true)
	return commit, nil
}

// RegistryUpdate fetches and shows what would change; --apply moves the pin.
func RegistryUpdate(p Paths, name string, apply bool) (string, error) {
	rs := Registries(p)
	for i, r := range rs {
		if r.Name != name {
			continue
		}
		dir := filepath.Join(registriesDir(p), name)
		if out, err := exec.Command("git", "-C", dir, "fetch", "--depth", "50", "origin").CombinedOutput(); err != nil {
			return "", fmt.Errorf("fetch failed: %s", out)
		}
		newC := strings.TrimSpace(gitOut(dir, "rev-parse", "--short", "FETCH_HEAD"))
		diff := gitOut(dir, "diff", "--stat", r.Commit, "FETCH_HEAD", "--", "modules")
		if !apply {
			return fmt.Sprintf("%s: pinned %s, upstream %s\n%s\nreview, then: kit registry update %s --apply", name, r.Commit, newC, diff, name), nil
		}
		if out, err := exec.Command("git", "-C", dir, "checkout", "--quiet", "FETCH_HEAD").CombinedOutput(); err != nil {
			return "", fmt.Errorf("checkout failed: %s", out)
		}
		rs[i].Commit = newC
		Journal(p, "cli", "registry.update", name, r.Commit+" -> "+newC, true)
		return "pinned " + name + " to " + newC, saveRegistries(p, rs)
	}
	return "", fmt.Errorf("no registry %s", name)
}

func RegistryRemove(p Paths, name string) error {
	inst := LoadEngine(p).Installed()
	for id := range inst {
		if strings.HasPrefix(id, name+"-") {
			return fmt.Errorf("module %s from this registry is installed; remove it first", id)
		}
	}
	var keep []Registry
	for _, r := range Registries(p) {
		if r.Name != name {
			keep = append(keep, r)
		}
	}
	if err := os.RemoveAll(filepath.Join(registriesDir(p), name)); err != nil {
		return err
	}
	Journal(p, "cli", "registry.remove", name, "", true)
	return saveRegistries(p, keep)
}

func gitHead(dir string) string { return strings.TrimSpace(gitOut(dir, "rev-parse", "--short", "HEAD")) }
func gitOut(dir string, args ...string) string {
	out, _ := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return string(out)
}

// loadRegistryModules is called by LoadEngine after core and local.
func (e *Engine) loadRegistryModules() {
	for _, r := range Registries(e.P) {
		files, _ := filepath.Glob(filepath.Join(registriesDir(e.P), r.Name, "modules", "*", "module.toml"))
		for _, mf := range files {
			m := &Module{}
			if err := decodeModule(mf, m); err != nil {
				e.Errors[filepath.Dir(mf)] = err.Error()
				continue
			}
			m.Dir, m.Source = filepath.Dir(mf), "registry:"+r.Name
			if !strings.HasPrefix(m.ID, r.Name+"-") {
				e.Errors[m.Dir] = fmt.Sprintf("%s: ids from registry %s must start with %q", m.ID, r.Name, r.Name+"-")
				continue
			}
			if err := checkContract(m); err != nil {
				e.Errors[m.Dir] = err.Error()
				continue
			}
			e.Modules[m.ID] = m
		}
	}
}
