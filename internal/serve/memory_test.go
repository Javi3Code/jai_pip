package serve

// S3 memory-wiring test at the serve seam: the server hands the resolved
// memory adapter to the loop, so a served prompt run retrieves the memory
// context bundle and MEMORY_RETRIEVED reports the real outcome.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// staticServeMemoryAdapter is a deterministic stand-in memory backend: it
// speaks only the memory.Adapter interface and returns a fixed document.
type staticServeMemoryAdapter struct{ doc string }

func (a *staticServeMemoryAdapter) Name() string { return "serve-test-memory" }

func (a *staticServeMemoryAdapter) Search(_ context.Context, _ string) (string, error) {
	return a.doc, nil
}

func (a *staticServeMemoryAdapter) Context(_ context.Context, _ string, _ int) (string, error) {
	return a.doc, nil
}

// TestServeWiresMemoryAdapterIntoTheLoop pins the serve wiring: with the
// memory adapter declared in Options, a served prompt run reaches the loop
// with the adapter — the retrieval runs and MEMORY_RETRIEVED reports
// outcome ok with the retrieved size — and the run still answers through
// the frozen JSON contract.
func TestServeWiresMemoryAdapterIntoTheLoop(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	doc := `{"results":[{"text":"serve memory"}]}`
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: agent.StubProvider{},
		Resolver: "stub",
		Memory:   &staticServeMemoryAdapter{doc: doc},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"add a greeting"}`)
	if rec.Code != 200 {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read event log %s: %v", logPath, err)
	}
	found := false
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		var ev struct {
			Event string         `json:"event"`
			Data  map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("event line is not parseable JSON (%q): %v", line, err)
		}
		if ev.Event == "MEMORY_RETRIEVED" {
			found = true
			if ev.Data["outcome"] != "ok" {
				t.Errorf("MEMORY_RETRIEVED outcome = %v, want %q", ev.Data["outcome"], "ok")
			}
			if ev.Data["retrieved"] != float64(len(doc)) {
				t.Errorf("MEMORY_RETRIEVED retrieved = %v, want %d (the retrieved size)", ev.Data["retrieved"], len(doc))
			}
		}
	}
	if !found {
		t.Errorf("event log lacks MEMORY_RETRIEVED — the serve wiring dropped the memory adapter:\n%s", data)
	}
}
