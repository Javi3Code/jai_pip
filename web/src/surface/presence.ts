/**
 * Pure presence snapshot (wave 6, odd/tasks/pip-flow-cards.md S3).
 *
 * Presence is state-bound: the ledger head shows what PIP is doing right now
 * — the mascot state, the active provider and model and the current step —
 * from real state (the same data the model panel and the sessions endpoint
 * provide), never a decorative label. Missing state degrades to an honest
 * fallback (`unknown` provider, `default` model, `no steps`), never to an
 * invented value.
 */
import { modelPillLabel } from '../gadgets/models.ts';
import { currentStep, type SessionStep, type StepState } from '../session/steps.ts';

export interface PresenceInput {
  /** The named mascot state derived from the real runtime signals. */
  mascotState: string;
  /** The active session's provider, when the sessions endpoint reported one. */
  provider?: string | null;
  /** The effective active model id from the model panel (`""` = default). */
  activeModel: string;
  /** The active session's typed steps from GET /api/sessions. */
  steps: readonly SessionStep[];
}

export interface PresenceSnapshot {
  /** The mascot state (the existing agent-state chip's real value). */
  state: string;
  /** The active provider, or `unknown` when no real provider is known. */
  provider: string;
  /** The active model label (id or `default`). */
  model: string;
  /** The current step line, or `no steps` when no plane is recorded. */
  step: string;
  /** The real current step state, or null when there is no step. */
  stepState: StepState | null;
}

/** Derive the ledger-head presence snapshot from real state. Pure. */
export function derivePresence(input: PresenceInput): PresenceSnapshot {
  const state = input.mascotState.trim().length > 0 ? input.mascotState : 'rest';
  const providerRaw = typeof input.provider === 'string' ? input.provider.trim() : '';
  const provider = providerRaw.length > 0 ? providerRaw : 'unknown';
  const model = modelPillLabel(input.activeModel);
  const current = currentStep(input.steps);
  const step =
    current === null ? 'no steps' : `#${current.index} ${current.command} · ${current.state}`;
  return { state, provider, model, step, stepState: current?.state ?? null };
}
