package serve

// Honest turn cards and plan-ledger steps on the wire (wave 6, S1/S2): the
// pinned additive shapes the chat reads — the cards on POST /api/prompt and
// GET /api/transcript, and the steps on GET /api/sessions entries. The
// cards are derived by the agent from its real steps (the guard verdict and
// the shell/sandbox observation), never parsed from the prose of the
// messages; this file only renders them and maps them to the honest step
// states. Additive only: every field is pointer-omitempty on the envelopes
// so the new keys never appear as null and stay absent when there is
// nothing to report (the frozen envelopes are byte-identical without them).

import (
	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/redact"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// turnCard is the pinned wire shape of one honest turn card:
//
//	{"command":"go test ./...","phase":"executed","verified":true,
//	 "exitCode":0,"output":"ok ...","reason":""}
//
// exitCode is pointer-omitempty: present whenever the exit code is known
// (including 0), absent — never null — when unknown. Output is bounded (the
// agent truncates honestly with a visible marker); reason names the guard
// rule on a denial, the failure on a failed card, or why an outcome is
// unverified, and is empty for a verified execution.
type turnCard struct {
	Command  string `json:"command"`
	Phase    string `json:"phase"`
	Verified bool   `json:"verified"`
	ExitCode *int   `json:"exitCode,omitempty"`
	Output   string `json:"output"`
	Reason   string `json:"reason"`
	// Uncertain and Question are the additive optional ask-don't-guess
	// fields (wave 7, S3): pointer-omitempty so they never appear as null
	// and stay absent when the card is not uncertain — the frozen wave-6
	// envelopes stay byte-identical without them.
	Uncertain *bool   `json:"uncertain,omitempty"`
	Question  *string `json:"question,omitempty"`
}

// copyIntPtr copies an optional integer so the wire shape never aliases the
// source (a nil stays nil: absent, never null).
func copyIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	n := *p
	return &n
}

// uncertainFields renders the additive optional uncertain/question wire
// fields: both nil (absent) unless the card is uncertain, in which case
// uncertain is true and question carries what the owner can do.
func uncertainFields(uncertain bool, question string) (*bool, *string) {
	if !uncertain {
		return nil, nil
	}
	u := true
	var q *string
	if question != "" {
		s := question
		q = &s
	}
	return &u, q
}

// redactedString runs s through the pure credential redaction pass
// (wave 7, S2): a secret-bearing card string carries the visible marker
// on the wire too; non-secret text is byte-identical.
func redactedString(s string) string {
	out, _ := redact.Redact(s)
	return out
}

// turnCardsFromAgent renders a turn's cards from the loop's report. An
// empty slice renders nil: the additive "cards" key is absent (never
// cards:null) and the frozen envelope stays byte-identical.
func turnCardsFromAgent(cards []agent.TurnCard) *[]turnCard {
	if len(cards) == 0 {
		return nil
	}
	out := make([]turnCard, len(cards))
	for i, c := range cards {
		question := redactedString(c.Question)
		uncertain, questionPtr := uncertainFields(c.Uncertain, question)
		out[i] = turnCard{
			Command:   redactedString(c.Command),
			Phase:     c.Phase,
			Verified:  c.Verified,
			ExitCode:  copyIntPtr(c.ExitCode),
			Output:    redactedString(c.Output),
			Reason:    redactedString(c.Reason),
			Uncertain: uncertain,
			Question:  questionPtr,
		}
	}
	return &out
}

// turnCardsFromRecord renders the whole session's cards from the durable
// session record. An empty slice renders nil: the additive "cards" key is
// absent (never cards:null) and the frozen transcript body stays
// byte-identical.
func turnCardsFromRecord(cards []session.Card) *[]turnCard {
	if len(cards) == 0 {
		return nil
	}
	out := make([]turnCard, len(cards))
	for i, c := range cards {
		question := redactedString(c.Question)
		uncertain, questionPtr := uncertainFields(c.Uncertain, question)
		out[i] = turnCard{
			Command:   redactedString(c.Command),
			Phase:     c.Phase,
			Verified:  c.Verified,
			ExitCode:  copyIntPtr(c.ExitCode),
			Output:    redactedString(c.Output),
			Reason:    redactedString(c.Reason),
			Uncertain: uncertain,
			Question:  questionPtr,
		}
	}
	return &out
}

// sessionStep is one entry of the additive "steps" array on a GET
// /api/sessions entry: the typed plan ledger of the session —
// {"index":1,"command":"...","state":"pending|running|verified|denied|failed"}.
// Index is 1-based, in the session's chronological order.
type sessionStep struct {
	Index   int    `json:"index"`
	Command string `json:"command"`
	State   string `json:"state"`
}

// The honest step states of the pinned plan ledger (wave 6, S2). A step
// that did not run is pending, never verified; an unverified outcome is
// never shown as a pass either. "running" is part of the declared enum (the
// live state of a step in flight — the presence surface); a persisted
// record is written at step boundaries, so no persisted step is in flight.
const (
	stepStatePending  = "pending"
	stepStateVerified = "verified"
	stepStateDenied   = "denied"
	stepStateFailed   = "failed"
)

// stepStateFromCard maps one persisted card to its honest ledger state:
// only an executed-and-verified card is a verified pass; a denial is
// denied, a failure failed, and a proposal that did not run — like any
// executed-but-unverified outcome — is pending (never a pass the ledger
// cannot prove).
func stepStateFromCard(c session.Card) string {
	switch c.Phase {
	case agent.CardPhaseExecuted:
		if c.Verified {
			return stepStateVerified
		}
		return stepStatePending
	case agent.CardPhaseDenied:
		return stepStateDenied
	case agent.CardPhaseFailed:
		return stepStateFailed
	default:
		// proposed (not executed) and any unknown phase: pending, never
		// verified.
		return stepStatePending
	}
}

// sessionStepsFromCards derives the plan-ledger steps from the record's
// persisted cards: one step per card in chronological order. An empty card
// list renders nil: the additive "steps" key is absent (never steps:null)
// and a record without cards keeps its exact entry shape.
func sessionStepsFromCards(cards []session.Card) *[]sessionStep {
	if len(cards) == 0 {
		return nil
	}
	steps := make([]sessionStep, len(cards))
	for i, c := range cards {
		steps[i] = sessionStep{Index: i + 1, Command: redactedString(c.Command), State: stepStateFromCard(c)}
	}
	return &steps
}
