package main

import (
	"bufio"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Metrics history (platform-design §6): one sample a minute, 7 days kept,
// as JSON lines in state/metrics.jsonl. No database needed at this size.

type Sample struct {
	T        int64            `json:"t"`
	MemFree  uint64           `json:"mem_free"`
	MemTotal uint64           `json:"mem_total"`
	Procs    int              `json:"procs"`
	RSS      int64            `json:"rss"`
	CPU      float64          `json:"cpu"`
	Services map[string]int64 `json:"services,omitempty"` // module -> rss, running only
}

const keepSamples = 7 * 24 * 60

func metricsFile(p Paths) string { return filepath.Join(p.State, "metrics.jsonl") }

func SampleMetrics(p Paths) {
	for {
		total, free := MemNow()
		ps := ReadProcs()
		s := Sample{T: time.Now().Unix(), MemFree: free, MemTotal: total, Procs: len(ps), Services: map[string]int64{}}
		for _, x := range ps {
			s.RSS += x.RSS
			s.CPU += x.CPU
		}
		for _, sv := range LoadEngine(p).Services(ps) {
			if sv.Running {
				s.Services[sv.Module] += sv.RSS
			}
		}
		appendSample(p, s)
		time.Sleep(time.Minute)
	}
}

func appendSample(p Paths, s Sample) {
	f, err := os.OpenFile(metricsFile(p), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	b, _ := json.Marshal(s)
	f.Write(append(b, '\n'))
	f.Close()
	// trim about once an hour
	if s.T%3600 < 60 {
		all := readSamples(p, 0)
		if len(all) > keepSamples {
			all = all[len(all)-keepSamples:]
			tmp := metricsFile(p) + ".tmp"
			if w, err := os.Create(tmp); err == nil {
				for _, x := range all {
					b, _ := json.Marshal(x)
					w.Write(append(b, '\n'))
				}
				w.Close()
				os.Rename(tmp, metricsFile(p))
			}
		}
	}
}

func readSamples(p Paths, since int64) []Sample {
	f, err := os.Open(metricsFile(p))
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Sample
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var s Sample
		if json.Unmarshal(sc.Bytes(), &s) == nil && s.T >= since {
			out = append(out, s)
		}
	}
	return out
}

func metricsHandler(p Paths) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
		if hours <= 0 {
			hours = 6
		}
		all := readSamples(p, time.Now().Add(-time.Duration(hours)*time.Hour).Unix())
		// at most ~240 points for the app
		step := len(all)/240 + 1
		var pts []Sample
		for i := 0; i < len(all); i += step {
			pts = append(pts, all[i])
		}
		writeJSON(w, 200, map[string]any{"samples": pts, "hours": hours})
	}
}
