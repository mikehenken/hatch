package main

import (
	"context"
	"embed"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

//go:embed profiles/devices/*.toml
var profileFS embed.FS

const profileCheckRAMFormat = "visible RAM %.1f is outside %.0f–%.0f GB"

type deviceProfile struct {
	ID       string   `toml:"id"`
	Name     string   `toml:"name"`
	SKURamGB float64  `toml:"sku_ram_gb"`
	Notes    []string `toml:"notes"`
	Expect   struct {
		Model     string  `toml:"model"`
		SDK       string  `toml:"sdk"`
		SOC       string  `toml:"soc"`
		GPUVendor string  `toml:"gpu_vendor"`
		RAMMin    float64 `toml:"ram_min"`
		RAMMax    float64 `toml:"ram_max"`
	} `toml:"expect"`
	Display struct {
		CoverPxW     int `toml:"cover_px_w"`
		CoverPxH     int `toml:"cover_px_h"`
		CoverWidthDp int `toml:"cover_width_dp"`
		InnerPxW     int `toml:"inner_px_w"`
		InnerPxH     int `toml:"inner_px_h"`
		InnerShortDp int `toml:"inner_short_dp"`
		TwoPaneDp    int `toml:"two_pane_dp"`
	} `toml:"display"`
}

func loadProfiles() []deviceProfile {
	entries, err := profileFS.ReadDir("profiles/devices")
	if err != nil {
		return nil
	}
	var out []deviceProfile
	for _, e := range entries {
		b, err := profileFS.ReadFile("profiles/devices/" + e.Name())
		if err != nil {
			continue
		}
		var p deviceProfile
		if toml.Unmarshal(b, &p) == nil && p.ID != "" {
			out = append(out, p)
		}
	}
	return out
}

func profileByID(id string) *deviceProfile {
	for _, p := range loadProfiles() {
		if p.ID == id {
			cp := p
			return &cp
		}
	}
	return nil
}

func profileForModel(model string) *deviceProfile {
	for _, p := range loadProfiles() {
		if p.Expect.Model != "" && p.Expect.Model == model {
			cp := p
			return &cp
		}
	}
	return nil
}

func (p deviceProfile) problems(facts map[string]string) []string {
	var out []string
	check := func(want, got, label string) {
		if want != "" && got != want {
			out = append(out, label+" is "+got+", profile expects "+want)
		}
	}
	check(p.Expect.Model, facts["device.model"], "model")
	check(p.Expect.SDK, facts["android.sdk"], "SDK")
	check(p.Expect.SOC, facts["soc.model"], "SoC")
	check(p.Expect.GPUVendor, facts["gpu.vendor"], "GPU")
	if p.Expect.RAMMax > 0 {
		ram, err := strconv.ParseFloat(facts["memory.total_gb"], 64)
		if err != nil || ram < p.Expect.RAMMin || ram > p.Expect.RAMMax {
			out = append(out, fmt.Sprintf(profileCheckRAMFormat, ram, p.Expect.RAMMin, p.Expect.RAMMax))
		}
	}
	if p.SKURamGB > 0 {
		raw := strings.TrimSpace(facts["memory.sku_gb"])
		got, err := strconv.ParseFloat(raw, 64)
		if err != nil || got != p.SKURamGB {
			if raw == "" {
				raw = "missing"
			}
			out = append(out, fmt.Sprintf("memory.sku_gb is %s, profile expects %.0f", raw, p.SKURamGB))
		}
	}
	return out
}

func flatFacts(m map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		if v == nil {
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

// EnrichFacts adds profile knowledge for a known model when probe did not record it.
func EnrichFacts(m map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	p := profileForModel(fmt.Sprint(m["device.model"]))
	if p == nil {
		return m
	}
	m["profile.id"] = p.ID
	m["profile.name"] = p.Name
	if p.SKURamGB > 0 {
		if _, ok := m["memory.sku_gb"]; !ok {
			m["memory.sku_gb"] = p.SKURamGB
		}
	}
	if _, ok := m["display.cover_width_dp"]; !ok && p.Display.CoverWidthDp > 0 {
		m["display.cover_width_dp"] = p.Display.CoverWidthDp
		m["display.inner_short_dp"] = p.Display.InnerShortDp
		m["display.two_pane_dp"] = p.Display.TwoPaneDp
	}
	return m
}

func addDisplayFacts(facts map[string]string) {
	if w, h, dpi, ok := wmDisplay(); ok {
		facts["display.current_px_w"] = strconv.Itoa(w)
		facts["display.current_px_h"] = strconv.Itoa(h)
		if dpi > 0 {
			facts["display.density_dpi"] = strconv.Itoa(dpi)
			short := w
			if h < short {
				short = h
			}
			facts["display.current_short_dp"] = strconv.Itoa(short * 160 / dpi)
		}
	}
	p := profileForModel(facts["device.model"])
	if p == nil {
		return
	}
	facts["profile.id"] = p.ID
	facts["profile.name"] = p.Name
	if p.SKURamGB > 0 {
		facts["memory.sku_gb"] = strconv.FormatFloat(p.SKURamGB, 'f', -1, 64)
	}
	if facts["display.cover_width_dp"] == "" && p.Display.CoverWidthDp > 0 {
		facts["display.cover_width_dp"] = strconv.Itoa(p.Display.CoverWidthDp)
		facts["display.inner_short_dp"] = strconv.Itoa(p.Display.InnerShortDp)
		facts["display.two_pane_dp"] = strconv.Itoa(p.Display.TwoPaneDp)
	}
}

var wmSize = regexp.MustCompile(`(\d+)x(\d+)`)

func wmDisplay() (w, h, dpi int, ok bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "wm", "size").Output()
	if err != nil {
		return 0, 0, 0, false
	}
	m := wmSize.FindStringSubmatch(string(out))
	if m == nil {
		return 0, 0, 0, false
	}
	w, _ = strconv.Atoi(m[1])
	h, _ = strconv.Atoi(m[2])
	if dens, err := exec.CommandContext(ctx, "wm", "density").Output(); err == nil {
		if nums := regexp.MustCompile(`(\d+)`).FindAllString(string(dens), -1); len(nums) > 0 {
			dpi, _ = strconv.Atoi(nums[len(nums)-1])
		}
	}
	return w, h, dpi, w > 0 && h > 0
}
