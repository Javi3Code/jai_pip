package main

// Tests for B-1 (F10 reachable shutdown): the serve binary installs signal
// handling for SIGINT/SIGTERM, shuts the HTTP server down gracefully, runs
// the close/report path and exits 0 on a requested shutdown — so the F10
// sink-failure report is reachable in the real binary instead of being lost
// to a default signal kill.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestServeSIGTERMShutsDownGracefullyAndReportsBrokenSink pins B-1 end to
// end on the built binary: with a broken PIP_EVENT_LOG (a directory), a
// live prompt is served, SIGTERM requests shutdown, the process exits 0
// (never a default signal kill) and stderr carries exactly the F10
// sink-failure line.
func TestServeSIGTERMShutsDownGracefullyAndReportsBrokenSink(t *testing.T) {
	bin := buildPipBinary(t)
	addr := freeLoopbackAddr(t)
	brokenLog := filepath.Join(t.TempDir(), "event-log-dir")
	if err := os.Mkdir(brokenLog, 0o755); err != nil {
		t.Fatalf("mkdir broken event log: %v", err)
	}
	cmd := exec.Command(bin, "serve",
		"-repo", fixtureRepo,
		"-resolver", "stub",
		"-provider", "echo",
		"-addr", addr,
		"-dist", t.TempDir(),
		"-session-dir", t.TempDir(),
		"-preset", filepath.Join(t.TempDir(), "absent-preset.json"),
	)
	cmd.Env = append(os.Environ(),
		"PIP_EVENT_LOG="+brokenLog,
		"PIP_EVENTS=",
		"PIP_PROVIDER=",
		"PIP_PRESET_FILE=",
		"PIP_EXEC_SANDBOX=",
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start pip serve: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	// Wait until the live server accepts connections.
	deadline := time.Now().Add(15 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("pip serve did not start listening on %s within 15s (stdout: %s, stderr: %s)", addr, stdout.String(), stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}

	// A live prompt is served by the running process: the broken sink is
	// counted and ignored, the prompt still succeeds.
	resp, err := http.Post("http://"+addr+"/api/prompt", "application/json", strings.NewReader(`{"prompt":"hola"}`))
	if err != nil {
		t.Fatalf("POST /api/prompt: %v", err)
	}
	var body struct {
		OK       bool   `json:"ok"`
		Response string `json:"response"`
		Error    string `json:"error"`
		ExitCode int    `json:"exitCode"`
	}
	decodeErr := json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if decodeErr != nil {
		t.Fatalf("decode prompt response: %v", decodeErr)
	}
	if resp.StatusCode != http.StatusOK || !body.OK {
		t.Fatalf("live prompt failed: HTTP %d, body %+v", resp.StatusCode, body)
	}

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("signal SIGTERM: %v", err)
	}
	waitDone := make(chan error, 1)
	go func() { waitDone <- cmd.Wait() }()
	var waitErr error
	select {
	case waitErr = <-waitDone:
	case <-time.After(15 * time.Second):
		t.Fatalf("pip serve did not exit within 15s after SIGTERM (stderr: %s)", stderr.String())
	}
	exit := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) {
			t.Fatalf("wait pip serve: %v", waitErr)
		}
		exit = exitErr.ExitCode()
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			t.Fatalf("pip serve was killed by signal %s on SIGTERM instead of shutting down gracefully (stderr: %s)", ws.Signal(), stderr.String())
		}
	}
	if exit != 0 {
		t.Fatalf("pip serve exit code = %d, want 0 on a requested SIGTERM shutdown (stderr: %s)", exit, stderr.String())
	}
	wantLine := "pip serve: warning: event sink recorded 1 failure — emission never fails a run"
	if got := strings.TrimSpace(stderr.String()); got != wantLine {
		t.Fatalf("serve shutdown stderr = %q, want exactly the F10 sink-failure line %q", got, wantLine)
	}
}
