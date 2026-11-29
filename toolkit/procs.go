package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

type Proc struct {
	PID       int     `json:"pid"`
	PPID      int     `json:"ppid"`
	Name      string  `json:"name"`
	Cmd       string  `json:"cmd"`
	State     string  `json:"state"`
	CPU       float64 `json:"cpu"`
	RSS       int64   `json:"rss"`
	Uptime    int64   `json:"uptime"`
	Side      string  `json:"side"`
	Module    string  `json:"module,omitempty"`
	Service   string  `json:"service,omitempty"`
	Protected bool    `json:"protected"`
	User      string  `json:"user,omitempty"`    // android: owning user (u0_a123, system, root…)
	Package   string  `json:"package,omitempty"` // android apps: package name
	Kind      string  `json:"kind,omitempty"`    // android: app | system
}

const clkTck = 100.0

var (
	prevMu sync.Mutex
	prev   = map[int][2]float64{} // pid -> ticks, wall at the start of the current window
	cpuNow = map[int]float64{}    // pid -> last CPU% from a full window
)

// CPU is measured over windows of at least minWindow seconds. Back-to-back callers (the app asks
// for processes and services in the same refresh) would otherwise divide one 10 ms tick by a few
// milliseconds and show ~60% for an idle process.
const minWindow = 1.5

// bootTime: /proc/stat and /proc/uptime are denied to apps on Android 17,
// so use CLOCK_BOOTTIME (same clock as /proc/<pid>/stat starttime).
func bootTime() float64 {
	var ts unix.Timespec
	_ = unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts)
	now := float64(time.Now().UnixNano()) / 1e9
	return now - (float64(ts.Sec) + float64(ts.Nsec)/1e9)
}

func ReadProcs() []Proc {
	me := os.Getuid()
	page := int64(os.Getpagesize())
	bt := bootTime()
	now := float64(time.Now().UnixNano()) / 1e9
	self := os.Getpid()
	ents, _ := os.ReadDir("/proc")
	var out []Proc
	prevMu.Lock()
	defer prevMu.Unlock()
	seen := map[int]bool{}
	for _, d := range ents {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		var st syscall.Stat_t
		if syscall.Stat("/proc/"+d.Name(), &st) != nil || int(st.Uid) != me {
			continue
		}
		raw, err := os.ReadFile("/proc/" + d.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(raw)
		l, r := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
		if l < 0 || r < 0 || r+2 > len(s) {
			continue
		}
		name := s[l+1 : r]
		f := strings.Fields(s[r+2:])
		if len(f) < 22 {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		ut, _ := strconv.ParseFloat(f[11], 64)
		stt, _ := strconv.ParseFloat(f[12], 64)
		start, _ := strconv.ParseFloat(f[19], 64)
		rssPages, _ := strconv.ParseInt(f[21], 10, 64)
		ticks := ut + stt
		cmdB, _ := os.ReadFile("/proc/" + d.Name() + "/cmdline")
		cmd := strings.TrimSpace(string(bytes.ReplaceAll(cmdB, []byte{0}, []byte{' '})))
		if cmd == "" {
			cmd = "[" + name + "]"
		}
		cpu := cpuNow[pid]
		if p, ok := prev[pid]; !ok {
			prev[pid] = [2]float64{ticks, now}
		} else if now-p[1] >= minWindow {
			cpu = (ticks - p[0]) / clkTck / (now - p[1]) * 100
			if cpu < 0 {
				cpu = 0
			}
			cpuNow[pid] = cpu
			prev[pid] = [2]float64{ticks, now}
		}
		seen[pid] = true
		side := "termux"
		if strings.Contains(cmd, "proot") || strings.HasPrefix(cmd, "/usr/") || strings.HasPrefix(cmd, "/root/") || strings.HasPrefix(cmd, "/home/") {
			side = "guest"
		}
		out = append(out, Proc{
			PID: pid, PPID: ppid, Name: name, Cmd: cmd, State: f[0],
			CPU: float64(int(cpu*10)) / 10, RSS: rssPages * page,
			Uptime: int64(now - (bt + start/clkTck)), Side: side,
			Protected: pid == self || name == "sshd" || name == "com.termux" || strings.Contains(cmd, "kit serve"),
		})
	}
	for pid := range prev {
		if !seen[pid] {
			delete(prev, pid)
			delete(cpuNow, pid)
		}
	}
	return out
}

// Tag processes with the module/service that owns them.
func (e *Engine) Tag(ps []Proc) {
	inst := e.Installed()
	for i := range ps {
		for id, m := range e.Modules {
			if _, ok := inst[id]; !ok {
				continue
			}
			for _, s := range m.Services {
				if s.Match != "" && strings.Contains(ps[i].Cmd, s.Match) {
					ps[i].Module, ps[i].Service = id, s.Name
				}
			}
		}
	}
}

type SvcState struct {
	Module    string  `json:"module"`
	Name      string  `json:"name"`
	Title     string  `json:"title"`
	Category  string  `json:"category"`
	Running   bool    `json:"running"`
	Port      int     `json:"port,omitempty"`
	RSS       int64   `json:"rss"`
	CPU       float64 `json:"cpu"`
	PIDs      []int   `json:"pids"`
	Autostart bool    `json:"autostart"`
	CanStart  bool    `json:"can_start"`
}

func (e *Engine) Services(ps []Proc) []SvcState {
	inst := e.Installed()
	var out []SvcState
	for id, m := range e.Modules {
		if _, ok := inst[id]; !ok {
			continue
		}
		for _, s := range m.Services {
			st := SvcState{Module: id, Name: s.Name, Title: m.Name, Category: m.Category, Port: s.Port, Autostart: s.Autostart}
			if len(m.Services) > 1 {
				st.Title = m.Name + " · " + s.Name
			}
			for _, p := range ps {
				if s.Match != "" && strings.Contains(p.Cmd, s.Match) {
					st.Running = true
					st.RSS += p.RSS
					st.CPU += p.CPU
					st.PIDs = append(st.PIDs, p.PID)
				}
			}
			_, err1 := os.Stat(m.Dir + "/start")
			st.CanStart = err1 == nil
			out = append(out, st)
		}
	}
	sortSvcs(out)
	return out
}

func sortSvcs(s []SvcState) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j].Title < s[j-1].Title; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
