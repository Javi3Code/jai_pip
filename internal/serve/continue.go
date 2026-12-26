package serve

// Continuing a session (Slice E, E1-d): a POST /api/prompt whose session
// id already has a durable record continues that session's conversation.
// The prior conversation — the record's real prompt, plan and results,
// with the prior run's status — is folded into the continued run's prompt
// as a clearly delimited context section, so the run keeps the prior
// context without faking a resume: the client's new prompt drives the new
// run, and the report is the new run's own report (Report.Resumed stays
// empty — no resume happened, and the report never claims one).
//
// agent.ResumeGated is deliberately NOT used here: it rehydrates the
// record's plan and ignores the client's new prompt — on a completed
// record it runs zero steps and would answer success with the preserved
// old results (a fake success: the new prompt never ran), and on an
// incomplete record it re-runs the old plan, silently dropping the new
// prompt. The CLI's `pip resume` keeps the true resume path (ResumeGated)
// for interrupted runs; serve's continue path preserves context the only
// honest way the frozen one-prompt-one-run contract allows.
//
// Honesty: every line of the context section comes from the persisted
// record — nothing is invented. A record that cannot be read or parsed is
// a broken-sink condition: S3 neutrality holds (persistence never fails a
// run), so the run proceeds fresh under the same id rather than
// fabricating context for a conversation it cannot read.

import (
	"fmt"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/session"
)

// priorContextMarker delimits the prior-session context section folded
// into a continued run's prompt. It is distinctive on purpose: when a
// continued record is continued again, priorUserPrompt strips the section
// back off, so nested continuations carry the user's original prompt
// instead of an ever-growing stack of sections.
const priorContextMarker = "--- prior session context"

// continuationPrompt builds the continued run's prompt: the client's new
// prompt verbatim, followed by the prior conversation — the record's real
// prompt (with any earlier context section stripped), its plan steps with
// the completed steps' results, the steps that never completed marked as
// such, and the prior run's status — as a delimited context section.
// Nothing is invented: every line comes from the persisted record.
func continuationPrompt(rec session.Record, prompt string) string {
	var b strings.Builder
	b.WriteString(prompt)
	b.WriteString("\n\n")
	b.WriteString(priorContextMarker)
	fmt.Fprintf(&b, " (session %s, prior run %s) ---\n", rec.SessionID, rec.Status)
	fmt.Fprintf(&b, "prior prompt: %s\n", priorUserPrompt(rec))
	b.WriteString("prior plan and results:\n")
	for i, step := range rec.Plan {
		if i <= rec.LastCompleted && i < len(rec.Results) {
			fmt.Fprintf(&b, "  %d. %s => %s\n", i+1, step, rec.Results[i])
		} else {
			fmt.Fprintf(&b, "  %d. %s => (not completed)\n", i+1, step)
		}
	}
	return b.String()
}

// priorUserPrompt returns the user's original prompt of a record: the
// record's prompt with any prior-context section stripped off (a
// continued record's prompt carries the section of the continuation
// before it). A record whose prompt carries no section returns its prompt
// verbatim.
func priorUserPrompt(rec session.Record) string {
	if i := strings.Index(rec.Prompt, priorContextMarker); i >= 0 {
		return strings.TrimRight(rec.Prompt[:i], " \t\n")
	}
	return rec.Prompt
}
