package memory

import (
	"fmt"
	"sort"
	"strings"
)

// DefaultAdapterName is the declared default memory adapter name (S5, the
// PIP-12 declaration surface): it stays "rhizoma". The declaration surface —
// the role, the declared name and env PIP_MEMORY_ADAPTER — lives in the
// provider package; this is the transport side's single source of truth for
// the default name.
const DefaultAdapterName = "rhizoma"

// BackendRhizoma is the backend the default adapter speaks over (S1): the
// error messages name the backend, never just the adapter.
const BackendRhizoma = "Rhizoma"

// Connector is a registered memory adapter: a declared name plus the
// transport that speaks it. A different backend plugs in by declaration
// alone (S2): it registers under its own declared name here, and the
// declaration (env PIP_MEMORY_ADAPTER) names it — no change to the agent
// loop or the core, which keep speaking only the Adapter interface.
type Connector struct {
	// Name is the declared adapter name (e.g. "rhizoma").
	Name string
	// New builds the Adapter for this connector. It is the registered
	// transport.
	New func() Adapter
}

// Registry holds the registered memory adapters, keyed by declared name.
type Registry struct {
	adapters map[string]Connector
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{adapters: make(map[string]Connector)}
}

// Register adds an adapter. It rejects an empty name, a nil transport
// factory and a duplicate name — the same guards as the provider
// connector registry.
func (r *Registry) Register(c Connector) error {
	if c.Name == "" {
		return fmt.Errorf("memory: adapter name is empty")
	}
	if c.New == nil {
		return fmt.Errorf("memory: adapter %q: nil transport factory", c.Name)
	}
	if _, dup := r.adapters[c.Name]; dup {
		return fmt.Errorf("memory: adapter %q is already registered", c.Name)
	}
	r.adapters[c.Name] = c
	return nil
}

// Get returns the adapter registered under name, if any.
func (r *Registry) Get(name string) (Connector, bool) {
	c, ok := r.adapters[name]
	return c, ok
}

// Names lists the registered adapter names, sorted deterministically.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.adapters))
	for name := range r.adapters {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Resolve maps a declared adapter name to its Adapter through the
// registered transport. An unregistered name fails honestly: the error
// names the missing adapter and lists the registered ones — never a silent
// fallback, never a fake success.
func (r *Registry) Resolve(name string) (Adapter, error) {
	c, ok := r.adapters[name]
	if !ok {
		return nil, fmt.Errorf("memory adapter %q has no registered transport (registered: %s)", name, strings.Join(r.Names(), ", "))
	}
	return c.New(), nil
}

// defaultRegistry is the package-level declared registry: the default
// Rhizoma transport under the declared default name. It is the plug-in
// point of the declaration surface — a future backend registers here and
// the declaration names it.
var defaultRegistry = func() *Registry {
	r := NewRegistry()
	if err := r.Register(Connector{
		Name: DefaultAdapterName,
		New:  func() Adapter { return &RhizomaAdapter{} },
	}); err != nil {
		panic(err)
	}
	return r
}()

// Default returns the package-level declared memory adapter registry,
// carrying the default Rhizoma transport under "rhizoma" plus any backend
// registered into it (the plug-in point of the declaration surface).
func Default() *Registry {
	return defaultRegistry
}
