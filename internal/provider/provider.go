// Package provider implements PIP's declared provider connector seam
// (T3, spec S2 / roadmap PIP-02): a registry of declared connectors and
// the declaration resolution that picks the active one.
//
// The connector is declared, the provider is not baked in: the loop keeps
// speaking only the agent.Provider interface, and the adapter here maps a
// registered Connector to it. The active connector is declared by the CLI
// (-provider), over env PIP_PROVIDER, over the default name "jai_inference"
// (the jai_org family default, Q7).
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
// jai_inference, the jai_org family default (Q7). It resolves to the
// omlx-client transport adapter (JaiInferenceProvider) over jai-inference's
// public CLI surface; when omlx-client is unavailable the run fails
// honestly (exit 2), never a silent fallback.
const DefaultName = "jai_inference"

// Protocol names the declaration protocol of a connector.
const (
	// ProtocolBuiltin marks a connector whose transport is registered
	// in-process (the deterministic connectors and the command provider).
	ProtocolBuiltin = "builtin"
	// ProtocolACP marks a connector declared through jai_faust's `acp`
	// surface (jai_faust SPEC §10.12: the declarative ACP connector
	// surface — declared only, never connects). No ACP transport is
	// registered in this unit; the declaration point is reserved for the
	// follow-up that ships the concrete transport.
	ProtocolACP = "acp"
)

// Connector is a declared provider connector: a name plus the transport
// that speaks it. The loop never sees a Connector — only the agent.Provider
// the adapter (Adapt) produces.
type Connector struct {
	// Name is the declared connector name (e.g. "stub", "echo",
	// "commands"; the default is "jai_inference").
	Name string
	// Protocol names the declaration protocol (ProtocolBuiltin or
	// ProtocolACP).
	Protocol string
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
	// The deterministic stub stays a declared connector (T1).
	mustRegister(r, Connector{
		Name:     "stub",
		Protocol: ProtocolBuiltin,
		New:      func() agent.Provider { return agent.StubProvider{} },
	})
	// The second distinct declared connector, used by the swap tests.
	mustRegister(r, Connector{
		Name:     "echo",
		Protocol: ProtocolBuiltin,
		New:      func() agent.Provider { return EchoProvider{} },
	})
	// The T2 command provider, now a declared connector: the faust
	// wiring declares it with -provider commands.
	mustRegister(r, Connector{
		Name:     "commands",
		Protocol: ProtocolBuiltin,
		New:      func() agent.Provider { return agent.CommandProvider{} },
	})
	// The default declared connector: the jai-inference transport adapter
	// (feature odd/tasks/pip-jai-inference.md T1). It speaks
	// `omlx-client chat --envelope`; an unavailable omlx-client fails the
	// run honestly, never a fake success.
	mustRegister(r, Connector{
		Name:     DefaultName,
		Protocol: ProtocolBuiltin,
		New:      func() agent.Provider { return &JaiInferenceProvider{} },
	})
	return r
}

func mustRegister(r *Registry, c Connector) {
	if err := r.Register(c); err != nil {
		panic(err)
	}
}

// DeclaredName applies the declaration precedence: an explicitly set flag
// value wins over env PIP_PROVIDER, which wins over DefaultName.
func DeclaredName(flagSet bool, flagValue, envValue string) string {
	if flagSet && flagValue != "" {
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
