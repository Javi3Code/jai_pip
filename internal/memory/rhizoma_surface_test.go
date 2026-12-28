package memory

// Executable pin on the rhiz public-CLI document envelope (the R3
// fixture-envelope-unasserted lineage): the refreshed search/context
// fixtures in rhizoma_test.go are the only in-repo record of the v2.1.0
// envelope, so a test parses them and asserts the members the real CLI
// emits — a fixture that drifts from the real shape fails here instead of
// silently rotting. The live probe runs the same assertions against the
// installed rhiz only when explicitly opted in with PIP_RHIZ_LIVE=1 (see
// TestRhizomaLiveEnvelopeShape), so the default suite stays
// environment-independent. The adapter itself stays verbatim pass-through
// (exit code + non-empty stdout); this file adds the shape contract around
// the fixtures, never inside the adapter.

import (
	"context"
	"encoding/json"
	"fmt"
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

// missingEnvelopeMembers parses one rhiz document and returns the required
// top-level members it lacks — the drift detector behind the fixture-shape
// assertions. A document that is not one JSON object fails with an error;
// the returned members are the drift signal for both the fixtures and the
// live CLI.
func missingEnvelopeMembers(doc string, members []string) ([]string, error) {
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		return nil, err
	}
	var missing []string
	for _, member := range members {
		if _, ok := parsed[member]; !ok {
			missing = append(missing, member)
		}
	}
	return missing, nil
}

// assertEnvelopeMembers parses one rhiz document and fails when a required
// top-level member is missing — the drift signal for both the fixtures and
// the live CLI.
func assertEnvelopeMembers(t *testing.T, doc string, members []string, what string) {
	t.Helper()
	missing, err := missingEnvelopeMembers(doc, members)
	if err != nil {
		t.Fatalf("%s: document is not one JSON object: %v\n%s", what, err, doc)
	}
	for _, member := range missing {
		t.Errorf("%s: top-level member %q missing — the document no longer matches the v2.1.0 envelope shape (drift)\n%s", what, member, doc)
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

// dropEnvelopeMember returns a copy of doc with one required top-level
// member removed — the mutated fixture the drift-detection test runs
// against. The real fixtures are never mutated.
func dropEnvelopeMember(t *testing.T, doc, member string) string {
	t.Helper()
	var parsed map[string]json.RawMessage
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		t.Fatalf("parse fixture for mutation: %v", err)
	}
	delete(parsed, member)
	out, err := json.Marshal(parsed)
	if err != nil {
		t.Fatalf("marshal mutated fixture: %v", err)
	}
	return string(out)
}

// TestRhizomaFixtureShapeDriftDetected pins the teeth of the shape pin:
// the fixture-shape detection fails on a document that lost a required
// member or is malformed, and passes on the real refreshed fixtures — so a
// fixture drifting from the v2.1.0 envelope fails a test instead of
// silently rotting (the R3-fixture-envelope-unasserted lineage). The
// adapter stays verbatim pass-through and is untouched by this test.
func TestRhizomaFixtureShapeDriftDetected(t *testing.T) {
	for _, tc := range []struct {
		name    string
		doc     string
		members []string
	}{
		{"search", searchDoc, searchEnvelopeMembers},
		{"context", contextDoc, contextEnvelopeMembers},
	} {
		t.Run(tc.name+"-real-fixture-no-drift", func(t *testing.T) {
			missing, err := missingEnvelopeMembers(tc.doc, tc.members)
			if err != nil {
				t.Fatalf("%s fixture: %v", tc.name, err)
			}
			if len(missing) != 0 {
				t.Errorf("%s fixture: missing members %v — want none", tc.name, missing)
			}
		})
		for _, member := range tc.members {
			t.Run(tc.name+"-missing-"+member, func(t *testing.T) {
				mutated := dropEnvelopeMember(t, tc.doc, member)
				missing, err := missingEnvelopeMembers(mutated, tc.members)
				if err != nil {
					t.Fatalf("mutated fixture no longer parses: %v", err)
				}
				if len(missing) != 1 || missing[0] != member {
					t.Errorf("dropping %q from the %s fixture: missing = %v, want exactly [%q]", member, tc.name, missing, member)
				}
			})
		}
		t.Run(tc.name+"-malformed", func(t *testing.T) {
			if _, err := missingEnvelopeMembers("{not-json", tc.members); err == nil {
				t.Error("malformed document parsed without an error — the drift detector would miss a corrupt fixture")
			}
		})
	}
}

// resolveLiveRhiz resolves the rhiz binary for the live probe: PIP_RHIZ_BIN
// when set (it must point at an existing executable — a set-but-missing or
// non-executable path reports no binary so the probe skips with a note
// instead of failing hard), otherwise exec.LookPath("rhiz"). ok is false
// when neither resolves — the probe skips instead of failing an offline run.
// why explains the skip for the skip note; it is empty when ok is true.
func resolveLiveRhiz() (bin string, ok bool, why string) {
	if env := os.Getenv("PIP_RHIZ_BIN"); env != "" {
		if _, err := os.Stat(env); err != nil {
			return "", false, fmt.Sprintf("PIP_RHIZ_BIN=%s does not exist", env)
		}
		if _, err := exec.LookPath(env); err != nil {
			return "", false, fmt.Sprintf("PIP_RHIZ_BIN=%s is not an executable", env)
		}
		return env, true, ""
	}
	found, err := exec.LookPath("rhiz")
	if err != nil {
		return "", false, "no rhiz on PATH (set PIP_RHIZ_BIN or put rhiz on PATH)"
	}
	return found, true, ""
}

// TestRhizomaLiveEnvelopeShape is the live probe, and it is opt-in by an
// explicit environment variable: it runs only when PIP_RHIZ_LIVE=1, and
// skips otherwise — even when a rhiz binary is on PATH — so the default
// suite stays environment-independent. When opted in it runs one
// `rhiz search` and one `rhiz context` through the adapter and asserts the
// same required members, so real-CLI drift is caught; once opted in, an
// adapter error is a hard failure (the run explicitly asked for the live
// check). Read-only verbs only — the probe never mutates the store.
func TestRhizomaLiveEnvelopeShape(t *testing.T) {
	if os.Getenv("PIP_RHIZ_LIVE") != "1" {
		t.Skip("live probe not opted in (set PIP_RHIZ_LIVE=1 to run it) — skipped")
	}
	bin, ok, why := resolveLiveRhiz()
	if !ok {
		t.Skipf("live probe opted in but no usable rhiz binary: %s", why)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	a := &RhizomaAdapter{Bin: bin}
	liveSearchDoc, err := a.Search(ctx, "deployment")
	if err != nil {
		t.Fatalf("live rhiz search (%s): %v", bin, err)
	}
	assertEnvelopeMembers(t, liveSearchDoc, searchEnvelopeMembers, "live search document")
	liveContextDoc, err := a.Context(ctx, "deployment", 500)
	if err != nil {
		t.Fatalf("live rhiz context (%s): %v", bin, err)
	}
	assertEnvelopeMembers(t, liveContextDoc, contextEnvelopeMembers, "live context document")
}

// TestRhizomaLiveProbeResolution pins the probe's resolution honesty: with
// no PIP_RHIZ_BIN and no rhiz on PATH it reports no binary (the live probe
// skips — the opt-in never breaks an offline run), and a rhiz on PATH (or
// PIP_RHIZ_BIN) resolves to it. A PIP_RHIZ_BIN that is set but does not
// resolve to an existing executable also reports no binary, so the probe
// skips with a note instead of failing hard.
func TestRhizomaLiveProbeResolution(t *testing.T) {
	t.Setenv("PIP_RHIZ_BIN", "")
	emptyDir := t.TempDir()
	t.Setenv("PATH", emptyDir) // hermetic: no rhiz anywhere
	if bin, ok, _ := resolveLiveRhiz(); ok {
		t.Errorf("resolveLiveRhiz() = %q, true; want no binary on a hermetic PATH", bin)
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "rhiz")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake rhiz: %v", err)
	}
	t.Setenv("PATH", dir)
	if got, ok, _ := resolveLiveRhiz(); !ok || got != bin {
		t.Errorf("resolveLiveRhiz() = %q, %v; want %q, true", got, ok, bin)
	}
	t.Setenv("PIP_RHIZ_BIN", bin)
	if got, ok, _ := resolveLiveRhiz(); !ok || got != bin {
		t.Errorf("resolveLiveRhiz() with PIP_RHIZ_BIN = %q, %v; want %q, true", got, ok, bin)
	}
	// Boundary: PIP_RHIZ_BIN set to a path that does not exist must report
	// no binary (the probe skips), never fail hard.
	missing := filepath.Join(dir, "no-such-rhiz")
	t.Setenv("PIP_RHIZ_BIN", missing)
	if got, ok, _ := resolveLiveRhiz(); ok {
		t.Errorf("resolveLiveRhiz() with PIP_RHIZ_BIN = %q (missing) = %q, true; want no binary", missing, got)
	}
	// Boundary: PIP_RHIZ_BIN set to an existing non-executable file must
	// also report no binary.
	plain := filepath.Join(dir, "plain-file")
	if err := os.WriteFile(plain, []byte("not executable\n"), 0o644); err != nil {
		t.Fatalf("write plain file: %v", err)
	}
	t.Setenv("PIP_RHIZ_BIN", plain)
	if got, ok, _ := resolveLiveRhiz(); ok {
		t.Errorf("resolveLiveRhiz() with PIP_RHIZ_BIN = %q (non-executable) = %q, true; want no binary", plain, got)
	}
}
