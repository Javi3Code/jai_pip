package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"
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

// TestRunOutputIsDeterministic pins the S1 exit criterion: same input must
// produce byte-identical output.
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

// TestRunPreservesCompletedStepsOnFailure pins the folded-in T1 handoff
// (R2-DUP-LOOP / R4-partial-progress-lost): the non-gated Run preserves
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
