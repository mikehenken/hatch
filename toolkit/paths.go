package main

import (
	"os"
	"path/filepath"
)

// Three separate trees (platform-design §9a): core is replaced on update,
// modules.local and config are never touched by updates.
type Paths struct {
	Core   string // kit core + official modules (replaced on update)
	Local  string // user and community modules
	Config string // all configuration
	State  string // installed.json, facts.toml
}

func home() string {
	if h := os.Getenv("HOME"); h != "" {
		return h
	}
	return "/data/data/com.termux/files/home"
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func defaultPaths() Paths {
	h := home()
	return Paths{
		Core:   env("KIT_CORE", filepath.Join(h, ".local/share/kit/core")),
		Local:  env("KIT_LOCAL", filepath.Join(h, ".local/share/kit/modules.local")),
		Config: env("KIT_CONFIG", filepath.Join(h, ".config/kit")),
		State:  env("KIT_STATE", filepath.Join(h, ".local/state/kit")),
	}
}

func (p Paths) ensure() error {
	for _, d := range []string{p.Local, p.Config, filepath.Join(p.Config, "features"), p.State} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}
