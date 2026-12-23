package provider

import (
	"context"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// EchoProvider is the second distinct declared connector (spec S2): a
// deterministic echo/record connector. It echoes the prompt back as its
// single plan step and each step back as its observation. It exists so the
// S2 exit criterion — changing the declared connector changes the provider
// — is provable offline, with no network and no real binaries.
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
