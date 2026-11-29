package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPaths(t *testing.T) Paths {
	d := t.TempDir()
	p := Paths{Core: filepath.Join(d, "core"), Local: filepath.Join(d, "local"), Config: filepath.Join(d, "cfg"), State: filepath.Join(d, "state")}
	for _, x := range []string{p.Core + "/modules/demo", p.Local, p.Config + "/features/demo.d", p.State} {
		if err := os.MkdirAll(x, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w := func(path, s string) {
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w(p.Core+"/defaults.toml", "[logging]\nprofile = \"normal\"\n[security]\nbind = \"127.0.0.1\"\nlocked = [\"security.bind\"]\n")
	w(p.State+"/profile.toml", "[resources]\nram_budget_gb = 7.5\n")
	w(p.Core+"/modules/demo/module.toml", `schema = 1
kit_api = ">=1 <2"
id = "demo"
name = "Demo"
category = "media"
[provides]
"image-gen.a1111" = { version = 1, endpoint = "http://127.0.0.1:1234" }
[consumes]
"secrets.broker" = { version = 1, optional = true }
[config]
inherits = ["logging", "security.bind"]
`)
	w(p.Core+"/modules/demo/defaults.toml", "[service]\nport = 1234\n[logging]\nprofile = \"quiet\"\n")
	return p
}

func TestLayering(t *testing.T) {
	p := testPaths(t)
	os.WriteFile(p.Config+"/kit.toml", []byte("# comment kept\n[logging]\nprofile = \"debug\"\n"), 0o600)
	os.WriteFile(p.Config+"/features/demo.toml", []byte("[service]\nport = 9999\n[security]\nbind = \"0.0.0.0\"\n"), 0o600)
	os.WriteFile(p.Config+"/features/demo.d/50-x.toml", []byte("[extra]\nnote = \"hi\"\n"), 0o600)
	e := LoadEngine(p)
	m := e.Modules["demo"]
	if m == nil {
		t.Fatalf("module not loaded: %v", e.Errors)
	}
	l, errs := FeatureConfig(p, m)
	if got := l["logging.profile"]; got.V != "debug" || !strings.Contains(got.Layer, "main config") {
		t.Errorf("main should override module default for inherited key: %+v", got)
	}
	if l["service.port"].V != int64(9999) {
		t.Errorf("feature config should override module default: %+v", l["service.port"])
	}
	if l["security.bind"].V != "127.0.0.1" {
		t.Errorf("locked key must not be overridden: %+v", l["security.bind"])
	}
	if len(errs) == 0 || !strings.Contains(strings.Join(errs, " "), "locked") {
		t.Errorf("expected a locked-key warning, got %v", errs)
	}
	if l["extra.note"].V != "hi" {
		t.Errorf("drop-in not applied: %+v", l["extra.note"])
	}
	main, _ := MainConfig(p)
	if main["resources.ram_budget_gb"].Layer != "device profile" {
		t.Errorf("device profile layer missing: %+v", main["resources.ram_budget_gb"])
	}
	os.Setenv("KIT__logging__profile", "quiet")
	defer os.Unsetenv("KIT__logging__profile")
	main, _ = MainConfig(p)
	if main["logging.profile"].Layer != "session" {
		t.Errorf("session layer should win: %+v", main["logging.profile"])
	}
}

func TestSetKeyKeepsComments(t *testing.T) {
	p := testPaths(t)
	f := p.Config + "/kit.toml"
	os.WriteFile(f, []byte("# top\n[logging]\nprofile = \"normal\"  # quiet, normal, debug\n"), 0o600)
	if err := SetKey(f, "logging.profile", "debug"); err != nil {
		t.Fatal(err)
	}
	if err := SetKey(f, "agents.default_tier", "read"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	s := string(b)
	for _, want := range []string{"# top", `profile = "debug"  # quiet, normal, debug`, "[agents]", `default_tier = "read"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
}

func TestContractAndCapabilities(t *testing.T) {
	for spec, want := range map[string]bool{">=1 <2": true, ">=2": false, "1": true, "<1": false, ">0": true} {
		if apiOK(spec, 1) != want {
			t.Errorf("apiOK(%q,1) != %v", spec, want)
		}
	}
	p := testPaths(t)
	os.MkdirAll(p.Local+"/needs", 0o700)
	os.WriteFile(p.Local+"/needs/module.toml", []byte("schema = 1\nid = \"needs\"\n[consumes]\n\"image-gen.a1111\" = { version = 1 }\n"), 0o600)
	os.MkdirAll(p.Local+"/future", 0o700)
	os.WriteFile(p.Local+"/future/module.toml", []byte("schema = 1\nkit_api = \">=2\"\nid = \"future\"\n"), 0o600)
	e := LoadEngine(p)
	if _, ok := e.Modules["future"]; ok {
		t.Error("module needing kit_api >=2 must be refused")
	}
	if why := e.Check(e.Modules["needs"]); len(why) == 0 {
		t.Error("needs should be blocked until a provider is installed")
	}
	e.saveInstalled(map[string]InstallRec{"demo": {}})
	if why := e.Check(e.Modules["needs"]); len(why) != 0 {
		t.Errorf("needs should be installable once demo provides the capability: %v", why)
	}
	if caps := e.Capabilities(); len(caps["image-gen.a1111"]) != 1 {
		t.Errorf("registry: %v", caps)
	}
}

func TestDocPathCannotEscape(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "a.md"), []byte("# A"), 0o600)
	if _, err := readDoc(d, "../../etc/passwd"); err == nil {
		t.Error("non-md path should be refused")
	}
	if s, err := readDoc(d, "../a.md"); err != nil || s != "# A" {
		t.Errorf("path should be cleaned to the root: %q %v", s, err)
	}
}

func TestSplitOpenURLHidesLink(t *testing.T) {
	msg, link := splitOpenURL("paired\nKIT_OPEN_URL=t3code://pair?x=secret\n")
	if link != "t3code://pair?x=secret" || strings.Contains(msg, "secret") || msg != "paired" {
		t.Errorf("msg=%q link=%q", msg, link)
	}
}

func TestSplitHandoffHidesCopy(t *testing.T) {
	msg, h := splitHandoff("ok\nKIT_COPY=http://x/pair#token=s3cret\nKIT_OPEN_APP=com.t3tools.t3code")
	if strings.Contains(msg, "s3cret") || h["KIT_COPY"] == "" || h["KIT_OPEN_APP"] != "com.t3tools.t3code" {
		t.Errorf("msg=%q h=%v", msg, h)
	}
}

func TestSchemaValidation(t *testing.T) {
	one, ten := 1.0, 10.0
	e := SchemaEntry{Type: "int", Min: &one, Max: &ten}
	if validateValue(e, "5") != "" || validateValue(e, "11") == "" || validateValue(e, "x") == "" {
		t.Error("int range")
	}
	c := SchemaEntry{Type: "choice", Options: []string{"a", "b"}}
	if validateValue(c, "a") != "" || validateValue(c, "z") == "" {
		t.Error("choice")
	}
	if validateValue(SchemaEntry{Type: "bool"}, "yes") == "" {
		t.Error("bool")
	}
}

func TestAndroidParsing(t *testing.T) {
	ps := `PID  PPID USER      RSS S     TIME NAME            ARGS
1       0 root     9000 S 00:00:05 init            /system/bin/init second_stage
2       0 root        0 S 00:00:00 kthreadd        [kthreadd]
900     1 system  120000 S 00:01:00 system_server  system_server
4321  700 u0_a201 204800 S 00:00:09 com.reddit.frontpage com.reddit.frontpage
4400  700 u0_a201  50000 S 00:00:01 com.reddit.frontpage:push com.reddit.frontpage:push
5000  700 u0_a90   80000 S 00:00:02 com.termux      com.termux`
	top := "PID %CPU\n4321 50.0\n900 3.0\nPID %CPU\n4321 12.5\n900 1.0\n"
	pkgs := parsePackageUIDs("package:com.reddit.frontpage uid:10201\npackage:com.termux uid:10090\n")
	got := parseAndroidPS(ps, parseTopCPU(top), pkgs)
	by := map[int]Proc{}
	for _, p := range got {
		by[p.PID] = p
	}
	if _, ok := by[2]; ok {
		t.Error("kernel thread kept")
	}
	if p := by[4321]; p.Package != "com.reddit.frontpage" || p.Kind != "app" || p.Protected || p.CPU != 12.5 || p.RSS != 204800*1024 {
		t.Errorf("app row: %+v", p)
	}
	if p := by[900]; p.Kind != "system" || !p.Protected {
		t.Errorf("system row: %+v", p)
	}
	if p := by[5000]; p.Kind != "app" || !p.Protected {
		t.Errorf("termux row should be protected: %+v", p)
	}
	if _, err := AppAction(Paths{Config: t.TempDir()}, "com.termux", "stop", "test"); err == nil {
		t.Error("protected package must be refused")
	}
	if _, err := AppAction(Paths{Config: t.TempDir()}, "rm -rf /", "stop", "test"); err == nil {
		t.Error("non-package must be refused")
	}
}
