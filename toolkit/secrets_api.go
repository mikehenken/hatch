package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
)

// Secrets UI for Hatch: list / set / unset via fold7-secrets in the guest.
// Values appear only on GET .../value for people (app/cli), never for agents,
// and are never written to the journal.

func secretsRoutes(p Paths, h func(string, http.HandlerFunc)) {
	h("GET /v1/secrets", func(w http.ResponseWriter, r *http.Request) {
		out, err := runFold7Secrets("list")
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"secrets": parseSecretsList(out)})
	})
	// Reveal one value after the app has unlocked the device (passcode / biometrics).
	h("GET /v1/secrets/{name}/value", func(w http.ResponseWriter, r *http.Request) {
		who := who(r)
		if who != "app" && who != "cli" {
			writeJSON(w, 403, map[string]string{"error": "secret values are only for the Hatch app or CLI after device unlock"})
			return
		}
		name := r.PathValue("name")
		if !validSecretName(name) {
			writeJSON(w, 400, map[string]string{"error": "bad name"})
			return
		}
		val, err := fold7SecretsGet(name)
		Journal(p, who, "secrets.reveal", name, "(value not logged)", err == nil)
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"name": name, "value": val})
	})
	h("PUT /v1/secrets/{name}", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(who(r), "agent") {
			writeJSON(w, 403, map[string]string{"error": "secrets can only be changed by a person (app or CLI)"})
			return
		}
		name := r.PathValue("name")
		if !validSecretName(name) {
			writeJSON(w, 400, map[string]string{"error": "bad name"})
			return
		}
		var req struct {
			Value string `json:"value"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil || req.Value == "" {
			writeJSON(w, 400, map[string]string{"error": "value required"})
			return
		}
		err := fold7SecretsSet(name, req.Value)
		Journal(p, who(r), "secrets.set", name, "(value not logged)", err == nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "name": name, "set": true})
	})
	h("DELETE /v1/secrets/{name}", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(who(r), "agent") {
			writeJSON(w, 403, map[string]string{"error": "secrets can only be changed by a person (app or CLI)"})
			return
		}
		name := r.PathValue("name")
		if !validSecretName(name) {
			writeJSON(w, 400, map[string]string{"error": "bad name"})
			return
		}
		_, err := runFold7Secrets("unset", name)
		Journal(p, who(r), "secrets.unset", name, "", err == nil)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "name": name, "set": false})
	})
}

func validSecretName(n string) bool {
	if n == "" || len(n) > 128 {
		return false
	}
	for _, c := range n {
		if (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
			continue
		}
		return false
	}
	return true
}

func guestFold7(args ...string) *exec.Cmd {
	a := []string{"login", "ubuntu", "--shared-tmp",
		"--bind", "/data/data/com.termux/files/home:/home/termux",
		"--", "fold7-secrets"}
	a = append(a, args...)
	return exec.Command("proot-distro", a...)
}

func runFold7Secrets(args ...string) (string, error) {
	cmd := guestFold7(args...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return out.String(), nil
}

func fold7SecretsSet(name, value string) error {
	// Value on stdin only — never argv (shows in ps).
	cmd := guestFold7("set", name)
	cmd.Stdin = strings.NewReader(value + "\n")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", redactSecret(msg, value))
	}
	return nil
}

func fold7SecretsGet(name string) (string, error) {
	// Allow pipe so the daemon can read the value for Hatch after device unlock.
	cmd := exec.Command("proot-distro", "login", "ubuntu", "--shared-tmp",
		"--bind", "/data/data/com.termux/files/home:/home/termux",
		"--", "env", "FOLD7_SECRETS_ALLOW_PIPE=1", "fold7-secrets", "get", "--reveal", name)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

func redactSecret(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[redacted]")
}

type secretInfo struct {
	Name    string `json:"name"`
	Set     bool   `json:"set"`
	Purpose string `json:"purpose"`
}

// parseSecretsList understands `fold7-secrets list` table output.
func parseSecretsList(out string) []secretInfo {
	var rows []secretInfo
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "NAME") || strings.HasPrefix(line, "---") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, state := fields[0], strings.ToLower(fields[1])
		if !validSecretName(name) {
			continue
		}
		purpose := ""
		if len(fields) > 2 {
			purpose = strings.Join(fields[2:], " ")
		}
		rows = append(rows, secretInfo{Name: name, Set: state == "set", Purpose: purpose})
	}
	return rows
}
