package main

import (
	"os"
	"strconv"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config schema (platform-design §3a): what each setting means and which values it accepts,
// so the app can show pickers, switches and help instead of bare text fields.
//
// config.schema.toml, in the kit core (main keys) and in any module (its own keys):
//
//	["logging.profile"]
//	type = "choice"                 # choice | bool | int | number | path | list | text
//	options = ["quiet", "normal", "debug"]
//	option_help = { quiet = "errors only", debug = "everything" }
//	options_from = "glob:~/models/*.safetensors"   # choices read from the system instead
//	min = 1                          # int / number
//	max = 365
//	help = "How much services write to their logs."
type SchemaEntry struct {
	Type        string            `toml:"type" json:"type"`
	Options     []string          `toml:"options" json:"options,omitempty"`
	OptionHelp  map[string]string `toml:"option_help" json:"option_help,omitempty"`
	OptionsFrom string            `toml:"options_from" json:"-"`
	Min         *float64          `toml:"min" json:"min,omitempty"`
	Max         *float64          `toml:"max" json:"max,omitempty"`
	Help        string            `toml:"help" json:"help"`
	Restart     bool              `toml:"restart" json:"restart,omitempty"` // service must restart to apply
}

func readSchema(path string) map[string]SchemaEntry {
	out := map[string]SchemaEntry{}
	if _, err := os.Stat(path); err != nil {
		return out
	}
	_, _ = toml.DecodeFile(path, &out)
	for k, e := range out {
		if e.OptionsFrom != "" {
			e.Options = append(e.Options, expandOptions(e.OptionsFrom)...)
			out[k] = e
		}
	}
	return out
}

// expandOptions turns "glob:~/dir/*.ext" into the matching base names without extension.
func expandOptions(spec string) []string {
	pat, ok := strings.CutPrefix(spec, "glob:")
	if !ok {
		return nil
	}
	files, _ := filepath.Glob(expand(pat))
	var out []string
	for _, f := range files {
		b := filepath.Base(f)
		out = append(out, strings.TrimSuffix(b, filepath.Ext(b)))
	}
	sort.Strings(out)
	return out
}

// MainSchema: the kit core's schema for the main config.
func MainSchema(p Paths) map[string]SchemaEntry {
	return readSchema(filepath.Join(p.Core, "config.schema.toml"))
}

// FeatureSchema: inherited main keys plus the module's own schema.
func FeatureSchema(p Paths, m *Module) map[string]SchemaEntry {
	out := map[string]SchemaEntry{}
	for k, e := range MainSchema(p) {
		for _, pre := range m.Config.Inherits {
			if k == pre || strings.HasPrefix(k, pre+".") {
				out[k] = e
			}
		}
	}
	for k, e := range readSchema(filepath.Join(m.Dir, "config.schema.toml")) {
		out[k] = e
	}
	return out
}

// validateValue checks a raw value against its schema entry, if any.
func validateValue(e SchemaEntry, raw string) string {
	switch e.Type {
	case "choice":
		if len(e.Options) == 0 {
			return ""
		}
		for _, o := range e.Options {
			if o == raw {
				return ""
			}
		}
		return "must be one of: " + strings.Join(e.Options, ", ")
	case "bool":
		if raw != "true" && raw != "false" {
			return "must be true or false"
		}
	case "int", "number":
		v, ok := parseScalar(raw).(int64)
		f := float64(v)
		if !ok {
			ff, ok2 := parseScalar(raw).(float64)
			if !ok2 || e.Type == "int" {
				return "must be a whole number"
			}
			f = ff
		}
		if e.Min != nil && f < *e.Min {
			return "must be at least " + trimFloat(*e.Min)
		}
		if e.Max != nil && f > *e.Max {
			return "must be at most " + trimFloat(*e.Max)
		}
	}
	return ""
}

func trimFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
