// Package events is PIP's minimal, dependency-free session event stream:
// one JSON object per event on a dedicated writer, so a session can be
// reconstructed from its log.
//
// The stream is strictly read-only with respect to behavior: emission never
// changes loop decisions and never fails a run. A broken sink is counted
// (Failures) and ignored — never surfaced as a run error.
//
// Format (one line per event):
//
//	{"event":..., "session":..., "ts":..., "seq":..., "data":{...}}
//
// with ts RFC3339Nano and seq monotonic per session. data carries durations
// (ms) and outcomes (allow/deny/error) where the event names them.
//
// Sinks are declared by environment, silent by default:
//
//   - PIP_EVENT_LOG=<file>: append the stream to the named file;
//   - PIP_EVENTS=1: also emit to stderr;
//   - neither: no sinks — existing output and tests are unchanged.
package events

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/Javi3Code/jai_pip/internal/redact"
)

// The required event vocabulary (S1). The writer may add events, but these
// names are never renamed or dropped.
const (
	SessionStarted   = "SESSION_STARTED"
	ContextResolved  = "CONTEXT_RESOLVED"
	TrustVerified    = "TRUST_VERIFIED"
	MemoryRetrieved  = "MEMORY_RETRIEVED"
	PlanCreated      = "PLAN_CREATED"
	ToolProposed     = "TOOL_PROPOSED"
	GuardAllowed     = "GUARD_ALLOWED"
	GuardDenied      = "GUARD_DENIED"
	ToolExecuted     = "TOOL_EXECUTED"
	ResultVerified   = "RESULT_VERIFIED"
	SessionCompleted = "SESSION_COMPLETED"
)

// Event is the S2 wire envelope: one JSON object per line.
type Event struct {
	Event   string         `json:"event"`
	Session string         `json:"session"`
	Ts      string         `json:"ts"`
	Seq     int64          `json:"seq"`
	Data    map[string]any `json:"data"`
}

// Emitter writes the event stream to its sinks. A nil *Emitter is a valid
// silent emitter: every method is a no-op, so the loop can always emit
// without nil checks at the call sites.
//
// The session id is bound per emitter view; the sinks, sequence counter and
// failure counter live in the shared core. Emitter.WithSession returns a
// view bound to a run's session id over the same core, so a long-lived
// process (pip serve) opens its sink once and never restarts seq per
// request (F2/F3).
type Emitter struct {
	session string
	core    *emitterCore
}

// emitterCore is the state shared by every session view of one emitter:
// the sinks, the sequence counter, the failure count and the opened
// closers.
type emitterCore struct {
	mu    sync.Mutex
	seq   int64
	now   func() time.Time
	sinks []io.Writer
	// closers are the files the emitter opened itself (PIP_EVENT_LOG):
	// closed exactly once by Close at process/server shutdown (F3).
	closers []io.Closer
	// failures counts sink write errors (and unopenable file sinks): a
	// broken sink is counted and ignored, never fatal (S3).
	failures int64
	// closed marks the emitter closed: a closed emitter emits nothing and
	// closing twice is harmless.
	closed bool
}

// New returns an emitter for the given session writing to sinks.
func New(session string, sinks ...io.Writer) *Emitter {
	return &Emitter{session: session, core: &emitterCore{now: time.Now, sinks: sinks}}
}

// NewSessionID returns a fresh, distinct session identifier.
func NewSessionID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "pip-" + hex.EncodeToString(b[:])
	}
	// Degraded entropy source: fall back to the clock, still distinct per
	// call at nanosecond resolution.
	return fmt.Sprintf("pip-%d", time.Now().UnixNano())
}

// FromEnv builds the process emitter from the environment declarations
// (S3) bound to the run's session sessionID (F2): a file sink when
// PIP_EVENT_LOG names a file, a stderr sink when PIP_EVENTS=1, and no
// sinks otherwise (silent by default). An unopenable PIP_EVENT_LOG path is
// a broken sink: counted and ignored, never fatal. The caller owns the
// emitter and closes it with Close at shutdown; for a long-lived server
// that serves many runs, build it once and scope it per run with
// WithSession (F3).
func FromEnv(session string) *Emitter {
	e := &Emitter{session: session, core: &emitterCore{now: time.Now}}
	if path := os.Getenv("PIP_EVENT_LOG"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			// Broken sink: counted and ignored — emission never fails a run.
			e.core.mu.Lock()
			e.core.failures++
			e.core.mu.Unlock()
		} else {
			e.core.sinks = append(e.core.sinks, f)
			e.core.closers = append(e.core.closers, f)
		}
	}
	if os.Getenv("PIP_EVENTS") == "1" {
		e.core.sinks = append(e.core.sinks, os.Stderr)
	}
	return e
}

// WithSession returns a view of the emitter bound to session: it shares the
// emitter's sinks, closers and sequence counter, so a server that builds the
// emitter once (F3) never restarts seq at 1 per request (F2) while every
// run's events carry that run's session id. A nil emitter stays nil.
func (e *Emitter) WithSession(session string) *Emitter {
	if e == nil {
		return nil
	}
	return &Emitter{session: session, core: e.core}
}

// Close closes the files the emitter opened itself (PIP_EVENT_LOG). It is
// idempotent and safe on a nil emitter; closing a shared emitter closes the
// single opened sink every session view shares. After Close the emitter
// emits nothing further.
func (e *Emitter) Close() error {
	if e == nil {
		return nil
	}
	e.core.mu.Lock()
	defer e.core.mu.Unlock()
	if e.core.closed {
		return nil
	}
	e.core.closed = true
	var firstErr error
	for _, c := range e.core.closers {
		if err := c.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	e.core.closers = nil
	return firstErr
}

// Emit writes one JSON line for the named event to every sink. data may be
// nil. Emission is best-effort by contract: a sink error is counted and
// ignored, and a nil emitter is a silent no-op (S3).
func (e *Emitter) Emit(name string, data map[string]any) {
	if e == nil {
		return
	}
	e.core.mu.Lock()
	defer e.core.mu.Unlock()
	if e.core.closed {
		return
	}
	e.core.seq++
	seq := e.core.seq
	ts := e.core.now().Format(time.RFC3339Nano)
	// Audit redaction (wave 7, S2): every persisted/emitted string of the
	// event line is redacted before it is marshalled, so the line stays
	// valid JSON and a redaction carries its visible marker inside the
	// redacted string value.
	session, _ := redact.Redact(e.session)
	line, err := json.Marshal(Event{
		Event:   name,
		Session: session,
		Ts:      ts,
		Seq:     seq,
		Data:    redactData(data),
	})
	if err != nil {
		// Unmarshalable payload: counted and ignored, never fatal.
		e.core.failures++
		return
	}
	line = append(line, '\n')
	for _, sink := range e.core.sinks {
		if _, werr := sink.Write(line); werr != nil {
			e.core.failures++
		}
	}
}

// Failures returns the number of sink failures counted so far (broken sinks
// are counted and ignored — S3).
func (e *Emitter) Failures() int64 {
	if e == nil {
		return 0
	}
	e.core.mu.Lock()
	defer e.core.mu.Unlock()
	return e.core.failures
}

// redactValue recursively redacts every string in an event data payload
// without mutating the caller's map or slices. Non-string values pass
// through unchanged; string values are run through the pure redaction pass
// (non-secret text is byte-identical, a redacted value ends with the
// visible marker).
func redactData(data map[string]any) map[string]any {
	if data == nil {
		return nil
	}
	out := make(map[string]any, len(data))
	for k, item := range data {
		out[k] = redactValue(item)
	}
	return out
}

func redactValue(v any) any {
	switch val := v.(type) {
	case string:
		out, _ := redact.Redact(val)
		return out
	case map[string]any:
		return redactData(val)
	case map[string]string:
		if val == nil {
			return val
		}
		out := make(map[string]string, len(val))
		for k, item := range val {
			red, _ := redact.Redact(item)
			out[k] = red
		}
		return out
	case []any:
		if val == nil {
			return val
		}
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactValue(item)
		}
		return out
	case []string:
		if val == nil {
			return val
		}
		out := make([]string, len(val))
		for i, item := range val {
			red, _ := redact.Redact(item)
			out[i] = red
		}
		return out
	default:
		return v
	}
}
