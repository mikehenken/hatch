package main

// Remote MCP: kit's tools over streamable HTTP for a cloud agent,
// published through a Cloudflare Tunnel behind Cloudflare Access.
//
// Layers, outermost first:
//  1. Cloudflare Access service token (checked at Cloudflare's edge).
//  2. Its own bearer token (config/remote-token), not the daemon token.
//  3. security.remote_mcp must be true: the kill switch. Agents cannot set security.* keys.
//  4. remote.security_level: read | ask | allow | run-everything (kit + shell; ask needs Approve).

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const remoteClient = "agent:remote"

func RemoteToken(p Paths) string {
	f := filepath.Join(p.Config, "remote-token")
	if b, err := os.ReadFile(f); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b))
	}
	buf := make([]byte, 32)
	_, _ = rand.Read(buf)
	t := base64.RawURLEncoding.EncodeToString(buf)
	_ = os.WriteFile(f, []byte(t), 0o600)
	return t
}

func RemoteEnabled(p Paths) bool {
	main, _ := MainConfig(p)
	v, ok := main["security.remote_mcp"]
	return ok && fmt.Sprint(v.V) == "true"
}

// RemoteSecurityLevel returns read|ask|allow|run-everything (default ask).
// Feature config for remote-mcp wins over main when set.
func RemoteSecurityLevel(p Paths) string {
	if m := LoadEngine(p).Modules["remote-mcp"]; m != nil {
		if cfg, _ := FeatureConfig(p, m); cfg != nil {
			if v, ok := cfg["remote.security_level"]; ok && fmt.Sprint(v.V) != "" {
				return normalizeRemoteLevel(fmt.Sprint(v.V))
			}
		}
	}
	main, _ := MainConfig(p)
	if v, ok := main["remote.security_level"]; ok && fmt.Sprint(v.V) != "" {
		return normalizeRemoteLevel(fmt.Sprint(v.V))
	}
	return "ask"
}

func normalizeRemoteLevel(s string) string {
	switch s {
	case "read", "ask", "allow", "run-everything":
		return s
	default:
		return "ask"
	}
}

// ---- approvals ----

type Approval struct {
	ID      string `json:"id"`
	Who     string `json:"who"`
	Action  string `json:"action"`
	Detail  string `json:"detail"`
	Created int64  `json:"created"`
	Expires int64  `json:"expires"`
	State   string `json:"state"` // pending | approved | denied | expired
	done    chan struct{}
}

var approvals = struct {
	sync.Mutex
	m map[string]*Approval
}{m: map[string]*Approval{}}

const approvalWait = 2 * time.Minute

// waitApproval blocks until a person decides, or the wait runs out (= denied).
func waitApproval(p Paths, who, action, detail string) bool {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	now := time.Now()
	a := &Approval{ID: fmt.Sprintf("%x", b), Who: who, Action: action, Detail: detail, Created: now.Unix(),
		Expires: now.Add(approvalWait).Unix(), State: "pending", done: make(chan struct{})}
	approvals.Lock()
	approvals.m[a.ID] = a
	approvals.Unlock()
	Journal(p, who, "approval asked", action, detail, true)
	select {
	case <-a.done:
	case <-time.After(approvalWait):
		approvals.Lock()
		if a.State == "pending" {
			a.State = "expired"
		}
		approvals.Unlock()
	}
	approvals.Lock()
	ok := a.State == "approved"
	approvals.Unlock()
	go func() { time.Sleep(10 * time.Minute); approvals.Lock(); delete(approvals.m, a.ID); approvals.Unlock() }()
	return ok
}

func decideApproval(p Paths, id, decision, by string) (*Approval, error) {
	approvals.Lock()
	defer approvals.Unlock()
	a := approvals.m[id]
	if a == nil {
		return nil, fmt.Errorf("no such approval")
	}
	if a.State != "pending" {
		return a, fmt.Errorf("already %s", a.State)
	}
	if decision == "approve" {
		a.State = "approved"
	} else {
		a.State = "denied"
	}
	close(a.done)
	Journal(p, by, "approval "+a.State, a.Action, a.Detail, true)
	return a, nil
}

func pendingApprovals() []Approval {
	approvals.Lock()
	defer approvals.Unlock()
	out := []Approval{}
	for _, a := range approvals.m {
		if a.State == "pending" {
			out = append(out, *a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created < out[j].Created })
	return out
}

// remoteGuard runs before tierCheck for the remote client.
// remote.security_level decides whether non-reads need Approve.
func remoteGuard(p Paths, r *http.Request) (handled bool, err error) {
	if who(r) != remoteClient {
		return false, nil
	}
	if !RemoteEnabled(p) {
		return true, fmt.Errorf("remote access is off (security.remote_mcp = false)")
	}
	level := RemoteSecurityLevel(p)
	isRead := r.Method == "GET"
	if level == "read" && !isRead {
		return true, fmt.Errorf("remote.security_level is \"read\": only read tools are allowed")
	}
	if isRead || level == "allow" || level == "run-everything" {
		return true, nil
	}
	// ask (default): every non-read waits for Approve
	detail := ""
	if r.Body != nil {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		detail = string(b)
	}
	if !waitApproval(p, remoteClient, r.Method+" "+r.URL.Path+qs(r), detail) {
		return true, fmt.Errorf("not approved (declined or no answer within 2 minutes)")
	}
	return true, nil
}

func qs(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}
	return "?" + r.URL.RawQuery
}

func approvalRoutes(p Paths, h func(string, http.HandlerFunc)) {
	h("GET /v1/approvals", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"approvals":       pendingApprovals(),
			"remote_enabled":  RemoteEnabled(p),
			"security_level":  RemoteSecurityLevel(p),
		})
	})
	h("POST /v1/approvals/{id}/{decision}", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(who(r), "agent") {
			writeJSON(w, 403, map[string]string{"error": "approvals are for people (app or CLI)"})
			return
		}
		d := r.PathValue("decision")
		if d != "approve" && d != "deny" {
			writeJSON(w, 400, map[string]string{"error": "approve or deny"})
			return
		}
		a, err := decideApproval(p, r.PathValue("id"), d, who(r))
		if err != nil {
			writeJSON(w, 409, map[string]any{"error": err.Error(), "approval": a})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "approval": a})
	})
}

// ---- the HTTP MCP endpoint (kit mcp-remote) ----

func MCPRemote(p Paths, addr string) error {
	token := Token(p)
	rtoken := RemoteToken(p)
	base := env("KIT_URL", "http://127.0.0.1:8765")
	client := &http.Client{Timeout: approvalWait + 8*time.Minute}
	_ = os.Setenv("KIT_REMOTE_LEVEL", RemoteSecurityLevel(p))
	mux := http.NewServeMux()
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		_ = os.Setenv("KIT_REMOTE_LEVEL", RemoteSecurityLevel(p))
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(rtoken)) != 1 {
			writeJSON(w, 401, map[string]string{"error": "bad token"})
			return
		}
		if !RemoteEnabled(p) {
			writeJSON(w, 403, map[string]string{"error": "remote access is off on the phone"})
			return
		}
		if r.Method != "POST" {
			w.Header().Set("Allow", "POST")
			w.WriteHeader(405) // no server-initiated stream
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "parse error"}})
			return
		}
		if req.ID == nil { // notification
			w.WriteHeader(202)
			return
		}
		res, rpcErr := mcpHandle(client, base, token, remoteClient, req.Method, req.Params)
		if rpcErr != nil {
			writeJSON(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": rpcErr})
			return
		}
		writeJSON(w, 200, map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
	})
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) })
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	fmt.Println("kit remote MCP on http://" + addr + "/mcp")
	return srv.ListenAndServe()
}

// cliCall sends one request to the running daemon as the CLI (a person).
func cliCall(p Paths, method, path string) (string, error) {
	req, _ := http.NewRequest(method, env("KIT_URL", "http://127.0.0.1:8765")+path, nil)
	req.Header.Set("Authorization", "Bearer "+Token(p))
	req.Header.Set("X-Kit-Client", "cli")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("%s", strings.TrimSpace(string(b)))
	}
	return strings.TrimSpace(string(b)), nil
}
