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
		Name:     "echo",
		Protocol: ProtocolBuiltin,
		New:      func() agent.Provider { return EchoProvider{} },
	}
}

func stubConnector() Connector {
	return Connector{
		Name:     "stub",
		Protocol: ProtocolBuiltin,
		New:      func() agent.Provider { return agent.StubProvider{} },
	}
}

// TestDeclaredNamePrecedence pins the declaration resolution: an explicitly
// set flag value wins over env PIP_PROVIDER, which wins over the default
// name (jai_inference).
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
		{"empty flag value falls through to env", true, "", "stub", "stub"},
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
	if err := r.Register(Connector{Name: "", Protocol: ProtocolBuiltin, New: func() agent.Provider { return EchoProvider{} }}); err == nil {
		t.Error("Register with empty name: expected error, got nil")
	}
	if err := r.Register(Connector{Name: "x", Protocol: ProtocolBuiltin, New: nil}); err == nil {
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
// connectors: the deterministic stub, the echo connector and the command
// provider are registered; the default name jai_inference is NOT (the
// jai_inference repository does not exist yet — feature doc Log L6), so it
// must resolve honestly to a missing-transport error.
func TestDefaultRegistryDeclaresBuiltInConnectors(t *testing.T) {
	r := Default()
	for _, name := range []string{"stub", "echo", "commands"} {
		if _, ok := r.Get(name); !ok {
			t.Errorf("Default() does not declare connector %q", name)
		}
	}
	if _, ok := r.Get(DefaultName); ok {
		t.Errorf("Default() must not declare a transport for %q (jai_inference does not exist yet)", DefaultName)
	}
	_, err := r.Resolve(DefaultName)
	if err == nil {
		t.Fatalf("Resolve(%q): expected missing-transport error, got nil", DefaultName)
	}
	if !strings.Contains(err.Error(), DefaultName) {
		t.Errorf("missing-transport error does not name %q: %s", DefaultName, err.Error())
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
