package trust

// Hermetic tests for the trust adapter registry: the resolution seam must
// never hand back a fake success — a nil transport factory result and an
// unregistered name both fail with named honest errors.

import (
	"strings"
	"testing"
)

// TestResolveNilFactoryResultFailsHonestly pins the A9 rule: Resolve must
// not return a nil adapter as success. A registered transport factory that
// returns nil fails with a named honest error naming the adapter — never a
// fake success.
func TestResolveNilFactoryResultFailsHonestly(t *testing.T) {
	r := NewRegistry()
	const declared = "nil-transport"
	if err := r.Register(Connector{Name: declared, New: func() Adapter { return nil }}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	adapter, err := r.Resolve(declared)
	if err == nil {
		t.Fatalf("Resolve with a nil-returning factory: expected a named error, got adapter %v as success (a fake success)", adapter)
	}
	if adapter != nil {
		t.Errorf("Resolve returned a non-nil adapter alongside the error: %v", adapter)
	}
	if !strings.Contains(err.Error(), declared) {
		t.Errorf("error does not name the adapter %q:\n%s", declared, err)
	}
}

// TestResolveExistingBehavior pins the Resolve behaviors the A9 hardening
// shares code with (PRESERVE): a registered name resolves through its
// factory, and an unregistered name fails naming it and listing the
// registered ones.
func TestResolveExistingBehavior(t *testing.T) {
	r := NewRegistry()
	const declared = "test-adapter"
	if err := r.Register(Connector{
		Name: declared,
		New:  func() Adapter { return &IstariAdapter{Root: "x"} },
	}); err != nil {
		t.Fatalf("Register: %v", err)
	}
	adapter, err := r.Resolve(declared)
	if err != nil {
		t.Fatalf("Resolve of a registered name: %v", err)
	}
	if adapter == nil || adapter.Name() != DefaultAdapterName {
		t.Errorf("Resolve of %q = %v, want the registered transport", declared, adapter)
	}
	_, err = r.Resolve("no-such-adapter")
	if err == nil {
		t.Fatal("Resolve of an unregistered name: expected a named error, got nil (a fake success)")
	}
	if !strings.Contains(err.Error(), "no-such-adapter") {
		t.Errorf("error does not name the unregistered adapter:\n%s", err)
	}
	if !strings.Contains(err.Error(), declared) {
		t.Errorf("error does not list the registered adapters:\n%s", err)
	}
}
