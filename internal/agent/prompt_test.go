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
