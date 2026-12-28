package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/session"
)

const fixtureRepo = "testdata/fixture-repo"

func TestRunEndToEndOnFixtureRepo(t *testing.T) {
	rep, err := Run(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Provider != "stub" {
		t.Errorf("Provider = %q, want %q", rep.Provider, "stub")
	}
	if rep.Contract.Name != "fixture-repo" {
		t.Errorf("Contract.Name = %q, want %q", rep.Contract.Name, "fixture-repo")
	}
	if len(rep.Contract.Tasks) == 0 {
		t.Error("Contract.Tasks is empty; fixture repo has one task")
	}
	if len(rep.Plan) == 0 {
		t.Error("Plan is empty")
	}
	if len(rep.Results) != len(rep.Plan) {
		t.Errorf("len(Results) = %d, want %d (one result per plan step)", len(rep.Results), len(rep.Plan))
	}
	if !strings.Contains(rep.Render(), "add a greeting") {
		t.Errorf("Render() does not contain the prompt:\n%s", rep.Render())
	}
}

// TestRunOutputIsDeterministic pins the determinism contract: same input
// must produce byte-identical output.
func TestRunOutputIsDeterministic(t *testing.T) {
	a, err := Run(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{})
	if err != nil {
		t.Fatalf("Run (first): %v", err)
	}
	b, err := Run(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{})
	if err != nil {
		t.Fatalf("Run (second): %v", err)
	}
	if a.Render() != b.Render() {
		t.Errorf("output not byte-identical:\n--- first ---\n%s\n--- second ---\n%s", a.Render(), b.Render())
	}
}

// recordingProvider proves the loop reaches any provider only through the
// Provider interface: no provider-specific code is required by the loop.
type recordingProvider struct {
	plans int
	acts  int
}

func (p *recordingProvider) Name() string { return "recording" }

func (p *recordingProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	p.plans++
	return []string{"step one", "step two"}, nil
}

func (p *recordingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.acts++
	return "done: " + step, nil
}

func TestLoopTalksToProviderOnlyThroughInterface(t *testing.T) {
	p := &recordingProvider{}
	rep, err := Run(context.Background(), "any prompt", fixtureRepo, p, StubResolver{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if p.plans != 1 {
		t.Errorf("Plan called %d times, want 1", p.plans)
	}
	if p.acts != len(rep.Plan) {
		t.Errorf("Act called %d times, want %d (one per plan step)", p.acts, len(rep.Plan))
	}
	if rep.Provider != "recording" {
		t.Errorf("Report.Provider = %q, want %q", rep.Provider, "recording")
	}
}

func TestStubProviderIsDeterministic(t *testing.T) {
	c := Contract{Name: "fixture-repo", Tasks: []string{"t"}}
	p1, err := StubProvider{}.Plan(context.Background(), "prompt", c)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	p2, err := StubProvider{}.Plan(context.Background(), "prompt", c)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(p1) != len(p2) {
		t.Fatalf("Plan lengths differ: %d vs %d", len(p1), len(p2))
	}
	for i := range p1 {
		if p1[i] != p2[i] {
			t.Errorf("Plan step %d differs: %q vs %q", i, p1[i], p2[i])
		}
	}
	a1, err := StubProvider{}.Act(context.Background(), "prompt", "step")
	if err != nil {
		t.Fatalf("Act: %v", err)
	}
	a2, err := StubProvider{}.Act(context.Background(), "prompt", "step")
	if err != nil {
		t.Fatalf("Act: %v", err)
	}
	if a1 != a2 {
		t.Errorf("Act outputs differ: %q vs %q", a1, a2)
	}
}

func TestStubResolverReadsFixtureTask(t *testing.T) {
	c, err := StubResolver{}.Resolve(context.Background(), fixtureRepo)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if c.Name != "fixture-repo" {
		t.Errorf("Name = %q, want %q", c.Name, "fixture-repo")
	}
	if len(c.Tasks) != 1 || c.Tasks[0] != "add a greeting to the fixture" {
		t.Errorf("Tasks = %q, want [%q]", c.Tasks, "add a greeting to the fixture")
	}
}

func TestRunFailsOnMissingRepo(t *testing.T) {
	if _, err := Run(context.Background(), "p", "testdata/does-not-exist", StubProvider{}, StubResolver{}); err == nil {
		t.Fatal("Run on missing repo: expected error, got nil")
	}
}

// modelProvider exposes the model identity its transport observed (S3):
// the loop carries it on the report and Render gains one additive line.
type modelProvider struct {
	model string
}

func (p *modelProvider) Name() string { return "modelled" }

// Model implements the loop's model identity capability: the model
// observed in the transport replies — never a guessed or configured value.
func (p *modelProvider) Model() string { return p.model }

func (p *modelProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{"step one", "step two"}, nil
}

func (p *modelProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "done: " + step, nil
}

// TestReportCarriesObservedModel pins S3 (model identity): a provider
// that observed a model identity exposes it on the report, and Render
// gains one additive "model:" line — the audit can then prove which
// model served the run.
func TestReportCarriesObservedModel(t *testing.T) {
	rep, err := Run(context.Background(), "p", fixtureRepo, &modelProvider{model: "qwen4"}, StubResolver{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Model != "qwen4" {
		t.Errorf("Report.Model = %q, want %q (the observed model identity)", rep.Model, "qwen4")
	}
	if !strings.Contains(rep.Render(), "model: qwen4\n") {
		t.Errorf("Render() does not carry the additive model line:\n%s", rep.Render())
	}
}

// failingModelProvider fails on "step two": the observed model identity
// must survive the failure paths — a run that fails after planning still
// proves which model answered.
type failingModelProvider struct {
	modelProvider
}

func (p *failingModelProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	if step == "step two" {
		return "", fmt.Errorf("boom")
	}
	return "done: " + step, nil
}

func TestReportModelOnFailurePath(t *testing.T) {
	rep, err := Run(context.Background(), "p", fixtureRepo, &failingModelProvider{modelProvider{model: "qwen4"}}, StubResolver{})
	if err == nil {
		t.Fatal("Run with a failing step: expected error, got nil")
	}
	if rep.Model != "qwen4" {
		t.Errorf("failed run Report.Model = %q, want %q", rep.Model, "qwen4")
	}
}

// TestRenderNoModelIsByteIdentical pins the additive contract: a provider
// without a model concept (stub, echo, commands) exposes none — the report
// carries no model and Render stays byte-identical to a run without model
// identity (the no-model case is what existing consumers pin). The model
// line is purely additive: every pre-existing line keeps its meaning and
// position.
func TestRenderNoModelIsByteIdentical(t *testing.T) {
	rep, err := Run(context.Background(), "add a greeting", fixtureRepo, StubProvider{}, StubResolver{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if rep.Model != "" {
		t.Errorf("stub Report.Model = %q, want the honest empty state", rep.Model)
	}
	if _, ok := interface{}(StubProvider{}).(ModelReporter); ok {
		t.Error("StubProvider must not expose a model concept")
	}
	if strings.Contains(rep.Render(), "model:") {
		t.Errorf("no-model report must not carry a model line:\n%s", rep.Render())
	}
	// The modelled render differs from the no-model render only by the
	// additive line right after the provider line: the rest is
	// byte-identical.
	base := Report{
		Provider: "stub",
		Repo:     rep.Repo,
		Prompt:   rep.Prompt,
		Contract: rep.Contract,
		Plan:     rep.Plan,
		Results:  rep.Results,
	}
	plain := base.Render()
	base.Model = "qwen4"
	withModel := base.Render()
	want := strings.Replace(plain, "provider: stub\n", "provider: stub\nmodel: qwen4\n", 1)
	if withModel != want {
		t.Errorf("the model line must be additive with every other line unchanged:\n--- with model ---\n%s--- want ---\n%s", withModel, want)
	}
}

// failingProvider succeeds on every step except failOn, which it fails.
type failingProvider struct{ failOn string }

func (p failingProvider) Name() string { return "failing" }

func (p failingProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{"step one", "step two", "step three"}, nil
}

func (p failingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	if step == p.failOn {
		return "", fmt.Errorf("boom")
	}
	return "done: " + step, nil
}

// planFailingModelProvider observes a model identity in its Plan reply
// envelope and then fails Plan: the provider/model provenance already
// observed must survive the failure path — a run that fails at Plan still
// proves which provider was wired and which model answered.
type planFailingModelProvider struct {
	modelProvider
}

func (p *planFailingModelProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	p.model = "qwen4" // the reply envelope was parsed: the model is observed
	return nil, fmt.Errorf("plan envelope rejected")
}

// TestReportProvenanceOnPlanFailure pins the failure-path provenance rule:
// when the loop fails at Plan, the returned report carries the provider
// identity and the model the provider actually observed in its reply
// envelope — the provenance is never discarded with the bare report — and
// the error text stays exactly as before.
func TestReportProvenanceOnPlanFailure(t *testing.T) {
	rep, err := Run(context.Background(), "p", fixtureRepo, &planFailingModelProvider{}, StubResolver{})
	if err == nil {
		t.Fatal("Run with a failing Plan: expected error, got nil")
	}
	if !strings.HasPrefix(err.Error(), "plan: ") {
		t.Errorf("error text changed: %q", err.Error())
	}
	if rep.Provider != "modelled" {
		t.Errorf("failed Plan Report.Provider = %q, want %q", rep.Provider, "modelled")
	}
	if rep.Model != "qwen4" {
		t.Errorf("failed Plan Report.Model = %q, want %q (the model observed in the reply envelope)", rep.Model, "qwen4")
	}
}

// planFailingProvider fails Plan and exposes no model concept: the report
// still carries the provider identity, and the model stays the honest
// empty state.
type planFailingProvider struct{}

func (planFailingProvider) Name() string { return "planfail" }

func (planFailingProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return nil, fmt.Errorf("boom")
}

func (planFailingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "done: " + step, nil
}

// TestReportProvenanceOnPlanFailureWithoutModel pins the honest-none half
// of the rule: a provider without a model concept (or one that observed no
// model) fails Plan with the provider identity carried and no model — the
// report never guesses a model.
func TestReportProvenanceOnPlanFailureWithoutModel(t *testing.T) {
	rep, err := Run(context.Background(), "p", fixtureRepo, planFailingProvider{}, StubResolver{})
	if err == nil {
		t.Fatal("Run with a failing Plan: expected error, got nil")
	}
	if rep.Provider != "planfail" {
		t.Errorf("failed Plan Report.Provider = %q, want %q", rep.Provider, "planfail")
	}
	if rep.Model != "" {
		t.Errorf("failed Plan Report.Model = %q, want the honest empty state", rep.Model)
	}
}

// failingResolver fails every contract resolution.
type failingResolver struct{}

func (failingResolver) Resolve(ctx context.Context, repoPath string) (Contract, error) {
	return Contract{}, fmt.Errorf("no contract here")
}

// TestReportProvenanceOnResolveFailure pins the pre-call failure rule: a
// resolve failure carries the provider identity, and no model — no provider
// call was made in this run, so no reply envelope was observed, and a
// shared provider instance's earlier observation belongs to another run,
// never to this report.
func TestReportProvenanceOnResolveFailure(t *testing.T) {
	rep, err := Run(context.Background(), "p", fixtureRepo, &modelProvider{model: "qwen4"}, failingResolver{})
	if err == nil {
		t.Fatal("Run with a failing resolver: expected error, got nil")
	}
	if !strings.HasPrefix(err.Error(), "resolve contract: ") {
		t.Errorf("error text changed: %q", err.Error())
	}
	if rep.Provider != "modelled" {
		t.Errorf("resolve failure Report.Provider = %q, want %q", rep.Provider, "modelled")
	}
	if rep.Model != "" {
		t.Errorf("resolve failure Report.Model = %q, want the honest empty state (no reply observed in this run)", rep.Model)
	}
}

// TestReportProvenanceOnTrustFailure pins the same pre-call rule on the
// trust gate: a fail-closed trust verification stops the run before any
// provider call, and the report carries the provider identity with no
// model.
func TestReportProvenanceOnTrustFailure(t *testing.T) {
	manifest := writeManifestFile(t, t.TempDir())
	a := &fakeTrustAdapter{err: fmt.Errorf("verify failed")}
	rep, err := RunEventsPersisted(context.Background(), "p", fixtureRepo, &modelProvider{model: "qwen4"}, StubResolver{}, nil, nil, "", nil, TrustVerify{Adapter: a, Manifest: manifest})
	if err == nil {
		t.Fatal("Run with a failing trust adapter: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "trust verify") {
		t.Errorf("error text changed: %q", err.Error())
	}
	if a.calls != 1 {
		t.Errorf("trust Verify called %d times, want 1", a.calls)
	}
	if rep.Provider != "modelled" {
		t.Errorf("trust failure Report.Provider = %q, want %q", rep.Provider, "modelled")
	}
	if rep.Model != "" {
		t.Errorf("trust failure Report.Model = %q, want the honest empty state (no reply observed in this run)", rep.Model)
	}
}

// TestResumeFailureReportCarriesProvenance pins the resume mirror of the
// rule: a resumed run that fails before any re-run step (an inconsistent
// record) still carries the provider identity on the report — the
// provenance is never discarded with the bare report — and no model, no
// reply envelope having been observed in the resumed run.
func TestResumeFailureReportCarriesProvenance(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-bad-provenance",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "recorded-provider",
		Plan:          []string{"step one", "step two"},
		LastCompleted: 5,
		Results:       []string{"a", "b", "c", "d", "e", "f"},
	}
	p := &modelProvider{model: "qwen4"}
	rep, err := Resume(context.Background(), rec, p, StubResolver{}, nil, nil, nil, TrustVerify{})
	if err == nil {
		t.Fatal("Resume with an inconsistent record: expected error, got nil")
	}
	if rep.Provider != "modelled" {
		t.Errorf("resumed failure Report.Provider = %q, want %q", rep.Provider, "modelled")
	}
	if rep.Model != "" {
		t.Errorf("resumed failure Report.Model = %q, want the honest empty state", rep.Model)
	}
}

// TestResumeGatedFailureReportCarriesRecordedProvider pins the gated
// resume mirror: the gated wiring speaks no provider, so the session's
// recorded provider identity is the honest provenance carried on the
// failure report — never discarded, never invented.
func TestResumeGatedFailureReportCarriesRecordedProvider(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-bad-provenance-gated",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "recorded-provider",
		Plan:          []string{"step one", "step two"},
		LastCompleted: 5,
		Results:       []string{"a", "b", "c", "d", "e", "f"},
	}
	rep, err := ResumeGated(context.Background(), rec, StubResolver{}, nil, nil, nil, nil, TrustVerify{})
	if err == nil {
		t.Fatal("ResumeGated with an inconsistent record: expected error, got nil")
	}
	if rep.Provider != "recorded-provider" {
		t.Errorf("gated resumed failure Report.Provider = %q, want %q", rep.Provider, "recorded-provider")
	}
	if rep.Model != "" {
		t.Errorf("gated resumed failure Report.Model = %q, want the honest empty state", rep.Model)
	}
}

// TestResumeResolveFailureReportCarriesProvenance pins the resume resolve
// mirror: a resumed run whose contract resolution fails carries the
// provider identity and no model — no provider call was made in the
// resumed run.
func TestResumeResolveFailureReportCarriesProvenance(t *testing.T) {
	rec := session.Record{
		SessionID:     "pip-resolve-bad",
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      "recorded-provider",
		Plan:          []string{"step one"},
		LastCompleted: -1,
	}
	rep, err := Resume(context.Background(), rec, &modelProvider{model: "qwen4"}, failingResolver{}, nil, nil, nil, TrustVerify{})
	if err == nil {
		t.Fatal("Resume with a failing resolver: expected error, got nil")
	}
	if rep.Provider != "modelled" {
		t.Errorf("resumed resolve failure Report.Provider = %q, want %q", rep.Provider, "modelled")
	}
	if rep.Model != "" {
		t.Errorf("resumed resolve failure Report.Model = %q, want the honest empty state", rep.Model)
	}
}

// TestRunPreservesCompletedStepsOnFailure pins the single-loop handoff: the
// non-gated Run preserves
// completed steps on failure — the report carries the observations of the
// steps that ran plus the failure; completed progress is never discarded.
func TestRunPreservesCompletedStepsOnFailure(t *testing.T) {
	rep, err := Run(context.Background(), "p", fixtureRepo, failingProvider{failOn: "step two"}, StubResolver{})
	if err == nil {
		t.Fatal("Run with a failing later step: expected error, got nil")
	}
	joined := strings.Join(rep.Results, "\n")
	if !strings.Contains(joined, "step one => done: step one") {
		t.Errorf("report lost the completed step:\nResults = %q\nerr = %v", rep.Results, err)
	}
	if !strings.Contains(joined, "step two") {
		t.Errorf("report does not carry the failure:\nResults = %q\nerr = %v", rep.Results, err)
	}
}
