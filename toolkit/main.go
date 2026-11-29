// kit: modules, layered config, capabilities, processes and a local daemon
// for a phone dev setup. See ~/fold7/research/platform-design.md.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const usage = `kit — manage this phone's dev setup

  kit serve [addr]                 run the daemon (default 127.0.0.1:8765)
  kit status                       one-screen summary
  kit ps [--sort mem|cpu|name|pid|age] [query]
  kit kill PID [-9] [--tree] [--force]
  kit services
  kit start|stop|restart MODULE [service]
  kit modules                      all modules, installed or not, with blockers
  kit install MODULE | kit remove MODULE [--purge] | kit doctor [MODULE]
  kit caps                         capability registry
  kit config get [MODULE]          effective values and where each came from
  kit config explain KEY [MODULE]
  kit config set KEY VALUE [MODULE]
  kit config edit [MODULE]         open the file in $EDITOR
  kit journal [N]
  kit probe                        read device facts; warns if the OS changed
  kit profile check                compare state facts.toml with the device profile
  kit exposure                     listening sockets; flags anything not on loopback
  kit lockdown [--ssh]             stop every service except the daemon (and sshd with --ssh)
  kit mcp                          MCP server on stdio for agents (tiers enforced by the daemon)
  kit mcp-remote [ADDR]            MCP over HTTP for a cloud agent (127.0.0.1:8766); needs security.remote_mcp = true
  kit approve ID | kit deny ID     answer a remote agent's pending request
  kit module new ID [--category C] scaffold a local module (survives updates)
  kit module adopt NAME --kind KIND --bin BIN
                                   register a program already on this phone
  kit bundle install ID            install a bundle's modules in order
  kit run MODULE COMMAND           run a module command whose kind is kit
  kit doc new TITLE [--group G]    add a Markdown document to the hub
  kit doc export PATH              copy a document into the hub export folder
  kit update [SRC] | kit rollback  staged update with preflight, backup, smoke test, rollback
  kit registry list|add NAME URL|update NAME [--apply]|remove NAME   community module sources, pinned
  kit lint [DIR...]                check modules like registry CI would
  kit report                       anonymous compatibility summary you may share
  kit token                        print the daemon token path (never the value)
  kit pair                         open the Kit app already paired with this daemon
`

func die(f string, a ...any) {
	fmt.Fprintf(os.Stderr, f+"\n", a...)
	os.Exit(1)
}

func main() {
	p := defaultPaths()
	if err := p.ensure(); err != nil {
		die("kit: %v", err)
	}
	args := os.Args[1:]
	if len(args) == 0 {
		fmt.Print(usage)
		return
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "serve":
		addr := "127.0.0.1:8765"
		if len(rest) > 0 {
			addr = rest[0]
		}
		if !strings.HasPrefix(addr, "127.0.0.1:") && os.Getenv("KIT_ALLOW_NONLOCAL") != "1" {
			die("kit: refusing to bind %s; the daemon is localhost-only", addr)
		}
		if facts, changed := Probe(p); changed {
			Journal(p, "kit", "os.update", facts["android.build"], "build fingerprint changed; re-run doctor", true)
		}
		die("kit: %v", Serve(p, addr))
	case "status":
		status(p)
	case "ps":
		ps(p, rest)
	case "kill":
		if len(rest) == 0 {
			die("kit kill PID [-9] [--tree] [--force]")
		}
		pid, _ := strconv.Atoi(rest[0])
		sig := "TERM"
		if has(rest, "-9") {
			sig = "KILL"
		}
		msg, code := KillProc(p, pid, sig, has(rest, "--force"), has(rest, "--tree"), "cli")
		printJSON(msg)
		if code != 200 {
			os.Exit(1)
		}
	case "services":
		e := LoadEngine(p)
		for _, s := range e.Services(ReadProcs()) {
			state := "stopped"
			if s.Running {
				state = fmt.Sprintf("running  %s  pids %v", mb(s.RSS), s.PIDs)
			}
			port := ""
			if s.Port > 0 {
				port = fmt.Sprintf(":%d", s.Port)
			}
			fmt.Printf("%-26s %-16s %-7s %s\n", s.Title, s.Module, port, state)
		}
	case "start", "stop", "restart":
		if len(rest) == 0 {
			die("kit %s MODULE [service]", cmd)
		}
		e := LoadEngine(p)
		m := e.Modules[rest[0]]
		if m == nil {
			die("no module %q", rest[0])
		}
		svc := ""
		if len(rest) > 1 {
			svc = rest[1]
		}
		out, err := ServiceAction(e, m, cmd, svc, "cli")
		fmt.Println(out)
		if err != nil {
			die("%v", err)
		}
	case "modules":
		modules(p)
	case "install", "remove":
		if len(rest) == 0 {
			die("kit %s MODULE", cmd)
		}
		e := LoadEngine(p)
		var out string
		var err error
		if cmd == "install" {
			out, err = e.Install(rest[0])
		} else {
			out, err = e.Remove(rest[0], has(rest, "--purge"))
		}
		Journal(p, "cli", "module."+cmd, rest[0], firstLine(out, err), err == nil)
		if out != "" {
			fmt.Println(out)
		}
		if err != nil {
			die("%v", err)
		}
		fmt.Println(cmd, rest[0], "ok")
	case "doctor":
		doctor(p, rest)
	case "caps":
		e := LoadEngine(p)
		caps := e.Capabilities()
		names := make([]string, 0, len(caps))
		for n := range caps {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			for _, pv := range caps[n] {
				fmt.Printf("%-28s @%d  %-16s %s\n", n, pv.Version, pv.Module, pv.Endpoint)
			}
		}
		for id, m := range e.Modules {
			if _, ok := e.Installed()[id]; !ok {
				continue
			}
			for n, c := range m.Consumes {
				if len(caps[n]) == 0 && !c.Optional {
					fmt.Printf("MISSING %s@%d needed by %s\n", n, c.Version, id)
				}
			}
		}
	case "config":
		configCmd(p, rest)
	case "journal":
		n := 20
		if len(rest) > 0 {
			n, _ = strconv.Atoi(rest[0])
		}
		for _, j := range ReadJournal(p, n) {
			ok := "ok "
			if !j.OK {
				ok = "ERR"
			}
			fmt.Printf("%s %s %-6s %-16s %-24s %s\n", tfmt(j.T), ok, j.Who, j.Action, j.Target, j.Detail)
		}
	case "profile":
		if len(rest) == 0 || rest[0] != "check" {
			die("kit profile check")
		}
		raw, _ := readTOML(filepath.Join(p.State, "facts.toml"))
		facts := flatFacts(EnrichFacts(raw))
		prof := profileForModel(facts["device.model"])
		if prof == nil {
			fmt.Printf("no device profile for model %q\n", facts["device.model"])
			return
		}
		probs := prof.problems(facts)
		if len(probs) == 0 {
			fmt.Printf("%s (%s) ok\n", prof.ID, prof.Name)
			return
		}
		for _, s := range probs {
			fmt.Fprintln(os.Stderr, s)
		}
		os.Exit(1)
	case "probe":
		facts, changed := Probe(p)
		keys := make([]string, 0, len(facts))
		for k := range facts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Printf("%-18s %s\n", k, facts[k])
		}
		if changed {
			fmt.Println("\nOS build changed since the last probe: run `kit doctor`.")
			Journal(p, "cli", "os.update", facts["android.build"], "build fingerprint changed", true)
		}
	case "mcp":
		MCP(p)
	case "mcp-remote":
		addr := "127.0.0.1:8766"
		if len(rest) > 0 {
			addr = rest[0]
		}
		if err := MCPRemote(p, addr); err != nil {
			die("%v", err)
		}
	case "approvals":
		for _, a := range pendingApprovals() {
			fmt.Println(a.ID, a.Action, a.Detail)
		}
		fmt.Println("(approvals live in the daemon: use the Hatch app, or kit approve ID / kit deny ID)")
	case "approve", "deny":
		if len(rest) < 1 {
			die("kit %s ID", cmd)
		}
		out, err := cliCall(p, "POST", "/v1/approvals/"+rest[0]+"/"+cmd)
		if err != nil {
			die("%v", err)
		}
		fmt.Println(out)
	case "doc":
		if len(rest) < 2 || (rest[0] != "new" && rest[0] != "export") {
			die("kit doc new TITLE [--group G] | kit doc export PATH")
		}
		if rest[0] == "export" {
			saved, _, err := ExportDoc(p, rest[1])
			if err != nil {
				die("%v", err)
			}
			fmt.Println(saved)
			return
		}
		title, group := "", ""
		for i := 1; i < len(rest); i++ {
			if rest[i] == "--group" && i+1 < len(rest) {
				group = rest[i+1]
				i++
				continue
			}
			if title == "" && !strings.HasPrefix(rest[i], "--") {
				title = rest[i]
			}
		}
		rel, err := CreateDoc(p, title, group, "", "cli")
		if err != nil {
			die("%v", err)
		}
		fmt.Println(rel)
	case "run":
		if len(rest) < 2 {
			die("kit run MODULE COMMAND")
		}
		e := LoadEngine(p)
		m := e.Modules[rest[0]]
		if m == nil {
			die("no module %q", rest[0])
		}
		if !kitCommand(m, rest[1]) {
			die("%s %s is not a kit command", rest[0], rest[1])
		}
		out, err := e.Run(m, rest[1])
		detail := rest[1]
		if line := firstLine(out, err); line != "" {
			detail = rest[1] + ": " + line
		}
		Journal(p, "cli", "module.run", rest[0], detail, err == nil)
		if out != "" {
			fmt.Println(out)
		}
		if err != nil {
			die("%v", err)
		}
	case "bundle":
		if len(rest) < 2 || rest[0] != "install" {
			die("kit bundle install ID")
		}
		out, err := BundleInstall(p, rest[1])
		if out != "" {
			fmt.Println(out)
		}
		if err != nil {
			die("%v", err)
		}
		fmt.Println("bundle", rest[1], "installed")
	case "module":
		if len(rest) < 2 || (rest[0] != "new" && rest[0] != "adopt") {
			die("kit module new ID [--category CAT] | kit module adopt NAME --kind KIND --bin BIN")
		}
		if rest[0] == "adopt" {
			kind, bin := "", ""
			for i := range rest {
				if rest[i] == "--kind" && i+1 < len(rest) {
					kind = rest[i+1]
				}
				if rest[i] == "--bin" && i+1 < len(rest) {
					bin = rest[i+1]
				}
			}
			dir, err := ModuleAdopt(p, rest[1], kind, bin)
			if err != nil {
				die("%v", err)
			}
			fmt.Println("adopted", dir)
			return
		}
		cat := ""
		for i := range rest {
			if rest[i] == "--category" && i+1 < len(rest) {
				cat = rest[i+1]
			}
		}
		dir, err := ModuleNew(p, rest[1], cat)
		if err != nil {
			die("%v", err)
		}
		fmt.Println("created", dir, "\nedit module.toml and the scripts, then: kit install", rest[1])
	case "update":
		src := ""
		if len(rest) > 0 {
			src = rest[0]
		}
		if err := Update(p, src, func(s string) { fmt.Println(s) }); err != nil {
			die("update: %v", err)
		}
	case "rollback":
		if err := Rollback(p); err != nil {
			die("rollback: %v", err)
		}
	case "preflight":
		if !Preflight(p) {
			os.Exit(1)
		}
	case "registry":
		if len(rest) == 0 {
			die("kit registry list | add NAME URL | update NAME [--apply] | remove NAME")
		}
		switch rest[0] {
		case "list":
			for _, r := range Registries(p) {
				fmt.Printf("%-12s %-9s %s\n", r.Name, r.Commit, r.URL)
			}
		case "add":
			if len(rest) < 3 {
				die("kit registry add NAME URL")
			}
			c, err := RegistryAdd(p, rest[1], rest[2])
			if err != nil {
				die("%v", err)
			}
			fmt.Println("added", rest[1], "pinned at", c, "\nits modules now show in `kit modules` (source registry:"+rest[1]+")")
		case "update":
			if len(rest) < 2 {
				die("kit registry update NAME [--apply]")
			}
			out, err := RegistryUpdate(p, rest[1], has(rest, "--apply"))
			if err != nil {
				die("%v", err)
			}
			fmt.Println(out)
		case "remove":
			if len(rest) < 2 {
				die("kit registry remove NAME")
			}
			if err := RegistryRemove(p, rest[1]); err != nil {
				die("%v", err)
			}
			fmt.Println("removed", rest[1])
		}
	case "lint":
		if n := Lint(p, rest); n > 0 {
			die("%d module(s) failed lint", n)
		}
	case "report":
		fmt.Print(Report(p))
	case "exposure":
		for _, l := range listeners() {
			flag := "loopback"
			if l.Exposed {
				flag = "EXPOSED"
			}
			fmt.Printf("%-5s %-28s %-9s %s\n", l.Proto, fmt.Sprintf("%s:%d", l.Addr, l.Port), l.Owner, flag)
		}
	case "lockdown":
		for _, s := range Lockdown(LoadEngine(p), has(rest, "--ssh"), "cli") {
			fmt.Println("stopped", s)
		}
	case "token":
		Token(p)
		fmt.Println(p.Config + "/token  (mode 600; never paste it into chat)")
	case "pair":
		t := Token(p)
		c := exec.Command("am", "start", "-n", "dev.kit.console/.MainActivity", "--es", "token", t)
		c.Stdout, c.Stderr = os.Stdout, os.Stderr
		if err := c.Run(); err != nil {
			die("am start failed: %v (is the Kit app installed?)", err)
		}
	default:
		fmt.Print(usage)
		os.Exit(2)
	}
}

func has(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

func printJSON(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}

func mb(b int64) string {
	m := float64(b) / 1048576
	if m >= 1024 {
		return fmt.Sprintf("%.1f GB", m/1024)
	}
	return fmt.Sprintf("%.0f MB", m)
}

func tfmt(t float64) string {
	return strings.Replace(fmt.Sprint(unixTime(t)), " +0000 UTC", "", 1)
}

func status(p Paths) {
	e := LoadEngine(p)
	ps := ReadProcs()
	total, free := MemNow()
	var rss int64
	for _, x := range ps {
		rss += x.RSS
	}
	inst := e.Installed()
	fmt.Printf("phone memory  %s free of %s   kit-user processes %d using %s\n", mb(int64(free)), mb(int64(total)), len(ps), mb(rss))
	fmt.Printf("modules       %d installed of %d known\n", len(inst), len(e.Modules))
	run := 0
	svcs := e.Services(ps)
	for _, s := range svcs {
		if s.Running {
			run++
		}
	}
	fmt.Printf("services      %d running of %d\n", run, len(svcs))
	for d, err := range e.Errors {
		fmt.Printf("refused       %s: %s\n", d, err)
	}
	if _, errs := MainConfig(p); len(errs) > 0 {
		fmt.Println("config errors", strings.Join(errs, "; "))
	}
}

func ps(p Paths, rest []string) {
	sortBy, q := "mem", ""
	for i := 0; i < len(rest); i++ {
		if rest[i] == "--sort" && i+1 < len(rest) {
			sortBy = rest[i+1]
			i++
		} else {
			q = strings.ToLower(rest[i])
		}
	}
	e := LoadEngine(p)
	ReadProcs()
	sleepMs(1600)
	list := ReadProcs()
	e.Tag(list)
	var out []Proc
	for _, x := range list {
		if q == "" || strings.Contains(strings.ToLower(x.Cmd+" "+x.Name+" "+x.Module), q) || strconv.Itoa(x.PID) == q {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		switch sortBy {
		case "cpu":
			return out[i].CPU > out[j].CPU
		case "name":
			return out[i].Name < out[j].Name
		case "pid":
			return out[i].PID < out[j].PID
		case "age":
			return out[i].Uptime < out[j].Uptime
		}
		return out[i].RSS > out[j].RSS
	})
	fmt.Printf("%7s %-7s %8s %6s %7s %-14s %s\n", "PID", "SIDE", "MEM", "CPU%", "AGE", "MODULE", "COMMAND")
	for _, x := range out {
		c := x.Cmd
		if len(c) > 70 {
			c = c[:70] + "…"
		}
		prot := ""
		if x.Protected {
			prot = "*"
		}
		fmt.Printf("%7d %-7s %8s %6.1f %7s %-14s %s%s\n", x.PID, x.Side, mb(x.RSS), x.CPU, age(x.Uptime), x.Module, prot, c)
	}
	fmt.Println("\n* protected: needs --force to stop. Only the Termux user's processes are visible.")
}

func age(s int64) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	case s < 86400:
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dd", s/86400)
}

func modules(p Paths) {
	e := LoadEngine(p)
	l := ModuleList(e)["modules"].([]ModInfo)
	cat := ""
	for _, m := range l {
		if m.Category != cat {
			cat = m.Category
			fmt.Println("\n" + strings.ToUpper(cat))
		}
		st := "available"
		if m.Installed {
			st = "installed"
		} else if len(m.Blockers) > 0 {
			st = "blocked: " + strings.Join(m.Blockers, "; ")
		}
		fmt.Printf("  %-16s %-8s %-6s %s\n", m.ID, m.Version, m.Source, st)
	}
	for d, err := range e.Errors {
		fmt.Printf("\nREFUSED %s: %s\n", d, err)
	}
}

func doctor(p Paths, rest []string) {
	e := LoadEngine(p)
	ids := rest
	if len(ids) == 0 {
		for id := range e.Installed() {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	}
	fail := 0
	for _, id := range ids {
		m := e.Modules[id]
		if m == nil {
			fmt.Printf("FAIL %-16s module not found (core or local)\n", id)
			fail++
			continue
		}
		out, err := e.Run(m, "doctor")
		mark := "ok  "
		if err != nil {
			mark = "FAIL"
			fail++
		}
		fmt.Printf("%s %-16s %s\n", mark, id, strings.ReplaceAll(out, "\n", "\n                      "))
		if _, errs := FeatureConfig(p, m); len(errs) > 0 {
			fmt.Printf("warn %-16s config: %s\n", id, strings.Join(errs, "; "))
		}
	}
	for d, err := range e.Errors {
		fmt.Printf("warn refused module %s: %s\n", d, err)
	}
	Journal(p, "cli", "doctor", strings.Join(ids, ","), fmt.Sprintf("%d failed", fail), fail == 0)
	if fail > 0 {
		os.Exit(1)
	}
}

func configCmd(p Paths, rest []string) {
	if len(rest) == 0 {
		die("kit config get|explain|set|edit ...")
	}
	e := LoadEngine(p)
	modFor := func(id string) *Module {
		m := e.Modules[id]
		if m == nil {
			die("no module %q", id)
		}
		return m
	}
	get := func(id string) (Layered, Errs) {
		if id == "" {
			return MainConfig(p)
		}
		return FeatureConfig(p, modFor(id))
	}
	switch rest[0] {
	case "get":
		id := ""
		if len(rest) > 1 {
			id = rest[1]
		}
		l, errs := get(id)
		for _, k := range l.Keys() {
			fmt.Printf("%-34s = %-24v  # %s\n", k, l[k].V, l[k].Layer)
		}
		for _, er := range errs {
			fmt.Println("warning:", er)
		}
	case "explain":
		if len(rest) < 2 {
			die("kit config explain KEY [MODULE]")
		}
		id := ""
		if len(rest) > 2 {
			id = rest[2]
		}
		l, _ := get(id)
		found := false
		for _, k := range l.Keys() {
			if k == rest[1] || strings.HasPrefix(k, rest[1]+".") {
				v := l[k]
				fmt.Printf("%s = %v\n  from: %s\n  file: %s\n", k, v.V, v.Layer, v.File)
				found = true
			}
		}
		if !found {
			fmt.Println(rest[1], "is not set in any layer")
		}
	case "set":
		if len(rest) < 3 {
			die("kit config set KEY VALUE [MODULE]")
		}
		id := ""
		if len(rest) > 3 {
			id = rest[3]
			modFor(id)
		}
		if err := ConfigSet(p, id, rest[1], rest[2], "cli"); err != nil {
			die("%v", err)
		}
		fmt.Println("set", rest[1], "=", rest[2])
	case "edit":
		f := p.Config + "/kit.toml"
		if len(rest) > 1 {
			f = p.Config + "/features/" + modFor(rest[1]).ID + ".toml"
		}
		ed := env("EDITOR", "nano")
		c := exec.Command(ed, f)
		c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
		_ = c.Run()
		var tmp map[string]any
		if _, errs := MainConfig(p); len(errs) > 0 {
			fmt.Println("warning:", strings.Join(errs, "; "))
		}
		_ = tmp
		Journal(p, "cli", "config.edit", f, "", true)
	default:
		die("kit config get|explain|set|edit ...")
	}
}
