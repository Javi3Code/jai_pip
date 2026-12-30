package events

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// failingWriter is a sink that always fails: the broken-sink case S3 names.
type failingWriter struct{ failures int }

func (f *failingWriter) Write(p []byte) (int, error) {
	f.failures++
	return 0, errSinkBroken
}

var errSinkBroken = &sinkError{}

type sinkError struct{}

func (*sinkError) Error() string { return "sink is broken" }

// decodeLine parses one emitted JSON line into the S2 envelope.
func decodeLine(t *testing.T, line string) Event {
	t.Helper()
	var ev Event
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		t.Fatalf("event line is not parseable JSON (%q): %v", line, err)
	}
	return ev
}

// TestEmitWritesOneJSONLinePerEvent pins the S2 format: one JSON object per
// event with event/session/ts/seq/data, ts RFC3339Nano, and the data payload
// carried through.
func TestEmitWritesOneJSONLinePerEvent(t *testing.T) {
	var buf bytes.Buffer
	e := New("sess-1", &buf)
	e.Emit(SessionStarted, map[string]any{"repo": "/r", "provider": "stub"})
	e.Emit(ToolExecuted, map[string]any{"outcome": "ok", "duration_ms": int64(12)})

	lines := strings.Split(strings.TrimRight(buf.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("emitted %d lines, want 2:\n%s", len(lines), buf.String())
	}
	first := decodeLine(t, lines[0])
	if first.Event != SessionStarted {
		t.Errorf("event = %q, want %q", first.Event, SessionStarted)
	}
	if first.Session != "sess-1" {
		t.Errorf("session = %q, want %q", first.Session, "sess-1")
	}
	if _, err := time.Parse(time.RFC3339Nano, first.Ts); err != nil {
		t.Errorf("ts %q is not RFC3339Nano: %v", first.Ts, err)
	}
	if first.Seq != 1 {
		t.Errorf("seq = %d, want 1 (monotonic per session)", first.Seq)
	}
	if first.Data["repo"] != "/r" || first.Data["provider"] != "stub" {
		t.Errorf("data = %v, want the emitted payload", first.Data)
	}
	second := decodeLine(t, lines[1])
	if second.Seq != 2 {
		t.Errorf("seq = %d, want 2", second.Seq)
	}
	if second.Data["outcome"] != "ok" {
		t.Errorf("data.outcome = %v, want %q", second.Data["outcome"], "ok")
	}
	if second.Data["duration_ms"] != float64(12) {
		t.Errorf("data.duration_ms = %v, want 12", second.Data["duration_ms"])
	}
}

// TestSeqIsMonotonicPerSession pins S2: seq increases by one per event of a
// session and never repeats.
func TestSeqIsMonotonicPerSession(t *testing.T) {
	var buf bytes.Buffer
	e := New("sess-m", &buf)
	for i := 0; i < 5; i++ {
		e.Emit(ToolProposed, map[string]any{"index": i})
	}
	var last int64
	for i, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		ev := decodeLine(t, line)
		if ev.Seq != last+1 {
			t.Errorf("line %d: seq = %d, want %d", i, ev.Seq, last+1)
		}
		last = ev.Seq
	}
	if last != 5 {
		t.Errorf("final seq = %d, want 5", last)
	}
}

// TestBrokenSinkIsCountedAndIgnored pins S3: a failing sink is counted and
// ignored — emission never fails, and a healthy sink still receives the
// event.
func TestBrokenSinkIsCountedAndIgnored(t *testing.T) {
	broken := &failingWriter{}
	var good bytes.Buffer
	e := New("sess-b", broken, &good)
	e.Emit(SessionStarted, nil)
	e.Emit(SessionCompleted, nil)
	if broken.failures != 2 {
		t.Errorf("broken sink failures = %d, want 2 (one per event)", broken.failures)
	}
	if e.Failures() != 2 {
		t.Errorf("Emitter.Failures() = %d, want 2", e.Failures())
	}
	if strings.Count(good.String(), "\n") != 2 {
		t.Errorf("healthy sink lost events:\n%s", good.String())
	}
}

// TestNilEmitterIsNoOp pins the silent-by-default wiring: a nil emitter (the
// default when no env declaration names a sink) emits nothing and never
// panics.
func TestNilEmitterIsNoOp(t *testing.T) {
	var e *Emitter
	e.Emit(SessionStarted, map[string]any{"x": 1}) // must not panic
	if e.Failures() != 0 {
		t.Errorf("nil emitter failures = %d, want 0", e.Failures())
	}
}

// TestFromEnvSilentByDefault pins S3: with neither PIP_EVENT_LOG nor
// PIP_EVENTS set, the emitter has no sinks — existing output stays unchanged.
func TestFromEnvSilentByDefault(t *testing.T) {
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")
	e := FromEnv("sess-env")
	if len(e.core.sinks) != 0 {
		t.Errorf("FromEnv attached %d sinks with no env declaration, want 0", len(e.core.sinks))
	}
	e.Emit(SessionStarted, nil) // no sink, no failure
	if e.Failures() != 0 {
		t.Errorf("Failures() = %d, want 0", e.Failures())
	}
}

// TestFromEnvFileSink pins S3: PIP_EVENT_LOG naming a file appends the event
// stream to that file.
func TestFromEnvFileSink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", path)
	t.Setenv("PIP_EVENTS", "")
	e := FromEnv("sess-env")
	e.Emit(SessionStarted, map[string]any{"repo": "/r"})
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read event log: %v", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) != 1 {
		t.Fatalf("event log has %d lines, want 1:\n%s", len(lines), data)
	}
	if ev := decodeLine(t, lines[0]); ev.Event != SessionStarted {
		t.Errorf("event = %q, want %q", ev.Event, SessionStarted)
	}
}

// TestFromEnvStderrSink pins S3: PIP_EVENTS=1 emits to stderr.
func TestFromEnvStderrSink(t *testing.T) {
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "1")
	// Capture the process stderr through a pipe: os.Stderr is an *os.File,
	// so the swap goes through a pipe endpoint rather than a buffer.
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	old := os.Stderr
	os.Stderr = write
	defer func() { os.Stderr = old }()
	e := FromEnv("sess-env")
	e.Emit(SessionStarted, nil)
	write.Close()
	data, err := io.ReadAll(read)
	if err != nil {
		t.Fatalf("read captured stderr: %v", err)
	}
	if !strings.Contains(string(data), SessionStarted) {
		t.Errorf("PIP_EVENTS=1 did not emit to stderr:\n%s", data)
	}
}

// TestFromEnvBrokenFileSinkIsCounted pins S3 at the file sink: an
// unopenable PIP_EVENT_LOG path is a counted, ignored broken sink — emission
// never fails.
func TestFromEnvBrokenFileSinkIsCounted(t *testing.T) {
	t.Setenv("PIP_EVENT_LOG", filepath.Join(t.TempDir(), "does-not-exist-dir", "events.jsonl"))
	t.Setenv("PIP_EVENTS", "")
	e := FromEnv("sess-env")
	e.Emit(SessionStarted, nil) // must not panic, must not fail the run
	if e.Failures() < 1 {
		t.Errorf("Failures() = %d, want >= 1 (broken file sink counted)", e.Failures())
	}
}

// TestNewSessionID pins the session identifier: non-empty and distinct per
// call, so two sessions never share an id.
func TestNewSessionID(t *testing.T) {
	a := NewSessionID()
	b := NewSessionID()
	if a == "" || b == "" {
		t.Fatalf("session ids must be non-empty, got %q and %q", a, b)
	}
	if a == b {
		t.Errorf("session ids repeated: %q", a)
	}
}
