package agent

import "strings"

// ProposalMarker is the documented proposal form — PIP's only
// machine-readable channel between the model and the executor (T1a, S1/S2).
// A model reply proposes a command only through a line that starts exactly
// with this marker, followed by whitespace and one bare command line. The
// marker is spelled out verbatim in SystemPrompt (prompt.go), so the model
// is taught exactly the form this parser accepts; anything else in a reply
// is plain prose and is never executed.
//
// The marker is deliberately unmistakable: an uppercase, spaced phrase that
// never occurs in ordinary conversational prose, so a reply like
// «Hola. Soy PIP.» parses as a plain answer with no proposal (S2).
const ProposalMarker = "PROPOSE CMD:"

// Proposal is the parsed shape of one model reply: either the final answer
// text (no command proposed) or one proposed command (T1a, S1/S2).
type Proposal struct {
	// Answer is the model's plain-text answer: the reply with the
	// proposal line removed, every other line kept verbatim and in
	// order. When no command is proposed, Answer is the reply unchanged.
	Answer string
	// Command is the one bare command line the reply proposes — the
	// trimmed remainder of the first valid ProposalMarker line. Empty
	// is the honest none state: the reply proposed nothing, so Answer
	// is the whole reply and nothing may be executed (S2).
	Command string
}

// ParseProposal parses one model reply into a Proposal. It is pure and
// deterministic: the same reply always yields the same Proposal.
//
// The rules (documented for the model in SystemPrompt):
//
//   - A line whose trimmed content starts exactly with ProposalMarker,
//     followed by a whitespace separator and a non-empty trimmed
//     remainder, proposes a command: the remainder is the command.
//   - The first valid proposal line wins. Later marker lines are not
//     proposals; they stay verbatim in Answer (only the extracted Command
//     can ever reach the executor).
//   - Everything else is plain prose: the marker mid-line, a lowercase
//     variant, a marker glued to its command, or a marker with an empty
//     command are all NOT proposals and stay verbatim in Answer.
//   - Answer is the reply with the winning proposal line removed; when no
//     proposal is found, Answer is the reply unchanged.
//
// ParseProposal never executes and never invents a command: conversational
// text parses as a plain answer (S2).
func ParseProposal(reply string) Proposal {
	lines := strings.Split(reply, "\n")
	answer := make([]string, 0, len(lines))
	command := ""
	for _, line := range lines {
		if command == "" {
			if cmd, ok := proposalLine(line); ok {
				command = cmd
				continue // the proposal line is machine syntax, not prose
			}
		}
		answer = append(answer, line)
	}
	return Proposal{Answer: strings.Join(answer, "\n"), Command: command}
}

// proposalLine reports whether one line is a valid proposal line and
// returns its command: the line, trimmed of surrounding whitespace, must
// start exactly with ProposalMarker followed by a whitespace separator,
// and the remainder after the marker must be non-empty once trimmed.
func proposalLine(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, ProposalMarker) {
		return "", false
	}
	rest := trimmed[len(ProposalMarker):]
	if rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
		return "", false
	}
	cmd := strings.TrimSpace(rest)
	if cmd == "" {
		return "", false
	}
	return cmd, true
}
