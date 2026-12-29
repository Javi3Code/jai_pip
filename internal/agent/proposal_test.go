package agent

import (
	"strings"
	"testing"
)

// The proposal form is PIP's only machine-readable channel between the
// model and the executor: a line that starts exactly with ProposalMarker
// followed by whitespace and one bare command line. These tests pin the
// S2 rule from the other side: conversational text must never parse as a
// command, and only the documented form may.

// TestParseProposalPlainAnswer pins S2: a conversational reply — including
// the exact defect text «Hola. Soy PIP.» — parses as a plain answer with
// no proposal.
func TestParseProposalPlainAnswer(t *testing.T) {
	cases := []string{
		"Hola. Soy PIP.",
		"como andas?",
		"Soy PIP, tu mascota. ¿En qué te ayudo?",
		"Línea una.\nLínea dos.\nNada que ejecutar aquí.",
		"El comando ls lista archivos; nada más.",
		"",
		"   ",
	}
	for _, reply := range cases {
		got := ParseProposal(reply)
		if got.Command != "" {
			t.Errorf("ParseProposal(%q) proposed command %q, want no proposal (S2: conversational text is never a command)", reply, got.Command)
		}
		if got.Answer != reply {
			t.Errorf("ParseProposal(%q).Answer = %q, want the reply unchanged", reply, got.Answer)
		}
	}
}

// TestParseProposalSingleProposal pins the happy path: one marker line is
// extracted as the command, and the answer is the reply minus that line
// (the other lines keep their order and content).
func TestParseProposalSingleProposal(t *testing.T) {
	reply := "Sure, let me check the repo.\n" + ProposalMarker + " ls -la\nThat should list it."
	got := ParseProposal(reply)
	if got.Command != "ls -la" {
		t.Errorf("Command = %q, want %q", got.Command, "ls -la")
	}
	want := "Sure, let me check the repo.\nThat should list it."
	if got.Answer != want {
		t.Errorf("Answer = %q, want %q (the reply minus the proposal line)", got.Answer, want)
	}
}

// TestParseProposalMarkerIsExact pins that only the exact documented form
// proposes: the marker must start the line (after optional surrounding
// whitespace), must be followed by whitespace, must carry a non-empty
// command, and is case-sensitive. Everything else stays plain prose.
func TestParseProposalMarkerIsExact(t *testing.T) {
	cases := []struct {
		name  string
		reply string
	}{
		{"marker glued to the command (no whitespace separator)", "PROPOSE CMD:ls -la"},
		{"marker alone on its line", "Let me look.\n" + ProposalMarker},
		{"marker with only whitespace after it", "Let me look.\n" + ProposalMarker + "   "},
		{"lowercase marker", "ok\npropose cmd: ls -la"},
		{"marker mid-line (prose mentioning it)", "I could PROPOSE CMD: ls -la if you want."},
		{"marker inside a fenced block without the line form", "```\nsee: " + ProposalMarker + " ls\n```"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseProposal(tc.reply)
			if got.Command != "" {
				t.Errorf("Command = %q, want no proposal", got.Command)
			}
			if got.Answer != tc.reply {
				t.Errorf("Answer = %q, want the reply unchanged", got.Answer)
			}
		})
	}
}

// TestParseProposalSurroundingWhitespaceTolerated pins that a valid marker
// line with surrounding whitespace still proposes: the command is the
// trimmed remainder after the marker.
func TestParseProposalSurroundingWhitespaceTolerated(t *testing.T) {
	got := ParseProposal("answer\n  " + ProposalMarker + "   git status  \nmore")
	if got.Command != "git status" {
		t.Errorf("Command = %q, want %q", got.Command, "git status")
	}
	want := "answer\nmore"
	if got.Answer != want {
		t.Errorf("Answer = %q, want %q", got.Answer, want)
	}
}

// TestParseProposalCommandMayContainColons pins that the command is the
// whole trimmed remainder of the line: colons, quotes and spaces inside
// the command are part of it.
func TestParseProposalCommandMayContainColons(t *testing.T) {
	cmd := `git commit -m "fix: typo"`
	got := ParseProposal("done\n" + ProposalMarker + " " + cmd)
	if got.Command != cmd {
		t.Errorf("Command = %q, want %q", got.Command, cmd)
	}
}

// TestParseProposalFirstProposalWins pins the deterministic rule for a
// reply carrying more than one marker line: the first valid marker line is
// the proposal; later marker lines are not proposals and stay verbatim in
// the answer (only the extracted command can ever reach the executor).
func TestParseProposalFirstProposalWins(t *testing.T) {
	second := ProposalMarker + " rm -rf /"
	reply := "first\n" + ProposalMarker + " ls\n" + second
	got := ParseProposal(reply)
	if got.Command != "ls" {
		t.Errorf("Command = %q, want %q (the first proposal)", got.Command, "ls")
	}
	if strings.Contains(got.Answer, "ls\n") {
		t.Errorf("Answer still carries the proposal line: %q", got.Answer)
	}
	if !strings.Contains(got.Answer, second) {
		t.Errorf("Answer does not keep the later marker line verbatim: %q", got.Answer)
	}
	if got.Answer != "first\n"+second {
		t.Errorf("Answer = %q, want %q", got.Answer, "first\n"+second)
	}
}

// TestProposalMarkerMatchesSystemPrompt pins the drift guard between the
// parser's marker and the system prompt that documents it: the model is
// only ever taught the form the parser accepts.
func TestProposalMarkerMatchesSystemPrompt(t *testing.T) {
	if ProposalMarker != "PROPOSE CMD:" {
		t.Errorf("ProposalMarker = %q, want %q", ProposalMarker, "PROPOSE CMD:")
	}
	if !strings.Contains(SystemPrompt, ProposalMarker) {
		t.Errorf("SystemPrompt does not document the proposal marker %q", ProposalMarker)
	}
}
