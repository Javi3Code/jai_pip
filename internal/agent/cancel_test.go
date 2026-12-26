package agent

// Tests for the cancellation contract (S1): a cancelled run stops at the
// next step boundary or kills the current step through ctx, and surfaces
// the named cancellation error (ErrCancelled) through the existing failure
// paths — completed steps are preserved, and a cancelled run never reports
// success. Hermetic: the fake provider pattern of agent_test.go, no signals,
// no processes, no machine state.

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// cancelDuringStepProvider cancels the run context while its first step
// acts (the signal analogue: the cancellation arrives mid-step) but the
// step itself completes — the loop must then stop at the next step boundary.
type cancelDuringStepProvider struct {
	cancel context.CancelFunc
	acts   int
}

func (p *cancelDuringStepProvider) Name() string { return "cancel-during-step" }

func (p *cancelDuringStepProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{"step one", "step two", "step three"}, nil
}

func (p *cancelDuringStepProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.acts++
	if step == "step one" {
		p.cancel() // the cancellation arrives while this step runs
	}
	return "done: " + step, nil
}

// TestRunCancelStopsAtStepBoundaryPreservingCompletedSteps pins S1's
// boundary rule: when the run context is cancelled, the loop stops before
// starting the next step, the completed steps are preserved (the report
// carries the observations of the steps that ran), and the run fails with
// the named cancellation error — never a silent success.
func TestRunCancelStopsAtStepBoundaryPreservingCompletedSteps(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &cancelDuringStepProvider{cancel: cancel}
	rep, err := Run(ctx, "p", fixtureRepo, p, StubResolver{})
	if err == nil {
		t.Fatal("cancelled run: expected error, got nil (never a silent success)")
	}
	if !errors.Is(err, ErrCancelled) {
		t.Errorf("error = %v, want it to wrap the named ErrCancelled", err)
	}
	if p.acts != 1 {
		t.Errorf("Act called %d times, want 1 (the loop must stop at the step boundary, not run step two/three)", p.acts)
	}
	if len(rep.Results) != 1 {
		t.Fatalf("len(Results) = %d, want 1 (completed progress is never discarded): %q", len(rep.Results), rep.Results)
	}
	if !strings.Contains(rep.Results[0], "step one => done: step one") {
		t.Errorf("the completed step was lost from the report: %q", rep.Results[0])
	}
	if strings.Contains(strings.Join(rep.Results, "\n"), "step two") {
		t.Errorf("a step after the cancellation ran: %q", rep.Results)
	}
}

// blockingProvider blocks every Act until the run context is cancelled or
// release closes — the fake executor analogue of a running child process
// that ctx kills.
type blockingProvider struct {
	entered chan string
	release chan struct{}
}

func (p *blockingProvider) Name() string { return "blocking" }

func (p *blockingProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{"step one", "step two"}, nil
}

func (p *blockingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	select {
	case p.entered <- step:
	default:
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.release:
		return "done: " + step, nil
	}
}

// TestRunCancelKillsCurrentStepWithNamedError pins S1's kill rule: when the
// cancellation arrives while a step runs, the current step is killed through
// ctx and the run fails with the named cancellation error; the completed
// steps are preserved and the killed step is reported as failed with the
// named error.
func TestRunCancelKillsCurrentStepWithNamedError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &blockingProvider{entered: make(chan string, 4), release: make(chan struct{})}
	defer close(p.release)

	type runResult struct {
		rep Report
		err error
	}
	done := make(chan runResult, 1)
	go func() {
		rep, err := Run(ctx, "p", fixtureRepo, p, StubResolver{})
		done <- runResult{rep, err}
	}()

	// Wait until the run is inside the first step, then cancel it.
	select {
	case step := <-p.entered:
		if step != "step one" {
			t.Fatalf("run entered step %q, want step one", step)
		}
	case <-done:
		t.Fatal("the run finished before the cancellation arrived")
	}
	cancel()

	res := <-done
	if res.err == nil {
		t.Fatal("cancelled run: expected error, got nil (never a silent success)")
	}
	if !errors.Is(res.err, ErrCancelled) {
		t.Errorf("error = %v, want it to wrap the named ErrCancelled", res.err)
	}
	joined := strings.Join(res.rep.Results, "\n")
	if !strings.Contains(joined, "step one => failed: run cancelled") {
		t.Errorf("the killed step is not reported as failed with the named error:\nResults = %q", res.rep.Results)
	}
}

// TestRunPreCancelledContextStopsBeforeFirstStep pins the boundary rule at
// the first step: a context cancelled before the act phase starts stops the
// loop before any step runs — no step is proposed or executed, no result is
// invented, and the run fails with the named cancellation error.
func TestRunPreCancelledContextStopsBeforeFirstStep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := &cancelDuringStepProvider{cancel: cancel}
	rep, err := Run(ctx, "p", fixtureRepo, p, StubResolver{})
	if err == nil {
		t.Fatal("pre-cancelled run: expected error, got nil (never a silent success)")
	}
	if !errors.Is(err, ErrCancelled) {
		t.Errorf("error = %v, want it to wrap the named ErrCancelled", err)
	}
	if p.acts != 0 {
		t.Errorf("Act called %d times, want 0 (no step may run after cancellation)", p.acts)
	}
	if len(rep.Results) != 0 {
		t.Errorf("Results = %q, want empty (no step ran)", rep.Results)
	}
}

// TestRunNonCancellationFailureKeepsItsError pins the preservation rule for
// the failure paths the cancellation mapping must not touch: an ordinary
// step failure still surfaces its own error, unchanged.
func TestRunNonCancellationFailureKeepsItsError(t *testing.T) {
	_, err := Run(context.Background(), "p", fixtureRepo, failingProvider{failOn: "step two"}, StubResolver{})
	if err == nil {
		t.Fatal("failing step: expected error, got nil")
	}
	if errors.Is(err, ErrCancelled) {
		t.Errorf("an ordinary failure was mapped to ErrCancelled: %v", err)
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("error does not carry the original failure: %v", err)
	}
}
