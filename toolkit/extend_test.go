package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestNarrowConfig(t *testing.T) {
	cfg := Layered{
		"logging.profile": {V: "debug"},
		"security.bind":   {V: "127.0.0.1"},
		"tool.bin":        {V: "/bin/true"},
	}
	out := narrowConfig(cfg, []string{"logging", "security"}, []string{"logging"})
	if _, ok := out["security.bind"]; ok {
		t.Fatalf("inherited key the command did not list was kept: %+v", out["security.bind"])
	}
	if out["logging.profile"].V != "debug" {
		t.Fatalf("listed inherited key missing: %+v", out["logging.profile"])
	}
	if out["tool.bin"].V != "/bin/true" {
		t.Fatalf("module key missing: %+v", out["tool.bin"])
	}
}

func TestCreateDoc(t *testing.T) {
	p := testPaths(t)
	docs := filepath.Join(t.TempDir(), "hub")
	if err := os.WriteFile(p.Config+"/kit.toml", []byte("[docs]\npath = "+strconv.Quote(docs)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateDoc(p, "Field note", "..", "nope", "test"); err == nil {
		t.Fatal("group .. should be rejected")
	}
	if _, err := CreateDoc(p, "Field note", "a/b/c", "nope", "test"); err == nil {
		t.Fatal("group with a second slash should be rejected")
	}
	body := "# Field note\n\nKept.\n"
	rel, err := CreateDoc(p, "Field note", "lab", body, "test")
	if err != nil {
		t.Fatal(err)
	}
	if rel != "lab/field-note.md" {
		t.Fatalf("path %q", rel)
	}
	got, err := openDoc(p, rel)
	if err != nil {
		t.Fatal(err)
	}
	if got != body {
		t.Fatalf("read-back %q", got)
	}
}

func TestCheckRAMSKU(t *testing.T) {
	p := testPaths(t)
	e := LoadEngine(p)
	m := &Module{}
	m.Requires.RAMGB = 12
	e.Facts = map[string]any{"memory.total_gb": 10.8, "memory.sku_gb": 12}
	if why := e.Check(m); len(why) != 0 {
		t.Fatalf("sku 12 should allow ram_gb 12: %v", why)
	}
	e.Facts = map[string]any{"memory.total_gb": 8}
	if why := e.Check(m); len(why) == 0 {
		t.Fatal("8 GB without sku should block ram_gb 12")
	}
	e.Facts = map[string]any{"device.model": "SM-F966U", "memory.total_gb": 10.8}
	if why := e.Check(m); len(why) != 0 {
		t.Fatalf("profile sku should allow 12 GB before probe writes the fact: %v", why)
	}
}

func TestProfileProblemsFold(t *testing.T) {
	prof := profileByID("sm-f966u")
	if prof == nil {
		t.Fatal("sm-f966u profile missing")
	}
	facts := map[string]string{
		"device.model":    "SM-F966U",
		"android.sdk":     "37",
		"soc.model":       "SM8750",
		"gpu.vendor":      "adreno",
		"memory.total_gb": "10.8",
		"memory.sku_gb":   "12",
	}
	if probs := prof.problems(facts); len(probs) != 0 {
		t.Fatalf("live phone should match: %v", probs)
	}
	delete(facts, "memory.sku_gb")
	if probs := prof.problems(facts); len(probs) == 0 {
		t.Fatal("missing sku should fail")
	}
	facts["memory.sku_gb"] = "12"
	facts["memory.total_gb"] = "9.5"
	if probs := prof.problems(facts); len(probs) == 0 {
		t.Fatal("measured RAM outside 10–12 should fail")
	}
	probed := map[string]string{"device.model": "SM-F966U", "memory.total_gb": "10.8"}
	addDisplayFacts(probed)
	if probed["memory.sku_gb"] != "12" {
		t.Fatalf("probe sku %q", probed["memory.sku_gb"])
	}
	if probed["memory.total_gb"] != "10.8" {
		t.Fatalf("measured RAM changed: %q", probed["memory.total_gb"])
	}
}

func TestModuleAdopt(t *testing.T) {
	p := testPaths(t)
	_, err := ModuleAdopt(p, "Missing Tool", "service", "kit-adopt-missing-zz")
	if err == nil || !strings.Contains(err.Error(), "not on this phone") {
		t.Fatalf("missing binary: %v", err)
	}
	binDir := t.TempDir()
	bin := filepath.Join(binDir, "fold7-sample")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir, err := ModuleAdopt(p, "Sample Tool", "service", "fold7-sample")
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		t.Fatalf("adopt should return a directory, got %q (%v)", dir, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "module.toml")); err != nil {
		t.Fatal(err)
	}
	e := LoadEngine(p)
	if e.Modules["sample-tool"] == nil || e.Modules["sample-tool"].Source != "local" {
		t.Fatalf("local module missing: %v", e.Errors)
	}
}

func TestBundleInstall(t *testing.T) {
	p := testPaths(t)
	dir := filepath.Join(p.Core, "modules", "bundled")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("module.toml", `schema = 1
id = "bundled"
name = "Bundled"
version = "1.0.0"
category = "device"
summary = "Fixture for bundle install."
[risk]
network = "none"
`, 0o644)
	write("install", "#!/bin/bash\necho bundled-ok\n", 0o755)
	write("remove", "#!/bin/bash\necho removed\n", 0o755)
	write("doctor", "#!/bin/bash\necho ok\n", 0o755)
	bundle := filepath.Join(p.Core, "bundles", "starter")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "bundle.toml"), []byte("id = \"starter\"\nname = \"Starter\"\nmodules = [\"bundled\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := BundleInstall(p, "starter")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "bundled-ok") {
		t.Fatalf("install output: %q", out)
	}
	if _, ok := LoadEngine(p).Installed()["bundled"]; !ok {
		t.Fatal("bundle module was not recorded as installed")
	}
}

func TestCloudflareLintAndDoctor(t *testing.T) {
	p := testPaths(t)
	if n := Lint(p, []string{"modules/cloudflare"}); n != 0 {
		t.Fatalf("cloudflare lint failed: %d", n)
	}
	cmd := exec.Command("bash", "modules/cloudflare/doctor")
	cmd.Env = append(os.Environ(), `KIT_CONFIG_JSON={"cloudflare.account_id":"SECRETVALUE","cloudflare.zone":""}`)
	out, err := cmd.CombinedOutput()
	if err == nil || strings.Contains(string(out), "SECRETVALUE") || !strings.Contains(string(out), "cloudflare.zone") {
		t.Fatalf("doctor out=%q err=%v", out, err)
	}
	if strings.Contains(string(out), "cloudflare.account_id") {
		t.Fatalf("set account id should not be listed as missing: %q", out)
	}
}

func TestMergeProbeFacts(t *testing.T) {
	prev := map[string]string{
		"device.model":    "SM-F966U",
		"device.maker":    "samsung",
		"android.build":   "samsung/q7qsqw/q7q:17/old",
		"android.release": "17",
		"android.sdk":     "37",
		"memory.total_gb": "10.8",
		"probed_at":       "1795148872",
	}
	fresh := map[string]string{
		"device.model":    "",
		"device.maker":    "",
		"android.build":   "",
		"android.release": "",
		"android.sdk":     "",
		"memory.total_gb": "10.8",
		"gpu.vendor":      "adreno",
		"cpu.arch":        "arm64",
	}
	got, changed := mergeProbeFacts(fresh, prev)
	if changed {
		t.Fatal("empty fingerprint must not count as an OS change")
	}
	if got["device.model"] != "SM-F966U" || got["android.build"] != prev["android.build"] {
		t.Fatalf("previous facts were dropped: %+v", got)
	}
	if _, ok := got["probed_at"]; ok {
		t.Fatal("probed_at is not a device fact")
	}
	fresh["android.build"] = "samsung/q7qsqw/q7q:17/new"
	got, changed = mergeProbeFacts(fresh, prev)
	if !changed || got["android.build"] != "samsung/q7qsqw/q7q:17/new" {
		t.Fatalf("real fingerprint change: changed=%v build=%q", changed, got["android.build"])
	}
	if got["device.model"] != "SM-F966U" {
		t.Fatal("unrelated empty fields should still be kept")
	}
}

func TestProbeKeepsModelWhenGetpropFails(t *testing.T) {
	if readProp("ro.product.model") != "" {
		t.Skip("this environment can read ro.product.model")
	}
	p := testPaths(t)
	body := `probed_at = 1

[android]
build = "samsung/q7qsqw/q7q:17/old"
release = "17"
sdk = 37

[device]
maker = "samsung"
model = "SM-F966U"

[memory]
total_gb = 10.8

[soc]
model = "SM8750"
`
	if err := os.WriteFile(filepath.Join(p.State, "facts.toml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	facts, changed := Probe(p)
	if changed {
		t.Fatal("failed property read was reported as an OS change")
	}
	if facts["device.model"] != "SM-F966U" || facts["soc.model"] != "SM8750" || facts["android.build"] == "" {
		t.Fatalf("probe dropped known facts: model=%q soc=%q build=%q", facts["device.model"], facts["soc.model"], facts["android.build"])
	}
	if facts["memory.sku_gb"] != "12" {
		t.Fatalf("restored model should still attach the Fold 7 sku, got %q", facts["memory.sku_gb"])
	}
}
