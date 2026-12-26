package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/faust"
)

// allowGuard is a deterministic Guard stand-in for the event tests.
type allowGuard struct {
	decision string
	err      error
	calls    int
}

func (g *allowGuard) Verdict(ctx context.Context, cmdline string) (faust.GuardVerdict, error) {
	g.calls++
	if g.err != nil {
		return faust.GuardVerdict{}, g.err
	}
	v := faust.GuardVerdict{Stage: "pre-tool", Decision: g.decision}
	if g.decision != "allow" {
		v.Violations = []faust.Violation{{Rule: "test", Reason: "denied by test guard"}}
	}
	return v, nil
}

// eventRecordingExecutor is a deterministic Executor stand-in.
type eventRecordingExecutor struct{ calls int }

func (e *eventRecordingExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	e.calls++
	return "out: " + cmdline, nil
}

// failingSink is a sink that always fails: the broken-sink case S3 names.
type failingSink struct{ failures int }

func (f *failingSink) Write(p []byte) (int, error) {
	f.failures++
	return 0, fmt.Errorf("sink is broken")
}

// decodeEvent parses one emitted JSON line into the S2 envelope.
func decodeEvent(t *testing.T, line string) events.Event {
	t.Helper()
	var ev events.Event
	if err := json.Unmarshal([]byte(line), &ev); err != nil {
		t.Fatalf("event line is not parseable JSON (%q): %v", line, err)
	}
	return ev
}

// parseEvents parses every line of the captured stream, asserting each line
// is parseable JSON.
func parseEvents(t *testing.T, stream string) []events.Event {
	t.Helper()
	var out []events.Event
	for _, line := range strings.Split(strings.TrimRight(stream, "\n"), "\n") {
		if line == "" {
			continue
		}
		out = append(out, decodeEvent(t, line))
	}
	return out
}

// TestLoopEmitsRequiredEventSequence pins S1/S2/S4 at the loop level: one
// full gated loop run emits the required vocabulary in order — start →
// context → memory → plan → tool proposed → guard verdict → executed →
// verified → completed — with monotonic seq per session and parseable JSON
// lines carrying durations (ms) and outcomes.
func TestLoopEmitsRequiredEventSequence(t *testing.T) {
	var buf bytes.Buffer
	em := events.New("test-session", &buf)
	guard := &allowGuard{decision: "allow"}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner, Events: em}

	rep, err := RunGatedEvents(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, ex, em)
	if err != nil {
		t.Fatalf("RunGatedEvents: %v", err)
	}
	if len(rep.Plan) != 3 {
		t.Fatalf("plan steps = %d, want 3 (StubProvider)", len(rep.Plan))
	}

	evs := parseEvents(t, buf.String())
	if len(evs) == 0 {
		t.Fatal("no events emitted")
	}
	// Session identity and monotonic seq (S2).
	var lastSeq int64
	for i, ev := range evs {
		if ev.Session != "test-session" {
			t.Errorf("event %d: session = %q, want %q", i, ev.Session, "test-session")
		}
		if ev.Seq != lastSeq+1 {
			t.Errorf("event %d (%s): seq = %d, want %d (monotonic per session)", i, ev.Event, ev.Seq, lastSeq+1)
		}
		lastSeq = ev.Seq
	}
	// The required vocabulary appears in order (S1): the nine named events
	// are the required sequence; added events may interleave but the named
	// ones must appear in this order.
	wantOrder := []string{
		events.SessionStarted,
		events.ContextResolved,
		events.MemoryRetrieved,
		events.PlanCreated,
		events.ToolProposed,
		events.GuardAllowed,
		events.ToolExecuted,
		events.ResultVerified,
		events.SessionCompleted,
	}
	pos := 0
	for _, ev := range evs {
		if pos < len(wantOrder) && ev.Event == wantOrder[pos] {
			pos++
		}
	}
	if pos != len(wantOrder) {
		t.Errorf("required event sequence incomplete: reached %d/%d (want %v); got:\n%s",
			pos, len(wantOrder), wantOrder, buf.String())
	}
	// Every plan step is proposed, guarded and executed exactly once.
	counts := map[string]int{}
	for _, ev := range evs {
		counts[ev.Event]++
	}
	for _, name := range []string{events.ToolProposed, events.GuardAllowed, events.ToolExecuted} {
		if counts[name] != 3 {
			t.Errorf("%s emitted %d times, want 3 (one per plan step)", name, counts[name])
		}
	}
	// Outcomes and durations where the spec names them (S2).
	for _, ev := range evs {
		switch ev.Event {
		case events.GuardAllowed:
			if ev.Data["outcome"] != "allow" {
				t.Errorf("GUARD_ALLOWED outcome = %v, want %q", ev.Data["outcome"], "allow")
			}
		case events.ToolExecuted:
			if ev.Data["outcome"] != "ok" {
				t.Errorf("TOOL_EXECUTED outcome = %v, want %q", ev.Data["outcome"], "ok")
			}
			if _, ok := ev.Data["duration_ms"]; !ok {
				t.Errorf("TOOL_EXECUTED carries no duration_ms: %v", ev.Data)
			}
		case events.ContextResolved, events.PlanCreated, events.SessionCompleted:
			if _, ok := ev.Data["duration_ms"]; !ok {
				t.Errorf("%s carries no duration_ms: %v", ev.Event, ev.Data)
			}
		}
	}
	if inner.calls != 3 {
		t.Errorf("inner executor ran %d commands, want 3", inner.calls)
	}
}

// TestLoopWithBrokenSinkIsBehaviorNeutral pins S3 at the loop level: a
// failing sink is counted and ignored — the run succeeds and the report is
// byte-identical to a run without events.
func TestLoopWithBrokenSinkIsBehaviorNeutral(t *testing.T) {
	broken := &failingSink{}
	em := events.New("neutral-session", broken)
	guard := &allowGuard{decision: "allow"}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner, Events: em}

	rep, err := RunGatedEvents(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, ex, em)
	if err != nil {
		t.Fatalf("RunGatedEvents with a broken sink: %v", err)
	}
	plain, plainErr := RunGatedEvents(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{},
		GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &eventRecordingExecutor{}}, nil)
	if plainErr != nil {
		t.Fatalf("RunGatedEvents without events: %v", plainErr)
	}
	if rep.Render() != plain.Render() {
		t.Errorf("report changed with a broken sink:\n--- with events ---\n%s\n--- without ---\n%s", rep.Render(), plain.Render())
	}
	if broken.failures == 0 {
		t.Error("broken sink was not counted")
	}
	if em.Failures() == 0 {
		t.Error("Emitter.Failures() = 0, want the counted broken-sink failures")
	}
}

// TestGatedExecutorDenyEmitsGuardDenied pins the deny verdict in the stream:
// GUARD_DENIED carries outcome "deny", the inner executor never runs, and
// the run fails honestly (the deny blocks execution, unchanged).
func TestGatedExecutorDenyEmitsGuardDenied(t *testing.T) {
	var buf bytes.Buffer
	em := events.New("deny-session", &buf)
	guard := &allowGuard{decision: "deny"}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner, Events: em}

	_, err := ex.Execute(context.Background(), "rm -rf /", DeclaredCommand{})
	if err == nil {
		t.Fatal("deny verdict: expected error, got nil")
	}
	if inner.calls != 0 {
		t.Errorf("inner executor ran %d commands after a deny, want 0", inner.calls)
	}
	evs := parseEvents(t, buf.String())
	if len(evs) != 1 || evs[0].Event != events.GuardDenied {
		t.Fatalf("events = %v, want exactly one %s", evs, events.GuardDenied)
	}
	if evs[0].Data["outcome"] != "deny" {
		t.Errorf("GUARD_DENIED outcome = %v, want %q", evs[0].Data["outcome"], "deny")
	}
}

// TestGatedExecutorGuardErrorEmitsErrorOutcome pins the fail-closed guard
// error in the stream: outcome "error", never "allow".
func TestGatedExecutorGuardErrorEmitsErrorOutcome(t *testing.T) {
	var buf bytes.Buffer
	em := events.New("err-session", &buf)
	guard := &allowGuard{err: fmt.Errorf("guard transport down")}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner, Events: em}

	if _, err := ex.Execute(context.Background(), "echo hi", DeclaredCommand{}); err == nil {
		t.Fatal("guard error: expected error, got nil")
	}
	if inner.calls != 0 {
		t.Errorf("inner executor ran %d commands after a guard error, want 0", inner.calls)
	}
	evs := parseEvents(t, buf.String())
	if len(evs) != 1 || evs[0].Event != events.GuardDenied {
		t.Fatalf("events = %v, want exactly one %s", evs, events.GuardDenied)
	}
	if evs[0].Data["outcome"] != "error" {
		t.Errorf("GUARD_DENIED outcome = %v, want %q", evs[0].Data["outcome"], "error")
	}
}
