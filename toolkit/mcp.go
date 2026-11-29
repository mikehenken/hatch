package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// kit mcp: an MCP server (stdio, JSON-RPC 2.0) that agents use to reach the
// daemon. It is a thin client: tiers are enforced by the daemon itself
// (see tierCheck), so a misbehaving client cannot skip them.

type tool struct {
	Name, Desc, Tier string
	Method, Path     string
	Props            map[string]string // arg -> description
	Required         []string
}

var mcpTools = []tool{
	{"kit_status", "Health: memory, kit API version", "read", "GET", "/v1/health", nil, nil},
	{"kit_processes", "Processes owned by the Termux user, with memory, CPU, owning module", "read", "GET", "/v1/processes", nil, nil},
	{"kit_services", "Services of installed modules: running or not, port, memory", "read", "GET", "/v1/services", nil, nil},
	{"kit_modules", "All modules: installed, available, blocked (with reasons), categories, capabilities", "read", "GET", "/v1/modules", nil, nil},
	{"kit_capabilities", "Capability registry: who provides what, at which endpoint", "read", "GET", "/v1/capabilities", nil, nil},
	{"kit_config_get", "Effective config with the layer each value came from. Omit module for the main config", "read", "GET", "/v1/config/{module}",
		map[string]string{"module": "module id (optional)"}, nil},
	{"kit_facts", "Device facts: model, Android, skin, chipset, GPU, RAM", "read", "GET", "/v1/facts", nil, nil},
	{"kit_journal", "Recent actions: who changed what, newest first", "read", "GET", "/v1/journal?limit=50", nil, nil},
	{"kit_docs", "List the hub's documents", "read", "GET", "/v1/docs", nil, nil},
	{"kit_doc", "Read one hub document (Markdown) by path from kit_docs", "read", "GET", "/v1/doc?path={path}",
		map[string]string{"path": "document path, e.g. runbooks/ai-media.md"}, []string{"path"}},
	{"kit_exposure", "Ports reachable from the network vs loopback only", "read", "GET", "/v1/exposure", nil, nil},
	{"kit_service", "Start, stop or restart a module's service", "operate", "POST", "/v1/services/{module}/{action}",
		map[string]string{"module": "module id", "action": "start | stop | restart"}, []string{"module", "action"}},
	{"kit_kill", "Stop a process (TERM by default). Protected processes are refused", "operate", "POST", "/v1/processes/{pid}/kill?signal={signal}",
		map[string]string{"pid": "process id", "signal": "TERM or KILL"}, []string{"pid"}},
	{"kit_doctor", "Run a module's health check", "operate", "POST", "/v1/modules/{module}/doctor",
		map[string]string{"module": "module id"}, []string{"module"}},
	{"kit_install", "Install a module (change tier: needs agents.default_tier = allow)", "change", "POST", "/v1/modules/{module}/install",
		map[string]string{"module": "module id"}, []string{"module"}},
	{"kit_remove", "Remove a module (change tier)", "change", "POST", "/v1/modules/{module}/remove",
		map[string]string{"module": "module id"}, []string{"module"}},
	{"kit_config_set", "Set a config key (change tier). security.* is never allowed for agents", "change", "POST", "/v1/config",
		map[string]string{"key": "dotted key", "value": "new value", "feature": "module id, or empty for the main config"}, []string{"key", "value"}},
	{"kit_shell", "Run a non-interactive command in the Ubuntu guest (cwd defaults to ~/code). Remote: gated by remote.security_level", "operate", "POST", "/v1/shell",
		map[string]string{"command": "shell command", "cwd": "optional working directory in the guest"}, []string{"command"}},
}

func MCP(p Paths) {
	token := Token(p)
	base := env("KIT_URL", "http://127.0.0.1:8765")
	client := &http.Client{Timeout: 10 * time.Minute}
	in := bufio.NewReader(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for {
		line, err := in.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) > 0 {
			var req struct {
				ID     json.RawMessage `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if json.Unmarshal(line, &req) != nil {
				continue
			}
			res, rpcErr := mcpHandle(client, base, token, "agent:mcp", req.Method, req.Params)
			if req.ID != nil {
				if rpcErr != nil {
					_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": rpcErr})
				} else {
					_ = out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": res})
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// mcpHandle answers one JSON-RPC method; shared by the stdio server and the remote HTTP one.
func mcpHandle(client *http.Client, base, token, as, method string, params json.RawMessage) (any, map[string]any) {
	switch method {
	case "initialize":
		ins := "Kit manages this phone's dev setup. Read tools are always allowed; operate and change tools follow agents.default_tier in the kit config, enforced by the daemon."
		if as == remoteClient {
			ins = "Kit Remote MCP. remote.security_level controls access: read = reads only; ask = Approve each non-read including shell; allow and run-everything = no approvals. Never retry a declined action without asking."
		}
		return map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{"tools": map[string]any{}},
			"serverInfo": map[string]any{"name": "kit", "version": "0.3.0"}, "instructions": ins}, nil
	case "tools/list":
		level := env("KIT_REMOTE_LEVEL", "ask")
		var tools []map[string]any
		for _, t := range mcpTools {
			if as == remoteClient && level == "read" && t.Tier != "read" {
				continue
			}
			props := map[string]any{}
			for k, d := range t.Props {
				props[k] = map[string]any{"type": "string", "description": d}
			}
			tools = append(tools, map[string]any{"name": t.Name, "description": "[" + t.Tier + "] " + t.Desc,
				"inputSchema": map[string]any{"type": "object", "properties": props, "required": nonNil(t.Required)},
				"annotations": map[string]any{"readOnlyHint": t.Tier == "read"}})
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var c struct {
			Name string         `json:"name"`
			Args map[string]any `json:"arguments"`
		}
		_ = json.Unmarshal(params, &c)
		text, isErr := callTool(client, base, token, as, c.Name, c.Args)
		return map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": isErr}, nil
	case "ping":
		return map[string]any{}, nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found"}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func callTool(c *http.Client, base, token, as, name string, args map[string]any) (string, bool) {
	var t *tool
	for i := range mcpTools {
		if mcpTools[i].Name == name {
			t = &mcpTools[i]
		}
	}
	if t == nil {
		return "unknown tool " + name, true
	}
	path := t.Path
	for k := range t.Props {
		v := fmt.Sprint(args[k])
		if args[k] == nil {
			v = ""
		}
		path = strings.ReplaceAll(path, "{"+k+"}", strings.ReplaceAll(v, "/", "%2F"))
	}
	if t.Name == "kit_doc" {
		path = "/v1/doc?path=" + fmt.Sprint(args["path"])
	}
	path = strings.TrimSuffix(strings.ReplaceAll(path, "signal=&", ""), "?signal=")
	path = strings.TrimSuffix(path, "/") // kit_config_get without a module
	var body io.Reader
	if t.Name == "kit_config_set" {
		b, _ := json.Marshal(map[string]any{"key": args["key"], "value": fmt.Sprint(args["value"]), "feature": strOr(args["feature"])})
		body = strings.NewReader(string(b))
	}
	if t.Name == "kit_shell" {
		b, _ := json.Marshal(map[string]any{"command": fmt.Sprint(args["command"]), "cwd": strOr(args["cwd"])})
		body = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(t.Method, base+path, body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Kit-Client", as)
	resp, err := c.Do(req)
	if err != nil {
		return "kit daemon not reachable: " + err.Error(), true
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return string(b), resp.StatusCode >= 400
}

func strOr(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// tierCheck: agents (X-Kit-Client: agent:*) are limited by agents.default_tier.
// read: GET only. ask: + operate (services, kill, doctor). allow: + change.
// People (app, cli) are not limited. Honest limit: an agent running as the
// same Linux user can read the token and forge the header; this is policy for
// cooperative agents, not a sandbox (platform-design §7, honest limits).
func tierCheck(p Paths, r *http.Request) error {
	if !strings.HasPrefix(who(r), "agent") || r.Method == "GET" {
		return nil
	}
	main, _ := MainConfig(p)
	tier := "ask"
	if v, ok := main["agents.default_tier"]; ok {
		tier = fmt.Sprint(v.V)
	}
	path := r.URL.Path
	operate := strings.HasPrefix(path, "/v1/services/") || strings.HasPrefix(path, "/v1/processes/") ||
		strings.HasSuffix(path, "/doctor") || path == "/v1/shell"
	switch {
	case tier == "allow":
		return nil
	case tier == "ask" && operate:
		return nil
	case tier == "ask":
		return fmt.Errorf("agents.default_tier is \"ask\": this change needs a person (app or `kit` CLI), or set the tier to allow")
	default:
		return fmt.Errorf("agents.default_tier is %q: agents may only read", tier)
	}
}

func agentGuard(p Paths, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		handled, err := remoteGuard(p, r)
		if !handled {
			err = tierCheck(p, r)
		}
		if err != nil {
			Journal(p, who(r), "refused", r.Method+" "+r.URL.Path, err.Error(), false)
			writeJSON(w, 403, map[string]string{"error": err.Error()})
			return
		}
		h(w, r)
	}
}

var _ = filepath.Join
