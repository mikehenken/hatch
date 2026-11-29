package main

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type Entry struct {
	T      float64 `json:"t"`
	Who    string  `json:"who"`
	Action string  `json:"action"`
	Target string  `json:"target,omitempty"`
	Detail string  `json:"detail,omitempty"`
	OK     bool    `json:"ok"`
}

func Journal(p Paths, who, action, target, detail string, ok bool) {
	f, err := os.OpenFile(filepath.Join(p.Config, "journal.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(Entry{float64(time.Now().UnixMilli()) / 1000, who, action, target, detail, ok})
	f.Write(append(b, '\n'))
}

func ReadJournal(p Paths, limit int) []Entry {
	f, err := os.Open(filepath.Join(p.Config, "journal.jsonl"))
	if err != nil {
		return nil
	}
	defer f.Close()
	var all []Entry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			if e.Target == "" { // old kitd.py lines
				var old map[string]any
				_ = json.Unmarshal(sc.Bytes(), &old)
				if n, ok := old["name"]; ok {
					e.Target, e.OK = n.(string), true
				}
			}
			all = append(all, e)
		}
	}
	// newest first
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}

// Probe writes device facts (platform-design §2) and reports whether the OS
// build changed since the last probe.
func Probe(p Paths) (map[string]string, bool) {
	gp := func(k string) string { return readProp(k) }
	fresh := map[string]string{
		"device.maker":     gp("ro.product.manufacturer"),
		"device.model":     gp("ro.product.model"),
		"android.release":  gp("ro.build.version.release"),
		"android.sdk":      gp("ro.build.version.sdk"),
		"android.skin":     skin(gp("ro.build.version.oneui")),
		"android.patch":    gp("ro.build.version.security_patch"),
		"android.build":    gp("ro.build.fingerprint"),
		"soc.model":        gp("ro.soc.model"),
		"gpu.vendor":       gpuVendor(),
		"cpu.arch":         runtime.GOARCH,
		"memory.total_gb":  memTotalGB(),
		"avf.protected_vm": gp("ro.boot.hypervisor.protected_vm.supported"),
		"avf.vm":           gp("ro.boot.hypervisor.vm.supported"),
		"termux.version":   os.Getenv("TERMUX_VERSION"),
		"termux.build":     os.Getenv("TERMUX_APK_RELEASE"),
	}
	old, _ := readTOML(filepath.Join(p.State, "facts.toml"))
	prev := flatFacts(old)
	// Restore the model before display facts, so a failed getprop still
	// attaches the known device profile. A second merge keeps display
	// measurements when `wm` cannot run.
	facts, changed := mergeProbeFacts(fresh, prev)
	addDisplayFacts(facts)
	facts, _ = mergeProbeFacts(facts, prev)
	var b strings.Builder
	b.WriteString("# written by `kit probe`; do not edit\n")
	b.WriteString("probed_at = " + strconv.FormatInt(time.Now().Unix(), 10) + "\n")
	keys := make([]string, 0, len(facts))
	for k := range facts {
		keys = append(keys, k)
	}
	sortStrings(keys)
	sections := map[string][]string{}
	var order []string
	for _, k := range keys {
		sec, name := k[:strings.Index(k, ".")], k[strings.Index(k, ".")+1:]
		if _, ok := sections[sec]; !ok {
			order = append(order, sec)
		}
		v := facts[k]
		lit := strconv.Quote(v)
		if name == "sdk" || name == "total_gb" || name == "sku_gb" {
			if _, err := strconv.ParseFloat(v, 64); err == nil {
				lit = v
			}
		}
		sections[sec] = append(sections[sec], name+" = "+lit)
	}
	for _, s := range order {
		b.WriteString("\n[" + s + "]\n" + strings.Join(sections[s], "\n") + "\n")
	}
	_ = os.WriteFile(filepath.Join(p.State, "facts.toml"), []byte(b.String()), 0o600)
	// device profile layer: RAM budget from real memory
	if gb, err := strconv.ParseFloat(facts["memory.total_gb"], 64); err == nil {
		prof := "# derived by `kit probe` from facts.toml\n[resources]\nram_budget_gb = " + strconv.FormatFloat(gb*0.7, 'f', 1, 64) + "\n"
		_ = os.WriteFile(filepath.Join(p.State, "profile.toml"), []byte(prof), 0o600)
	}
	return facts, changed
}

// readProp reads one Android property. /system/bin/getprop is preferred so
// termux-exec, loaded via LD_PRELOAD in the daemon, can run the Android
// binary. The Termux getprop wrapper unsets that preload and then fails here.
func readProp(key string) string {
	try := func(name string) (string, bool) {
		out, err := exec.Command(name, key).Output()
		if err != nil {
			return "", false
		}
		return strings.TrimSpace(string(out)), true
	}
	if v, ok := try("/system/bin/getprop"); ok {
		return v
	}
	if v, ok := try("getprop"); ok {
		return v
	}
	return ""
}

// mergeProbeFacts keeps a previous reading when this probe got an empty
// value. An empty build fingerprint is a failed read, not a new OS.
// Keys without a dot (such as probed_at) are not device facts.
func mergeProbeFacts(fresh, previous map[string]string) (map[string]string, bool) {
	rawBuild := strings.TrimSpace(fresh["android.build"])
	oldBuild := strings.TrimSpace(previous["android.build"])
	out := make(map[string]string, len(fresh)+len(previous))
	for k, v := range fresh {
		out[k] = v
	}
	for k, prev := range previous {
		if strings.TrimSpace(prev) == "" || !strings.Contains(k, ".") {
			continue
		}
		if strings.TrimSpace(out[k]) == "" {
			out[k] = prev
		}
	}
	changed := rawBuild != "" && oldBuild != "" && rawBuild != oldBuild
	return out, changed
}

func skin(oneui string) string {
	if oneui == "" {
		return ""
	}
	if n, err := strconv.Atoi(oneui); err == nil {
		return "One UI " + strconv.Itoa(n/10000) + "." + strconv.Itoa(n/100%100)
	}
	return oneui
}

func gpuVendor() string {
	if _, err := os.Stat("/dev/kgsl-3d0"); err == nil {
		return "adreno"
	}
	if _, err := os.Stat("/dev/mali0"); err == nil {
		return "mali"
	}
	return "unknown"
}

func memTotalGB() string {
	var si unixSysinfo
	if sysinfo(&si) == nil {
		return strconv.FormatFloat(float64(si.Totalram)*float64(si.Unit)/1073741824, 'f', 1, 64)
	}
	return ""
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
