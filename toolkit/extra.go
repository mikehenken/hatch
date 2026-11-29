package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---- docs: serve the hub's Markdown so the app can render it natively ----

func docsRoot(p Paths) string {
	main, _ := MainConfig(p)
	if v, ok := main["docs.path"]; ok {
		return expand(fmt.Sprint(v.V))
	}
	return filepath.Join(home(), "fold7")
}

type Doc struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Group string `json:"group"`
}

func listDocs(root string) []Doc {
	var out []Doc
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "site", "node_modules", ".obsidian", "public", "mydoc":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		group := "hub"
		if i := strings.IndexByte(rel, '/'); i > 0 {
			group = rel[:i]
		}
		out = append(out, Doc{Path: rel, Title: docTitle(path, d.Name()), Group: group})
		return nil
	})
	sort.Slice(out, func(i, j int) bool {
		if out[i].Group != out[j].Group {
			return out[i].Group < out[j].Group
		}
		return out[i].Title < out[j].Title
	})
	return out
}

func docTitle(path, fallback string) string {
	f, err := os.Open(path)
	if err != nil {
		return fallback
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for i := 0; sc.Scan() && i < 12; i++ {
		if t, ok := strings.CutPrefix(sc.Text(), "title:"); ok {
			return strings.Trim(strings.TrimSpace(t), `"`)
		}
	}
	return strings.TrimSuffix(fallback, ".md")
}

func cleanDoc(rel string) (string, error) {
	clean := filepath.Clean("/" + rel)[1:] // no escaping the root
	if clean == "" || clean == "." || !strings.HasSuffix(clean, ".md") {
		return "", fmt.Errorf("only .md files")
	}
	return clean, nil
}

func readDoc(root, rel string) (string, error) {
	clean, err := cleanDoc(rel)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(filepath.Join(root, clean))
	return string(b), err
}

// docAbs resolves a hub path or a module doc (module/<id>/<file>).
func docAbs(p Paths, rel string) (string, error) {
	if rest, ok := strings.CutPrefix(rel, "module/"); ok {
		id, file, found := strings.Cut(rest, "/")
		if !found || id == "" || strings.Contains(id, "..") {
			return "", fmt.Errorf("bad path")
		}
		m := LoadEngine(p).Modules[id]
		if m == nil {
			return "", fmt.Errorf("no module %s", id)
		}
		clean, err := cleanDoc(file)
		if err != nil {
			return "", err
		}
		return filepath.Join(m.Dir, "docs", clean), nil
	}
	clean, err := cleanDoc(rel)
	if err != nil {
		return "", err
	}
	return filepath.Join(docsRoot(p), clean), nil
}

func openDoc(p Paths, rel string) (string, error) {
	abs, err := docAbs(p, rel)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(abs)
	return string(b), err
}

// ---- exposure: listening sockets, flag anything not on loopback ----

type Listener struct {
	Addr     string `json:"addr"`
	Port     int    `json:"port"`
	Proto    string `json:"proto"`
	Exposed  bool   `json:"exposed"`
	Owner    string `json:"owner"`
	Inode    string `json:"-"`
}

// lanIP learns the address other devices on the network would use, by asking
// the kernel which source address a UDP "connection" would take. Nothing is sent.
func lanIP() string {
	c, err := net.Dial("udp", "8.8.8.8:53")
	if err != nil {
		return ""
	}
	defer c.Close()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// listeners: /proc/net/tcp is denied to apps on Android 10+, so probe known
// ports on loopback and on the LAN address instead.
func listeners() []Listener {
	if _, err := os.Stat("/proc/net/tcp"); err == nil {
		if l := procListeners(); len(l) > 0 {
			return l
		}
	}
	ports := map[int]string{22: "ssh", 8022: "sshd", 8765: "kitd", 1234: "gpu-image", 8188: "comfyui",
		8080: "web", 3000: "web", 5000: "web", 8000: "web", 8888: "web", 5555: "adb", 6000: "x11"}
	for _, m := range LoadEngine(defaultPaths()).Modules {
		for _, s := range m.Services {
			if s.Port > 0 {
				ports[s.Port] = m.ID
			}
		}
	}
	lan := lanIP()
	var out []Listener
	for port, owner := range ports {
		up := func(host string) bool {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 150*time.Millisecond)
			if err != nil {
				return false
			}
			c.Close()
			return true
		}
		if lan != "" && up(lan) {
			out = append(out, Listener{Addr: lan, Port: port, Proto: "tcp", Exposed: true, Owner: owner})
		} else if up("127.0.0.1") {
			out = append(out, Listener{Addr: "127.0.0.1", Port: port, Proto: "tcp", Owner: owner})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

func procListeners() []Listener {
	var out []Listener
	me := strconv.Itoa(os.Getuid())
	for _, f := range []struct{ file, proto string }{{"/proc/net/tcp", "tcp"}, {"/proc/net/tcp6", "tcp6"}} {
		fh, err := os.Open(f.file)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(fh)
		sc.Scan()
		for sc.Scan() {
			fl := strings.Fields(sc.Text())
			if len(fl) < 10 || fl[3] != "0A" { // 0A = LISTEN
				continue
			}
			hp := strings.Split(fl[1], ":")
			port, _ := strconv.ParseInt(hp[1], 16, 32)
			ip := decodeIP(hp[0])
			owner := "other app"
			if fl[7] == me {
				owner = "termux"
			}
			out = append(out, Listener{Addr: ip, Port: int(port), Proto: f.proto,
				Exposed: !(ip == "127.0.0.1" || ip == "::1" || strings.HasPrefix(ip, "::ffff:127.")), Owner: owner})
		}
		fh.Close()
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}

func decodeIP(h string) string {
	b, err := hex.DecodeString(h)
	if err != nil {
		return h
	}
	// /proc/net stores each 32-bit word little-endian
	for i := 0; i+4 <= len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
	return net.IP(b).String()
}

// ---- lockdown: stop every service except the daemon (and sshd unless asked) ----

func Lockdown(e *Engine, includeSSH bool, by string) []string {
	var done []string
	ps := ReadProcs()
	for _, s := range e.Services(ps) {
		if !s.Running || s.Module == "kitd" || (s.Module == "sshd" && !includeSSH) {
			continue
		}
		m := e.Modules[s.Module]
		if out, err := e.Run(m, "stop", s.Name); err == nil {
			done = append(done, s.Title)
		} else {
			done = append(done, s.Title+" (failed: "+firstLine(out, err)+")")
		}
	}
	Journal(e.P, by, "lockdown", strings.Join(done, ", "), fmt.Sprintf("ssh included: %v", includeSSH), true)
	return done
}

func registerExtra(p Paths, h func(string, http.HandlerFunc)) {
	h("GET /v1/metrics", metricsHandler(p))
	h("GET /v1/docs", func(w http.ResponseWriter, r *http.Request) {
		root := docsRoot(p)
		writeJSON(w, 200, map[string]any{"root": root, "docs": listHubDocs(p)})
	})
	h("GET /v1/docs/search", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"hits": searchHubDocs(p, r.URL.Query().Get("q"), 60)})
	})
	h("GET /v1/doc", func(w http.ResponseWriter, r *http.Request) {
		rel := r.URL.Query().Get("path")
		s, err := openDoc(p, rel)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"path": rel, "markdown": s})
	})
	h("POST /v1/docs", func(w http.ResponseWriter, r *http.Request) {
		if who(r) != "app" && who(r) != "cli" {
			writeJSON(w, 403, map[string]string{"error": "only the app or CLI can add documents"})
			return
		}
		var req struct{ Title, Group, Body string }
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if json.Unmarshal(b, &req) != nil || strings.TrimSpace(req.Title) == "" {
			writeJSON(w, 400, map[string]string{"error": "need {title}"})
			return
		}
		rel, err := CreateDoc(p, req.Title, req.Group, req.Body, who(r))
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"path": rel})
	})
	h("POST /v1/docs/export", func(w http.ResponseWriter, r *http.Request) {
		if who(r) != "app" && who(r) != "cli" {
			writeJSON(w, 403, map[string]string{"error": "only the app or CLI can export documents"})
			return
		}
		var req struct{ Path string }
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		_ = json.Unmarshal(b, &req)
		if req.Path == "" {
			req.Path = r.URL.Query().Get("path")
		}
		saved, md, err := ExportDoc(p, req.Path)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"path": req.Path, "saved": saved, "markdown": md})
	})
	h("GET /v1/exposure", func(w http.ResponseWriter, r *http.Request) {
		ls := listeners()
		n := 0
		for _, l := range ls {
			if l.Exposed {
				n++
			}
		}
		main, _ := MainConfig(p)
		sec := map[string]any{}
		for k, v := range main {
			if strings.HasPrefix(k, "security.") || strings.HasPrefix(k, "network.") || strings.HasPrefix(k, "agents.") {
				sec[k] = v.V
			}
		}
		writeJSON(w, 200, map[string]any{"listeners": ls, "exposed_termux": n, "settings": sec})
	})
	h("POST /v1/lockdown", func(w http.ResponseWriter, r *http.Request) {
		if who(r) != "app" && who(r) != "cli" {
			writeJSON(w, 403, map[string]string{"error": "lockdown is for people (app or CLI)"})
			return
		}
		writeJSON(w, 200, map[string]any{"stopped": Lockdown(LoadEngine(p), r.URL.Query().Get("ssh") == "1", who(r))})
	})
}

type Hit struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Line  int    `json:"line"`
	Text  string `json:"text"`
}

// searchDocs: case-insensitive full-text search across one root, at most `limit` hits, two per document.
func searchDocs(root, q string, limit int) []Hit {
	q = strings.ToLower(strings.TrimSpace(q))
	if len(q) < 2 {
		return nil
	}
	var out []Hit
	for _, d := range listDocs(root) {
		f, err := os.Open(filepath.Join(root, d.Path))
		if err != nil {
			continue
		}
		out = append(out, scanDocHits(f, d, q, 2, limit-len(out))...)
		f.Close()
		if len(out) >= limit {
			break
		}
	}
	return out
}

func scanDocHits(f *os.File, d Doc, q string, perDoc, room int) []Hit {
	if room <= 0 {
		return nil
	}
	var out []Hit
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	n, per := 0, 0
	for sc.Scan() {
		n++
		t := sc.Text()
		if !strings.Contains(strings.ToLower(t), q) {
			continue
		}
		t = strings.TrimSpace(t)
		if len(t) > 220 {
			i := strings.Index(strings.ToLower(t), q)
			s := i - 80
			if s < 0 {
				s = 0
			}
			e := s + 220
			if e > len(t) {
				e = len(t)
			}
			t = "…" + t[s:e] + "…"
		}
		out = append(out, Hit{d.Path, d.Title, n, t})
		per++
		if per >= perDoc || len(out) >= room {
			break
		}
	}
	return out
}
