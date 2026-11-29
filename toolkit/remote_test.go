package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRemoteApprovals(t *testing.T) {
	dir := t.TempDir()
	p := Paths{Core: dir, Local: filepath.Join(dir, "l"), Config: filepath.Join(dir, "c"), State: filepath.Join(dir, "s")}
	for _, d := range []string{p.Config, p.State, filepath.Join(dir, "modules")} {
		_ = os.MkdirAll(d, 0o755)
	}
	req := func(method string) *http.Request {
		r := httptest.NewRequest(method, "/v1/services/x/start", strings.NewReader(""))
		r.Header.Set("X-Kit-Client", remoteClient)
		return r
	}
	// off by default: refused even for reads
	if h, err := remoteGuard(p, req("GET")); !h || err == nil {
		t.Fatal("remote access should be off by default")
	}
	_ = os.WriteFile(filepath.Join(p.Config, "kit.toml"), []byte("[security]\nremote_mcp = true\n[remote]\nsecurity_level = \"ask\"\n"), 0o644)
	if h, err := remoteGuard(p, req("GET")); !h || err != nil {
		t.Fatalf("read should pass when on: %v", err)
	}
	go func() {
		for i := 0; i < 50; i++ {
			if a := pendingApprovals(); len(a) == 1 {
				_, _ = decideApproval(p, a[0].ID, "approve", "app")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if _, err := remoteGuard(p, req("POST")); err != nil {
		t.Fatalf("approved call refused: %v", err)
	}
	go func() {
		for i := 0; i < 50; i++ {
			if a := pendingApprovals(); len(a) == 1 {
				_, _ = decideApproval(p, a[0].ID, "deny", "app")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if _, err := remoteGuard(p, req("POST")); err == nil {
		t.Fatal("denied call went through")
	}
	// other agents are untouched by the remote guard
	r := httptest.NewRequest("POST", "/v1/x", nil)
	r.Header.Set("X-Kit-Client", "agent:mcp")
	if h, _ := remoteGuard(p, r); h {
		t.Fatal("local agents must go through tierCheck")
	}
}

func TestRemoteSecurityLevels(t *testing.T) {
	dir := t.TempDir()
	p := Paths{Core: dir, Local: filepath.Join(dir, "l"), Config: filepath.Join(dir, "c"), State: filepath.Join(dir, "s")}
	_ = os.MkdirAll(p.Config, 0o755)
	_ = os.MkdirAll(p.State, 0o755)
	post := httptest.NewRequest("POST", "/v1/shell", strings.NewReader(`{"command":"true"}`))
	post.Header.Set("X-Kit-Client", remoteClient)
	get := httptest.NewRequest("GET", "/v1/health", nil)
	get.Header.Set("X-Kit-Client", remoteClient)

	write := func(level string) {
		_ = os.WriteFile(filepath.Join(p.Config, "kit.toml"), []byte("[security]\nremote_mcp = true\n[remote]\nsecurity_level = \""+level+"\"\n"), 0o644)
	}

	write("read")
	if _, err := remoteGuard(p, get); err != nil {
		t.Fatalf("read level GET: %v", err)
	}
	if _, err := remoteGuard(p, post); err == nil {
		t.Fatal("read level should refuse POST")
	}

	for _, level := range []string{"allow", "run-everything"} {
		write(level)
		if _, err := remoteGuard(p, post); err != nil {
			t.Fatalf("%s should skip approval: %v", level, err)
		}
	}

	write("ask")
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 80; i++ {
			if a := pendingApprovals(); len(a) >= 1 {
				_, _ = decideApproval(p, a[0].ID, "approve", "app")
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}()
	if _, err := remoteGuard(p, post); err != nil {
		t.Fatalf("ask+approve: %v", err)
	}
	<-done
}

func TestParseSecretsList(t *testing.T) {
	in := "NAME  STATE  PURPOSE\nFOO   set    something\nBAR   unset  other\n"
	rows := parseSecretsList(in)
	if len(rows) != 2 || !rows[0].Set || rows[1].Set || rows[0].Name != "FOO" {
		t.Fatalf("got %#v", rows)
	}
}

func TestShellQuote(t *testing.T) {
	if shellQuote("a'b") != `'a'\''b'` {
		t.Fatal(shellQuote("a'b"))
	}
}
