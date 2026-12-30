package main

// Tests for T2 visibility (F10): broken sinks are counted and ignored during
// the run, and surfaced on stderr at process exit — one honest line naming
// the failure count and the sink, only when > 0. Also pins the CLI help
// documentation of the F13 JSON request body cap.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func blockerFile(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	return blocker
}

// TestRunBrokenEventSinkReportedAtExit pins F10 on the run path: an
// unopenable PIP_EVENT_LOG is a broken event sink — counted and ignored
// during the run (the run still succeeds), and surfaced on stderr at process
// exit with the failure count naming the event sink.
func TestRunBrokenEventSinkReportedAtExit(t *testing.T) {
	blocker := blockerFile(t)
	t.Setenv("PIP_EVENT_LOG", filepath.Join(blocker, "events.jsonl"))
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_SESSION_DIR", "")
	t.Setenv("PIP_PROVIDER", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hi", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	msg := errBuf.String()
	if !strings.Contains(msg, "event sink") {
		t.Errorf("stderr does not name the event sink at exit:\n%s", msg)
	}
	if !strings.Contains(msg, "1 failure") {
		t.Errorf("stderr does not name the event sink failure count 1:\n%s", msg)
	}
	if !strings.Contains(strings.ToLower(msg), "warning") {
		t.Errorf("stderr does not present the failure report as a warning:\n%s", msg)
	}
}

// TestRunBrokenSessionSinkReportedAtExit pins F10 on the session state sink:
// an unwritable PIP_SESSION_DIR is counted and ignored during the run, and
// the failure count naming the session state sink is surfaced on stderr at
// process exit.
func TestRunBrokenSessionSinkReportedAtExit(t *testing.T) {
	blocker := blockerFile(t)
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_SESSION_DIR", filepath.Join(blocker, "state"))
	t.Setenv("PIP_PROVIDER", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hi", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	msg := errBuf.String()
	if !strings.Contains(msg, "session state sink") {
		t.Errorf("stderr does not name the session state sink at exit:\n%s", msg)
	}
	if !strings.Contains(msg, "failure") {
		t.Errorf("stderr does not name the session sink failure count:\n%s", msg)
	}
}

// TestRunHealthySinksAreSilent pins the F10 exception: with no sink
// failures, process exit emits no failure line.
func TestRunHealthySinksAreSilent(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_SESSION_DIR", t.TempDir())
	t.Setenv("PIP_PROVIDER", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hi", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if strings.Contains(errBuf.String(), "sink") {
		t.Errorf("healthy sinks emitted a failure line:\n%s", errBuf.String())
	}
}

// TestServeHelpDocumentsJSONBodyCap pins F13's documentation contract: the
// serve help text names the JSON request body cap the way the STT/TTS caps
// are documented.
func TestServeHelpDocumentsJSONBodyCap(t *testing.T) {
	for _, args := range [][]string{{"serve", "-h"}, {"-h"}} {
		var out, errBuf bytes.Buffer
		run(args, &out, &errBuf)
		msg := errBuf.String()
		if !strings.Contains(msg, "1 MiB") && !strings.Contains(msg, "1048576") {
			t.Errorf("%v help does not document the JSON request body cap:\n%s", args, msg)
		}
		if !strings.Contains(msg, "MaxBytesReader") &&
			!strings.Contains(strings.ToLower(msg), "request bod") {
			t.Errorf("%v help does not describe the request body cap:\n%s", args, msg)
		}
	}
}
