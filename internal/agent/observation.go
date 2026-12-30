package agent

// Honest turn cards (wave 6, S1/S2): the structured record of what was
// proposed and what came out, derived from the agent's REAL steps — the
// guard verdict (GatedExecutor, internal/agent/faust.go), the shell/sandbox
// observation (ShellExecutor, SandboxExecutor) and the conversational
// proposal loop (conversation.go) — never parsed from the prose of the
// messages.
//
// The structured observation of one step travels through a per-step context
// sink (the same per-run context pattern as WithMemoryContext and
// WithModelObservation): the executors the loop drives write what they
// really observed — the guard verdict and the execution result — and the
// conversational loop reads it back to build the card. The sink is additive
// and behavior-neutral: an executor invoked without a sink (direct callers,
// the plan/act loop) records nothing and behaves byte-identically.
//
// Honesty rules (pinned by tests):
//   - Verified is true ONLY when the guard allowed, the command really ran
//     and exited 0 — never for a proposal, a denial, a failure or an
//     unknown outcome.
//   - A proposal that was not executed is Phase "proposed" with
//     Verified false.
//   - A guard denial (or a fail-closed guard error) is Phase "denied" with
//     Reason naming the rule, Verified false and no output/exit code.
//   - A non-zero exit or a sandbox failure is Phase "failed" with ExitCode
//     when known and Verified false.
//   - An unknown or ambiguous outcome is never Verified.
//   - Output is bounded: a long output is truncated with a visible marker
//     naming the real total (MaxCardOutputBytes).

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/redact"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// The honest card phases of the pinned contract (wave 6).
const (
	// CardPhaseProposed is a proposal that was not executed (for example a
	// proposal beyond the proposal bound, or a step handed to a seam with
	// no guard verdict).
	CardPhaseProposed = "proposed"
	// CardPhaseExecuted is a command the guard allowed and that really ran.
	CardPhaseExecuted = "executed"
	// CardPhaseDenied is a command the guard denied (or failed closed on);
	// the reason names the rule.
	CardPhaseDenied = "denied"
	// CardPhaseFailed is a command that ran and exited non-zero, or whose
	// sandbox failed; the exit code rides when known.
	CardPhaseFailed = "failed"
)

// MaxCardOutputBytes bounds the output carried by one turn card: the
// observation the model reads is bounded by the executor's ingestion bound
// (1 MiB), but a card is a UI artifact — 4 KiB carries the useful head of
// any command's output, and a longer output is truncated honestly with a
// visible marker naming the real total, never cut silently.
const MaxCardOutputBytes = 4096

// TurnCard is one honest turn card (wave 6, S1/S2): what was proposed and
// what came out. It is the loop's live form of the durable session.Card —
// the record converts between the two at the record boundary, the same way
// Message converts to session.Message.
type TurnCard struct {
	// Command is the command line that was proposed.
	Command string
	// Phase is the honest phase: proposed|executed|denied|failed.
	Phase string
	// Verified is true ONLY when the guard allowed, the command really ran
	// and exited 0 — never for a proposal, a denial, a failure or an
	// unknown outcome.
	Verified bool
	// ExitCode is the observed exit code when known; nil when unknown.
	ExitCode *int
	// Output is the observed output, bounded with a visible truncation
	// marker when long; empty when nothing ran.
	Output string
	// Reason names the guard rule on a denial, the failure on a failed card
	// or why an outcome is unverified; empty for a verified execution.
	Reason string
	// Uncertain marks a denial the guard could not judge safely (a
	// fail-closed / unjudgeable rule, or a verdict the pipeline could not
	// classify): the proposal is denied and never executed or verified, and
	// Question names what the owner can do. A plain named-rule denial keeps
	// Uncertain false with no Question.
	Uncertain bool
	// Question names what the owner can do for an uncertain denial
	// (reformulate the command or run it themselves); empty when Uncertain
	// is false.
	Question string
}

// guardOutcome is the guard verdict recorded for one step.
type guardOutcome int

const (
	// guardUnseen: no guard verdict was recorded (a non-gated act seam).
	guardUnseen guardOutcome = iota
	// guardAllowed: the guard served the allow verdict.
	guardAllowed
	// guardDenied: the guard served a deny verdict; the command did not run.
	guardDenied
	// guardFailed: the guard failed — fail-closed, treated as a denial; the
	// command did not run.
	guardFailed
)

// execRecord is the structured execution observation the shell and sandbox
// executors record: whether the command really ran, its exit code when
// known, whether the attempt failed, and the output observed. The zero
// value is "no observation recorded".
type execRecord struct {
	// seen reports whether an execution observation was recorded at all.
	seen bool
	// ran reports whether the command really ran to a result.
	ran bool
	// exitCode is the observed exit code when known; nil when unknown.
	exitCode *int
	// failed reports a failure (non-zero exit, sandbox failure, refusal
	// before any spawn).
	failed bool
	// reason names the failure; empty on success.
	reason string
	// output is the observed output (unbounded here — the card bounds it).
	output string
}

// stepObservation is the per-step structured observation sink carried in
// the step's context: the guard verdict plus the execution record the
// executors the loop drives report. It is safe for concurrent use.
type stepObservation struct {
	mu          sync.Mutex
	guard       guardOutcome
	guardReason string
	exec        execRecord
}

// stepObservationKey is the private context key carrying a step's
// structured observation sink.
type stepObservationKey struct{}

// withStepObservation attaches a fresh structured observation sink for one
// step: the conversational loop wraps the step's call context with it, the
// gated executor and the inner executors record what they really observed
// into it, and the loop reads it back to build the honest card. A step
// without a sink (direct executor callers, the plan/act loop) records
// nothing — behavior byte-identical.
func withStepObservation(ctx context.Context) (context.Context, *stepObservation) {
	obs := &stepObservation{}
	return context.WithValue(ctx, stepObservationKey{}, obs), obs
}

// stepObservationFrom returns the step observation sink carried by ctx, or
// nil when ctx carries none.
func stepObservationFrom(ctx context.Context) *stepObservation {
	if ctx == nil {
		return nil
	}
	obs, _ := ctx.Value(stepObservationKey{}).(*stepObservation)
	return obs
}

// recordGuardAllowed records the guard's allow verdict for this step.
func recordGuardAllowed(ctx context.Context) {
	if obs := stepObservationFrom(ctx); obs != nil {
		obs.mu.Lock()
		obs.guard = guardAllowed
		obs.guardReason = ""
		obs.mu.Unlock()
	}
}

// recordGuardDenied records the guard's deny verdict (or its fail-closed
// error) for this step, with the reason naming the rule. uncertain marks a
// fail-closed / unjudgeable rule or an unclassifiable verdict, which the
// card renders as an uncertain question for the owner; a plain named-rule
// denial stays certain.
func recordGuardDenied(ctx context.Context, reason string, uncertain bool) {
	if obs := stepObservationFrom(ctx); obs != nil {
		obs.mu.Lock()
		if uncertain {
			obs.guard = guardFailed
		} else {
			obs.guard = guardDenied
		}
		obs.guardReason = reason
		obs.mu.Unlock()
	}
}

// recordExecResult records the executor's structured observation for this
// step: what really happened to the command.
func recordExecResult(ctx context.Context, res execRecord) {
	if obs := stepObservationFrom(ctx); obs != nil {
		obs.mu.Lock()
		obs.exec = res
		obs.mu.Unlock()
	}
}

// observationSnapshot is a consistent copy of one step's observation.
type observationSnapshot struct {
	guard       guardOutcome
	guardReason string
	exec        execRecord
}

// snapshot returns a consistent copy of the step's observation; a nil sink
// yields the zero snapshot (no guard verdict, no execution observation).
func (o *stepObservation) snapshot() observationSnapshot {
	if o == nil {
		return observationSnapshot{}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return observationSnapshot{guard: o.guard, guardReason: o.guardReason, exec: o.exec}
}

// exitCodePtr returns a pointer to a copy of code.
func exitCodePtr(code int) *int { return &code }

// buildTurnCard derives one honest card from the step's structured
// observation, the act seam's returned output and its error. The rules are
// the pinned honesty rules of the contract:
//
//   - a guard denial (or a fail-closed guard error) is denied, verified
//     false, the reason naming the rule, no output and no exit code;
//   - with the guard's allow verdict the execution observation decides: a
//     failure (non-zero exit, sandbox failure, refused spawn) is failed with
//     the exit code when known; only an observed run that exited 0 is
//     executed/verified;
//   - a guard allow with no execution observation is never verified (the
//     exit status was never observed);
//   - a step with no guard verdict at all (a non-gated act seam) is
//     proposed/verified:false when the seam reports no failure — nothing was
//     guarded and nothing really ran — and failed when the seam errored;
//   - a nil observation (the proposal never reached the act seam) is
//     proposed/verified:false.
func buildTurnCard(cmd string, snap observationSnapshot, actOut string, actErr error) (card TurnCard) {
	// Audit redaction (wave 7, S2): every string field of the card — the
	// command, the output and the reason/question — is redacted before the
	// card is stored or rendered on the wire, with the visible marker; a
	// non-secret value stays byte-identical. This covers both the live
	// report card and the persisted session card copied from it.
	safeCmd, _ := redact.Redact(cmd)
	card = TurnCard{Command: safeCmd}
	defer func() {
		if card.Output != "" {
			card.Output, _ = redact.Redact(card.Output)
		}
		if card.Reason != "" {
			card.Reason, _ = redact.Redact(card.Reason)
		}
		if card.Question != "" {
			card.Question, _ = redact.Redact(card.Question)
		}
	}()
	switch snap.guard {
	case guardDenied:
		card.Phase = CardPhaseDenied
		card.Verified = false
		card.Reason = snap.guardReason
		if card.Reason == "" {
			card.Reason = fmt.Sprintf("guard did not allow the command (%s)", safeCmd)
		}
		return card
	case guardFailed:
		card.Phase = CardPhaseDenied
		card.Verified = false
		card.Reason = snap.guardReason
		if card.Reason == "" {
			card.Reason = fmt.Sprintf("guard did not allow the command (%s)", safeCmd)
		}
		// Ask, don't guess (wave 7, S3): a fail-closed / unjudgeable rule or
		// an unclassifiable verdict is never a plain denial — the owner is
		// asked what to do. The proposal never executed and is never
		// verified.
		card.Uncertain = true
		card.Question = uncertainQuestion(safeCmd)
		return card
	case guardAllowed:
		res := snap.exec
		if res.seen {
			card.Output = truncateCardOutput(res.output)
			if res.exitCode != nil {
				card.ExitCode = exitCodePtr(*res.exitCode)
			}
			if res.failed || actErr != nil {
				card.Phase = CardPhaseFailed
				card.Verified = false
				card.Reason = res.reason
				if card.Reason == "" && actErr != nil {
					card.Reason = actErr.Error()
				}
				if card.Reason == "" {
					card.Reason = fmt.Sprintf("execution failed (%s)", safeCmd)
				}
				return card
			}
			if res.ran && res.exitCode != nil && *res.exitCode == 0 {
				card.Phase = CardPhaseExecuted
				card.Verified = true
				return card
			}
			// Guard allowed, no observed zero exit: never a verified pass.
			card.Phase = CardPhaseExecuted
			card.Verified = false
			card.Reason = "execution exit status not observed: outcome not verified"
			return card
		}
		// Guard allowed, no execution observation recorded by the executor:
		// the exit status was never observed — never verified.
		if actErr != nil {
			card.Phase = CardPhaseFailed
			card.Verified = false
			card.Output = truncateCardOutput(actOut)
			card.Reason = actErr.Error()
			return card
		}
		card.Phase = CardPhaseExecuted
		card.Verified = false
		card.Output = truncateCardOutput(actOut)
		card.Reason = "execution observation missing: outcome not verified"
		return card
	default:
		// No guard verdict was recorded: the act seam is not the guard gate
		// (the provider's Act, a stub) — nothing was guarded and nothing
		// really ran. A seam error is an honest failure; a seam success is
		// still only a proposal, never a verified execution.
		if actErr != nil {
			card.Phase = CardPhaseFailed
			card.Verified = false
			card.Reason = actErr.Error()
			return card
		}
		card.Phase = CardPhaseProposed
		card.Verified = false
		card.Reason = "no guard verdict recorded: the step did not run through the guard gate — not verified"
		return card
	}
}

// truncateCardOutput bounds one card's output honestly: output within
// MaxCardOutputBytes is returned verbatim; a longer output is cut at a rune
// boundary and marked with the real total byte count, so the truncation is
// visible and never silent.
func truncateCardOutput(s string) string {
	if len(s) <= MaxCardOutputBytes {
		return s
	}
	cut := MaxCardOutputBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + fmt.Sprintf("\n… [output truncated: %d bytes total]", len(s))
}

// toSessionCard converts one live turn card to the session record's
// persisted shape, copying the exit code so the record never aliases the
// loop's live card.
func toSessionCard(c TurnCard) session.Card {
	var code *int
	if c.ExitCode != nil {
		code = exitCodePtr(*c.ExitCode)
	}
	return session.Card{
		Command:   c.Command,
		Phase:     c.Phase,
		Verified:  c.Verified,
		ExitCode:  code,
		Output:    c.Output,
		Reason:    c.Reason,
		Uncertain: c.Uncertain,
		Question:  c.Question,
	}
}

// uncertainQuestion names what the owner can do when the guard could not
// judge a proposed command safely: reformulate it or run it themselves. It
// is only attached to an uncertain denial, never to a plain named-rule
// denial.
func uncertainQuestion(cmd string) string {
	return fmt.Sprintf("The guard could not judge %q safely. Could you reformulate the command or run it yourself?", cmd)
}

// guardVerdictUncertain classifies a deny verdict (wave 7, S3): a named
// unjudgeable rule, a fail-closed rule, or a verdict the pipeline cannot
// classify is uncertain; a plain named deny rule is not. A verdict whose
// decision is neither allow nor deny can never be classified into the plain
// denial path, and a deny verdict with no named rule is likewise
// unclassifiable — both ask the owner instead of pretending it was a plain
// rule denial.
func guardVerdictUncertain(v faust.GuardVerdict) bool {
	switch v.Decision {
	case "allow":
		return false
	case "deny":
		named := false
		for _, viol := range v.Violations {
			if ruleIsUncertain(viol.Rule) || ruleIsUncertain(viol.Code) {
				return true
			}
			if strings.TrimSpace(viol.Rule) != "" {
				named = true
			}
		}
		return !named
	default:
		return true
	}
}

// ruleIsUncertain reports whether a guard rule/code identifies a
// fail-closed or unjudgeable refusal (the faust lexical gate names its
// unjudgeable rules unjudgeable_*).
func ruleIsUncertain(rule string) bool {
	r := strings.ToLower(strings.TrimSpace(rule))
	if r == "" {
		return false
	}
	return strings.Contains(r, "unjudgeable") ||
		strings.Contains(r, "fail_closed") ||
		strings.Contains(r, "fail-closed") ||
		strings.Contains(r, "failclosed")
}

// guardDenialReason renders a guard verdict's denial reason so it names the
// rule: each violation's rule id with its reason ("rule: reason"), falling
// back to the verdict's own reason, then to the decision itself. The error
// and observation texts of the gated executor keep their existing form —
// this reason rides on the card only.
func guardDenialReason(v faust.GuardVerdict) string {
	parts := make([]string, 0, len(v.Violations))
	for _, viol := range v.Violations {
		switch {
		case viol.Rule != "" && viol.Reason != "":
			parts = append(parts, viol.Rule+": "+viol.Reason)
		case viol.Rule != "":
			parts = append(parts, viol.Rule)
		case viol.Reason != "":
			parts = append(parts, viol.Reason)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "; ")
	}
	if r := v.Reason(); r != "" {
		return r
	}
	if v.Decision != "" {
		return fmt.Sprintf("decision %q", v.Decision)
	}
	return "guard denied"
}
