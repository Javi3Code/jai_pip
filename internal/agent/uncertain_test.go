package agent

// Tests for the uncertain-proposal classification (wave 7, S3): a proposal
// whose guard verdict is a fail-closed / unjudgeable rule, or whose verdict
// the pipeline cannot classify, is denied + verified:false + uncertain:true
// with a question naming what the owner can do. A plain named-rule denial
// stays uncertain:false with no question. Uncertain proposals are never
// executed and never verified.

import (
	"context"
	"errors"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust"
)

// recordingShell delegates to a ShellExecutor while recording every
// command it was asked to execute, so the test observes both the real exit
// observation of the allowed case and the zero executions of denied cases.
type recordingShell struct {
	ex   Executor
	cmds []string
}

func (r *recordingShell) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	r.cmds = append(r.cmds, cmdline)
	return r.ex.Execute(ctx, cmdline, attrs)
}

type verdictGuard struct {
	verdict faust.GuardVerdict
	err     error
	calls   int
}

func (g *verdictGuard) Verdict(ctx context.Context, cmdline string) (faust.GuardVerdict, error) {
	g.calls++
	if g.err != nil {
		return faust.GuardVerdict{}, g.err
	}
	return g.verdict, nil
}

func TestUncertainClassificationPerVerdictKind(t *testing.T) {
	namedDeny := faust.GuardVerdict{
		Stage:    "pre-tool",
		Decision: "deny",
		Violations: []faust.Violation{{
			Code:   "deny_path",
			Rule:   "deny_paths[0]",
			Reason: "this path is denied",
		}},
	}
	unjudgeable := faust.GuardVerdict{
		Stage:    "pre-tool",
		Decision: "deny",
		Violations: []faust.Violation{{
			Code:   "unjudgeable_quoted_construct",
			Rule:   "unjudgeable_quoted_construct",
			Reason: "the lexical gate cannot judge this construct",
		}},
	}
	unclassifiedDecision := faust.GuardVerdict{
		Stage:    "pre-tool",
		Decision: "maybe",
	}
	unclassifiedDenyNoRule := faust.GuardVerdict{
		Stage:    "pre-tool",
		Decision: "deny",
	}

	cases := []struct {
		name          string
		guard         Guard
		wantPhase     string
		wantVerified  bool
		wantUncertain bool
	}{
		{
			name:          "plain named deny rule",
			guard:         &verdictGuard{verdict: namedDeny},
			wantPhase:     CardPhaseDenied,
			wantVerified:  false,
			wantUncertain: false,
		},
		{
			name:          "unjudgeable rule",
			guard:         &verdictGuard{verdict: unjudgeable},
			wantPhase:     CardPhaseDenied,
			wantVerified:  false,
			wantUncertain: true,
		},
		{
			name:          "fail-closed guard error",
			guard:         &verdictGuard{err: errors.New("faust exit 2: invalid config")},
			wantPhase:     CardPhaseDenied,
			wantVerified:  false,
			wantUncertain: true,
		},
		{
			name:          "unclassified verdict decision",
			guard:         &verdictGuard{verdict: unclassifiedDecision},
			wantPhase:     CardPhaseDenied,
			wantVerified:  false,
			wantUncertain: true,
		},
		{
			name:          "deny verdict with no named rule",
			guard:         &verdictGuard{verdict: unclassifiedDenyNoRule},
			wantPhase:     CardPhaseDenied,
			wantVerified:  false,
			wantUncertain: true,
		},
		{
			name:          "allowed verdict",
			guard:         &verdictGuard{verdict: faust.GuardVerdict{Stage: "pre-tool", Decision: "allow"}},
			wantPhase:     CardPhaseExecuted,
			wantVerified:  true,
			wantUncertain: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo tested", "done"}}
			inner := &recordingShell{ex: ShellExecutor{Dir: fixtureRepo}}
			ex := GatedExecutor{Guard: tc.guard, Inner: inner}
			rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
			if err != nil {
				t.Fatalf("RunGatedConversational: %v", err)
			}
			if len(rep.Cards) != 1 {
				t.Fatalf("Cards = %+v, want one card", rep.Cards)
			}
			c := rep.Cards[0]
			if c.Phase != tc.wantPhase {
				t.Errorf("Phase = %q, want %q", c.Phase, tc.wantPhase)
			}
			if c.Verified != tc.wantVerified {
				t.Errorf("Verified = %v, want %v", c.Verified, tc.wantVerified)
			}
			if c.Uncertain != tc.wantUncertain {
				t.Errorf("Uncertain = %v, want %v", c.Uncertain, tc.wantUncertain)
			}
			if tc.wantUncertain {
				if len(inner.cmds) != 0 {
					t.Errorf("uncertain proposal executed %d command(s), want 0", len(inner.cmds))
				}
				if c.ExitCode != nil || c.Output != "" {
					t.Errorf("uncertain card carries exitCode %v / output %q, want neither", c.ExitCode, c.Output)
				}
				if c.Question == "" {
					t.Error("Question is empty, want what the owner can do")
				}
				for _, want := range []string{"reformulate", "yourself"} {
					if !containsFold(c.Question, want) {
						t.Errorf("Question = %q, want it to name %q", c.Question, want)
					}
				}
			} else if c.Question != "" {
				t.Errorf("Question = %q, want empty when the card is not uncertain", c.Question)
			}
		})
	}
}

func TestUncertainCardPersistsAndCopiesToSessionCard(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo tested", "done"}}
	inner := &scriptedExecutor{}
	guard := &verdictGuard{err: errors.New("guard transport down")}
	ex := GatedExecutor{Guard: guard, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	sc := toSessionCard(rep.Cards[0])
	if !sc.Uncertain || sc.Question == "" {
		t.Errorf("session card = %+v, want Uncertain true with a Question", sc)
	}
}

func containsFold(s, sub string) bool {
	return len(s) >= len(sub) && (indexFold(s, sub) >= 0)
}

func indexFold(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := 0; j < len(sub); j++ {
			a, b := s[i+j], sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
