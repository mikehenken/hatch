package main

import (
	"os"
	"os/exec"
	"strings"
	"time"
	_ "time/tzdata" // Android has no /etc/localtime; embed the zone database
)

func init() {
	// Android keeps the zone in a system property, not /etc/localtime.
	if os.Getenv("TZ") != "" {
		return
	}
	out, err := exec.Command("getprop", "persist.sys.timezone").Output()
	if err != nil {
		return
	}
	if loc, err := time.LoadLocation(strings.TrimSpace(string(out))); err == nil {
		time.Local = loc
	}
}

func unixTime(t float64) string {
	return time.Unix(int64(t), 0).Local().Format("01-02 15:04:05")
}

func sleepMs(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }
