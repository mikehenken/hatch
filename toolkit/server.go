package main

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
	"strconv"
	"strings"
	"syscall"
	"time"
)

func Token(p Paths) string {
	f := filepath.Join(p.Config, "token")
	if b, err := os.ReadFile(f); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b))
	}
	buf := make([]byte, 24)
	_, _ = rand.Read(buf)
	t := base64.RawURLEncoding.EncodeToString(buf)
	_ = os.WriteFile(f, []byte(t), 0o600)
	return t
}

type server struct {
	p     Paths
	token string
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *server) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) != 1 {
			writeJSON(w, 401, map[string]string{"error": "bad token"})
			return
		}
		if r.Header.Get("Origin") != "" { // browsers send Origin; the app and CLI do not
			writeJSON(w, 403, map[string]string{"error": "browser requests refused"})
			return
		}
		h(w, r)
	}
}

func who(r *http.Request) string {
	if c := r.Header.Get("X-Kit-Client"); c != "" {
		return c
	}
	return "api"
}

func Serve(p Paths, addr string) error {
	s := &server{p: p, token: Token(p)}
	ReadProcs() // prime CPU deltas
	mux := http.NewServeMux()
	h := func(path string, f http.HandlerFunc) { mux.HandleFunc(path, s.auth(agentGuard(p, f))) }
	go SampleMetrics(p)
	approvalRoutes(p, h)
	shellRoutes(p, h)
	secretsRoutes(p, h)

	h("GET /v1/health", func(w http.ResponseWriter, r *http.Request) {
		total, free := MemNow()
		writeJSON(w, 200, map[string]any{"ok": true, "kit_api": KitAPI, "pid": os.Getpid(),
			"mem_total": total, "mem_free": free, "time": time.Now().Unix()})
	})
	h("GET /v1/processes", func(w http.ResponseWriter, r *http.Request) {
		e := LoadEngine(p)
		ps := ReadProcs()
		e.Tag(ps)
		resp := map[string]any{"processes": ps}
		if r.URL.Query().Get("android") == "1" {
			and, errMsg, at := AndroidProcs()
			resp["processes"] = append(ps, and...)
			resp["android"] = map[string]any{"connected": errMsg == "" && !at.IsZero(), "error": errMsg, "updated": at.Unix()}
		}
		writeJSON(w, 200, resp)
	})
	h("POST /v1/processes/{pid}/kill", func(w http.ResponseWriter, r *http.Request) {
		pid, err := strconv.Atoi(r.PathValue("pid"))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": "bad pid"})
			return
		}
		sig := strings.ToUpper(r.URL.Query().Get("signal"))
		force := r.URL.Query().Get("force") == "1"
		tree := r.URL.Query().Get("tree") == "1"
		msg, code := KillProc(p, pid, sig, force, tree, who(r))
		writeJSON(w, code, msg)
	})
	h("GET /v1/services", func(w http.ResponseWriter, r *http.Request) {
		e := LoadEngine(p)
		writeJSON(w, 200, map[string]any{"services": e.Services(ReadProcs())})
	})
	h("POST /v1/services/{module}/{action}", func(w http.ResponseWriter, r *http.Request) {
		e := LoadEngine(p)
		m := e.Modules[r.PathValue("module")]
		act := r.PathValue("action")
		if m == nil || (act != "start" && act != "stop" && act != "restart") {
			writeJSON(w, 404, map[string]string{"error": "unknown module or action"})
			return
		}
		out, err := ServiceAction(e, m, act, r.URL.Query().Get("service"), who(r))
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error(), "output": out})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true", "output": out})
	})
	h("GET /v1/modules", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, ModuleList(LoadEngine(p)))
	})
	h("POST /v1/modules/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		e := LoadEngine(p)
		id, act := r.PathValue("id"), r.PathValue("action")
		var out string
		var err error
		switch act {
		case "install":
			out, err = e.Install(id)
		case "remove":
			out, err = e.Remove(id, r.URL.Query().Get("purge") == "1")
		case "open":
			m := e.Modules[id]
			i, _ := strconv.Atoi(r.URL.Query().Get("i"))
			if m == nil || i < 0 || i >= len(m.Open) || m.Open[i].Kind != "script" {
				writeJSON(w, 400, map[string]string{"error": "no such script open action"})
				return
			}
			raw, rerr := e.Run(m, "open", m.Open[i].Target)
			msg, hand := splitHandoff(raw)
			Journal(p, who(r), "module.open", id, firstLine(msg, rerr), rerr == nil)
			if rerr != nil {
				writeJSON(w, 500, map[string]string{"error": rerr.Error(), "output": msg})
				return
			}
			writeJSON(w, 200, map[string]string{"ok": "true", "output": msg,
				"open_url": hand["KIT_OPEN_URL"], "copy": hand["KIT_COPY"], "open_app": hand["KIT_OPEN_APP"]})
			return
		case "doctor":
			if m := e.Modules[id]; m != nil {
				out, err = e.Run(m, "doctor")
			} else {
				err = fmt.Errorf("no module %q", id)
			}
		default:
			writeJSON(w, 404, map[string]string{"error": "unknown action"})
			return
		}
		Journal(p, who(r), "module."+act, id, firstLine(out, err), err == nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error(), "output": out})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true", "output": out})
	})
	h("POST /v1/modules/adopt", func(w http.ResponseWriter, r *http.Request) {
		if who(r) != "app" && who(r) != "cli" {
			writeJSON(w, 403, map[string]string{"error": "only the app or CLI can adopt a program"})
			return
		}
		var req struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
			Bin  string `json:"bin"`
		}
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if json.Unmarshal(b, &req) != nil || strings.TrimSpace(req.Name) == "" {
			writeJSON(w, 400, map[string]string{"error": "need {name, kind, bin}"})
			return
		}
		dir, err := ModuleAdopt(p, req.Name, req.Kind, req.Bin)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true", "dir": dir})
	})
	h("POST /v1/modules/{id}/run/{command}", func(w http.ResponseWriter, r *http.Request) {
		if who(r) != "app" && who(r) != "cli" {
			writeJSON(w, 403, map[string]string{"error": "only the app or CLI can run a kit command"})
			return
		}
		e := LoadEngine(p)
		id, name := r.PathValue("id"), r.PathValue("command")
		m := e.Modules[id]
		if m == nil {
			writeJSON(w, 404, map[string]string{"error": "no such module"})
			return
		}
		if !kitCommand(m, name) {
			writeJSON(w, 400, map[string]string{"error": "only a command of kind kit can be run"})
			return
		}
		out, err := e.Run(m, name)
		detail := name
		if line := firstLine(out, err); line != "" {
			detail = name + ": " + line
		}
		Journal(p, who(r), "module.run", id, detail, err == nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error(), "output": out})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true", "output": out})
	})
	h("POST /v1/bundles/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		if who(r) != "app" && who(r) != "cli" {
			writeJSON(w, 403, map[string]string{"error": "only the app or CLI can install a bundle"})
			return
		}
		out, err := BundleInstall(p, r.PathValue("id"))
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error(), "output": out})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true", "output": out})
	})
	h("GET /v1/capabilities", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, LoadEngine(p).Capabilities())
	})
	h("GET /v1/config", func(w http.ResponseWriter, r *http.Request) {
		l, errs := MainConfig(p)
		writeJSON(w, 200, map[string]any{"values": l, "errors": errs, "locked": lockedKeys(l),
			"file": filepath.Join(p.Config, "kit.toml"), "schema": MainSchema(p)})
	})
	h("GET /v1/config/{id}", func(w http.ResponseWriter, r *http.Request) {
		e := LoadEngine(p)
		m := e.Modules[r.PathValue("id")]
		if m == nil {
			writeJSON(w, 404, map[string]string{"error": "no such module"})
			return
		}
		l, errs := FeatureConfig(p, m)
		main, _ := MainConfig(p)
		writeJSON(w, 200, map[string]any{"values": l, "errors": errs, "inherits": m.Config.Inherits,
			"file": filepath.Join(p.Config, "features", m.ID+".toml"), "schema": FeatureSchema(p, m), "locked": lockedKeys(main)})
	})
	h("POST /v1/config", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Key, Value, Feature string }
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		if json.Unmarshal(b, &req) != nil || req.Key == "" {
			writeJSON(w, 400, map[string]string{"error": "need {key, value, feature?}"})
			return
		}
		err := ConfigSet(p, req.Feature, req.Key, req.Value, who(r))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true"})
	})
	h("GET /v1/journal", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		if n == 0 {
			n = 100
		}
		writeJSON(w, 200, map[string]any{"entries": ReadJournal(p, n)})
	})
	h("GET /v1/facts", func(w http.ResponseWriter, r *http.Request) {
		f, _ := readTOML(filepath.Join(p.State, "facts.toml"))
		writeJSON(w, 200, EnrichFacts(f))
	})
	h("GET /v1/profile", func(w http.ResponseWriter, r *http.Request) {
		f, _ := readTOML(filepath.Join(p.State, "facts.toml"))
		facts := flatFacts(EnrichFacts(f))
		resp := map[string]any{
			"id": "", "name": "", "notes": []string{}, "problems": []string{}, "sku_ram_gb": 0,
		}
		if prof := profileForModel(facts["device.model"]); prof != nil {
			notes := prof.Notes
			if notes == nil {
				notes = []string{}
			}
			probs := prof.problems(facts)
			if probs == nil {
				probs = []string{}
			}
			resp["id"] = prof.ID
			resp["name"] = prof.Name
			resp["notes"] = notes
			resp["problems"] = probs
			resp["sku_ram_gb"] = prof.SKURamGB
		}
		writeJSON(w, 200, resp)
	})

	registerExtra(p, h)
	registerAndroid(p, h)

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	fmt.Println("kit serve on", addr)
	return srv.ListenAndServe()
}

func firstLine(out string, err error) string {
	if err != nil {
		return err.Error()
	}
	if i := strings.IndexByte(out, '\n'); i >= 0 {
		return out[:i]
	}
	return out
}

// KillProc stops a Termux-user process, guarding protected ones.
func KillProc(p Paths, pid int, sig string, force, tree bool, by string) (map[string]any, int) {
	if sig == "" {
		sig = "TERM"
	}
	if sig != "TERM" && sig != "KILL" {
		return map[string]any{"error": "signal must be TERM or KILL"}, 400
	}
	ps := ReadProcs()
	var target *Proc
	for i := range ps {
		if ps[i].PID == pid {
			target = &ps[i]
		}
	}
	if target == nil {
		return map[string]any{"error": "no such process (or not owned by the Termux user)"}, 404
	}
	if target.Protected && !force {
		return map[string]any{"error": target.Name + " is protected; confirm with force=1"}, 409
	}
	pids := []int{pid}
	if tree {
		pids = append(pids, descendants(ps, pid)...)
	}
	s := syscall.SIGTERM
	if sig == "KILL" {
		s = syscall.SIGKILL
	}
	var failed []string
	for _, x := range pids {
		if err := syscall.Kill(x, s); err != nil {
			failed = append(failed, fmt.Sprintf("%d: %v", x, err))
		}
	}
	Journal(p, by, "process.kill", fmt.Sprintf("%s (%d)", target.Name, pid), sig+fmt.Sprintf(" %d process(es)", len(pids)), len(failed) == 0)
	if len(failed) > 0 {
		return map[string]any{"error": strings.Join(failed, "; ")}, 500
	}
	return map[string]any{"ok": true, "killed": pids}, 200
}

func descendants(ps []Proc, root int) []int {
	var out []int
	for _, p := range ps {
		if p.PPID == root {
			out = append(out, p.PID)
			out = append(out, descendants(ps, p.PID)...)
		}
	}
	return out
}

func ServiceAction(e *Engine, m *Module, act, svc, by string) (string, error) {
	if act == "restart" {
		o1, _ := e.Run(m, "stop", svc)
		time.Sleep(time.Second)
		o2, err := e.Run(m, "start", svc)
		Journal(e.P, by, "service.restart", m.ID, firstLine(o2, err), err == nil)
		return strings.TrimSpace(o1 + "\n" + o2), err
	}
	if act == "start" {
		// conflicts: refuse while a conflicting module's service runs
		ps := ReadProcs()
		for _, c := range m.Conflicts.Running {
			if om := e.Modules[c]; om != nil {
				for _, s := range om.Services {
					for _, p := range ps {
						if s.Match != "" && strings.Contains(p.Cmd, s.Match) {
							err := fmt.Errorf("%s is running and conflicts with %s (RAM); stop it first", om.Name, m.Name)
							Journal(e.P, by, "service.start", m.ID, err.Error(), false)
							return "", err
						}
					}
				}
			}
		}
	}
	out, err := e.Run(m, act, svc)
	Journal(e.P, by, "service."+act, m.ID, firstLine(out, err), err == nil)
	return out, err
}

type ModInfo struct {
	*Module
	Installed bool     `json:"installed"`
	Blockers  []string `json:"blockers,omitempty"`
}

func ModuleList(e *Engine) map[string]any {
	inst := e.Installed()
	var mods []ModInfo
	for id, m := range e.Modules {
		_, ok := inst[id]
		mi := ModInfo{Module: m, Installed: ok}
		if !ok {
			mi.Blockers = e.Check(m, id)
		}
		mods = append(mods, mi)
	}
	sort.Slice(mods, func(i, j int) bool {
		if mods[i].Category != mods[j].Category {
			return mods[i].Category < mods[j].Category
		}
		return mods[i].ID < mods[j].ID
	})
	return map[string]any{"modules": mods, "errors": e.Errors}
}

func ConfigSet(p Paths, feature, key, value, by string) error {
	main, _ := MainConfig(p)
	schema := MainSchema(p)
	if feature != "" {
		if m := LoadEngine(p).Modules[feature]; m != nil {
			schema = FeatureSchema(p, m)
		}
	}
	if e, ok := schema[key]; ok {
		if why := validateValue(e, value); why != "" {
			Journal(p, by, "config.set", strings.TrimPrefix(feature+":"+key, ":"), "refused: "+why, false)
			return fmt.Errorf("%s %s", key, why)
		}
		if e.Type == "list" && !strings.HasPrefix(strings.TrimSpace(value), "[") {
			var items []string
			for _, it := range strings.Split(value, ",") {
				if it = strings.TrimSpace(it); it != "" {
					items = append(items, strconv.Quote(it))
				}
			}
			value = "[" + strings.Join(items, ", ") + "]"
		}
	}
	file := filepath.Join(p.Config, "kit.toml")
	if feature != "" {
		if isLocked(key, lockedKeys(main)) {
			Journal(p, by, "config.set", feature+":"+key, "refused: locked", false)
			return fmt.Errorf("%s is locked by security.locked; change it in the main config", key)
		}
		file = filepath.Join(p.Config, "features", feature+".toml")
	} else if strings.HasPrefix(key, "security.") && by != "cli" && by != "app" {
		Journal(p, by, "config.set", key, "refused: agents cannot change security", false)
		return fmt.Errorf("security settings can only be changed by a person (app or CLI)")
	}
	err := SetKey(file, key, value)
	Journal(p, by, "config.set", strings.TrimPrefix(feature+":"+key, ":"), value, err == nil)
	return err
}

// splitHandoff removes hand-off lines from a script's output:
//
//	KIT_OPEN_URL=<link>   the app opens it
//	KIT_COPY=<text>       the app copies it to the clipboard, marked sensitive, cleared after 2 minutes
//	KIT_OPEN_APP=<pkg>    the app launches that Android app
//
// These can carry one-time credentials (T3 pairing), so they go only to the authenticated caller,
// never to the journal or the visible output.
func splitHandoff(out string) (string, map[string]string) {
	hand := map[string]string{}
	var keep []string
	for _, l := range strings.Split(out, "\n") {
		t := strings.TrimSpace(l)
		matched := false
		for _, k := range []string{"KIT_OPEN_URL", "KIT_COPY", "KIT_OPEN_APP"} {
			if v, ok := strings.CutPrefix(t, k+"="); ok {
				hand[k], matched = v, true
			}
		}
		if !matched {
			keep = append(keep, l)
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n")), hand
}

func splitOpenURL(out string) (string, string) {
	msg, h := splitHandoff(out)
	return msg, h["KIT_OPEN_URL"]
}
