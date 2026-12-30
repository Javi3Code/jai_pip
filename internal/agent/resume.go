package agent

// Resume wiring (S4): rehydrate a persisted session record and continue it.
// Steps at or below the record's last completed index are skipped — their
// observations are preserved, never re-run — and the remaining steps re-run
// through the same act seam as a fresh run.
//
// The faust invariant holds on resume: every re-executed command line
// passes the guard gate again (the GatedExecutor path) — no guard verdict
// is ever cached or skipped. A resumed step never reports an old result as
// new: re-executed steps carry the observation of their new run, and the
// report is marked with the resumed session id (Report.Resumed) so the
// preserved observations are never mistaken for fresh ones.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// resumeLoop is the resumed mini loop shared by Resume and ResumeGated:
// rehydrate the record, resolve the contract, skip the completed steps, act
// through the seam, persist at step boundaries. Completed steps are
// preserved on failure exactly as in runLoop — completed progress is never
// discarded — and the record is updated at every step boundary, so a second
// interruption leaves a resumable record.
//
// p is the resumed run's provider when it speaks one (nil in the gated
// wiring, where the executor runs the command lines): its re-run steps'
// Act calls carry the retrieved memory context through the per-call
// context (WithMemoryContext). The resumed report carries the model
// identity the provider observed in its re-run reply envelopes (S6),
// exactly like the fresh run: re-read after every completed re-run step,
// never guessed, never a previous run's observation. mem carries the
// resolved memory adapter (S3): the loop retrieves the memory context
// bundle for the record's prompt before the first model call (the re-run
// steps' Act) — best-effort, reported honestly; a nil adapter is an
// honest skip, exactly like the fresh run.
//
// tv carries the trust verification declaration (S4): when the trust
// adapter is resolved and a manifest is declared, the resumed run verifies
// the working repo through the adapter before re-running any step —
// fail-closed, exactly like the fresh run: a mismatch or any adapter
// failure stops the resume before the first re-run step (the record is
// left untouched for a later resume); an unresolved trust role or no
// declared manifest is an honest skip.
//
// The record's persisted conversation (T2, S4) is preserved across the
// resume's step-boundary writes: the resumed run does not call the model,
// so the conversation neither grows nor is dropped — a later follow-up
// prompt still continues the conversation the interrupted turn built.
func resumeLoop(ctx context.Context, rec session.Record, p Provider, r ContractResolver, act stepAct, em *events.Emitter, st *session.Store, mem memory.Adapter, tv TrustVerify) (Report, error) {
	// A record with no plan is not resumable (A2): a conversational record
	// has no plan steps to re-run, so resume would report "0 of 0 step(s)"
	// and mark the record completed while doing nothing — a misleading
	// success. Fail honestly with the named error before any call or
	// mutation, the same rule `pip resume` enforces at the CLI boundary.
	if len(rec.Plan) == 0 {
		return failureProvenance(p, rec.Provider), fmt.Errorf("resume session %q: %w", rec.SessionID, session.ErrSessionNoPlan)
	}
	loopStart := time.Now()
	em.Emit(events.SessionStarted, map[string]any{
		"repo":     rec.Repo,
		"provider": rec.Provider,
		"resumed":  true,
		"session":  rec.SessionID,
	})
	resolveStart := time.Now()
	contract, err := r.Resolve(ctx, rec.Repo)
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
		// Failure provenance (mirroring the fresh run): no provider call was
		// made yet — the report carries the provider identity (the resumed
		// run's provider, or the session's recorded provider in the gated
		// wiring) and no model: no reply envelope was observed in the
		// resumed run.
		return failureProvenance(p, rec.Provider), fmt.Errorf("resolve contract: %w", err)
	}
	em.Emit(events.ContextResolved, map[string]any{
		"outcome":     "ok",
		"duration_ms": durationMS(resolveStart),
		"name":        contract.Name,
	})
	// Trust verification (S4), mirroring the fresh run: the resumed run
	// verifies the working repo against the declared manifest before
	// re-running any step — fail-closed: a mismatch or any adapter failure
	// stops the resume before the first re-run step and surfaces the named
	// error (the record is left untouched for a later resume); an
	// unresolved trust role or no declared manifest is an honest skip.
	if err := verifyTrust(ctx, em, tv, rec.Repo); err != nil {
		em.Emit(events.SessionCompleted, map[string]any{
			"outcome":     "error",
			"duration_ms": durationMS(loopStart),
			"error":       err.Error(),
		})
		// Failure provenance (mirroring the fresh run): the resume stopped
		// before any re-run step — the report carries the provider identity
		// and no model (honest none).
		return failureProvenance(p, rec.Provider), err
	}
	// Memory retrieval (S3), mirroring the fresh run: the loop retrieves
	// the memory context bundle for the record's prompt through the
	// declared memory adapter before the first model call — best-effort, an
	// unresolved memory role is an honest skip — and injects it into the
	// per-call context of the re-run steps' Act calls.
	memoryContext := retrieveMemory(ctx, em, mem, rec.Prompt)
	// Per-call memory context injection, mirroring the fresh run: the
	// resumed run's retrieval result rides into the per-call context of
	// every re-run step's Act call — the empty string included, never a
	// stale context from a previous run, and never shared provider state
	// mutated per run (`pip serve` keeps one provider across concurrent
	// requests).
	resumeCtx := WithMemoryContext(ctx, memoryContext)
	// Per-call model observation (F11), mirroring the fresh run: the resumed
	// run's observed model rides through its own context sink, never shared
	// provider state.
	resumeCtx = WithModelObservation(resumeCtx)
	// The plan is rehydrated from the record, not re-planned: a resumed run
	// continues the plan the session declared. A record whose indices do not
	// line up with its plan fails honestly — never a silently wrong resume.
	plan := rec.Plan
	if rec.LastCompleted >= len(plan) || rec.LastCompleted < -1 {
		// Failure provenance (mirroring the fresh run): the record fails
		// before any re-run step — the report carries the provider identity
		// and no model (honest none).
		return failureProvenance(p, rec.Provider), fmt.Errorf("resume session %q: record inconsistent: last_completed %d out of range for a plan of %d step(s)", rec.SessionID, rec.LastCompleted, len(plan))
	}
	if len(rec.Results) < rec.LastCompleted+1 {
		// Failure provenance (mirroring the fresh run): the record fails
		// before any re-run step — the report carries the provider identity
		// and no model (honest none).
		return failureProvenance(p, rec.Provider), fmt.Errorf("resume session %q: record inconsistent: %d result(s) for %d completed step(s)", rec.SessionID, len(rec.Results), rec.LastCompleted+1)
	}
	em.Emit(events.PlanCreated, map[string]any{
		"outcome":     "ok",
		"duration_ms": 0,
		"steps":       len(plan),
		"resumed":     true,
	})
	rep := Report{
		Provider: rec.Provider,
		Repo:     rec.Repo,
		Prompt:   rec.Prompt,
		Contract: contract,
		Plan:     plan,
		Resumed:  rec.SessionID,
	}
	// Preserved observations: exactly the completed steps. The failed or
	// killed step of the previous run is not completed progress — it is
	// re-run below, and its old result is never reported as new.
	results := append([]string(nil), rec.Results[:rec.LastCompleted+1]...)
	rep.Results = results
	declaredByCmd := declaredCommandsByCmd(contract)
	actStart := time.Now()
	for i := rec.LastCompleted + 1; i < len(plan); i++ {
		step := plan[i]
		// Cancellation at a step boundary: stop before starting the next
		// step, exactly as in runLoop — the completed steps are preserved
		// and the run fails with the named cancellation error.
		if ctx.Err() != nil {
			em.Emit(events.SessionCompleted, map[string]any{
				"outcome":     "error",
				"steps":       len(plan),
				"duration_ms": durationMS(loopStart),
				"error":       ErrCancelled.Error(),
			})
			persistState(st, stateRecord(rec.SessionID, rep, i-1, append([]string(nil), results...), rec.Messages, rec.Cards, session.StatusCancelled))
			return rep, fmt.Errorf("act %q: %w", step, ErrCancelled)
		}
		em.Emit(events.ToolProposed, map[string]any{
			"index": i,
			"step":  step,
		})
		stepStart := time.Now()
		out, err := act(resumeCtx, step, declaredByCmd[step])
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
			// Preserve the completed steps; the record keeps the completed
			// steps only (the failed step is re-run on the next resume).
			status := session.StatusFailed
			if errors.Is(err, ErrCancelled) {
				status = session.StatusCancelled
			}
			persistState(st, stateRecord(rec.SessionID, rep, i-1, append([]string(nil), results...), rec.Messages, rec.Cards, status))
			rep.Results = append(rep.Results, fmt.Sprintf("%s => failed: %v", step, err))
			return rep, fmt.Errorf("act %q: %w", step, err)
		}
		em.Emit(events.ToolExecuted, map[string]any{
			"index":       i,
			"step":        step,
			"outcome":     "ok",
			"duration_ms": durationMS(stepStart),
		})
		results = append(results, fmt.Sprintf("%s => %s", step, out))
		rep.Results = results
		// Model identity (S6), mirroring the fresh run: re-read after every
		// completed re-run step — a later reply envelope is the most recent
		// observation, and the resumed report carries the models its own
		// re-run actually observed, never a guessed or configured value. A
		// provider without a model concept (or the gated wiring's nil
		// provider) exposes none and the report carries no model.
		rep.Model = observedModel(resumeCtx, p)
		persistState(st, stateRecord(rec.SessionID, rep, i, append([]string(nil), results...), rec.Messages, rec.Cards, session.StatusRunning))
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
	persistState(st, stateRecord(rec.SessionID, rep, len(plan)-1, append([]string(nil), results...), rec.Messages, rec.Cards, session.StatusCompleted))
	return rep, nil
}

// Resume continues a persisted session (S4) through the provider's Act
// seam: the plan and results are rehydrated from rec, steps at or below
// rec.LastCompleted are skipped (their observations preserved, never
// re-run), and the remaining steps re-run through p.Act with the record's
// prompt. st carries the state store the record was written to (nil keeps
// the resumed run unpersisted); the resumed run persists at step boundaries
// under the same session id, so a second interruption leaves a resumable
// record. The record's persisted conversation is preserved across those
// writes (T2, S4) — the resumed run does not call the model, so the
// conversation neither grows nor is dropped. mem carries the resolved
// memory adapter (S3): the resumed run retrieves the memory context
// bundle for the record's prompt before the first model call (best-effort
// — a failed retrieval is reported honestly and never fails the run); a
// nil adapter reports the honest skipped outcome. tv carries the trust
// verification declaration (S4): the trust gate runs exactly like the
// fresh run's (fail-closed before the first re-run step; honest skip when
// the trust role is unresolved or no manifest is declared).
func Resume(ctx context.Context, rec session.Record, p Provider, r ContractResolver, em *events.Emitter, st *session.Store, mem memory.Adapter, tv TrustVerify) (Report, error) {
	return resumeLoop(ctx, rec, p, r, func(ctx context.Context, step string, _ DeclaredCommand) (string, error) {
		return p.Act(ctx, rec.Prompt, step)
	}, em, st, mem, tv)
}

// ResumeGated continues a persisted session (S4) through the Executor seam:
// every re-executed command line passes the guard gate again — a resumed
// run never caches or skips a guard verdict. The provider is not consulted:
// the plan is rehydrated from the record and the executor runs the command
// lines. st carries the state store (nil keeps the resumed run unpersisted).
// The record's persisted conversation is preserved across the resumed run's
// step-boundary writes (T2, S4) — the resumed run does not call the model,
// so the conversation neither grows nor is dropped.
// mem carries the resolved memory adapter (S3): the memory retrieval runs
// exactly like the fresh run's (best-effort, reported honestly); the
// retrieved context has no prompt to feed here — the gated executor runs the
// rehydrated command lines. tv carries the trust verification declaration
// (S4): the trust gate runs exactly like the fresh run's (fail-closed
// before the first re-run step; honest skip when the trust role is
// unresolved or no manifest is declared).
func ResumeGated(ctx context.Context, rec session.Record, r ContractResolver, ex Executor, em *events.Emitter, st *session.Store, mem memory.Adapter, tv TrustVerify) (Report, error) {
	return resumeLoop(ctx, rec, nil, r, func(ctx context.Context, step string, attrs DeclaredCommand) (string, error) {
		return ex.Execute(ctx, step, attrs)
	}, em, st, mem, tv)
}
