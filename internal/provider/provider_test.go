package provider

import (
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// echoConnector is the second deterministic declared connector used by the
// tests (spec S2 / roadmap PIP-02).
func echoConnector() Connector {
	return Connector{
		Name: "echo",
		New:  func() agent.Provider { return EchoProvider{} },
	}
}

func stubConnector() Connector {
	return Connector{
		Name: "stub",
		New:  func() agent.Provider { return agent.StubProvider{} },
	}
}

// TestDeclaredNamePrecedence pins the declaration resolution: an explicitly
// set flag wins over env PIP_PROVIDER, which wins over the default name
// (jai_inference). "Flag was set" is the declaration signal even when the
// value is empty (R3-EMPTY-PROVIDER-FLAG-IGNORED): a declared-but-empty
// connector name never silently falls through to env or the default — it
// resolves to nothing and fails as a usage error at the CLI.
func TestDeclaredNamePrecedence(t *testing.T) {
	cases := []struct {
		name      string
		flagSet   bool
		flagValue string
		envValue  string
		want      string
	}{
		{"flag beats env", true, "echo", "stub", "echo"},
		{"explicit flag at the default name beats env", true, DefaultName, "stub", DefaultName},
		{"env beats default", false, DefaultName, "stub", "stub"},
		{"default when nothing is declared", false, DefaultName, "", DefaultName},
		{"explicit empty flag is a declared empty name, not a fall-through", true, "", "stub", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DeclaredName(tc.flagSet, tc.flagValue, tc.envValue)
			if got != tc.want {
				t.Errorf("DeclaredName(%v, %q, %q) = %q, want %q", tc.flagSet, tc.flagValue, tc.envValue, got, tc.want)
			}
		})
	}
}

// TestAdaptMapsConnectorToProvider pins the adapter: a registered Connector
// maps to the agent.Provider the loop speaks.
func TestAdaptMapsConnectorToProvider(t *testing.T) {
	c := stubConnector()
	p := Adapt(c)
	if p == nil {
		t.Fatal("Adapt returned nil provider")
	}
	if p.Name() != "stub" {
		t.Errorf("Adapt(c).Name() = %q, want %q", p.Name(), "stub")
	}
}

// TestRegistryResolveMapsConnectorToProvider proves the registry resolves a
// declared name to a working provider through the adapter.
func TestRegistryResolveMapsConnectorToProvider(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(stubConnector()); err != nil {
		t.Fatalf("Register: %v", err)
	}
	p, err := r.Resolve("stub")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if p.Name() != "stub" {
		t.Errorf("Resolve(\"stub\").Name() = %q, want %q", p.Name(), "stub")
	}
}

// TestRegistryResolveUnknownNamesMissingConnector proves an unregistered
// name fails honestly: the error names the missing connector and lists the
// registered ones — never a silent fallback.
func TestRegistryResolveUnknownNamesMissingConnector(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(echoConnector()); err != nil {
		t.Fatalf("Register: %v", err)
	}
	p, err := r.Resolve("jai_inference")
	if err == nil {
		t.Fatalf("Resolve of unregistered connector: expected error, got provider %v", p)
	}
	if p != nil {
		t.Errorf("Resolve of unregistered connector returned a provider: %v", p)
	}
	msg := err.Error()
	if !strings.Contains(msg, `"jai_inference"`) {
		t.Errorf("error does not name the missing connector: %s", msg)
	}
	if !strings.Contains(msg, "no registered transport") {
		t.Errorf("error does not explain the missing transport: %s", msg)
	}
	if !strings.Contains(msg, "echo") {
		t.Errorf("error does not list the registered connectors: %s", msg)
	}
}

// TestRegistryRegisterRejectsInvalid pins the registration invariants.
func TestRegistryRegisterRejectsInvalid(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(Connector{Name: "", New: func() agent.Provider { return EchoProvider{} }}); err == nil {
		t.Error("Register with empty name: expected error, got nil")
	}
	if err := r.Register(Connector{Name: "x", New: nil}); err == nil {
		t.Error("Register with nil transport factory: expected error, got nil")
	}
	if err := r.Register(stubConnector()); err != nil {
		t.Fatalf("Register stub: %v", err)
	}
	if err := r.Register(stubConnector()); err == nil {
		t.Error("Register duplicate name: expected error, got nil")
	}
}

// TestRegistryNamesSorted pins deterministic listing.
func TestRegistryNamesSorted(t *testing.T) {
	r := NewRegistry()
	if err := r.Register(echoConnector()); err != nil {
		t.Fatalf("Register echo: %v", err)
	}
	if err := r.Register(stubConnector()); err != nil {
		t.Fatalf("Register stub: %v", err)
	}
	names := r.Names()
	if len(names) != 2 || names[0] != "echo" || names[1] != "stub" {
		t.Errorf("Names() = %q, want [echo stub]", names)
	}
}

// TestDefaultRegistryDeclaresBuiltInConnectors pins the built-in declared
// connectors: the deterministic stub, the echo connector, the command
// provider and the default name jai_inference are all registered. The
// default name resolves to the jai-inference omlx-client transport adapter
// (feature odd/tasks/pip-jai-inference.md T1); an unavailable omlx-client
// fails the run honestly at call time, never a fake success.
func TestDefaultRegistryDeclaresBuiltInConnectors(t *testing.T) {
	r := Default()
	for _, name := range []string{"stub", "echo", "commands", DefaultName} {
		if _, ok := r.Get(name); !ok {
			t.Errorf("Default() does not declare connector %q", name)
		}
	}
	p, err := r.Resolve(DefaultName)
	if err != nil {
		t.Fatalf("Resolve(%q): %v", DefaultName, err)
	}
	if p.Name() != DefaultName {
		t.Errorf("Resolve(%q).Name() = %q, want %q", DefaultName, p.Name(), DefaultName)
	}
}

// TestEchoProviderIsDeterministic pins the echo connector's determinism.
func TestEchoProviderIsDeterministic(t *testing.T) {
	c := agent.Contract{Name: "fixture-repo", Tasks: []string{"t"}}
	p1, err := EchoProvider{}.Plan(t.Context(), "prompt", c)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	p2, err := EchoProvider{}.Plan(t.Context(), "prompt", c)
	if err != nil {
		t.Fatalf("Plan (second): %v", err)
	}
	if len(p1) != len(p2) {
		t.Fatalf("Plan lengths differ: %d vs %d", len(p1), len(p2))
	}
	for i := range p1 {
		if p1[i] != p2[i] {
			t.Errorf("Plan step %d differs: %q vs %q", i, p1[i], p2[i])
		}
	}
	a1, err := EchoProvider{}.Act(t.Context(), "prompt", "step")
	if err != nil {
		t.Fatalf("Act: %v", err)
	}
	a2, err := EchoProvider{}.Act(t.Context(), "prompt", "step")
	if err != nil {
		t.Fatalf("Act (second): %v", err)
	}
	if a1 != a2 {
		t.Errorf("Act outputs differ: %q vs %q", a1, a2)
	}
	if !strings.Contains(a1, "step") {
		t.Errorf("Act does not echo the step: %q", a1)
	}
	if name := (EchoProvider{}).Name(); name != "echo" {
		t.Errorf("Name() = %q, want %q", name, "echo")
	}
}
