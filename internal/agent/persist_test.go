package agent

// Tests for the durable session state store and resume (S3/S4): the loop
// writes a resumable record at step boundaries when the state store is
// declared, a failed or cancelled run leaves the completed steps in the
// record, and a resumed run skips the completed steps and re-gates every
// re-executed command — never caching a guard verdict, never reporting an
// old result as new. Hermetic: the fake guard/executor of events_test.go,
// fresh t.TempDir() state directories — no processes, no machine state.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// snapshotProvider reads the session record from inside every Act: the
// record it observes proves the loop writes at step boundaries (the record
// before step i carries exactly the i-1 completed steps).
type snapshotProvider struct {
	st        *session.Store
	sid       string
	snapshots []session.Record
	loadErrs  []error
}

func (p *snapshotProvider) Name() string { return "snapshot" }

func (p *snapshotProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{"step one", "step two", "step three"}, nil
}

func (p *snapshotProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	rec, err := p.st.Load(p.sid)
	p.snapshots = append(p.snapshots, rec)
	p.loadErrs = append(p.loadErrs, err)
	return "done: " + step, nil
}

// TestRunPersistedWritesRecordAtStepBoundaries pins S3's write rule: with
// the store declared, the loop writes the record before the first step
// (last completed -1, running) and after every completed step (the record
// observed inside step i carries exactly i-1 completed steps), and the
// finalized record is completed with every step's result.
func TestRunPersistedWritesRecordAtStepBoundaries(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	p := &snapshotProvider{st: st, sid: "pip-persist"}
	rep, err := RunEventsPersisted(context.Background(), "p", fixtureRepo, p, StubResolver{}, nil, st, "pip-persist", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("RunEventsPersisted: %v", err)
	}
	if len(rep.Results) != 3 {
		t.Fatalf("len(Results) = %d, want 3", len(rep.Results))
	}
	if len(p.snapshots) != 3 {
		t.Fatalf("snapshots = %d, want 3 (one record observed per step)", len(p.snapshots))
	}
	for i, snap := range p.snapshots {
		if p.loadErrs[i] != nil {
			t.Fatalf("Load inside step %d: %v", i, p.loadErrs[i])
		}
		if snap.LastCompleted != i-1 {
			t.Errorf("record observed inside step %d: last_completed = %d, want %d (step boundaries)", i, snap.LastCompleted, i-1)
		}
		if snap.Status != session.StatusRunning {
			t.Errorf("record observed inside step %d: status = %q, want %q", i, snap.Status, session.StatusRunning)
		}
		if len(snap.Results) != i {
			t.Errorf("record observed inside step %d: %d result(s), want %d (completed steps only)", i, len(snap.Results), i)
		}
	}
	got, err := st.Load("pip-persist")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Status != session.StatusCompleted || got.LastCompleted != 2 || len(got.Results) != 3 {
		t.Errorf("final record = %+v, want completed/2/3 results", got)
	}
	if got.Repo != filepath.Clean(fixtureRepo) || got.Prompt != "p" || got.Provider != "snapshot" {
		t.Errorf("final record identity wrong: repo=%q prompt=%q provider=%q", got.Repo, got.Prompt, got.Provider)
	}
	if len(got.Plan) != 3 {
		t.Errorf("final record plan = %q, want the 3 plan steps", got.Plan)
	}
}

// TestRunPersistedFailedRunLeavesResumableRecord pins the crash/cancel
// analogue at the loop level: a run that fails at step two leaves a record
// with the completed step preserved (last completed 0, one result, status
// failed) — the resumable record a cancelled or crashed run leaves behind.
func TestRunPersistedFailedRunLeavesResumableRecord(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	rep, err := RunEventsPersisted(context.Background(), "p", fixtureRepo, failingProvider{failOn: "step two"}, StubResolver{}, nil, st, "pip-failed", nil, TrustVerify{})
	if err == nil {
		t.Fatal("failing run: expected error, got nil")
	}
	if len(rep.Results) != 2 {
		t.Fatalf("len(Results) = %d, want 2 (completed step + the failed step's entry)", len(rep.Results))
	}
	got, err := st.Load("pip-failed")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Status != session.StatusFailed {
		t.Errorf("status = %q, want %q", got.Status, session.StatusFailed)
	}
	if got.LastCompleted != 0 || len(got.Results) != 1 {
		t.Errorf("record = %+v, want last_completed 0 with exactly the completed step's result", got)
	}
	if !strings.Contains(got.Results[0], "step one => done: step one") {
		t.Errorf("the completed step was lost from the record: %q", got.Results[0])
	}
	if strings.Contains(strings.Join(got.Results, "\n"), "step two") {
		t.Errorf("the failed step's entry is in the record (it is not completed progress): %q", got.Results)
	}
}

// recordingActProvider records every Act it is asked to run: the resume
// tests assert on the exact set of re-executed steps.
type recordingActProvider struct {
	acts []string
}

func (p *recordingActProvider) Name() string { return "recording-act" }

func (p *recordingActProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return nil, fmt.Errorf("a resumed run never re-plans")
}

func (p *recordingActProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.acts = append(p.acts, step)
	return "done: " + step, nil
}

// TestResumeSkipsCompletedStepsAndReRunsTheRest pins S4's core rule: a
// resumed run rehydrates the plan and results, skips every step at or below
// the last completed index (its observation preserved, never re-run), and
// re-runs the remaining steps through the act seam.
func TestResumeSkipsCompletedStepsAndReRunsTheRest(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	rec := session.Record{
		SessionID:     "pip-resume",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "recording-act",
		Plan:          []string{"step one", "step two", "step three"},
		Results:       []string{"step one => done: step one"},
		LastCompleted: 0,
		Status:        session.StatusCancelled,
	}
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	p := &recordingActProvider{}
	var buf bytes.Buffer
	em := events.New("resume-session", &buf)
	rep, err := Resume(context.Background(), rec, p, StubResolver{}, em, st, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if len(p.acts) != 2 || p.acts[0] != "step two" || p.acts[1] != "step three" {
		t.Errorf("re-executed steps = %q, want [step two step three] (step one is completed and skipped)", p.acts)
	}
	if rep.Resumed != "pip-resume" {
		t.Errorf("Report.Resumed = %q, want %q (the resumed report is marked)", rep.Resumed, "pip-resume")
	}
	if len(rep.Results) != 3 || !strings.Contains(rep.Results[0], "step one => done: step one") {
		t.Errorf("preserved results wrong: %q", rep.Results)
	}
	if !strings.Contains(rep.Results[1], "step two => done: step two") {
		t.Errorf("re-run step result wrong: %q", rep.Results[1])
	}
	if !strings.Contains(rep.Render(), "resumed: pip-resume") {
		t.Errorf("Render() does not mark the resumed report:\n%s", rep.Render())
	}
	got, err := st.Load("pip-resume")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Status != session.StatusCompleted || got.LastCompleted != 2 || len(got.Results) != 3 {
		t.Errorf("resumed final record = %+v, want completed/2/3", got)
	}
}

// TestResumeGatedReGatesEveryReExecutedCommand pins the faust invariant on
// resume (S4): every re-executed command line passes the guard gate again —
// the fake guard is consulted exactly once per re-executed step, no verdict
// is cached or skipped, and the completed step is never gated or executed.
func TestResumeGatedReGatesEveryReExecutedCommand(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	rec := session.Record{
		SessionID:     "pip-regate",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "commands",
		Plan:          []string{"step one", "step two", "step three"},
		Results:       []string{"step one => done: step one"},
		LastCompleted: 0,
		Status:        session.StatusFailed,
	}
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	guard := &allowGuard{decision: "allow"}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner}
	rep, err := ResumeGated(context.Background(), rec, StubResolver{}, ex, nil, st, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("ResumeGated: %v", err)
	}
	if guard.calls != 2 {
		t.Errorf("guard consulted %d times, want 2 (once per re-executed step — never cached, never skipped)", guard.calls)
	}
	if inner.calls != 2 {
		t.Errorf("inner executor ran %d commands, want 2 (the completed step is skipped)", inner.calls)
	}
	if len(rep.Results) != 3 || !strings.Contains(rep.Results[2], "step three => out: step three") {
		t.Errorf("resumed results wrong: %q", rep.Results)
	}
	got, err := st.Load("pip-regate")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Status != session.StatusCompleted || got.LastCompleted != 2 {
		t.Errorf("resumed final record = %+v, want completed/2", got)
	}
}

// TestResumeNeverReportsOldResultAsNew pins the honesty rule (S4): a step
// re-run on resume carries the observation of its new run — an old result
// left in the record (the failed step's entry) is never reported as new.
func TestResumeNeverReportsOldResultAsNew(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	rec := session.Record{
		SessionID:     "pip-honest",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "recording-act",
		Plan:          []string{"step one", "step two"},
		Results:       []string{"step one => done: step one", "step two => OLD-RESULT"},
		LastCompleted: 0,
		Status:        session.StatusFailed,
	}
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	p := &recordingActProvider{}
	rep, err := Resume(context.Background(), rec, p, StubResolver{}, nil, st, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	joined := strings.Join(rep.Results, "\n")
	if strings.Contains(joined, "OLD-RESULT") {
		t.Errorf("the resumed report carries the old result as new:\n%s", joined)
	}
	if !strings.Contains(joined, "step two => done: step two") {
		t.Errorf("the re-run step does not carry its new observation:\n%s", joined)
	}
}

// TestResumeCompletedRecordRunsNoSteps pins the completed-record edge at
// the loop level: a record whose last completed index covers the whole plan
// re-runs nothing — the preserved observations come back as they are.
func TestResumeCompletedRecordRunsNoSteps(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-done",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "recording-act",
		Plan:          []string{"step one", "step two"},
		Results:       []string{"step one => done: step one", "step two => done: step two"},
		LastCompleted: 1,
		Status:        session.StatusCompleted,
	}
	p := &recordingActProvider{}
	rep, err := Resume(context.Background(), rec, p, StubResolver{}, nil, nil, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if len(p.acts) != 0 {
		t.Errorf("a completed record re-ran %v, want no steps", p.acts)
	}
	if len(rep.Results) != 2 {
		t.Errorf("Results = %q, want the 2 preserved observations", rep.Results)
	}
}

// TestResumeInconsistentRecordFailsHonestly pins the record-integrity rule:
// a record whose last completed index or results do not line up with its
// plan fails with an honest error — never a silently wrong resume.
func TestResumeInconsistentRecordFailsHonestly(t *testing.T) {
	base := session.Record{
		SessionID: "pip-bad",
		Repo:      fixtureRepo,
		Prompt:    "p",
		Plan:      []string{"step one", "step two"},
	}
	cases := map[string]session.Record{
		"last completed beyond the plan": func() session.Record {
			r := base
			r.LastCompleted = 5
			r.Results = []string{"a", "b", "c", "d", "e", "f"}
			return r
		}(),
		"fewer results than completed steps": func() session.Record {
			r := base
			r.LastCompleted = 1
			r.Results = []string{"a"}
			return r
		}(),
	}
	for name, rec := range cases {
		t.Run(name, func(t *testing.T) {
			p := &recordingActProvider{}
			if _, err := Resume(context.Background(), rec, p, StubResolver{}, nil, nil, nil, TrustVerify{}); err == nil {
				t.Fatal("inconsistent record: expected error, got nil")
			}
			if len(p.acts) != 0 {
				t.Errorf("inconsistent record re-ran %v, want no steps", p.acts)
			}
		})
	}
}

// TestBrokenStateSinkIsBehaviorNeutral pins S3's neutrality rule for the
// state store: a broken sink (an unwritable state location) is counted and
// ignored — the run succeeds and the report is byte-identical to a run
// without the store.
func TestBrokenStateSinkIsBehaviorNeutral(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	st := session.NewStore(filepath.Join(blocker, "state"))
	rep, err := RunEventsPersisted(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, nil, st, "pip-broken", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("RunEventsPersisted with a broken sink: %v", err)
	}
	plain, plainErr := RunEvents(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, nil)
	if plainErr != nil {
		t.Fatalf("RunEvents without the store: %v", plainErr)
	}
	if rep.Render() != plain.Render() {
		t.Errorf("report changed with a broken state sink:\n--- with store ---\n%s\n--- without ---\n%s", rep.Render(), plain.Render())
	}
	if st.Failures() == 0 {
		t.Error("broken state sink was not counted")
	}
}

// TestDefaultOffIsByteIdentical pins the opt-in declaration (S3): with no
// store (the default), the persisted entry points behave exactly like the
// plain ones — byte-identical report, no state written anywhere.
func TestDefaultOffIsByteIdentical(t *testing.T) {
	plain, err := RunEvents(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, nil)
	if err != nil {
		t.Fatalf("RunEvents: %v", err)
	}
	off, err := RunEventsPersisted(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, nil, nil, "", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("RunEventsPersisted with a nil store: %v", err)
	}
	if off.Render() != plain.Render() {
		t.Errorf("report not byte-identical with the store off:\n--- off ---\n%s\n--- plain ---\n%s", off.Render(), plain.Render())
	}
	gatedPlain, err := RunGatedEvents(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{},
		GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &eventRecordingExecutor{}}, nil)
	if err != nil {
		t.Fatalf("RunGatedEvents: %v", err)
	}
	gatedOff, err := RunGatedEventsPersisted(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{},
		GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &eventRecordingExecutor{}}, nil, nil, "", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("RunGatedEventsPersisted with a nil store: %v", err)
	}
	if gatedOff.Render() != gatedPlain.Render() {
		t.Errorf("gated report not byte-identical with the store off:\n--- off ---\n%s\n--- plain ---\n%s", gatedOff.Render(), gatedPlain.Render())
	}
}

// TestRunPersistedDeclaresFreshSessionIDWhenEmpty pins the fallback: an
// enabled store with an empty session id declares a fresh one — the record
// is written under a non-empty id, not under an empty name.
func TestRunPersistedDeclaresFreshSessionIDWhenEmpty(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	if _, err := RunEventsPersisted(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{}, nil, st, "", nil, TrustVerify{}); err != nil {
		t.Fatalf("RunEventsPersisted: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 1 || !strings.HasSuffix(entries[0].Name(), ".json") {
		t.Fatalf("state dir holds %v, want exactly one record file", entries)
	}
	id := strings.TrimSuffix(entries[0].Name(), ".json")
	if id == "" {
		t.Fatal("record written under an empty session id")
	}
	rec, err := st.Load(id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if rec.Status != session.StatusCompleted {
		t.Errorf("record status = %q, want %q", rec.Status, session.StatusCompleted)
	}
}

// TestResumeCancelledRunLeavesNoStaleRecord pins the cancel analogue of the
// resumable record: a run cancelled at a step boundary leaves the record at
// the last completed step with status cancelled — exactly what `pip resume`
// picks up.
func TestResumeCancelledRunLeavesNoStaleRecord(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	ctx, cancel := context.WithCancel(context.Background())
	p := &cancelDuringStepProvider{cancel: cancel} // cancels inside step one
	_, err := RunEventsPersisted(ctx, "p", fixtureRepo, p, StubResolver{}, nil, st, "pip-cancelled", nil, TrustVerify{})
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancelled run: err = %v, want it to wrap ErrCancelled", err)
	}
	got, loadErr := st.Load("pip-cancelled")
	if loadErr != nil {
		t.Fatalf("Load: %v", loadErr)
	}
	if got.Status != session.StatusCancelled {
		t.Errorf("status = %q, want %q", got.Status, session.StatusCancelled)
	}
	// Step one completed before the cancellation landed at the boundary of
	// step two: the record preserves it and resumes from step two.
	if got.LastCompleted != 0 || len(got.Results) != 1 {
		t.Errorf("record = %+v, want last_completed 0 with the completed step preserved", got)
	}
}
