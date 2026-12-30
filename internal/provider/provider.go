// Package provider implements PIP's declared provider connector seam: a
// registry of declared connectors and the declaration resolution that
// picks the active one.
//
// The connector is declared, the provider is not baked in: the loop keeps
// speaking only the agent.Provider interface, and the adapter here maps a
// registered Connector to it. The active connector is declared by the CLI
// (-provider), over env PIP_PROVIDER, over the default name "jai_inference"
// (the jai_org family default).
//
// Honesty rule: if the declared name has no registered transport, Resolve
// fails naming the missing connector — never a silent fallback to another
// provider, never a fake success. The default name jai_inference resolves
// to the omlx-client transport adapter (JaiInferenceProvider,
// jai_inference.go) over jai-inference's public CLI surface; an
// unavailable omlx-client fails the run honestly (exit 2), never a silent
// fallback, never a fake success.
package provider

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// DefaultName is the default declared connector name: inference via
// jai_inference, the jai_org family default. It resolves to the
// omlx-client transport adapter (JaiInferenceProvider) over jai-inference's
// public CLI surface; when omlx-client is unavailable the run fails
// honestly (exit 2), never a silent fallback.
const DefaultName = "jai_inference"

// Message is one turn of the conversation a provider conversation call
// carries (T1a, S1): the speaker's role and the turn's text. The roles in
// PIP's loop are "user" (the owner's prompt), "assistant" (the model's
// reply) and "observation" (the harness feedback after a proposed command:
// the command's stdout/stderr and exit code, or the guard's denial rule —
// T1b, S3). The conversation lives in PIP, not in the connector:
// omlx-client exposes no history or session flag (odd/tasks/pip-agent-turn.md
// L4), so Chat serializes the turns into the prompt.
type Message struct {
	// Role is the turn's speaker ("user", "assistant" or "observation" in
	// PIP's loop).
	Role string
	// Text is the turn's content.
	Text string
}

// Connector is a declared provider connector: a name plus the transport
// that speaks it. The loop never sees a Connector — only the agent.Provider
// the adapter (Adapt) produces. Connectors are declared by name only: a
// protocol-classified surface (e.g. jai_faust's ACP connector) arrives with
// its own registration when the transport that consumes it ships — a dead
// classification field that mislabels out-of-process transports was
// removed instead.
type Connector struct {
	// Name is the declared connector name (e.g. "stub", "echo",
	// "commands"; the default is "jai_inference").
	Name string
	// New builds the agent.Provider for this connector. It is the
	// registered transport.
	New func() agent.Provider
}

// Adapt maps a registered Connector to the agent.Provider the loop speaks.
// This is the only place a Connector becomes a Provider.
func Adapt(c Connector) agent.Provider {
	return c.New()
}

// Registry holds the registered connectors, keyed by declared name.
type Registry struct {
	connectors map[string]Connector
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{connectors: make(map[string]Connector)}
}

// Register adds a connector. It rejects an empty name, a nil transport
// factory and a duplicate name.
func (r *Registry) Register(c Connector) error {
	if c.Name == "" {
		return fmt.Errorf("provider: connector name is empty")
	}
	if c.New == nil {
		return fmt.Errorf("provider: connector %q: nil transport factory", c.Name)
	}
	if _, dup := r.connectors[c.Name]; dup {
		return fmt.Errorf("provider: connector %q is already registered", c.Name)
	}
	r.connectors[c.Name] = c
	return nil
}

// Get returns the connector registered under name, if any.
func (r *Registry) Get(name string) (Connector, bool) {
	c, ok := r.connectors[name]
	return c, ok
}

// Names lists the registered connector names, sorted deterministically.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.connectors))
	for name := range r.connectors {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Resolve maps a declared connector name to its agent.Provider through the
// adapter. An unregistered name fails honestly: the error names the missing
// connector and lists the registered ones — never a silent fallback.
func (r *Registry) Resolve(name string) (agent.Provider, error) {
	c, ok := r.connectors[name]
	if !ok {
		return nil, fmt.Errorf("provider connector %q has no registered transport (registered: %s)", name, strings.Join(r.Names(), ", "))
	}
	return Adapt(c), nil
}

// Default returns the registry with the built-in declared connectors: the
// deterministic stub, the deterministic echo connector, the command
// provider and the default name jai_inference (the jai-inference
// omlx-client transport adapter). An unavailable omlx-client fails the run
// honestly at call time (exit 2), never a fake success.
func Default() *Registry {
	r := NewRegistry()
	// The deterministic stub stays a declared connector.
	mustRegister(r, Connector{
		Name: "stub",
		New:  func() agent.Provider { return agent.StubProvider{} },
	})
	// The second distinct declared connector, used by the swap tests.
	mustRegister(r, Connector{
		Name: "echo",
		New:  func() agent.Provider { return EchoProvider{} },
	})
	// The command provider, now a declared connector: the faust
	// wiring declares it with -provider commands.
	mustRegister(r, Connector{
		Name: "commands",
		New:  func() agent.Provider { return agent.CommandProvider{} },
	})
	// The default declared connector: the jai-inference transport adapter.
	// It speaks `omlx-client chat --envelope`; an unavailable omlx-client
	// fails the run honestly, never a fake success.
	mustRegister(r, Connector{
		Name: DefaultName,
		New:  func() agent.Provider { return &JaiInferenceProvider{} },
	})
	// The local OpenAI-compatible endpoint connector: a declared local
	// endpoint (-openai-url / env PIP_OPENAI_URL) listed and selectable in
	// the model selector. Resolving it without a URL fails closed as a CLI
	// usage error; no auth header, no cloud.
	mustRegister(r, Connector{
		Name: OpenAICompatName,
		New:  func() agent.Provider { return &OpenAICompatProvider{} },
	})
	return r
}

func mustRegister(r *Registry, c Connector) {
	if err := r.Register(c); err != nil {
		panic(err)
	}
}

// DeclaredName applies the declaration precedence: an explicitly set flag
// wins over env PIP_PROVIDER, which wins over DefaultName. "Flag was set"
// is the declaration signal even when the value is empty: a
// declared-but-empty connector name
// resolves to nothing and fails as a usage error at the CLI — it never
// silently falls through to env or the default.
func DeclaredName(flagSet bool, flagValue, envValue string) string {
	if flagSet {
		return flagValue
	}
	if envValue != "" {
		return envValue
	}
	return DefaultName
}

// EnvVar is the environment variable that declares the active connector
// when -provider is not set.
const EnvVar = "PIP_PROVIDER"

// DeclaredFromEnv reads the env declaration.
func DeclaredFromEnv() string {
	return os.Getenv(EnvVar)
}
