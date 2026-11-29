package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Android-wide processes. Android hides other apps' /proc entries from Termux, but the phone is
// paired with itself over wireless debugging (setup/fold-adb-fix.sh), and the adb shell user can
// list every process and stop apps. Wireless debugging only runs on Wi-Fi, so this degrades to
// "not connected" on mobile data and the app falls back to its own recent-apps list.

var (
	andMu      sync.Mutex
	andProcs   []Proc
	andErr     string
	andAt      time.Time
	andWanted  time.Time // last time a client asked; the refresher stops 30 s after that
	andRunning bool
)

// Packages Kit refuses to stop: stopping them breaks the phone, Termux or Kit itself.
var protectedPackages = map[string]bool{
	"android": true, "com.android.systemui": true, "com.android.phone": true, "com.android.settings": true,
	"com.termux": true, "com.termux.api": true, "com.termux.boot": true, "com.termux.widget": true,
	"com.termux.x11": true, "dev.kit.console": true, "com.google.android.gms": true,
	"com.sec.android.app.launcher": true, "com.samsung.android.honeyboard": true,
}

func adbSerial() string {
	out, err := exec.Command("adb", "devices").Output()
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) == 2 && f[1] == "device" {
			return f[0]
		}
	}
	return ""
}

func adbShell(serial, cmd string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "adb", "-s", serial, "shell", cmd).CombinedOutput()
	return string(out), err
}

// AndroidProcs returns the last snapshot and starts the refresher if needed.
func AndroidProcs() ([]Proc, string, time.Time) {
	andMu.Lock()
	defer andMu.Unlock()
	andWanted = time.Now()
	if !andRunning {
		andRunning = true
		go androidRefresher()
	}
	return andProcs, andErr, andAt
}

func androidRefresher() {
	for {
		andMu.Lock()
		idle := time.Since(andWanted) > 30*time.Second
		if idle {
			andRunning = false
			andMu.Unlock()
			return
		}
		andMu.Unlock()
		procs, err := snapshotAndroid()
		andMu.Lock()
		if err != nil {
			andErr, andProcs = err.Error(), nil
		} else {
			andErr, andProcs = "", procs
		}
		andAt = time.Now()
		andMu.Unlock()
		time.Sleep(4 * time.Second)
	}
}

var uidRe = regexp.MustCompile(`^u(\d+)_a(\d+)$`)

func snapshotAndroid() ([]Proc, error) {
	s := adbSerial()
	if s == "" {
		return nil, fmt.Errorf("wireless debugging is not connected (it only runs on Wi-Fi)")
	}
	psOut, err := adbShell(s, "ps -A -o PID,PPID,USER,RSS,S,TIME,NAME,ARGS", 10*time.Second)
	if err != nil {
		return nil, fmt.Errorf("adb ps failed: %v", err)
	}
	cpu := map[int]float64{}
	if topOut, err := adbShell(s, "top -b -n 2 -d 1 -q -o PID,%CPU", 10*time.Second); err == nil {
		cpu = parseTopCPU(topOut)
	}
	pkgs := map[int]string{}
	if pm, err := adbShell(s, "pm list packages -U", 10*time.Second); err == nil {
		pkgs = parsePackageUIDs(pm)
	}
	return parseAndroidPS(psOut, cpu, pkgs), nil
}

// parseAndroidPS reads toybox `ps -A -o PID,PPID,USER,RSS,S,TIME,NAME,ARGS` (RSS in KiB).
func parseAndroidPS(out string, cpu map[int]float64, pkgs map[int]string) []Proc {
	me := strconv.Itoa(os.Getuid() % 100000)
	var res []Proc
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		f := strings.Fields(sc.Text())
		if len(f) < 7 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		ppid, _ := strconv.Atoi(f[1])
		user := f[2]
		rssKB, _ := strconv.ParseInt(f[3], 10, 64)
		name := f[6]
		cmd := name
		if len(f) > 7 {
			cmd = strings.Join(f[7:], " ")
		}
		if pid == 2 || ppid == 2 || ppid == 0 && pid != 1 { // kernel threads
			continue
		}
		p := Proc{PID: pid, PPID: ppid, Name: name, Cmd: cmd, State: f[4], RSS: rssKB * 1024,
			CPU: float64(int(cpu[pid]*10)) / 10, Side: "android", User: user, Kind: "system", Protected: true}
		if m := uidRe.FindStringSubmatch(user); m != nil {
			userID, _ := strconv.Atoi(m[1])
			appID, _ := strconv.Atoi(m[2])
			uid := userID*100000 + 10000 + appID
			if strconv.Itoa(10000+appID) == me && userID == 0 {
				continue // Termux's own processes: already listed with full detail
			}
			p.Package = pkgs[uid]
			if p.Package == "" {
				p.Package = strings.SplitN(name, ":", 2)[0]
			}
			p.Kind = "app"
			p.Protected = protectedPackages[p.Package]
		}
		res = append(res, p)
	}
	return res
}

// parseTopCPU takes the second iteration of `top -b -n 2 -o PID,%CPU` (the first has no interval).
func parseTopCPU(out string) map[int]float64 {
	res := map[int]float64{}
	blocks := 0
	for _, l := range strings.Split(out, "\n") {
		f := strings.Fields(l)
		if len(f) >= 2 && f[0] == "PID" {
			blocks++
			res = map[int]float64{}
			continue
		}
		if len(f) == 2 {
			pid, e1 := strconv.Atoi(f[0])
			c, e2 := strconv.ParseFloat(f[1], 64)
			if e1 == nil && e2 == nil {
				res[pid] = c
			}
		}
	}
	return res
}

// parsePackageUIDs reads `pm list packages -U` lines: "package:com.foo uid:10123[,10456]".
func parsePackageUIDs(out string) map[int]string {
	res := map[int]string{}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimSpace(l)
		pk, rest, ok := strings.Cut(strings.TrimPrefix(l, "package:"), " uid:")
		if !ok {
			continue
		}
		for _, u := range strings.Split(rest, ",") {
			if n, err := strconv.Atoi(strings.TrimSpace(u)); err == nil {
				res[n] = pk
			}
		}
	}
	return res
}

var pkgRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*(\.[A-Za-z0-9_]+)+$`)

// AppAction stops another app through adb: "stop" = am force-stop, "kill" = am kill (background only).
func AppAction(p Paths, pkg, action, by string) (string, error) {
	if !pkgRe.MatchString(pkg) {
		return "", fmt.Errorf("not a package name")
	}
	if protectedPackages[pkg] {
		Journal(p, by, "app."+action, pkg, "refused: protected", false)
		return "", fmt.Errorf("%s is protected: stopping it would break the phone, Termux or Hatch", pkg)
	}
	cmds := map[string]string{"stop": "am force-stop " + pkg, "kill": "am kill " + pkg}
	c, ok := cmds[action]
	if !ok {
		return "", fmt.Errorf("action must be stop or kill")
	}
	s := adbSerial()
	if s == "" {
		return "", fmt.Errorf("wireless debugging is not connected (Wi-Fi only); use App info instead")
	}
	out, err := adbShell(s, c, 15*time.Second)
	msg := map[string]string{"stop": "force-stopped " + pkg, "kill": "killed " + pkg + " (if it was in the background)"}[action]
	Journal(p, by, "app."+action, pkg, strings.TrimSpace(out), err == nil)
	if err != nil {
		return strings.TrimSpace(out), err
	}
	return msg, nil
}

func registerAndroid(p Paths, h func(string, http.HandlerFunc)) {
	h("GET /v1/android/status", func(w http.ResponseWriter, r *http.Request) {
		s := adbSerial()
		_, errMsg, at := AndroidProcs()
		writeJSON(w, 200, map[string]any{"connected": s != "", "error": errMsg, "updated": at.Unix()})
	})
	h("POST /v1/android/connect", func(w http.ResponseWriter, r *http.Request) {
		script := filepath.Join(home(), "fold7", "setup", "fold-adb-fix.sh")
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, _ := exec.CommandContext(ctx, "bash", script, "status").CombinedOutput()
		ok := adbSerial() != ""
		msg := "connected"
		if !ok {
			msg = "could not connect: turn on Wi-Fi and Developer options > Wireless debugging, then try again"
			if strings.Contains(string(out), "without arguments") {
				msg += " (if this phone was never paired, run setup/fold-adb-fix.sh in Termux once)"
			}
		}
		Journal(p, who(r), "android.connect", "", msg, ok)
		writeJSON(w, 200, map[string]any{"connected": ok, "message": msg})
	})
	h("POST /v1/android/apps/{pkg}/{action}", func(w http.ResponseWriter, r *http.Request) {
		msg, err := AppAction(p, r.PathValue("pkg"), r.PathValue("action"), who(r))
		if err != nil {
			writeJSON(w, 409, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "true", "output": msg})
	})
}
