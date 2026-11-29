package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"
)

const (
	shellTimeout = 120 * time.Second
	shellMaxOut  = 256 * 1024
)

// RunGuestShell runs command in the Ubuntu guest (non-interactive). Used by POST /v1/shell.
func RunGuestShell(command, cwd string) (stdout, stderr string, exitCode int, err error) {
	command = strings.TrimSpace(command)
	if command == "" {
		return "", "", 1, fmt.Errorf("empty command")
	}
	if cwd == "" {
		cwd = "/home/termux/code"
	}
	// Single bash -lc so the guest gets a login-like PATH; cwd is applied inside.
	inner := "cd " + shellQuote(cwd) + " && " + command
	ctx, cancel := context.WithTimeout(context.Background(), shellTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "proot-distro", "login", "ubuntu",
		"--shared-tmp",
		"--bind", "/data/data/com.termux/files/home:/home/termux",
		"--", "bash", "-lc", inner)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &limitedWriter{buf: &outBuf, n: shellMaxOut}
	cmd.Stderr = &limitedWriter{buf: &errBuf, n: shellMaxOut}
	runErr := cmd.Run()
	stdout, stderr = outBuf.String(), errBuf.String()
	exitCode = 0
	if runErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return stdout, stderr, 124, fmt.Errorf("timed out after %s", shellTimeout)
		}
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
			return stdout, stderr, exitCode, nil
		}
		return stdout, stderr, 1, runErr
	}
	return stdout, stderr, 0, nil
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

type limitedWriter struct {
	buf *bytes.Buffer
	n   int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	remain := w.n - w.buf.Len()
	if remain <= 0 {
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = w.buf.Write(p[:remain])
		_, _ = w.buf.WriteString("\n…truncated")
		return len(p), nil
	}
	return w.buf.Write(p)
}

func shellRoutes(p Paths, h func(string, http.HandlerFunc)) {
	h("POST /v1/shell", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Command string `json:"command"`
			Cwd     string `json:"cwd"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		out, errOut, code, err := RunGuestShell(req.Command, req.Cwd)
		detail := req.Command
		if len(detail) > 200 {
			detail = detail[:200] + "…"
		}
		ok := err == nil
		Journal(p, who(r), "shell", detail, fmt.Sprintf("exit %d", code), ok && code == 0)
		if err != nil && code == 124 {
			writeJSON(w, 504, map[string]any{"error": err.Error(), "stdout": out, "stderr": errOut, "exit_code": code})
			return
		}
		if err != nil {
			writeJSON(w, 500, map[string]any{"error": err.Error(), "stdout": out, "stderr": errOut, "exit_code": code})
			return
		}
		writeJSON(w, 200, map[string]any{"stdout": out, "stderr": errOut, "exit_code": code})
	})
}
