/**
 * Pure typed step ledger (wave 6, odd/tasks/pip-flow-cards.md S2).
 *
 * GET /api/sessions entries gain an additive optional `steps` array:
 * `[{"index":1,"command":"...","state":"pending|running|verified|denied|failed"}]`.
 * The states are honest: an unexecuted or unverified step is `pending` (or
 * `running` while in flight), never a pass. NO DOM, NO fetch: the parser is
 * shared with ./client.ts and the view binds through App.tsx.
 */

/** The contract's five step states. */
export type StepState = 'pending' | 'running' | 'verified' | 'denied' | 'failed';

/** Every real state the contract names. */
export const STEP_STATES: readonly StepState[] = [
  'pending',
  'running',
  'verified',
  'denied',
  'failed',
];

/** One typed step of the plan ledger. */
export interface SessionStep {
  index: number;
  command: string;
  state: StepState;
}

/** The minimal session shape the step helpers read (the list entry). */
export interface SessionStepSource {
  id: string;
  steps?: SessionStep[];
}

/**
 * Parse the additive `steps` array of one GET /api/sessions entry. Returns
 * `undefined` when the field is absent or not an array; malformed entries
 * (bad index, bad command, unknown state) are dropped — never invented.
 */
export function parseSessionSteps(value: unknown): SessionStep[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const steps: SessionStep[] = [];
  for (const entry of value) {
    if (typeof entry !== 'object' || entry === null) continue;
    const record = entry as Record<string, unknown>;
    if (typeof record.index !== 'number' || !Number.isFinite(record.index)) continue;
    if (typeof record.command !== 'string' || record.command.trim().length === 0) continue;
    if (typeof record.state !== 'string' || !STEP_STATES.includes(record.state as StepState)) {
      continue;
    }
    steps.push({
      index: record.index,
      command: record.command,
      state: record.state as StepState,
    });
  }
  return steps;
}

/** The steps of the active session, or an honest empty list when none. */
export function sessionStepsFor(
  sessions: readonly SessionStepSource[],
  sessionId: string | null,
): SessionStep[] {
  if (sessionId === null) return [];
  const active = sessions.find((session) => session.id === sessionId);
  return active?.steps !== undefined ? active.steps : [];
}

/**
 * The current step: the step really in flight (`running`), else the next
 * pending step, else the last recorded step. An unexecuted step stays
 * `pending` — never relabelled into a pass.
 */
export function currentStep(steps: readonly SessionStep[]): SessionStep | null {
  if (steps.length === 0) return null;
  const running = steps.find((step) => step.state === 'running');
  if (running !== undefined) return running;
  const pending = steps.find((step) => step.state === 'pending');
  if (pending !== undefined) return pending;
  return steps[steps.length - 1];
}

/** Display label for a step state: the server vocabulary stays exact. */
export function stepStateLabel(state: StepState): string {
  return state;
}
