package serve

// Tests for T1 internal defects (F2, F3, F6, F7): the shared event emitter
// binds events to the run's session id, sequence never restarts per request,
// the emitter is constructed once and closed at shutdown, and serve.New
// validates the ConversationProvider seam and the sandbox configuration at
// construction time.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// providerOnly is an agent.Provider that does not speak the
// ConversationProvider seam: serve.New must reject it at construction.
type providerOnly struct{}

func (providerOnly) Name() string { return "plain-provider" }

func (providerOnly) Plan(context.Context, string, agent.Contract) ([]string, error) {
	return nil, fmt.Errorf("plain-provider: not a plan provider")
}

func (providerOnly) Act(context.Context, string, string) (string, error) {
	return "", fmt.Errorf("plain-provider: not an acting provider")
}

type serveEventLine struct {
	Event   string         `json:"event"`
	Session string         `json:"session"`
	Ts      string         `json:"ts"`
	Seq     int64          `json:"seq"`
	Data    map[string]any `json:"data"`
}

func readServeEventLines(t *testing.T, path string) []serveEventLine {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read event log %s: %v", path, err)
	}
	var out []serveEventLine
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		var ev serveEventLine
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("event line is not parseable JSON (%q): %v", line, err)
		}
		out = append(out, ev)
	}
	return out
}

// TestServeEventsCarryRunSessionIDAndSeqNeverRestarts pins F2 and F3 at the
// serve boundary: the events of each request carry that run's session id (the
// one returned in the response), and the second request's seq continues from
// the shared emitter instead of restarting at 1.
func TestServeEventsCarryRunSessionIDAndSeqNeverRestarts(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"stub: {{prompt}}"}},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if c, ok := h.(io.Closer); ok {
		defer c.Close()
	}

	r1 := postPrompt(t, h, `{"prompt":"one"}`)
	r2 := postPrompt(t, h, `{"prompt":"two"}`)
	if r1.Code != 200 || r2.Code != 200 {
		t.Fatalf("statuses = %d/%d, want 200/200 (bodies: %s / %s)", r1.Code, r2.Code, r1.Body.String(), r2.Body.String())
	}
	pr1, pr2 := decodePrompt(t, r1), decodePrompt(t, r2)
	if pr1.Session == "" || pr2.Session == "" || pr1.Session == pr2.Session {
		t.Fatalf("server-minted session ids = %q/%q, want two distinct non-empty ids", pr1.Session, pr2.Session)
	}
	evs := readServeEventLines(t, logPath)
	if len(evs) == 0 {
		t.Fatal("event log is empty")
	}
	seen := map[string]bool{}
	var lastSeq int64
	for i, ev := range evs {
		if ev.Session != pr1.Session && ev.Session != pr2.Session {
			t.Errorf("event line %d (%s): session = %q, matches neither response session %q/%q", i, ev.Event, ev.Session, pr1.Session, pr2.Session)
		}
		if ev.Session != pr1.Session && ev.Session != pr2.Session {
			continue
		}
		seen[ev.Session] = true
		if ev.Seq <= lastSeq {
			t.Errorf("event line %d (%s): seq = %d after %d — seq restarted instead of sharing the emitter", i, ev.Event, ev.Seq, lastSeq)
		}
		lastSeq = ev.Seq
	}
	for _, id := range []string{pr1.Session, pr2.Session} {
		if !seen[id] {
			t.Errorf("the event log carries no event for session %q (events use an unrelated session id)", id)
		}
	}
}

// TestServeCloseClosesSharedEventSink pins F3's shutdown half: the handler
// exposes Close for the shared emitter built once in serve.New, closing twice
// is harmless, and a closed emitter writes nothing further.
func TestServeCloseClosesSharedEventSink(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"stub: {{prompt}}"}},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	closer, ok := h.(io.Closer)
	if !ok {
		t.Fatal("serve handler does not expose Close for its shared event sink")
	}
	first := postPrompt(t, h, `{"prompt":"before close"}`)
	if first.Code != 200 {
		t.Fatalf("status = %d, want 200 (body: %s)", first.Code, first.Body.String())
	}
	before, err := os.ReadFile(logPath)
	if err != nil || len(before) == 0 {
		t.Fatalf("event log before close = %q, err %v, want non-empty", before, err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := closer.Close(); err != nil {
		t.Fatalf("second Close: %v (must be idempotent)", err)
	}
	second := postPrompt(t, h, `{"prompt":"after close"}`)
	if second.Code != 200 {
		t.Fatalf("status after Close = %d, want 200 (body: %s)", second.Code, second.Body.String())
	}
	after, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read event log after close: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("the closed emitter still wrote to the log:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

// TestNewRejectsProviderWithoutConversationSeam pins F6: a provider that
// cannot answer a conversational turn is rejected at construction naming the
// provider and the ConversationProvider seam.
func TestNewRejectsProviderWithoutConversationSeam(t *testing.T) {
	_, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: providerOnly{},
		Resolver: "stub",
	})
	if err == nil {
		t.Fatal("New accepted a provider without the ConversationProvider seam, want an error")
	}
	if !strings.Contains(err.Error(), "plain-provider") {
		t.Errorf("error does not name the provider: %v", err)
	}
	if !strings.Contains(err.Error(), "ConversationProvider") {
		t.Errorf("error does not name the ConversationProvider seam: %v", err)
	}
}

// TestNewRejectsInvalidSandboxExecConfig pins F7: an invalid PIP_EXEC_SANDBOX
// value fails at construction (the CLI turns this into a usage error) instead
// of failing every request with 502.
func TestNewRejectsInvalidSandboxExecConfig(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "maybe")
	for _, resolver := range []string{"stub", "faust"} {
		t.Run(resolver, func(t *testing.T) {
			_, err := New(Options{
				Dist:     t.TempDir(),
				Repo:     fixtureRepo,
				Provider: &serveConversationProvider{replies: []string{"ok"}},
				Resolver: resolver,
			})
			if err == nil {
				t.Fatal("New accepted an invalid PIP_EXEC_SANDBOX value, want an error")
			}
			if !errors.Is(err, agent.ErrSandboxExecConfig) {
				t.Errorf("error does not wrap ErrSandboxExecConfig: %v", err)
			}
			if !strings.Contains(err.Error(), agent.SandboxExecEnvVar) {
				t.Errorf("error does not name %s: %v", agent.SandboxExecEnvVar, err)
			}
		})
	}
}
