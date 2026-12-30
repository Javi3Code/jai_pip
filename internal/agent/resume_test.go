package agent

// Resume model provenance (S6): the resumed run's report carries the model
// identity its own re-run actually observed from the provider's reply
// envelopes — the same observedModel/ModelReporter rule as the fresh run,
// never a guessed or configured value, never the previous run's or a stale
// shared-provider observation presented as this run's. A provider without a
// model concept stays empty and the resumed render stays byte-identical.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/session"
)

// observingModelProvider simulates a provider whose transport replies carry
// a model identity: every Act parses a reply envelope and observes its model
// field (the fake's envelope model changes per call, so the test can tell
// "observed during this re-run" from any earlier value). It exposes the
// ModelReporter capability exactly like a real transport provider.
type observingModelProvider struct {
	model string
	acts  int
}

func (p *observingModelProvider) Name() string { return "observing-model" }

// Model implements the loop's model identity capability: the model observed
// in the most recent reply envelope — never a guessed or configured value.
func (p *observingModelProvider) Model() string { return p.model }

func (p *observingModelProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return nil, fmt.Errorf("a resumed run never re-plans")
}

func (p *observingModelProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.acts++
	p.model = fmt.Sprintf("model-%d", p.acts) // the reply envelope's model field, observed
	return "done: " + step, nil
}

// resumeRecord builds a session record with one completed step and two
// remaining steps: the resumed run re-runs "step two" and "step three".
func resumeRecord(id string) session.Record {
	return session.Record{
		SessionID:     id,
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "observing-model",
		Plan:          []string{"step one", "step two", "step three"},
		Results:       []string{"step one => done: step one"},
		LastCompleted: 0,
		Status:        session.StatusCancelled,
	}
}

// TestResumeReportCarriesObservedModel pins S6 (resume model provenance): a
// resumed run against a model-observing provider carries on its report the
// model identity its own re-run observed from the reply envelopes — the most
// recent observation, exactly like the fresh run — and Render gains the one
// additive "model:" line right after the provider line.
func TestResumeReportCarriesObservedModel(t *testing.T) {
	p := &observingModelProvider{}
	rep, err := Resume(context.Background(), resumeRecord("pip-resume-model"), p, StubResolver{}, nil, nil, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if rep.Model != "model-2" {
		t.Errorf("Report.Model = %q, want %q (the model observed in the re-run's most recent reply envelope)", rep.Model, "model-2")
	}
	if !strings.Contains(rep.Render(), "provider: observing-model\nmodel: model-2\n") {
		t.Errorf("Render() does not carry the additive model line after the provider line:\n%s", rep.Render())
	}
	if rep.Resumed != "pip-resume-model" {
		t.Errorf("Report.Resumed = %q, want %q (the resumed marker is unchanged)", rep.Resumed, "pip-resume-model")
	}
}

// resumeFailingModelProvider observes a model identity on its first re-run
// step and fails the second: the observed provenance must survive the
// failure path — a resumed run that fails after observing a reply still
// proves which model answered, exactly like the fresh run's failure path.
type resumeFailingModelProvider struct {
	observingModelProvider
}

func (p *resumeFailingModelProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	if step == "step three" {
		return "", fmt.Errorf("boom")
	}
	p.acts++
	p.model = fmt.Sprintf("model-%d", p.acts)
	return "done: " + step, nil
}

// TestResumeReportModelOnActFailureAfterObservation pins the act-path parity
// with the fresh run (TestReportModelOnFailurePath): a resumed run that
// fails a re-run step after an earlier re-run step observed a model carries
// that observation on the failure report, and the error text stays exactly
// as before.
func TestResumeReportModelOnActFailureAfterObservation(t *testing.T) {
	p := &resumeFailingModelProvider{}
	rep, err := Resume(context.Background(), resumeRecord("pip-resume-model-fail"), p, StubResolver{}, nil, nil, nil, TrustVerify{})
	if err == nil {
		t.Fatal("Resume with a failing re-run step: expected error, got nil")
	}
	if !strings.HasPrefix(err.Error(), "act ") {
		t.Errorf("error text changed: %q", err.Error())
	}
	if rep.Model != "model-1" {
		t.Errorf("failed resumed run Report.Model = %q, want %q (the model observed before the failure)", rep.Model, "model-1")
	}
}

// TestResumeNoModelProviderRendersByteIdentical pins the additive contract
// on resume: a provider without a model concept (stub, echo, commands)
// exposes none — the resumed report carries no model and Render stays
// byte-identical to a resumed report without model identity.
func TestResumeNoModelProviderRendersByteIdentical(t *testing.T) {
	rec := resumeRecord("pip-resume-nomodel")
	rec.Provider = "stub"
	rep, err := Resume(context.Background(), rec, StubProvider{}, StubResolver{}, nil, nil, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if rep.Model != "" {
		t.Errorf("stub resumed Report.Model = %q, want the honest empty state", rep.Model)
	}
	if strings.Contains(rep.Render(), "model:") {
		t.Errorf("no-model resumed report must not carry a model line:\n%s", rep.Render())
	}
}

// TestResumeCompletedRecordObservesNoModel pins the honest-none half on
// resume: a record with nothing left to re-run makes no provider call in
// the resumed run — no reply envelope is observed, so the report carries no
// model, never a stale or previous run's observation.
func TestResumeCompletedRecordObservesNoModel(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-resume-complete",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "observing-model",
		Plan:          []string{"step one", "step two"},
		Results:       []string{"step one => done: step one", "step two => done: step two"},
		LastCompleted: 1,
		Status:        session.StatusFailed,
	}
	p := &observingModelProvider{}
	rep, err := Resume(context.Background(), rec, p, StubResolver{}, nil, nil, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if p.acts != 0 {
		t.Errorf("provider Act called %d times, want 0 (nothing left to re-run)", p.acts)
	}
	if rep.Model != "" {
		t.Errorf("zero-rerun resumed Report.Model = %q, want the honest empty state (no reply observed in this run)", rep.Model)
	}
	if strings.Contains(rep.Render(), "model:") {
		t.Errorf("zero-rerun resumed report must not carry a model line:\n%s", rep.Render())
	}
}

// TestResumeRecordWithoutPlanFailsHonest pins A2 at the loop seam: resuming
// a record with no plan (a conversational record) is the named no-plan
// failure — no provider call, no record mutation, never a misleading
// "0 of 0 step(s)" success.
func TestResumeRecordWithoutPlanFailsHonest(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-resume-no-plan",
		Repo:          fixtureRepo,
		Prompt:        "hola",
		Provider:      "observing-model",
		LastCompleted: -1,
		Status:        session.StatusFailed,
		Messages: []session.Message{
			{Role: "user", Text: "hola"},
			{Role: "assistant", Text: "Hola."},
		},
	}
	dir := t.TempDir()
	st := session.NewStore(dir)
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save record: %v", err)
	}
	p := &observingModelProvider{}
	_, err := Resume(context.Background(), rec, p, StubResolver{}, nil, st, nil, TrustVerify{})
	if err == nil {
		t.Fatal("Resume of a record with no plan must fail honestly, got nil error")
	}
	if !errors.Is(err, session.ErrSessionNoPlan) {
		t.Errorf("error = %v, want the named session.ErrSessionNoPlan", err)
	}
	if p.acts != 0 {
		t.Errorf("provider Act called %d times, want 0", p.acts)
	}
	after, err := st.Load(rec.SessionID)
	if err != nil {
		t.Fatalf("Load after refused resume: %v", err)
	}
	if !reflect.DeepEqual(after, rec) {
		t.Errorf("the refused resume mutated the record:\n got = %+v\nwant = %+v", after, rec)
	}
}

// TestResumeGatedCarriesNoModel pins the gated resume mirror: the gated
// wiring speaks no provider (nil), so the resumed report carries no model —
// the honest empty state, never an invented value.
func TestResumeGatedCarriesNoModel(t *testing.T) {
	rec := resumeRecord("pip-resume-gated-model")
	rec.Provider = "commands"
	guard := &allowGuard{decision: "allow"}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner}
	rep, err := ResumeGated(context.Background(), rec, StubResolver{}, ex, nil, nil, nil, TrustVerify{})
	if err != nil {
		t.Fatalf("ResumeGated: %v", err)
	}
	if rep.Model != "" {
		t.Errorf("gated resumed Report.Model = %q, want the honest empty state", rep.Model)
	}
	if strings.Contains(rep.Render(), "model:") {
		t.Errorf("gated resumed report must not carry a model line:\n%s", rep.Render())
	}
}
