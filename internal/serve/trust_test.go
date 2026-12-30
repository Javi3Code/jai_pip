package serve

// S4 trust-wiring test at the serve seam: the server hands the resolved
// trust adapter to the loop, so a served prompt run verifies the working
// repo against the declared manifest (env PIP_TRUST_MANIFEST) before any
// command executes, and TRUST_VERIFIED reports the real outcome —
// fail-closed: a mismatch stops the run through the frozen honest error
// path (502, exitCode 2, the named error), never a fake success.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

// staticServeTrustAdapter is a deterministic stand-in trust backend: it
// speaks only the trust.Adapter interface and records its Verify calls.
type staticServeTrustAdapter struct {
	doc      string
	err      error
	calls    int
	dir      string
	manifest string
}

func (a *staticServeTrustAdapter) Name() string { return "serve-test-trust" }

func (a *staticServeTrustAdapter) Record(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

func (a *staticServeTrustAdapter) Verify(_ context.Context, dir, manifest string) (string, error) {
	a.calls++
	a.dir = dir
	a.manifest = manifest
	if a.err != nil {
		return "", a.err
	}
	return a.doc, nil
}

// TestServeWiresTrustAdapterIntoTheLoop pins the serve wiring: with the
// trust adapter declared in Options and PIP_TRUST_MANIFEST naming a
// manifest, a served prompt run reaches the loop with the declaration —
// the verification runs against the working repo and the manifest — and
// TRUST_VERIFIED reports outcome ok, while the run still answers through
// the frozen JSON contract.
func TestServeWiresTrustAdapterIntoTheLoop(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	t.Setenv("PIP_TRUST_MANIFEST", manifest)
	a := &staticServeTrustAdapter{doc: `{"status":"ok"}`}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"stub: {{prompt}}"}},
		Resolver: "stub",
		Trust:    a,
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
	if a.calls != 1 || a.dir != fixtureRepo || a.manifest != manifest {
		t.Errorf("trust Verify = %d calls dir=%q manifest=%q, want 1/%q/%q", a.calls, a.dir, a.manifest, fixtureRepo, manifest)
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
		if ev.Event == "TRUST_VERIFIED" {
			found = true
			if ev.Data["outcome"] != "ok" {
				t.Errorf("TRUST_VERIFIED outcome = %v, want %q", ev.Data["outcome"], "ok")
			}
		}
	}
	if !found {
		t.Errorf("event log lacks TRUST_VERIFIED — the serve wiring dropped the trust adapter:\n%s", data)
	}
}

// TestServeTrustMismatchFailsTheRun pins the fail-closed rule at the serve
// seam: a verify mismatch stops the run through the frozen honest error
// path (502, exitCode 2, the named error) — never a fake success, never a
// silent fallback.
func TestServeTrustMismatchFailsTheRun(t *testing.T) {
	t.Setenv("PIP_EVENTS", "")
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	t.Setenv("PIP_TRUST_MANIFEST", manifest)
	a := &staticServeTrustAdapter{err: &trust.TrustMismatchError{
		Adapter: "jai_istari",
		Backend: "jai_istari",
		Detail:  "verify reported a mismatch (exit 5): hashes differ",
	}}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: agent.StubProvider{},
		Resolver: "stub",
		Trust:    a,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"add a greeting"}`)
	if rec.Code != 502 {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Fatalf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, "mismatch") {
		t.Errorf("the failure does not carry the named mismatch:\n%s", pr.Error)
	}
	if a.calls != 1 {
		t.Errorf("trust Verify called %d times, want 1", a.calls)
	}
}
