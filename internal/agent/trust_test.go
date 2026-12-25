package agent

// S4 trust-chain tests at the loop level: with the trust adapter resolved
// and a manifest declared (env PIP_TRUST_MANIFEST), the loop verifies the
// working repo through the declared adapter BEFORE executing any command —
// fail-closed: a mismatch (trust.TrustMismatchError) or any adapter failure
// stops the run before the first command and surfaces the named error, and
// the inner executor is never invoked. An unresolved trust role or no
// declared manifest is an honest skip (TRUST_VERIFIED outcome skipped),
// never a silent verification claim.

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/session"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

// orderRecorder records the interleaving of the loop's seams (trust
// verify, command execution) so a test can pin that trust verification
// precedes every command.
type orderRecorder struct{ marks []string }

func (o *orderRecorder) mark(name string) { o.marks = append(o.marks, name) }

// fakeTrustAdapter is a deterministic stand-in trust backend: it speaks
// only the trust.Adapter interface and records every Verify call (dir,
// manifest, invocation count) plus its position in the shared order.
type fakeTrustAdapter struct {
	order       *orderRecorder
	doc         string
	err         error
	calls       int
	recordCalls int
	dir         string
	manifest    string
}

func (a *fakeTrustAdapter) Name() string { return "fake-trust" }

func (a *fakeTrustAdapter) Record(_ context.Context, _, _ string) (string, error) {
	a.recordCalls++
	return "", nil
}

func (a *fakeTrustAdapter) Verify(_ context.Context, dir, manifest string) (string, error) {
	if a.order != nil {
		a.order.mark("trust-verify")
	}
	a.calls++
	a.dir = dir
	a.manifest = manifest
	if a.err != nil {
		return "", a.err
	}
	return a.doc, nil
}

// orderRecordingExecutor records each invocation in the shared order and
// delegates to the deterministic executor stand-in, so a test can pin that
// the trust verify precedes every executed command.
type orderRecordingExecutor struct {
	inner *eventRecordingExecutor
	order *orderRecorder
}

func (e *orderRecordingExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	e.order.mark("execute:" + cmdline)
	return e.inner.Execute(ctx, cmdline, attrs)
}

// writeManifestFile writes a minimal manifest artifact at path (the fake
// backend never reads it, but the declaration names a real file).
func writeManifestFile(t *testing.T, dir string) string {
	t.Helper()
	manifest := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(manifest, []byte(`{"schema":"istari.saruman.sbom/v1"}`), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return manifest
}

// TestRunVerifiesTrustBeforeAnyCommandExecutes pins S4 item 1 at the loop
// level on the production gated wiring: with the trust adapter resolved
// and a manifest declared, the loop calls Verify(ctx, workspaceDir,
// manifestPath) before executing any command — the verify mark precedes
// every execute mark — and TRUST_VERIFIED reports outcome ok between
// CONTEXT_RESOLVED and MEMORY_RETRIEVED.
func TestRunVerifiesTrustBeforeAnyCommandExecutes(t *testing.T) {
	order := &orderRecorder{}
	a := &fakeTrustAdapter{order: order, doc: `{"status":"ok"}`}
	manifest := writeManifestFile(t, t.TempDir())
	guard := &allowGuard{decision: "allow"}
	inner := &orderRecordingExecutor{inner: &eventRecordingExecutor{}, order: order}
	ex := GatedExecutor{Guard: guard, Inner: inner, Events: nil}
	var buf bytes.Buffer
	em := events.New("trust-ok", &buf)
	rep, err := RunGatedEventsPersisted(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{}, ex, em, nil, "", nil, TrustVerify{Adapter: a, Manifest: manifest})
	if err != nil {
		t.Fatalf("RunGatedEventsPersisted: %v", err)
	}
	if a.calls != 1 {
		t.Fatalf("trust Verify called %d times, want 1 (one verification per run)", a.calls)
	}
	if a.dir != fixtureRepo {
		t.Errorf("Verify dir = %q, want the working repo %q", a.dir, fixtureRepo)
	}
	if a.manifest != manifest {
		t.Errorf("Verify manifest = %q, want %q", a.manifest, manifest)
	}
	if a.recordCalls != 0 {
		t.Errorf("Record called %d times, want 0 (a run verifies, never records)", a.recordCalls)
	}
	if len(rep.Results) != 3 {
		t.Errorf("len(Results) = %d, want 3 (the loop completed every step of the stub plan)", len(rep.Results))
	}
	// The trust verify precedes every command execution.
	if len(order.marks) < 3 || order.marks[0] != "trust-verify" {
		t.Fatalf("order marks = %v, want trust-verify before every execute", order.marks)
	}
	for _, m := range order.marks[1:] {
		if !strings.HasPrefix(m, "execute:") {
			t.Errorf("unexpected order mark %q", m)
		}
	}
	// TRUST_VERIFIED: outcome ok, between CONTEXT_RESOLVED and
	// MEMORY_RETRIEVED, before PLAN_CREATED.
	evs := parseEvents(t, buf.String())
	trustEv := findEvent(t, evs, events.TrustVerified)
	if trustEv.Data["outcome"] != "ok" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "ok")
	}
	ctxIdx, trustIdx := eventIndex(evs, events.ContextResolved), eventIndex(evs, events.TrustVerified)
	memIdx, planIdx := eventIndex(evs, events.MemoryRetrieved), eventIndex(evs, events.PlanCreated)
	if !(ctxIdx >= 0 && trustIdx > ctxIdx && memIdx > trustIdx && planIdx > memIdx) {
		t.Errorf("event order wrong: CONTEXT_RESOLVED@%d TRUST_VERIFIED@%d MEMORY_RETRIEVED@%d PLAN_CREATED@%d (want ctx < trust < memory < plan)", ctxIdx, trustIdx, memIdx, planIdx)
	}
}

// TestRunTrustMismatchStopsBeforeFirstCommand pins S4 item 1's fail-closed
// rule: a verify mismatch (trust.TrustMismatchError — the exit-5 outcome)
// stops the run before the first command executes — the inner executor is
// never invoked — and surfaces the named error: TRUST_VERIFIED outcome
// error with the failure detail, SESSION_COMPLETED error, and the run error
// carries the named *trust.TrustMismatchError.
func TestRunTrustMismatchStopsBeforeFirstCommand(t *testing.T) {
	a := &fakeTrustAdapter{err: &trust.TrustMismatchError{
		Adapter: "jai_istari",
		Backend: "jai_istari",
		Detail:  "istari verify testdata/fixture-repo --manifest m.json reported a mismatch (exit 5): hashes differ",
	}}
	manifest := writeManifestFile(t, t.TempDir())
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner, Events: nil}
	var buf bytes.Buffer
	em := events.New("trust-mismatch", &buf)
	rep, err := RunGatedEventsPersisted(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{}, ex, em, nil, "", nil, TrustVerify{Adapter: a, Manifest: manifest})
	if err == nil {
		t.Fatal("a trust mismatch must stop the run, got nil error")
	}
	var mismatch *trust.TrustMismatchError
	if !errors.As(err, &mismatch) {
		t.Errorf("run error %v does not carry the named *trust.TrustMismatchError", err)
	}
	if !strings.Contains(err.Error(), "mismatch") {
		t.Errorf("run error %q does not surface the named mismatch", err)
	}
	if inner.calls != 0 {
		t.Errorf("inner executor invoked %d times, want 0 (the mismatch stops the run before the first command)", inner.calls)
	}
	if a.calls != 1 {
		t.Errorf("trust Verify called %d times, want 1 (the verification was attempted)", a.calls)
	}
	if len(rep.Results) != 0 {
		t.Errorf("len(Results) = %d, want 0 (no step ran before the trust failure)", len(rep.Results))
	}
	evs := parseEvents(t, buf.String())
	trustEv := findEvent(t, evs, events.TrustVerified)
	if trustEv.Data["outcome"] != "error" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "error")
	}
	detail, _ := trustEv.Data["error"].(string)
	if !strings.Contains(detail, "mismatch") {
		t.Errorf("TRUST_VERIFIED error detail = %q, want it to carry the named failure", detail)
	}
	if eventIndex(evs, events.PlanCreated) >= 0 || eventIndex(evs, events.ToolProposed) >= 0 {
		t.Errorf("the run reached planning/steps despite the trust mismatch")
	}
	completed := findEvent(t, evs, events.SessionCompleted)
	if completed.Data["outcome"] != "error" {
		t.Errorf("SESSION_COMPLETED outcome = %v, want %q", completed.Data["outcome"], "error")
	}
}

// TestRunTrustAdapterErrorStopsBeforeFirstCommand pins S4 item 1's general
// rule: ANY adapter failure (not only a mismatch) stops the run before the
// first command and surfaces the failure detail — never a silent
// verification claim, never a pass.
func TestRunTrustAdapterErrorStopsBeforeFirstCommand(t *testing.T) {
	a := &fakeTrustAdapter{err: errors.New("trust: jai_istari: jai_istari: PIP_ISTARI_ROOT is not set")}
	manifest := writeManifestFile(t, t.TempDir())
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner, Events: nil}
	var buf bytes.Buffer
	em := events.New("trust-err", &buf)
	_, err := RunGatedEventsPersisted(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{}, ex, em, nil, "", nil, TrustVerify{Adapter: a, Manifest: manifest})
	if err == nil {
		t.Fatal("an adapter failure must stop the run, got nil error")
	}
	if !strings.Contains(err.Error(), "PIP_ISTARI_ROOT") {
		t.Errorf("run error %q does not carry the adapter failure detail", err)
	}
	if inner.calls != 0 {
		t.Errorf("inner executor invoked %d times, want 0", inner.calls)
	}
	evs := parseEvents(t, buf.String())
	trustEv := findEvent(t, evs, events.TrustVerified)
	if trustEv.Data["outcome"] != "error" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "error")
	}
}

// TestRunTrustNotResolvedOrUndeclaredManifestSkips pins S4 item 2 at the
// loop level: without a resolved trust adapter or without a declared
// manifest, TRUST_VERIFIED reports outcome skipped (an honest skip — never
// a silent verification claim), no verification runs, and the run
// continues to completion.
func TestRunTrustNotResolvedOrUndeclaredManifestSkips(t *testing.T) {
	for _, tc := range []struct {
		name string
		tv   TrustVerify
	}{
		{"unresolved trust role", TrustVerify{}},
		{"no manifest declared", TrustVerify{Adapter: &fakeTrustAdapter{}}},
		{"blank manifest", TrustVerify{Adapter: &fakeTrustAdapter{}, Manifest: "   "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := tc.tv.Adapter.(*fakeTrustAdapter)
			var buf bytes.Buffer
			em := events.New("trust-skip", &buf)
			rep, err := RunEventsPersisted(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{}, em, nil, "", nil, tc.tv)
			if err != nil {
				t.Fatalf("RunEventsPersisted: %v", err)
			}
			if len(rep.Results) != 3 || !strings.Contains(rep.Render(), "status: ok") {
				t.Errorf("the run did not complete: results=%d\n%s", len(rep.Results), rep.Render())
			}
			if a != nil && a.calls != 0 {
				t.Errorf("Verify called %d times, want 0 (nothing to verify)", a.calls)
			}
			trustEv := findEvent(t, parseEvents(t, buf.String()), events.TrustVerified)
			if trustEv.Data["outcome"] != "skipped" {
				t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "skipped")
			}
		})
	}
}

// TestResumeVerifiesTrustBeforeReRunSteps pins the resumed loop's mirror:
// a resumed run verifies the working repo against the declared manifest
// before re-running any step (the verify mark precedes every execute mark);
// a mismatch stops the resume before the first re-run step and surfaces the
// named error — the record is left untouched for a later resume.
func TestResumeVerifiesTrustBeforeReRunSteps(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-resume-trust",
		Repo:          fixtureRepo,
		Prompt:        "add a greeting",
		Provider:      "commands",
		Plan:          []string{"step one"},
		LastCompleted: -1,
		Status:        session.StatusCancelled,
	}
	manifest := writeManifestFile(t, t.TempDir())

	// Passing verify: runs before the re-run step, outcome ok.
	order := &orderRecorder{}
	a := &fakeTrustAdapter{order: order, doc: `{"status":"ok"}`}
	inner := &orderRecordingExecutor{inner: &eventRecordingExecutor{}, order: order}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner, Events: nil}
	var buf bytes.Buffer
	em := events.New("resume-trust", &buf)
	rep, err := ResumeGated(context.Background(), rec, StubResolver{}, ex, em, nil, nil, TrustVerify{Adapter: a, Manifest: manifest})
	if err != nil {
		t.Fatalf("ResumeGated: %v", err)
	}
	if a.calls != 1 || a.dir != fixtureRepo || a.manifest != manifest {
		t.Errorf("resume Verify = %d calls dir=%q manifest=%q, want 1/%q/%q", a.calls, a.dir, a.manifest, fixtureRepo, manifest)
	}
	if len(order.marks) == 0 || order.marks[0] != "trust-verify" {
		t.Errorf("order marks = %v, want trust-verify before the re-run step", order.marks)
	}
	if len(rep.Results) != 1 {
		t.Errorf("len(Results) = %d, want 1 (the resumed run completed)", len(rep.Results))
	}
	trustEv := findEvent(t, parseEvents(t, buf.String()), events.TrustVerified)
	if trustEv.Data["outcome"] != "ok" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "ok")
	}

	// Mismatch on resume: stops before the first re-run step.
	a2 := &fakeTrustAdapter{err: &trust.TrustMismatchError{Adapter: "jai_istari", Backend: "jai_istari", Detail: "verify reported a mismatch (exit 5)"}}
	inner2 := &eventRecordingExecutor{}
	ex2 := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner2, Events: nil}
	var buf2 bytes.Buffer
	_, err = ResumeGated(context.Background(), rec, StubResolver{}, ex2, events.New("resume-trust-mismatch", &buf2), nil, nil, TrustVerify{Adapter: a2, Manifest: manifest})
	if err == nil {
		t.Fatal("a trust mismatch must stop the resumed run")
	}
	if inner2.calls != 0 {
		t.Errorf("the resumed run executed %d commands despite the trust failure, want 0", inner2.calls)
	}
	trustEv2 := findEvent(t, parseEvents(t, buf2.String()), events.TrustVerified)
	if trustEv2.Data["outcome"] != "error" {
		t.Errorf("resume TRUST_VERIFIED outcome = %v, want %q", trustEv2.Data["outcome"], "error")
	}
}
