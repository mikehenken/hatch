package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var moduleIDRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)

func slugID(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	var b strings.Builder
	dash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
			continue
		}
		if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 40 {
		out = strings.Trim(out[:40], "-")
	}
	return out
}

func lookupBin(bin string) (string, error) {
	bin = strings.TrimSpace(bin)
	if bin == "" || strings.ContainsAny(bin, "\n;|&$`") {
		return "", fmt.Errorf("need a program name")
	}
	if strings.Contains(bin, "/") {
		st, err := os.Stat(bin)
		if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
			return "", fmt.Errorf("%s is not on this phone", bin)
		}
		return bin, nil
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", fmt.Errorf("%s is not on this phone", bin)
	}
	return path, nil
}

// ModuleAdopt writes a local module that wraps a program already on the phone.
// It does not download or install packages.
func ModuleAdopt(p Paths, name, kind, bin string) (string, error) {
	switch kind {
	case "database", "agent", "service":
	default:
		return "", fmt.Errorf("kind must be database, agent, or service")
	}
	id := slugID(name)
	if !moduleIDRe.MatchString(id) || len(id) < 2 {
		return "", fmt.Errorf("name must become an id like my-tool")
	}
	e := LoadEngine(p)
	if m := e.Modules[id]; m != nil && m.Source == "core" {
		return "", fmt.Errorf("%s is already a built-in module", id)
	}
	dir := filepath.Join(p.Local, id)
	if _, err := os.Stat(dir); err == nil {
		return "", fmt.Errorf("%s already exists", dir)
	}
	abs, err := lookupBin(bin)
	if err != nil {
		return "", err
	}
	if err := writeAdopted(dir, id, name, kind, abs); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	Journal(p, "cli", "module.adopt", id, kind+" "+abs, true)
	return dir, nil
}

func writeAdopted(dir, id, name, kind, abs string) error {
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		return err
	}
	capName := map[string]string{"database": "database.local", "agent": "agent.cli", "service": "tool.local"}[kind]
	manifest := fmt.Sprintf(`schema = 1
kit_api = ">=1 <2"
id = %q
name = %q
version = "0.1.0"
category = %q
side = "host"
summary = "Registered on this phone. Wraps %s. Kit did not install it."

[provides]
%q = { version = 1, endpoint = %q }

[config]
inherits = ["logging"]

[[commands]]
name = "doctor"
kind = "lifecycle"
script = "doctor"

[risk]
network = "localhost"
downloads = []
privileges = []
`, id, name, adoptCategory(kind), abs, capName, abs)
	files := map[string]string{
		"module.toml": manifest,
		"defaults.toml": "tool.bin = " + strconvQuote(abs) + "\ntool.kind = " + strconvQuote(kind) + "\n",
		"install":       "#!/bin/bash\nset -e\necho \"registered " + id + "\"\n",
		"remove":        "#!/bin/bash\necho \"stopped tracking " + id + "; the program was not deleted\"\n",
		"doctor": `#!/bin/bash
set -e
bin=$(python3 -c 'import json,os; print(json.loads(os.environ.get("KIT_CONFIG_JSON") or "{}").get("tool.bin",""))')
if [ -z "$bin" ] || { [ ! -x "$bin" ] && ! command -v "$bin" >/dev/null; }; then
  echo "missing ${bin:-program}"
  exit 1
fi
echo "ok $bin"
`,
		"docs/runbook.md": "---\ntitle: " + name + "\ndescription: Registered local program.\ntags: [module]\n---\n\n# " + name + "\n\nWraps `" + abs + "`. Kit did not install this program.\n",
	}
	for fname, body := range files {
		mode := os.FileMode(0o644)
		if !strings.Contains(fname, ".") {
			mode = 0o755
		}
		if err := os.WriteFile(filepath.Join(dir, fname), []byte(body), mode); err != nil {
			return err
		}
	}
	return nil
}

func adoptCategory(kind string) string {
	switch kind {
	case "agent":
		return "agent"
	case "database":
		return "runtime"
	default:
		return "device"
	}
}

func strconvQuote(s string) string {
	return fmt.Sprintf("%q", s)
}
