package provider

import (
	"context"
	"fmt"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// EchoProvider is the second distinct declared connector: a deterministic
// echo/record connector. It echoes the prompt back as its single plan step
// and each step back as its observation. It exists so the exit criterion —
// changing the declared connector changes the provider — is provable
// offline, with no network and no real binaries.
type EchoProvider struct{}

// Name implements agent.Provider.
func (EchoProvider) Name() string { return "echo" }

// Plan implements agent.Provider deterministically.
func (EchoProvider) Plan(ctx context.Context, prompt string, c agent.Contract) ([]string, error) {
	return []string{"echo: " + prompt}, nil
}

// Act implements agent.Provider deterministically.
func (EchoProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "echo: " + step, nil
}

// Converse implements agent.ConversationProvider deterministically (T1b,
// S1): the echo connector answers the conversation's most recent turn
// echoed back — the honest echo of the turn it received. It never proposes
// a command, so a conversational turn through the echo connector always
// ends on the first answer with nothing executed (S2).
func (EchoProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	if len(messages) == 0 {
		return "", fmt.Errorf("echo: conversation carries no messages")
	}
	last := messages[len(messages)-1]
	return "echo: " + last.Text, nil
}
