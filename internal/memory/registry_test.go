package memory

import (
	"context"
	"strings"
	"testing"
)

// staticMemoryAdapter is a deterministic stand-in backend used by the
// plug-in tests: it proves a declared non-default backend resolves and runs
// through the registry, speaking only the Adapter interface.
type staticMemoryAdapter struct {
	name string
	doc  string
}

func (a *staticMemoryAdapter) Name() string { return a.name }

func (a *staticMemoryAdapter) Search(_ context.Context, _ string) (string, error) {
	return a.doc, nil
}

func (a *staticMemoryAdapter) Context(_ context.Context, _ string, _ int) (string, error) {
	return a.doc, nil
}

// TestDefaultRegistryResolvesRhizoma pins the default declaration at the
// registry: the declared
// default memory backend is Rhizoma, registered under the declared default
// name "rhizoma", and the default registry declares exactly that adapter.
func TestDefaultRegistryResolvesRhizoma(t *testing.T) {
	reg := Default()
	c, ok := reg.Get(DefaultAdapterName)
	if !ok {
		t.Fatalf("the default memory registry does not declare %q", DefaultAdapterName)
	}
	a := c.New()
	if a.Name() != "rhizoma" {
		t.Errorf("the declared default memory adapter reports %q, want %q", a.Name(), "rhizoma")
	}
	// The default backend is the Rhizoma adapter: it must be the CLI-backed
	// transport, never a stub pretending to be one.
	rhizoma, ok := a.(*RhizomaAdapter)
	if !ok {
		t.Errorf("the declared default memory adapter is %T, want the Rhizoma CLI transport (*memory.RhizomaAdapter)", a)
		return
	}
	if rhizoma == nil {
		t.Error("the declared default memory adapter transport is nil")
	}
	names := reg.Names()
	if len(names) != 1 || names[0] != "rhizoma" {
		t.Errorf("the default registry declares %q, want exactly [rhizoma]", names)
	}
}

// TestResolveUnknownNameFailsNamingIt pins the registry's honesty contract
// (the unknown-name surface, mirroring the connector registry): an
// unknown declared name fails naming it and listing the registered ones —
// never a silent default substitution.
func TestResolveUnknownNameFailsNamingIt(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(Connector{Name: "rhizoma", New: func() Adapter { return &RhizomaAdapter{} }}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	_, err := reg.Resolve("bogus-memory")
	if err == nil {
		t.Fatal("Resolve with an unknown name: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "bogus-memory") {
		t.Errorf("error does not name the unknown adapter:\n%s", err)
	}
	if !strings.Contains(err.Error(), "rhizoma") {
		t.Errorf("error does not list the registered adapters:\n%s", err)
	}
}

// TestRegisterGuards pins the registry's registration guards, mirroring the
// connector registry: an empty name, a nil transport factory and a duplicate
// name are all rejected.
func TestRegisterGuards(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(Connector{Name: "", New: func() Adapter { return &RhizomaAdapter{} }}); err == nil {
		t.Error("Register with an empty name: expected error, got nil")
	}
	if err := reg.Register(Connector{Name: "rhizoma", New: nil}); err == nil {
		t.Error("Register with a nil transport factory: expected error, got nil")
	}
	if err := reg.Register(Connector{Name: "rhizoma", New: func() Adapter { return &RhizomaAdapter{} }}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := reg.Register(Connector{Name: "rhizoma", New: func() Adapter { return &RhizomaAdapter{} }}); err == nil {
		t.Error("Register with a duplicate name: expected error, got nil")
	}
}

// TestBackendPlugsInByDeclarationAlone pins the declaration-only contract:
// a different backend plugs in
// by declaration alone — it registers under its own declared name and
// resolves through the registry speaking only the Adapter interface. No
// change to the agent loop or the core is involved: the loop and the
// resolution keep speaking the interface, never the backend.
func TestBackendPlugsInByDeclarationAlone(t *testing.T) {
	reg := NewRegistry()
	if err := reg.Register(Connector{
		Name: "test-backend",
		New:  func() Adapter { return &staticMemoryAdapter{name: "test-backend", doc: `{"results":[{"id":"alt"}]}`} },
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	// The declared non-default backend actually resolves and runs.
	var a Adapter
	a, err := reg.Resolve("test-backend")
	if err != nil {
		t.Fatalf("Resolve of a declared non-default backend: %v", err)
	}
	if a.Name() != "test-backend" {
		t.Errorf("resolved adapter name = %q, want %q", a.Name(), "test-backend")
	}
	got, err := a.Search(t.Context(), "q")
	if err != nil {
		t.Fatalf("Search on the declared non-default backend: %v", err)
	}
	if got != `{"results":[{"id":"alt"}]}` {
		t.Errorf("Search document = %q, want the backend's own answer", got)
	}
	// Names lists the registered adapters deterministically.
	names := reg.Names()
	if len(names) != 1 || names[0] != "test-backend" {
		t.Errorf("Names() = %q, want [test-backend]", names)
	}
}

// TestDefaultRegistryIsStable pins the package-level default registry: it is
// the same registry every resolution reads, so a backend registered into it
// is declared-resolvable (the plug-in point of the declaration surface).
func TestDefaultRegistryIsStable(t *testing.T) {
	if Default() != Default() {
		t.Error("Default() does not return the stable package-level registry")
	}
}
