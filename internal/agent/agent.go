// Package agent implements PIP's provider-agnostic mini loop: receive a
// prompt, resolve the working repo's contract, plan, act, report.
//
// The loop knows only two seams:
//
//   - ContractResolver: how the working repo's contract is resolved. A stub
//     resolver ships first; the faust-backed resolver (FaustResolver, faust.go)
//     replaces it in the production wiring; the stub stays for tests and
//     determinism.
//   - Provider: how work is planned and acted on. Providers connect through
//     this interface; no provider-specific code lives in the loop.
//   - memory.Adapter: how the loop reaches a memory backend (the declared
//     memory role). The loop speaks only the Adapter interface, never a
//     backend; an unresolved memory role (nil adapter) is an honest skip.
//   - trust.Adapter: how the loop reaches a trust/provenance backend (the
//     declared trust role). The loop speaks only the Adapter interface,
//     never a backend; an unresolved trust role (nil adapter) or an
//     undeclared manifest is an honest skip.
package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/session"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

// ErrCancelled is the named cancellation outcome of a run: the run was
// cancelled — SIGINT/SIGTERM through signal.NotifyContext in the CLI, or
// POST /api/cancel in serve — and stopped: at the next step boundary when
// the cancellation arrives between steps, or by killing the current step's
// child process through ctx while it runs. A cancelled run always surfaces
// through the failure paths (exit 2 in the CLI, the honest error path in
// serve) with this named error; it never reports success. Completed steps
// are preserved per the loop's existing semantics.
var ErrCancelled = errors.New("run cancelled")

// namedCancellation maps a run error to the named cancellation error when
// the run's context was cancelled: a cancelled run surfaces one honest
// named outcome (ErrCancelled) through the existing failure paths instead
// of a generic context error. Any other error passes through unchanged.
func namedCancellation(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil {
		return ErrCancelled
	}
	return err
}

// DeclaredCommand is one command declared in the working repo's contract
// (faust show data.commands.<name>): the command line plus the attributes
// the executor must honor.
type DeclaredCommand struct {
	// Cmd is the command line the loop executes.
	Cmd string
	// Cwd is the working directory for the command; empty means the
	// executor's own directory applies.
	Cwd string
	// Env carries extra environment variables for the command, on top
	// of the executor's own environment; empty means none.
	Env map[string]string
	// TimeoutS bounds the command when present and positive; zero means
	// the executor's default deadline applies.
	TimeoutS int
}

// Contract is the resolved working-repo contract.
type Contract struct {
	RepoPath string
	Name     string
	Tasks    []string
	// Purpose is the contract's purpose text (faust show data.purpose).
	Purpose string
	// Capabilities lists the resolved capabilities as "id:grant_status",
	// with the store-computed grant status from faust session --json.
	Capabilities []string
	// Commands maps declared command names to their declared commands
	// (faust show data.commands), carrying the command line plus the
	// cwd/env/timeout_s attributes the executor must honor.
	Commands map[string]DeclaredCommand
}

// ContractResolver resolves the working repo's contract.
type ContractResolver interface {
	Resolve(ctx context.Context, repoPath string) (Contract, error)
}

// MemoryMaxTokens is the documented token budget the loop requests from
// the memory adapter for the prompt context bundle (S3): a bounded
// retrieval so the memory section cannot crowd out the contract and the
// task. The adapter enforces the budget (the Rhizoma transport passes it
// to `rhiz context --max-tokens`); the value is a named constant, never an
// invented number per call.
const MemoryMaxTokens = 2048

// memoryContextKey is the private context key carrying a run's retrieved
// memory context bundle.
type memoryContextKey struct{}

// WithMemoryContext returns a context carrying the run's retrieved memory
// context bundle (S3). The loop injects it into the per-call context of
// every Plan/Act call of the run, so a provider reads its own run's
// context through MemoryContext without any shared provider state being
// mutated per run: `pip serve` keeps one provider instance across
// concurrent request handlers, and mutating a shared provider field per
// run would race between the handlers and leak one request's memory
// context into another request's prompts. The empty string is carried
// honestly — a run without retrieval (unresolved memory role, failed
// retrieval) carries the empty context, never a previous run's.
func WithMemoryContext(ctx context.Context, memoryContext string) context.Context {
	return context.WithValue(ctx, memoryContextKey{}, memoryContext)
}

// MemoryContext returns the memory context bundle carried by ctx — the
// run's own retrieval result the loop injected per call. Empty is the
// honest none state: the context carries no memory context (no retrieval,
// a failed retrieval, or an unresolved memory role).
func MemoryContext(ctx context.Context) string {
	s, _ := ctx.Value(memoryContextKey{}).(string)
	return s
}

// modelObservationKey is the private context key carrying a run's per-call
// model observation sink (F11).
type modelObservationKey struct{}

// modelObservation is one run's observed model identity, reported by the
// provider through the per-call context seam (ObserveModel) instead of a
// shared provider field. It is safe for concurrent use.
type modelObservation struct {
	mu    sync.Mutex
	model string
	seen  bool
}

// WithModelObservation returns a context carrying a fresh per-run model
// observation sink (F11). The loop injects it into the per-call context of
// every provider call of the run, so a provider reports its observed reply
// model through ObserveModel and each run reads only its own reply — never
// another concurrent run's model from shared provider state.
func WithModelObservation(ctx context.Context) context.Context {
	return context.WithValue(ctx, modelObservationKey{}, &modelObservation{})
}

// ObserveModel records the model identity observed in one reply envelope
// into the per-call observation sink carried by ctx (F11). It reports
// whether a sink was present: false keeps a direct provider caller on its
// own accessor. The empty string is recorded honestly (seen) — a reply
// envelope without a model resets this run's observed identity to empty,
// never a stale value from an earlier reply.
func ObserveModel(ctx context.Context, model string) bool {
	if ctx == nil {
		return false
	}
	obs, ok := ctx.Value(modelObservationKey{}).(*modelObservation)
	if !ok || obs == nil {
		return false
	}
	obs.mu.Lock()
	obs.model = strings.TrimSpace(model)
	obs.seen = true
	obs.mu.Unlock()
	return true
}

// TrustVerify carries the loop's trust verification declaration (S4): the
// resolved trust/provenance adapter and the manifest file the run verifies
// the working repo against. The wiring layer builds it from the declared
// adapter set (the resolved Trust adapter) and the declaration env
// PIP_TRUST_MANIFEST (trust.ManifestEnvVar); the loop speaks only this
// declaration, never a backend.
//
// Honesty: a nil Adapter (trust role not resolved) or an empty Manifest
// (no manifest declared) is an honest skip — TRUST_VERIFIED reports
// outcome skipped and the run continues, never a silent verification
// claim. A resolved adapter with a declared manifest is a fail-closed
// gate: Verify runs before any command executes, and a mismatch
// (trust.TrustMismatchError) or any adapter failure stops the run before
// the first command, surfacing the named error.
type TrustVerify struct {
	// Adapter is the resolved trust/provenance adapter; nil means the
	// trust role is not resolved.
	Adapter trust.Adapter
	// Manifest is the manifest file the run verifies the working repo
	// against (declaration env PIP_TRUST_MANIFEST); empty means no
	// manifest was declared.
	Manifest string
}

// Provider is the seam through which the loop reaches a model provider.
// The loop is provider-agnostic: it calls only these methods and never
// references a concrete provider.
type Provider interface {
	// Name identifies the provider in the report.
	Name() string
	// Plan turns the prompt and the resolved contract into ordered steps.
	Plan(ctx context.Context, prompt string, c Contract) ([]string, error)
	// Act executes one plan step and returns its observation.
	Act(ctx context.Context, prompt string, step string) (string, error)
}

// ModelReporter is the optional Provider capability for model identity
// (S3): a provider that observed a model identity from its transport
// replies implements it and exposes the model of the most recent observed
// reply — honestly, never a guessed or configured value. A provider
// without a model concept (stub, echo, commands) does not implement it:
// the report carries no model and Render stays byte-identical to a run
// without model identity.
type ModelReporter interface {
	// Model returns the model identity observed in the provider's most
	// recent transport reply envelope; empty when no observed reply
	// carried a model identity (or none was observed yet). An empty
	// model is the honest none state — never a fake value.
	Model() string
}

// PerCallModelReporter marks a provider whose observed model identity
// travels through the per-call context seam (ObserveModel) instead of
// shared provider state (F11). The loop trusts only the run's own
// observation sink for such a provider: before this run observed a reply
// the honest state is empty, never another concurrent run's model from a
// shared accessor.
type PerCallModelReporter interface {
	ModelReporter
	ObservesModelPerCall()
}

// observedModel returns the model identity observed for this run: the
// per-call observation sink carried by ctx when this run observed a reply
// (F11), or the provider's ModelReporter seam for providers without the
// per-call observation. A PerCallModelReporter that has not yet observed a
// reply in this run exposes the honest empty state — never another run's
// model from shared provider state.
func observedModel(ctx context.Context, p Provider) string {
	if ctx != nil {
		if obs, ok := ctx.Value(modelObservationKey{}).(*modelObservation); ok && obs != nil {
			obs.mu.Lock()
			model, seen := obs.model, obs.seen
			obs.mu.Unlock()
			if seen {
				return model
			}
		}
	}
	if _, ok := p.(PerCallModelReporter); ok {
		return ""
	}
	if mr, ok := p.(ModelReporter); ok {
		return mr.Model()
	}
	return ""
}

// failureProvenance builds the additive report carried on a failure path
// that fails before the loop observes any provider reply envelope: the
// provider identity — the provider the run speaks when it has one, the
// session's recorded provider otherwise — and no model identity. No reply
// was observed in this run, so the report never carries a model it did not
// observe: a shared provider instance's earlier observation belongs to
// another run, never to this report. The failure paths stay byte-identical
// on the wire (the CLI and serve discard the report on error and surface
// the same error text and exit code); only the returned Report is enriched.
func failureProvenance(p Provider, recorded string) Report {
	if p != nil {
		return Report{Provider: p.Name()}
	}
	return Report{Provider: recorded}
}

// Report is the loop's final output. Render is deterministic: the same
// input always produces byte-identical text.
type Report struct {
	Provider string
	Repo     string
	Prompt   string
	Contract Contract
	Plan     []string
	Results  []string
	// Model is the model identity the provider actually observed in its
	// transport reply envelope (S3): the model that served the run —
	// never a guessed or configured value. Empty when the provider
	// exposes no model concept (stub, echo, commands) or no observed
	// reply carried a model; Render then stays byte-identical to a report
	// without model identity.
	Model string
	// Resumed marks the report as produced by a resumed run (S4): the
	// durable session id the run resumed from. Empty for a fresh run, so
	// Render stays byte-identical for every run that did not resume.
	Resumed string
	// Answer is the model's final plain-text answer of a conversational
	// turn (T1b, S1): the reply with no proposal — the answer the user
	// reads, carried so the serve wiring can return it. Empty for a
	// plan/act run and for a failed or cancelled conversational turn, so
	// Render stays byte-identical for every run without an answer.
	Answer string
	// Messages is the conversation turns this run added (S1): the new user
	// prompt, assistant replies and harness observations — never the prior
	// history of a continued session. Additive: Render does not print it and
	// a plan/act run leaves it nil, keeping existing reports byte-identical.
	Messages []Message
	// Cards is the honest turn cards this run produced (wave 6, S1/S2): one
	// structured card per proposed command of a conversational turn — the
	// command, the guard verdict, the sandbox observation, the exit code and
	// the bounded output — derived from the agent's real steps, never parsed
	// from prose. Additive: Render does not print it and a run with no
	// proposals (a plan/act run, a plain answer) leaves it nil, keeping
	// existing reports byte-identical.
	Cards []TurnCard
}

// Render formats the report as stable, deterministic text.
func (r Report) Render() string {
	var b strings.Builder
	b.WriteString("PIP report\n")
	fmt.Fprintf(&b, "provider: %s\n", r.Provider)
	// The model identity line (S3) is additive: it appears only when the
	// provider observed a model, so a run without model identity renders
	// byte-identical to the pre-model-identity reports.
	if r.Model != "" {
		fmt.Fprintf(&b, "model: %s\n", r.Model)
	}
	fmt.Fprintf(&b, "repo: %s\n", r.Repo)
	fmt.Fprintf(&b, "prompt: %s\n", r.Prompt)
	fmt.Fprintf(&b, "contract: %s (%d task(s))\n", r.Contract.Name, len(r.Contract.Tasks))
	b.WriteString("plan:\n")
	for i, s := range r.Plan {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, s)
	}
	b.WriteString("actions:\n")
	for i, res := range r.Results {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, res)
	}
	// The answer section (T1b, S1) is additive: it appears only when a
	// conversational turn produced an answer, so a plan/act run renders
	// byte-identical to the pre-T1b reports.
	if r.Answer != "" {
		b.WriteString("answer:\n")
		for _, line := range strings.Split(r.Answer, "\n") {
			fmt.Fprintf(&b, "  %s\n", line)
		}
	}
	if r.Resumed != "" {
		fmt.Fprintf(&b, "resumed: %s\n", r.Resumed)
	}
	b.WriteString("status: ok\n")
	return b.String()
}

// stepAct is the shared loop's per-step execution seam: the loop drives
// every plan step through it. Run wires it to the provider's Act; RunGated
// (faust.go) wires it to the Executor seam so every command line passes the
// guard gate first. attrs carries the step's declared command attributes
// (cwd/env/timeout_s) when the step is a declared command.
type stepAct func(ctx context.Context, step string, attrs DeclaredCommand) (string, error)

// durationMS renders an elapsed duration as milliseconds for the event
// stream's duration fields (S2).
func durationMS(start time.Time) int64 { return time.Since(start).Milliseconds() }

// runLoop is the single mini loop implementation shared by Run and RunGated:
// resolve the contract, plan, act through the seam, report.
// Completed steps are preserved on failure: the report carries the
// observations of the steps that ran plus the failure — completed progress
// is never discarded.
//
// em carries the session event stream (S1/S3): the loop emits the required
// vocabulary at the named points. Emission is behavior-neutral — a nil
// emitter is silent, and a broken sink is counted and ignored; no event
// failure changes a loop decision or fails a run.
//
// st carries the durable session state store (S3): when declared, the loop
// writes the session record at step boundaries (after each completed step)
// so a cancelled or crashed run leaves a resumable record. Persistence is
// behavior-neutral like the event stream — a nil store is a no-op (the
// default off keeps behavior byte-identical) and a broken sink is counted
// inside the store and ignored; it never fails a run. sessionID is the id
// the record is written under (empty with an enabled store declares a fresh
// one).
//
// mem carries the resolved memory adapter (S3): when declared, the loop
// retrieves the memory context bundle for the prompt before the first model
// call and injects it into the per-call context of every Plan/Act call
// (WithMemoryContext). Retrieval is best-effort — a failed retrieval is
// reported honestly in the event stream and the loop continues; a nil
// adapter (memory not resolved) is an honest skip. The injection is per
// call, never shared provider state: `pip serve` keeps one provider
// instance across concurrent request handlers, so a per-run mutation of a
// shared provider field would race between the handlers and leak one
// request's memory context into another request's prompts.
//
// tv carries the trust verification declaration (S4): when the trust
// adapter is resolved and a manifest is declared, the loop verifies the
// working repo through the adapter before executing any command —
// fail-closed: a mismatch or any adapter failure stops the run before the
// first command and surfaces the named error; an unresolved trust role or
// no declared manifest is an honest skip.
//
// mode selects the turn behavior (T1b): turnPlanAct is the plan/act turn
// (the Run/RunGated families — byte-identical to the pre-T1b behavior);
// turnConversational is the normal-agent turn (the RunConversational/
// RunGatedConversational families — conversational.go): the model is
// called through the ConversationProvider seam per step, only an
// explicitly proposed command reaches the act seam, and the reply
// without a proposal is the answer (Report.Answer). One loop
// implementation serves both turns — the mode is the seam, never a
// duplicated loop.
func runLoop(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, act stepAct, em *events.Emitter, st *session.Store, sessionID string, mem memory.Adapter, tv TrustVerify, mode turnMode) (Report, error) {
	loopStart := time.Now()
	em.Emit(events.SessionStarted, map[string]any{
		"repo":     filepath.Clean(repo),
		"provider": p.Name(),
	})
	resolveStart := time.Now()
	contract, err := r.Resolve(ctx, repo)
	if err != nil {
		err = namedCancellation(ctx, err)
		em.Emit(events.ContextResolved, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(resolveStart),
			"error":       err.Error(),
		})
		em.Emit(events.SessionCompleted, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(loopStart),
			"error":       err.Error(),
		})
		// Failure provenance: no provider call was made yet — the report
		// carries the provider identity and no model (honest none: no reply
		// envelope was observed in this run).
		return failureProvenance(p, ""), fmt.Errorf("resolve contract: %w", err)
	}
	em.Emit(events.ContextResolved, map[string]any{
		"outcome":     "ok",
		"duration_ms": durationMS(resolveStart),
		"name":        contract.Name,
	})
	// Trust verification (S4): with the trust adapter resolved and a
	// manifest declared (env PIP_TRUST_MANIFEST), the loop verifies the
	// working repo through the declared adapter BEFORE any command executes
	// — fail-closed: a mismatch (trust.TrustMismatchError) or any adapter
	// failure stops the run before the first command and surfaces the named
	// error. An unresolved trust role or no declared manifest is an honest
	// skip (TRUST_VERIFIED outcome skipped), never a silent verification
	// claim. The verification runs before memory retrieval and planning: it
	// is the run's gate, not a best-effort step.
	if err := verifyTrust(ctx, em, tv, repo); err != nil {
		em.Emit(events.SessionCompleted, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(loopStart),
			"error":       err.Error(),
		})
		// Failure provenance: the run stopped before any provider call — the
		// report carries the provider identity and no model (honest none).
		return failureProvenance(p, ""), err
	}
	// Memory retrieval (S3): the loop retrieves the memory context bundle
	// for the user's request through the declared memory adapter before the
	// first model call — best-effort: a retrieval failure is reported
	// honestly and the loop continues; an unresolved memory role is an
	// honest skip. The retrieved context reaches the model calls through
	// the per-call context (WithMemoryContext) before Plan; a provider that
	// does not read it builds byte-identical prompts.
	memoryContext := retrieveMemory(ctx, em, mem, prompt)
	// Per-call memory context injection: the run's retrieval result rides
	// into the per-call context of every Plan/Act call — the empty string
	// included — so a provider reads its own run's context through
	// MemoryContext. No shared provider state is mutated per run: `pip
	// serve` keeps one provider instance across concurrent request
	// handlers, and a per-run mutation of a shared field would race between
	// the handlers and leak one request's memory context into another
	// request's prompts.
	callCtx := WithMemoryContext(ctx, memoryContext)
	// Per-call model observation (F11): the run's own observed model rides
	// back from each provider call through this context sink — the same
	// per-call pattern as the memory context above — so concurrent runs on
	// one shared provider each read only their own reply.
	callCtx = WithModelObservation(callCtx)
	// The conversational turn (T1b, S1/S2/S3): when the wiring declares
	// the normal-agent turn, the loop drives the model through the
	// ConversationProvider seam and parses the reply ONLY with
	// ParseProposal — see conversationalTurn. The plan/act turn below is
	// untouched for the Run/RunGated families.
	if mode == turnConversational {
		return conversationalTurn(ctx, prompt, repo, p, contract, callCtx, act, em, st, sessionID, loopStart, memoryContext)
	}
	planStart := time.Now()
	plan, err := p.Plan(callCtx, prompt, contract)
	if err != nil {
		err = namedCancellation(ctx, err)
		em.Emit(events.PlanCreated, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(planStart),
			"error":       err.Error(),
		})
		em.Emit(events.SessionCompleted, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(loopStart),
			"error":       err.Error(),
		})
		// Failure provenance: the Plan call already ran — a provider that
		// observed a model identity in its reply envelope carries it on the
		// report (honest, never guessed); a provider without a model concept
		// (or that observed none) carries the honest empty state. The error
		// text and the exit code stay exactly as before.
		return Report{Provider: p.Name(), Model: observedModel(callCtx, p)}, fmt.Errorf("plan: %w", err)
	}
	em.Emit(events.PlanCreated, map[string]any{
		"outcome":     "ok",
		"duration_ms": durationMS(planStart),
		"steps":       len(plan),
	})
	rep := Report{
		Provider: p.Name(),
		Repo:     filepath.Clean(repo),
		Prompt:   prompt,
		Contract: contract,
		Plan:     plan,
	}
	// Model identity (S3): the report carries the model the provider
	// actually observed in its transport replies — honestly, never a
	// guessed or configured value. A provider without a model concept
	// exposes none and the report carries no model.
	rep.Model = observedModel(callCtx, p)
	// The durable session state record (S3): written before the first step
	// and after every completed step, so a cancelled or crashed run leaves
	// a resumable record. A resolve/plan failure leaves no record: there is
	// no plan to resume. Default off (nil store) is a no-op — behavior
	// byte-identical.
	if st != nil && sessionID == "" {
		sessionID = events.NewSessionID()
	}
	persistState(st, stateRecord(sessionID, rep, -1, nil, nil, nil, session.StatusRunning))
	declaredByCmd := declaredCommandsByCmd(contract)
	actStart := time.Now()
	for i, step := range plan {
		// Cancellation at a step boundary: stop before starting the next
		// step. The completed steps are preserved (the report carries the
		// observations of the steps that ran) and the run fails with the
		// named cancellation error — never a silent success.
		if ctx.Err() != nil {
			em.Emit(events.SessionCompleted, map[string]any{
				"outcome":     "error",
				"steps":       len(plan),
				"duration_ms": durationMS(loopStart),
				"error":       ErrCancelled.Error(),
			})
			persistState(st, stateRecord(sessionID, rep, i-1, append([]string(nil), rep.Results...), nil, nil, session.StatusCancelled))
			return rep, fmt.Errorf("act %q: %w", step, ErrCancelled)
		}
		em.Emit(events.ToolProposed, map[string]any{
			"index": i,
			"step":  step,
		})
		stepStart := time.Now()
		out, err := act(callCtx, step, declaredByCmd[step])
		if err != nil {
			// A cancelled run kills the current step through ctx: surface the
			// named cancellation error instead of the generic context error.
			err = namedCancellation(ctx, err)
			em.Emit(events.ToolExecuted, map[string]any{
				"index":       i,
				"step":        step,
				"outcome":     "error",
				"duration_ms": durationMS(stepStart),
				"error":       err.Error(),
			})
			em.Emit(events.ResultVerified, map[string]any{
				"outcome":     "error",
				"verified":    i,
				"total":       len(plan),
				"duration_ms": durationMS(actStart),
			})
			em.Emit(events.SessionCompleted, map[string]any{
				"outcome":     "error",
				"steps":       len(plan),
				"duration_ms": durationMS(loopStart),
				"error":       err.Error(),
			})
			// Preserve the completed steps: the report carries the
			// observations of the steps that ran plus the failure —
			// completed progress is never discarded. The record keeps the
			// completed steps only (the failed step is not completed
			// progress — a resumed run re-runs it).
			status := session.StatusFailed
			if errors.Is(err, ErrCancelled) {
				status = session.StatusCancelled
			}
			persistState(st, stateRecord(sessionID, rep, i-1, append([]string(nil), rep.Results...), nil, nil, status))
			rep.Results = append(rep.Results, fmt.Sprintf("%s => failed: %v", step, err))
			return rep, fmt.Errorf("act %q: %w", step, err)
		}
		em.Emit(events.ToolExecuted, map[string]any{
			"index":       i,
			"step":        step,
			"outcome":     "ok",
			"duration_ms": durationMS(stepStart),
		})
		rep.Results = append(rep.Results, fmt.Sprintf("%s => %s", step, out))
		// Model identity (S3): re-read after every completed step — a later
		// reply envelope is the most recent observation, and the report
		// reflects the replies actually observed in this run (F11).
		rep.Model = observedModel(callCtx, p)
		persistState(st, stateRecord(sessionID, rep, i, append([]string(nil), rep.Results...), nil, nil, session.StatusRunning))
	}
	em.Emit(events.ResultVerified, map[string]any{
		"outcome":     "ok",
		"verified":    len(plan),
		"total":       len(plan),
		"duration_ms": durationMS(actStart),
	})
	em.Emit(events.SessionCompleted, map[string]any{
		"outcome":     "ok",
		"steps":       len(plan),
		"duration_ms": durationMS(loopStart),
	})
	persistState(st, stateRecord(sessionID, rep, len(plan)-1, append([]string(nil), rep.Results...), nil, nil, session.StatusCompleted))
	return rep, nil
}

// declaredCommandsByCmd maps each declared command line to its declared
// attributes so the loop honors cwd/env/timeout_s per step. Deterministic:
// names are visited in sorted order, so the first declaration of a command
// line wins.
func declaredCommandsByCmd(contract Contract) map[string]DeclaredCommand {
	declaredByCmd := make(map[string]DeclaredCommand, len(contract.Commands))
	cmdNames := make([]string, 0, len(contract.Commands))
	for name := range contract.Commands {
		cmdNames = append(cmdNames, name)
	}
	sort.Strings(cmdNames)
	for _, name := range cmdNames {
		dc := contract.Commands[name]
		if _, dup := declaredByCmd[dc.Cmd]; !dup {
			declaredByCmd[dc.Cmd] = dc
		}
	}
	return declaredByCmd
}

// persistState writes the session state record at a step boundary (S3).
// Persistence is behavior-neutral like the event stream: a broken sink is
// counted inside the store and ignored — it never fails a run and never
// changes a loop decision. A nil store (the default off) is a no-op.
func persistState(st *session.Store, rec session.Record) {
	_ = st.Save(rec)
}

// stateRecord builds the session state record for the loop's current state.
// results must carry exactly the completed steps (len == lastCompleted+1,
// nil when lastCompleted < 0). messages carries the conversation of a
// conversational session (T2, S4) — nil for a plan/act run, whose record
// has no conversation (the JSON field is omitempty, so the record shape of
// a run without a conversation is unchanged). cards carries the honest turn
// cards (wave 6, S1/S2) — nil for a plan/act run, so a record without cards
// keeps its exact JSON shape.
func stateRecord(sessionID string, rep Report, lastCompleted int, results []string, messages []session.Message, cards []session.Card, status string) session.Record {
	return session.Record{
		SessionID:     sessionID,
		Repo:          rep.Repo,
		Prompt:        rep.Prompt,
		Provider:      rep.Provider,
		Plan:          rep.Plan,
		Results:       results,
		LastCompleted: lastCompleted,
		Messages:      messages,
		Cards:         cards,
		Status:        status,
	}
}

// retrieveMemory performs the loop's memory retrieval (S3) and emits the
// MEMORY_RETRIEVED outcome: skipped when the memory role is not resolved
// (nil adapter), error with the failure detail when retrieval fails (the
// loop continues — memory is best-effort; an adapter error is never
// reported as an empty ok), ok with the retrieved size when it succeeds.
// It returns the retrieved context bundle ("" when nothing was retrieved).
func retrieveMemory(ctx context.Context, em *events.Emitter, mem memory.Adapter, query string) string {
	if mem == nil {
		em.Emit(events.MemoryRetrieved, map[string]any{
			"outcome":   "skipped",
			"retrieved": 0,
		})
		return ""
	}
	doc, err := mem.Context(ctx, query, MemoryMaxTokens)
	if err != nil {
		em.Emit(events.MemoryRetrieved, map[string]any{
			"outcome":   "error",
			"retrieved": 0,
			"error":     err.Error(),
		})
		return ""
	}
	em.Emit(events.MemoryRetrieved, map[string]any{
		"outcome":   "ok",
		"retrieved": len(doc),
	})
	return doc
}

// verifyTrust performs the loop's trust verification (S4) and emits the
// TRUST_VERIFIED outcome: skipped when the trust role is not resolved
// (nil adapter) or no manifest is declared (an honest skip — never a
// silent verification claim), error with the failure detail when the
// adapter fails (fail-closed: the returned error stops the run before the
// first command), ok when the verification passes. The backend's public
// result document is not consumed by the loop — the verdict is the gate.
func verifyTrust(ctx context.Context, em *events.Emitter, tv TrustVerify, dir string) error {
	if tv.Adapter == nil || strings.TrimSpace(tv.Manifest) == "" {
		em.Emit(events.TrustVerified, map[string]any{
			"outcome": "skipped",
		})
		return nil
	}
	trustStart := time.Now()
	_, err := tv.Adapter.Verify(ctx, dir, tv.Manifest)
	if err != nil {
		em.Emit(events.TrustVerified, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(trustStart),
			"error":       err.Error(),
		})
		return fmt.Errorf("trust verify %q: %w", tv.Manifest, namedCancellation(ctx, err))
	}
	em.Emit(events.TrustVerified, map[string]any{
		"outcome":     "ok",
		"duration_ms": durationMS(trustStart),
	})
	return nil
}

// Run executes the mini loop: resolve the contract, plan, act, report. The
// act phase goes through the provider's Act seam; the gated wiring
// (RunGated) shares this same loop with an Executor seam instead. The event
// stream stays silent (nil emitter); RunEvents adds the stream. Memory
// retrieval is off (MEMORY_RETRIEVED reports skipped honestly) and trust
// verification is off (TRUST_VERIFIED reports skipped honestly): the
// production wiring uses RunEventsPersisted / RunGatedEventsPersisted,
// which carry the resolved memory adapter and trust declaration.
func Run(ctx context.Context, prompt, repo string, p Provider, r ContractResolver) (Report, error) {
	return RunEvents(ctx, prompt, repo, p, r, nil)
}

// RunEvents is Run with the session event stream: em carries the emitter
// (nil keeps the stream silent). Emission is behavior-neutral (S3). Memory
// retrieval is off (MEMORY_RETRIEVED reports skipped honestly); trust
// verification is off (TRUST_VERIFIED reports skipped honestly).
func RunEvents(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, em *events.Emitter) (Report, error) {
	return runLoop(ctx, prompt, repo, p, r, func(ctx context.Context, step string, _ DeclaredCommand) (string, error) {
		return p.Act(ctx, prompt, step)
	}, em, nil, "", nil, TrustVerify{}, turnPlanAct)
}

// RunEventsPersisted is RunEvents with the durable session state store
// (S3): st carries the store (nil keeps persistence off — behavior
// byte-identical) and sessionID the id the record is written under (empty
// with an enabled store declares a fresh one). The record is written at
// step boundaries so a cancelled or crashed run leaves a resumable record;
// persistence is behavior-neutral — a broken sink is counted and ignored,
// never fails a run.
//
// mem carries the resolved memory adapter (S3): when declared, the loop
// retrieves the memory context bundle for the prompt before the first model
// call (best-effort — a failed retrieval is reported honestly and never
// fails the run) and injects it into the per-call context of every Plan/Act
// call (WithMemoryContext); a nil adapter reports the honest skipped
// outcome.
//
// tv carries the trust verification declaration (S4): when the trust
// adapter is resolved and a manifest is declared, the loop verifies the
// working repo through the adapter before executing any command —
// fail-closed: a mismatch or any adapter failure stops the run before the
// first command and surfaces the named error; an unresolved trust role or
// no declared manifest reports the honest skipped outcome.
func RunEventsPersisted(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, em *events.Emitter, st *session.Store, sessionID string, mem memory.Adapter, tv TrustVerify) (Report, error) {
	return runLoop(ctx, prompt, repo, p, r, func(ctx context.Context, step string, _ DeclaredCommand) (string, error) {
		return p.Act(ctx, prompt, step)
	}, em, st, sessionID, mem, tv, turnPlanAct)
}

// StubProvider is a deterministic stand-in used until the declared connector
// arrives. It contains no provider-specific logic.
type StubProvider struct{}

// Name implements Provider.
func (StubProvider) Name() string { return "stub" }

// Plan implements Provider deterministically.
func (StubProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{
		"inspect contract " + c.Name,
		"apply prompt: " + prompt,
		"verify outcome",
	}, nil
}

// Act implements Provider deterministically.
func (StubProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "ok: " + step, nil
}

// StubResolver resolves a repo's contract by reading TASK.md. It is the
// original stub, kept for tests and determinism; the production wiring uses the
// faust-backed FaustResolver (faust.go).
type StubResolver struct{}

// Resolve implements ContractResolver.
func (StubResolver) Resolve(ctx context.Context, repoPath string) (Contract, error) {
	info, err := os.Stat(repoPath)
	if err != nil {
		return Contract{}, fmt.Errorf("repo %q: %w", repoPath, err)
	}
	if !info.IsDir() {
		return Contract{}, fmt.Errorf("repo %q: not a directory", repoPath)
	}
	data, err := os.ReadFile(filepath.Join(repoPath, "TASK.md"))
	if err != nil {
		return Contract{}, fmt.Errorf("repo %q: TASK.md: %w", repoPath, err)
	}
	var tasks []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- ") {
			tasks = append(tasks, strings.TrimSpace(line[2:]))
		}
	}
	return Contract{
		RepoPath: filepath.Clean(repoPath),
		Name:     filepath.Base(filepath.Clean(repoPath)),
		Tasks:    tasks,
	}, nil
}
