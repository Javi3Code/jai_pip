package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunWritesEventLogFileWhenPIPEventLogSet pins the CLI wiring of the
// event stream (S1/S3): with PIP_EVENT_LOG naming a file, one full run
// appends the structured JSON event stream to that file — parseable lines,
// monotonic seq, and the session start/completed events present — while the
// report on stdout is unchanged.
func TestRunWritesEventLogFileWhenPIPEventLogSet(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf strings.Builder
	_ = errBuf
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read event log %s: %v", logPath, err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) == 0 {
		t.Fatal("event log is empty")
	}
	var lastSeq int64
	seen := map[string]bool{}
	for i, line := range lines {
		var ev struct {
			Event   string `json:"event"`
			Session string `json:"session"`
			Ts      string `json:"ts"`
			Seq     int64  `json:"seq"`
			Data    map[string]any
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("line %d is not parseable JSON (%q): %v", i, line, err)
		}
		if ev.Session == "" {
			t.Errorf("line %d: empty session id", i)
		}
		if ev.Seq != lastSeq+1 {
			t.Errorf("line %d (%s): seq = %d, want %d", i, ev.Event, ev.Seq, lastSeq+1)
		}
		lastSeq = ev.Seq
		seen[ev.Event] = true
	}
	for _, want := range []string{"SESSION_STARTED", "SESSION_COMPLETED"} {
		if !seen[want] {
			t.Errorf("event log lacks %s:\n%s", want, data)
		}
	}
	// The report on stdout is unchanged by the event stream.
	if !strings.Contains(out.String(), "PIP report") || !strings.Contains(out.String(), "status: ok") {
		t.Errorf("stdout does not carry the report:\n%s", out.String())
	}
}

// TestRunSilentWithoutEventEnv pins S3's default: with neither PIP_EVENT_LOG
// nor PIP_EVENTS set, no event stream is emitted anywhere — stderr stays
// free of event lines.
func TestRunSilentWithoutEventEnv(t *testing.T) {
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf strings.Builder
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if strings.Contains(errBuf.String(), "SESSION_STARTED") || strings.Contains(errBuf.String(), `"event"`) {
		t.Errorf("stderr carries event lines without an env declaration:\n%s", errBuf.String())
	}
}
