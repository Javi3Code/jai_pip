/**
 * The typed step ledger (wave 6, odd/tasks/pip-flow-cards.md S2).
 *
 * Renders the active session's additive `steps` array from GET /api/sessions
 * as a compact ledger with its REAL states (pending, running, verified,
 * denied, failed). An unexecuted step stays `pending` and is styled as not
 * done — it never looks like a pass.
 */
import { stepStateLabel, type SessionStep } from '../session/steps.ts';

export interface StepLedgerProps {
  steps: readonly SessionStep[];
}

/** Compact typed ledger of the active session's plan steps. */
export function StepLedger({ steps }: StepLedgerProps) {
  if (steps.length === 0) return null;
  return (
    <ol className="step-ledger" aria-label="Plan steps">
      {steps.map((step) => (
        <li
          key={step.index}
          className={`step-ledger-row step-ledger-row-${step.state}`}
          data-step-index={step.index}
          data-step-state={step.state}
        >
          <span className="step-ledger-index">#{step.index}</span>
          <code className="step-ledger-command" title={step.command}>
            {step.command}
          </code>
          <span className={`step-ledger-state step-ledger-state-${step.state}`}>
            {stepStateLabel(step.state)}
          </span>
        </li>
      ))}
    </ol>
  );
}
