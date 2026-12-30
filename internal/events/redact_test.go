package events

// Tests for the audit redaction on the PIP_EVENT_LOG sink (wave 7, S2):
// every emitted event-log string is redacted before it is written, the
// line stays valid JSON, the visible marker rides inside the redacted
// string, and the event log file is created 0600.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEventLogRedactsSecretsAndCreatesFile0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", path)
	t.Setenv("PIP_EVENTS", "")
	e := FromEnv("sess-redact")
	e.Emit(GuardDenied, map[string]any{
		"cmdline": "API_KEY=fake-api-key-123456",
		"error":   "Bearer fake-bearer-token-123456",
	})
	if err := e.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read event log: %v", err)
	}
	log := string(data)
	for _, secret := range []string{"fake-api-key-123456", "fake-bearer-token-123456"} {
		if strings.Contains(log, secret) {
			t.Errorf("event log still carries the fake secret %q:\n%s", secret, log)
		}
	}
	lines := strings.Split(strings.TrimRight(log, "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("event log has %d lines, want 1:\n%s", len(lines), log)
	}
	ev := decodeLine(t, lines[0])
	cmdline, _ := ev.Data["cmdline"].(string)
	if !strings.Contains(cmdline, "API_KEY=[REDACTED]") {
		t.Errorf("data.cmdline = %q, want the assignment key kept and value redacted", cmdline)
	}
	if !strings.HasSuffix(cmdline, "… [1 secret(s) redacted]") {
		t.Errorf("data.cmdline = %q, want the visible marker suffix", cmdline)
	}
	errText, _ := ev.Data["error"].(string)
	if !strings.Contains(errText, "Bearer [REDACTED]") || !strings.HasSuffix(errText, "… [1 secret(s) redacted]") {
		t.Errorf("data.error = %q, want the Bearer redacted with the visible marker", errText)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat event log: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("event log mode = %04o, want 0600", perm)
	}
}

func TestEmitRedactsSecretsInAnySink(t *testing.T) {
	var buf strings.Builder
	w := &stringWriter{buf: &buf}
	e := New("sess-redact-mem", w)
	e.Emit(ToolExecuted, map[string]any{"out": "PASSWORD=fake-password-123456"})
	line := strings.TrimSpace(buf.String())
	if strings.Contains(line, "fake-password-123456") {
		t.Errorf("emitted line still carries the fake secret: %s", line)
	}
	ev := decodeLine(t, line)
	out, _ := ev.Data["out"].(string)
	if !strings.Contains(out, "PASSWORD=[REDACTED]") || !strings.HasSuffix(out, "… [1 secret(s) redacted]") {
		t.Errorf("data.out = %q, want redacted value and visible marker", out)
	}
}

type stringWriter struct{ buf *strings.Builder }

func (s *stringWriter) Write(p []byte) (int, error) { return s.buf.Write(p) }
