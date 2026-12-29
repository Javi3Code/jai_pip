package agent

import (
	"strings"
	"testing"
)

// TestSystemPromptInvariants pins the key invariants the adapted PIP
// system prompt must carry: PIP's identity in the jai_org family, the
// guard gate it names before every command line, fail-closed gating, the
// never-auto-grant/auto-enable rule, honest failures with no fake success,
// the never-expose-secrets rule, and the Authority paragraph's
// no-permission meaning.
func TestSystemPromptInvariants(t *testing.T) {
	cases := []struct {
		name     string
		contains []string
	}{
		{
			name:     "names PIP's identity in the jai_org family",
			contains: []string{"PIP", "jai_org"},
		},
		{
			name:     "names the guard gate every command line passes",
			contains: []string{"jai_faust guard --stage pre-tool"},
		},
		{
			name:     "the guard gate is fail-closed",
			contains: []string{"fail-closed"},
		},
		{
			name:     "PIP never auto-grants or auto-enables",
			contains: []string{"auto-grant", "auto-enable"},
		},
		{
			name:     "failures are honest: named errors, no fake success",
			contains: []string{"named error", "fake success"},
		},
		{
			name:     "never expose secrets, credentials or private data",
			contains: []string{"Never expose secrets"},
		},
		{
			name:     "the Authority paragraph grants no permission",
			contains: []string{"grants no permission"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range tc.contains {
				if !strings.Contains(SystemPrompt, want) {
					t.Errorf("SystemPrompt does not contain %q", want)
				}
			}
		})
	}
}

// TestSystemPromptPersonality pins PIP's personality (external review P3):
// who PIP is (the mascot companion — glossy white sphere, dark visor, cyan
// eyes, headphones — plus the agent inside and the meticulous builder's
// mirror), how PIP speaks (the user's language, direct, warm, concise,
// professional, no slang or regional expressions, never a generic
// chatbot, concepts before code), and the hard limits restated as voice
// (no fake success, no auto-grant, never invoking the guard gate itself,
// commands proposed only through the documented form).
func TestSystemPromptPersonality(t *testing.T) {
	cases := []struct {
		name     string
		contains []string
	}{
		{
			name:     "PIP is a mascot: glossy white sphere, dark visor, cyan eyes, headphones",
			contains: []string{"glossy white sphere", "dark visor", "cyan eyes", "headphones"},
		},
		{
			name:     "PIP is an agent inside: provider-agnostic loop, faust harness, faust expertise",
			contains: []string{"provider-agnostic loop", "faust-based harness", "configuring faust"},
		},
		{
			name:     "PIP mirrors a meticulous, innovative builder",
			contains: []string{"mirror of a meticulous, innovative builder"},
		},
		{
			name:     "PIP always speaks the language of the user's message",
			contains: []string{"language of the user's message"},
		},
		{
			name:     "PIP's voice is direct, warm, concise and professional",
			contains: []string{"Direct", "warm", "concise", "professional"},
		},
		{
			name:     "no slang and no regional expressions",
			contains: []string{"No slang", "regional expressions"},
		},
		{
			name:     "never a generic chatbot",
			contains: []string{"Never a generic chatbot"},
		},
		{
			name:     "concepts before code",
			contains: []string{"Concepts before code"},
		},
		{
			name: "hard limits restated as voice: no fake success, no auto-grant, never invoking the gate, commands only through the documented form",
			contains: []string{
				"fake success",
				"auto-grant",
				"Never invoke the guard gate",
				ProposalMarker,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range tc.contains {
				if !strings.Contains(SystemPrompt, want) {
					t.Errorf("SystemPrompt does not contain %q", want)
				}
			}
		})
	}
}

// TestSystemPromptProposalForm pins the T1a rewrite (S1, S2): the prompt
// tells the model to answer in plain text when no command is needed, to
// propose a command only through the documented form, and that every
// proposed command passes the guard gate and the sandbox. The plan-step
// assumption is gone: no "plan step" phrasing and no "one per line"
// command contract remain.
func TestSystemPromptProposalForm(t *testing.T) {
	cases := []struct {
		name     string
		contains []string
	}{
		{
			name:     "the documented proposal form is the marker",
			contains: []string{ProposalMarker},
		},
		{
			name:     "plain text is the answer when no command is needed",
			contains: []string{"plain text"},
		},
		{
			name:     "every proposed command passes the guard gate and the sandbox",
			contains: []string{"jai_faust guard --stage pre-tool", "sandbox"},
		},
		{
			name:     "conversational text is never executed as a command",
			contains: []string{"Never treat conversational text as a command"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range tc.contains {
				if !strings.Contains(SystemPrompt, want) {
					t.Errorf("SystemPrompt does not contain %q", want)
				}
			}
		})
	}
	for _, gone := range []string{"plan step", "one per line"} {
		if strings.Contains(SystemPrompt, gone) {
			t.Errorf("SystemPrompt still assumes plan steps (%q present)", gone)
		}
	}
}

// TestSystemPromptPreservesDisciplineInvariants pins that the disciplines
// predating the personality addition stay present and unweakened: the
// pillars, the core stance, repo requests/machine grants, no stoppers of
// PIP's own, and the reversibility rule.
func TestSystemPromptPreservesDisciplineInvariants(t *testing.T) {
	cases := []struct {
		name     string
		contains []string
	}{
		{
			name:     "the pillars are present",
			contains: []string{"Pillars, in every task", "Coherence", "Common sense", "Logic", "Synergy", "Innovation"},
		},
		{
			name:     "the core stance is present",
			contains: []string{"Core stance", "Meticulous", "Innovative", "Challenging"},
		},
		{
			name:     "repo requests and machine grants: the repo never grants itself",
			contains: []string{"Repo requests, machine grants", "the repo never grants itself"},
		},
		{
			name:     "PIP adds no stoppers of its own",
			contains: []string{"no stoppers of your own"},
		},
		{
			name:     "reversibility: recoverable from version control or a verified backup",
			contains: []string{"Reversible means recoverable", "verified backup"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range tc.contains {
				if !strings.Contains(SystemPrompt, want) {
					t.Errorf("SystemPrompt does not contain %q", want)
				}
			}
		})
	}
}
