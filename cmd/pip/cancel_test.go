package main

// Tests for the CLI cancellation contract (S1): SIGINT/SIGTERM cancel a
// running loop — the loop stops at the next step boundary or kills the
// current step's child process through ctx, and the run exits through the
// existing exit-2 failure path with the named cancellation error, never a
// silent success. Hermetic: the fake jai_faust harness (fausttest) serves
// the contract, the declared commands are a fast marker step and a slow
// sleep step, and the signal is sent to the built binary — no real faust
// binary, no network, no machine state.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// buildPipBinary builds the pip binary the signal test runs: the signal
// handling lives in the production wiring, so the test exercises the real
// artifact, not a test double.
func buildPipBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "pip")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build -o %s: %v\n%s", bin, err, out)
	}
	return bin
}

// TestRunSignalCancelStopsLoopWithNamedError pins S1 end to end: a running
// loop cancelled by SIGTERM exits through the exit-2 failure path with the
// named cancellation error (never a silent success, never an answer on
// stdout), and the completed proposal is preserved in the session event
// stream (TOOL_EXECUTED ok for the first step, SESSION_COMPLETED with
// outcome error). The conversational turn proposes the first (fast)
// declared command, then the slow second one; the cancellation arrives
// while the slow command runs, so the current child process is killed
// through ctx; a cancellation landing between steps takes the same honest
// exit-2 path via the step boundary.
func TestRunSignalCancelStopsLoopWithNamedError(t *testing.T) {
	bin := buildPipBinary(t)
	marker := filepath.Join(t.TempDir(), "step-one-ran")
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, fmt.Sprintf(
		`{"name":"fixture-repo","purpose":"fixture","commands":{"a-step-one":{"cmd":"touch '%s'","cwd":"","timeout_s":30,"env":{}},"b-step-two":{"cmd":"sleep 30","cwd":"","timeout_s":30,"env":{}}}}`,
		marker), 0), 0)
	// The conversational turn: propose the fast command, then the slow
	// one, then answer (the answer repeats — cancellation lands before it).
	fakeOmlxSeqOnPath(t,
		"PROPOSE CMD: touch '"+marker+"'",
		"PROPOSE CMD: sleep 30",
		"done",
	)
	t.Setenv("PIP_PROVIDER", "")

	repo := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "events.jsonl")

	cmd := exec.Command(bin, "-prompt", "p", "-repo", repo, "-faust-bin", f.Bin())
	cmd.Env = append(os.Environ(), "PIP_EVENT_LOG="+logPath, "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0")
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start pip: %v", err)
	}
	t.Cleanup(func() {
		// Never leave the process running if the test fails mid-way (the
		// goroutine's cmd.Wait reaps it when it returns).
		_ = cmd.Process.Kill()
	})

	// Wait until the first (fast) proposed command has completed: the loop
	// is now at or inside the slow second command.
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the first declared command never ran (stderr: %s)", stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Cancel the running loop.
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatalf("send SIGTERM: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("pip did not exit through the failure path: err = %v (stdout: %s, stderr: %s)", err, stdout.String(), stderr.String())
		}
		if code := exitErr.ExitCode(); code != 2 {
			t.Errorf("exit code = %d, want 2 (the loop failure path; stderr: %s)", code, stderr.String())
		}
	case <-time.After(60 * time.Second):
		t.Fatal("the run did not exit after SIGTERM (a cancelled run must never hang, never a silent success)")
	}

	// The honest named cancellation outcome: exit-2 failure path, the named
	// cancellation error on stderr, no answer on stdout.
	if !strings.Contains(stderr.String(), "run cancelled") {
		t.Errorf("stderr does not carry the named cancellation error:\n%s", stderr.String())
	}
	if stdout.Len() != 0 {
		t.Errorf("stdout is not empty on a cancelled run (never a silent success):\n%s", stdout.String())
	}

	// Completed proposals are preserved in the session event stream: the
	// first step completed (TOOL_EXECUTED ok), the session completed with an
	// error outcome.
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read event log %s: %v", logPath, err)
	}
	sawCompletedStep, sawErrorCompletion := false, false
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		var ev struct {
			Event string `json:"event"`
			Data  struct {
				Index   *int   `json:"index"`
				Outcome string `json:"outcome"`
				Error   string `json:"error"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("event log line is not parseable JSON (%q): %v", line, err)
		}
		if ev.Event == "TOOL_EXECUTED" && ev.Data.Index != nil && *ev.Data.Index == 0 && ev.Data.Outcome == "ok" {
			sawCompletedStep = true
		}
		if ev.Event == "SESSION_COMPLETED" && ev.Data.Outcome == "error" {
			sawErrorCompletion = true
			if !strings.Contains(ev.Data.Error, "run cancelled") {
				t.Errorf("SESSION_COMPLETED does not carry the named cancellation error: %q", ev.Data.Error)
			}
		}
	}
	if !sawCompletedStep {
		t.Errorf("the completed proposal was lost from the event stream (completed progress is never discarded):\n%s", data)
	}
	if !sawErrorCompletion {
		t.Errorf("the event stream lacks an error SESSION_COMPLETED:\n%s", data)
	}
}
