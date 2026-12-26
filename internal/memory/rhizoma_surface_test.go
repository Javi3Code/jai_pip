package memory

// Executable pin on the rhiz public-CLI document envelope (the R3
// fixture-envelope-unasserted lineage): the refreshed search/context
// fixtures in rhizoma_test.go are the only in-repo record of the v2.1.0
// envelope, so a test parses them and asserts the members the real CLI
// emits — a fixture that drifts from the real shape fails here instead of
// silently rotting. An opt-in live probe runs the same assertions against
// the installed rhiz when the binary exists, so real-CLI drift is caught
// too. The adapter itself stays verbatim pass-through (exit code +
// non-empty stdout); this file adds the shape contract around the
// fixtures, never inside the adapter.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// searchEnvelopeMembers are the top-level members of the `rhiz search`
// document the v2.1.0 CLI emits (observed 2026-12-26 against the installed
// binary, tag v2.1.0 = 58287d1; recorded in docs/versions-policy.md).
var searchEnvelopeMembers = []string{
	"abstain_reason",
	"abstained",
	"degraded_reason",
	"degraded_reasons",
	"explanations",
	"features",
	"plan_trace",
	"results",
}

// contextEnvelopeMembers are the top-level members of the `rhiz context`
// bundle document the v2.1.0 CLI emits (same observation). The real CLI
// additionally emits degraded_reason/degraded_reasons on the context
// document; they are not required members here.
var contextEnvelopeMembers = []string{
	"command",
	"query",
	"text",
	"items",
	"dropped",
	"tokens_used",
	"max_tokens",
	"truncated",
	"store",
	"plan_id",
	"semantic_provider",
}

// assertEnvelopeMembers parses one rhiz document and fails when a required
// top-level member is missing — the drift signal for both the fixtures and
// the live CLI.
func assertEnvelopeMembers(t *testing.T, doc string, members []string, what string) {
	t.Helper()
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("%s: document is not one JSON object: %v\n%s", what, err, doc)
	}
	for _, member := range members {
		if _, ok := parsed[member]; !ok {
			t.Errorf("%s: top-level member %q missing — the document no longer matches the v2.1.0 envelope shape (drift)\n%s", what, member, doc)
		}
	}
}

// TestRhizomaSearchFixtureMatchesEnvelope pins the search fixture against
// the observed v2.1.0 envelope: the fixture is the in-repo record of the
// CLI surface, so it must carry every member the real CLI emits.
func TestRhizomaSearchFixtureMatchesEnvelope(t *testing.T) {
	assertEnvelopeMembers(t, searchDoc, searchEnvelopeMembers, "search fixture")
}

// TestRhizomaContextFixtureMatchesEnvelope pins the context fixture the
// same way.
func TestRhizomaContextFixtureMatchesEnvelope(t *testing.T) {
	assertEnvelopeMembers(t, contextDoc, contextEnvelopeMembers, "context fixture")
}

// resolveLiveRhiz resolves the rhiz binary for the live probe: PIP_RHIZ_BIN
// when set, otherwise exec.LookPath("rhiz"). ok is false when neither
// resolves — the probe skips instead of failing an offline run.
func resolveLiveRhiz() (string, bool) {
	if bin := os.Getenv("PIP_RHIZ_BIN"); bin != "" {
		return bin, true
	}
	bin, err := exec.LookPath("rhiz")
	return bin, err == nil
}

// TestRhizomaLiveEnvelopeShape is the opt-in live probe: when a real rhiz
// binary exists it runs one `rhiz search` and one `rhiz context` through
// the adapter and asserts the same required members, so real-CLI drift is
// caught whenever the binary is present. Read-only verbs only — the probe
// never mutates the store.
func TestRhizomaLiveEnvelopeShape(t *testing.T) {
	bin, ok := resolveLiveRhiz()
	if !ok {
		t.Skip("no rhiz binary (set PIP_RHIZ_BIN or put rhiz on PATH) — live probe skipped")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := &RhizomaAdapter{Bin: bin}
	searchDoc, err := a.Search(ctx, "deployment")
	if err != nil {
		t.Fatalf("live rhiz search (%s): %v", bin, err)
	}
	assertEnvelopeMembers(t, searchDoc, searchEnvelopeMembers, "live search document")
	contextDoc, err := a.Context(ctx, "deployment", 500)
	if err != nil {
		t.Fatalf("live rhiz context (%s): %v", bin, err)
	}
	assertEnvelopeMembers(t, contextDoc, contextEnvelopeMembers, "live context document")
}

// TestRhizomaLiveProbeResolution pins the probe's resolution honesty: with
// no PIP_RHIZ_BIN and no rhiz on PATH it reports no binary (the live probe
// skips — the opt-in never breaks an offline run), and a rhiz on PATH (or
// PIP_RHIZ_BIN) resolves to it.
func TestRhizomaLiveProbeResolution(t *testing.T) {
	t.Setenv("PIP_RHIZ_BIN", "")
	emptyDir := t.TempDir()
	t.Setenv("PATH", emptyDir) // hermetic: no rhiz anywhere
	if bin, ok := resolveLiveRhiz(); ok {
		t.Errorf("resolveLiveRhiz() = %q, true; want no binary on a hermetic PATH", bin)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "rhiz")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake rhiz: %v", err)
	}
	t.Setenv("PATH", dir)
	if got, ok := resolveLiveRhiz(); !ok || got != bin {
		t.Errorf("resolveLiveRhiz() = %q, %v; want %q, true", got, ok, bin)
	}
	t.Setenv("PIP_RHIZ_BIN", bin)
	if got, ok := resolveLiveRhiz(); !ok || got != bin {
		t.Errorf("resolveLiveRhiz() with PIP_RHIZ_BIN = %q, %v; want %q, true", got, ok, bin)
	}
}
