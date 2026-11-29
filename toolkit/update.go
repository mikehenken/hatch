package main

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// ---- kit module new: scaffold a local module (never touched by updates) ----

func ModuleNew(p Paths, id, category string) (string, error) {
	if id == "" || strings.ContainsAny(id, "/ .") {
		return "", fmt.Errorf("module id must be a simple name like my-tool")
	}
	if category == "" {
		category = "media"
	}
	dir := filepath.Join(p.Local, id)
	if _, err := os.Stat(dir); err == nil {
		return "", fmt.Errorf("%s already exists", dir)
	}
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		return "", err
	}
	files := map[string]string{
		"module.toml": fmt.Sprintf(`schema = 1
kit_api = ">=1 <2"
id = %q
name = %q
version = "0.1.0"
category = %q       # runtime, display, desktop-app, editor, agent, inference-provider,
                    # local-model, model-store, media, cloud, security, observability, device
side = "host"       # host (Termux), guest (Ubuntu) or both
summary = "What this does, in one line"

# What must be true before install. Delete what you do not need.
[requires]
# android = 31      # minimum SDK
# ram_gb = 4
# modules = ["sshd"]
# paths = ["~/my-tool/run.sh"]

# Capabilities this module offers to others, and uses from others.
[provides]
# "inference.openai-compatible" = { version = 1, endpoint = "http://127.0.0.1:8080/v1" }

[consumes]
# "secrets.broker" = { version = 1, optional = true }

[config]
inherits = ["logging", "security.bind", "resources.autostart"]

# One block per long-running process. match = a substring of its command line.
# [[services]]
# name = %q
# match = "my-tool serve"
# port = 8080
# autostart = false

[risk]
network = "localhost"   # none, localhost, lan, internet
downloads = []
privileges = []
`, id, id, category, id),
		"defaults.toml": "# Default settings for this module (layer 1). Users override them in\n# ~/.config/kit/features/" + id + ".toml without editing this file.\n[service]\n# port = 8080\n",
		"install":       "#!/bin/bash\n# Idempotent. $KIT_CONFIG_JSON holds the effective config.\nset -e\necho \"installed " + id + "\"\n",
		"remove":        "#!/bin/bash\n# Leave user data unless called with --purge.\necho \"removed " + id + "\"\n",
		"doctor":        "#!/bin/bash\n# Exit 0 when healthy; print one line that says why.\necho ok\n",
		"start":         "#!/bin/bash\n# Start in the background; return quickly.\necho \"start " + id + ": not implemented\"\n",
		"stop":          "#!/bin/bash\necho \"stop " + id + ": not implemented\"\n",
		"docs/runbook.md": "---\ntitle: " + id + "\ndescription: How to use " + id + ".\ntags: [module]\n---\n\n# " + id + "\n\nWhat it is, how to start it, what can go wrong.\n",
	}
	for name, body := range files {
		mode := os.FileMode(0o644)
		if !strings.Contains(name, ".") {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), mode); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// ---- kit update: preflight, backup, stage, migrate, smoke test, switch, rollback (§9a) ----

func Update(p Paths, src string, log func(string)) error {
	if src == "" {
		src = filepath.Join(home(), "code/kit")
	}
	src, _ = filepath.Abs(src)
	releases := filepath.Join(filepath.Dir(p.Core), "releases")
	stamp := time.Now().Format("20060102-150405")
	stage := filepath.Join(releases, stamp)
	prev, _ := os.Readlink(p.Core)

	log("1/7 stage: copy " + src + " -> " + stage)
	if err := copyTree(src, stage); err != nil {
		return err
	}
	log("    build kit in the staged tree")
	if out, err := run(stage, "go", "build", "-o", "kit", "."); err != nil {
		_ = os.Rename(stage, stage+".failed")
		return fmt.Errorf("build failed, nothing changed:\n%s", out)
	}
	newBin := filepath.Join(stage, "kit")
	envStaged := append(os.Environ(), "KIT_CORE="+stage)

	log("2/7 preflight: every installed module, local ones too, against the new kit")
	cmd := exec.Command(newBin, "preflight")
	cmd.Env = envStaged
	out, err := cmd.CombinedOutput()
	log(indent(string(out)))
	if err != nil {
		policy := "block"
		if main, _ := MainConfig(p); main["update.on_incompatible"].V != nil {
			policy = fmt.Sprint(main["update.on_incompatible"].V)
		}
		if policy == "block" {
			_ = os.Rename(stage, stage+".failed")
			return fmt.Errorf("preflight failed; update blocked (set update.on_incompatible = \"disable\" to disable such modules instead). Staged copy left at %s.failed", stage)
		}
		log("    on_incompatible = disable: incompatible local modules will be skipped by the new kit")
	}

	log("3/7 backup: config and state")
	bk := filepath.Join(p.State, "backups", "pre-update-"+stamp+".tar.gz")
	if err := tarDirs(bk, map[string]string{"config": p.Config, "state": p.State}); err != nil {
		return fmt.Errorf("backup failed, nothing changed: %w", err)
	}
	log("    " + bk)

	log("4/7 migrate: recorded config migrations not yet applied")
	if err := migrate(p, stage, log); err != nil {
		return fmt.Errorf("migration failed (config restored from backup): %w", restoreConfig(p, bk, err))
	}

	log("5/7 smoke test: staged kit reads config; doctor may not fail anything that passes today")
	failing := func(bin string, env []string) map[string]bool {
		c := exec.Command(bin, "doctor")
		c.Env = env
		out, _ := c.CombinedOutput()
		f := map[string]bool{}
		for _, l := range strings.Split(string(out), "\n") {
			if fs := strings.Fields(l); len(fs) > 1 && fs[0] == "FAIL" {
				f[fs[1]] = true
			}
		}
		return f
	}
	cmd = exec.Command(newBin, "status")
	cmd.Env = envStaged
	statusOut, statusErr := cmd.CombinedOutput()
	before := failing(filepath.Join(prev, "kit"), os.Environ())
	after := failing(newBin, envStaged)
	var regressions []string
	for id := range after {
		if !before[id] {
			regressions = append(regressions, id)
		}
	}
	if len(before) > 0 {
		var known []string
		for id := range before {
			known = append(known, id)
		}
		log("    already failing before the update (ignored): " + strings.Join(known, ", "))
	}
	if statusErr != nil || len(regressions) > 0 {
		log(indent(string(statusOut)))
		if len(regressions) > 0 {
			log("    newly failing: " + strings.Join(regressions, ", "))
		}
		_ = os.Rename(stage, stage+".failed")
		return fmt.Errorf("smoke test failed; still on %s. Staged copy at %s.failed", prev, stage)
	}

	log("6/7 switch: core -> " + stage)
	_ = os.WriteFile(filepath.Join(p.State, "core.previous"), []byte(prev), 0o600)
	tmp := p.Core + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(stage, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.Core); err != nil {
		return err
	}
	_ = os.Symlink(newBin, filepath.Join(os.Getenv("PREFIX"), "bin", "kit.new"))
	_ = os.Rename(filepath.Join(os.Getenv("PREFIX"), "bin", "kit.new"), filepath.Join(os.Getenv("PREFIX"), "bin", "kit"))

	log("7/7 restart the daemon and verify")
	_, _ = run("", "sh", "-c", "SVDIR=$PREFIX/var/service sv restart kitd")
	time.Sleep(2 * time.Second)
	if _, err := run("", "sh", "-c", `curl -sf -m 3 -H "Authorization: Bearer $(cat `+p.Config+`/token)" 127.0.0.1:8765/v1/health`); err != nil {
		log("    daemon did not come back: rolling back to " + prev)
		_ = os.Remove(tmp)
		_ = os.Symlink(prev, tmp)
		_ = os.Rename(tmp, p.Core)
		_ = os.Symlink(filepath.Join(prev, "kit"), filepath.Join(os.Getenv("PREFIX"), "bin", "kit.new"))
		_ = os.Rename(filepath.Join(os.Getenv("PREFIX"), "bin", "kit.new"), filepath.Join(os.Getenv("PREFIX"), "bin", "kit"))
		_, _ = run("", "sh", "-c", "SVDIR=$PREFIX/var/service sv restart kitd")
		return fmt.Errorf("rolled back to %s", prev)
	}
	log("done. Previous core kept at " + prev + " (kit rollback switches back)")
	Journal(p, "cli", "kit.update", stamp, "from "+prev, true)
	return nil
}

func Rollback(p Paths) error {
	releases := filepath.Join(filepath.Dir(p.Core), "releases")
	cur, _ := os.Readlink(p.Core)
	ents, _ := os.ReadDir(releases)
	target := ""
	if b, err := os.ReadFile(filepath.Join(p.State, "core.previous")); err == nil {
		if t := strings.TrimSpace(string(b)); t != "" && t != cur {
			if _, err := os.Stat(filepath.Join(t, "kit")); err == nil {
				target = t
			}
		}
	}
	if target == "" {
		var names []string
		for _, e := range ents {
			if e.IsDir() && !strings.HasSuffix(e.Name(), ".failed") && filepath.Join(releases, e.Name()) != cur {
				names = append(names, e.Name())
			}
		}
		if len(names) == 0 {
			return fmt.Errorf("no earlier release in %s", releases)
		}
		sort.Strings(names)
		target = filepath.Join(releases, names[len(names)-1])
	}
	_ = os.WriteFile(filepath.Join(p.State, "core.previous"), []byte(cur), 0o600)
	tmp := p.Core + ".new"
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.Core); err != nil {
		return err
	}
	_, _ = run("", "sh", "-c", "ln -sf "+filepath.Join(target, "kit")+" $PREFIX/bin/kit && SVDIR=$PREFIX/var/service sv restart kitd")
	Journal(p, "cli", "kit.rollback", target, "from "+cur, true)
	fmt.Println("core ->", target)
	return nil
}

// Preflight is run by the *new* binary: it reports installed modules it cannot load.
func Preflight(p Paths) bool {
	e := LoadEngine(p)
	inst := e.Installed()
	ok := true
	for id := range inst {
		if _, loaded := e.Modules[id]; !loaded {
			reason := "not found"
			for dir, er := range e.Errors {
				if filepath.Base(dir) == id {
					reason = er
				}
			}
			fmt.Printf("FAIL %-16s %s\n", id, reason)
			ok = false
		} else {
			fmt.Printf("ok   %-16s\n", id)
		}
	}
	return ok
}

func migrate(p Paths, stage string, log func(string)) error {
	done := map[string]bool{}
	rec := filepath.Join(p.State, "migrations.applied")
	if b, err := os.ReadFile(rec); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			done[strings.TrimSpace(l)] = true
		}
	}
	files, _ := filepath.Glob(filepath.Join(stage, "migrations", "*.sh"))
	sort.Strings(files)
	for _, f := range files {
		name := filepath.Base(f)
		if done[name] {
			continue
		}
		log("    run " + name)
		cmd := exec.Command("bash", f)
		cmd.Env = append(os.Environ(), "KIT_CONFIG="+p.Config, "KIT_STATE="+p.State)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v\n%s", name, err, out)
		}
		fh, _ := os.OpenFile(rec, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fh.WriteString(name + "\n")
		fh.Close()
	}
	return nil
}

func restoreConfig(p Paths, backup string, cause error) error {
	if _, err := run(filepath.Dir(p.Config), "sh", "-c", "tar -xzf "+backup+" --strip-components=1 -C "+p.Config+" config"); err != nil {
		return fmt.Errorf("%v; restore also failed: %v", cause, err)
	}
	return cause
}

func run(dir, name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	if dir != "" {
		c.Dir = dir
	}
	out, err := c.CombinedOutput()
	return string(out), err
}

func indent(s string) string {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return ""
	}
	return "    " + strings.ReplaceAll(s, "\n", "\n    ")
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if info.IsDir() && (info.Name() == ".git" || info.Name() == "releases") {
			return filepath.SkipDir
		}
		if rel == "kit" { // old binary
			return nil
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode()|0o700)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			l, _ := os.Readlink(path)
			return os.Symlink(l, target)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		o, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode())
		if err != nil {
			return err
		}
		defer o.Close()
		_, err = io.Copy(o, in)
		return err
	})
}

func tarDirs(dst string, dirs map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	for prefix, dir := range dirs {
		err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() || strings.Contains(path, "/backups/") || strings.HasSuffix(path, "metrics.jsonl") {
				return nil
			}
			rel, _ := filepath.Rel(dir, path)
			hdr, _ := tar.FileInfoHeader(info, "")
			hdr.Name = prefix + "/" + rel
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			in, err := os.Open(path)
			if err != nil {
				return nil
			}
			defer in.Close()
			_, err = io.Copy(tw, in)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}
