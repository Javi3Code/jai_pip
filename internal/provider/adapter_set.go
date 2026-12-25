package provider

// The declared default adapter set: PIP's default wiring declares the
// public jai_org family — inference over jai_inference, memory over
// Rhizoma, trust/provenance over jai_istari — while every adapter stays
// replaceable by declaration alone (a declared name, never a code change
// in the agent loop, which keeps speaking only its interfaces).
//
// Honesty: a declared adapter whose backend is unavailable fails
// naming the adapter and the missing backend — never a silent fallback to
// another adapter, never a fake success. The inference adapter keeps the
// existing jai_inference behavior (exit 2 when omlx-client is unavailable).
// A declaration naming an unknown adapter fails naming that name —
// never a silent default substitution.
//
// The memory and trust seams started as declared-only seams. Both seams'
// honest failures were replaced by the real transports: the memory role
// resolves through the memory adapter registry — the default "rhizoma" name
// to the Rhizoma transport over the public `rhiz` CLI, and any other
// registered backend by declaration alone — and the trust role resolves
// through the trust adapter registry — the default "jai_istari" name to the
// jai_istari transport over the public `python3 -m istari.saruman` CLI
// (sbom/verify, PYTHONPATH from env PIP_ISTARI_ROOT), and any other
// registered backend by declaration alone. The declaration surface — the
// role, the declared name and the backend — is the contract the transports
// plug into without touching the loop.

import (
	"fmt"
	"os"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

// Role is one slot of PIP's declared adapter set: the role a declared
// adapter fills. A role is a declaration seam, never loop code — the loop
// keeps speaking only its interfaces (agent.Provider, agent.ContractResolver).
type Role string

const (
	// RoleInference is the inference role: the agent.Provider the loop
	// speaks, resolved through the connector registry.
	RoleInference Role = "inference"
	// RoleMemory is the memory role: the declared adapter over Rhizoma.
	RoleMemory Role = "memory"
	// RoleTrust is the trust/provenance role: the declared adapter over
	// jai_istari.
	RoleTrust Role = "trust"
)

// The declared default adapter names — the jai_org family.
const (
	// DefaultInferenceAdapter is the default declared inference adapter:
	// the existing jai_inference connector (DefaultName), resolving to the
	// omlx-client transport adapter. An unavailable omlx-client fails the
	// run honestly (exit 2), never a silent fallback.
	DefaultInferenceAdapter = DefaultName
	// DefaultMemoryAdapter is the default declared memory adapter over
	// Rhizoma. The transport has landed: the name resolves
	// through the memory adapter registry to the Rhizoma CLI transport.
	DefaultMemoryAdapter = memory.DefaultAdapterName
	// DefaultTrustAdapter is the default declared trust/provenance adapter
	// over jai_istari. The transport has landed: the name resolves
	// through the trust adapter registry to the jai_istari CLI transport.
	DefaultTrustAdapter = "jai_istari"
)

// Declaration environment variables: the memory and trust roles are
// declared by env name over their jai_org defaults. The inference role
// keeps the existing declaration: the -provider flag over env PIP_PROVIDER
// (DeclaredName). An empty env value is not a declaration — it falls
// through to the default, the same as env PIP_PROVIDER.
const (
	// MemoryEnvVar declares the memory role's adapter name.
	MemoryEnvVar = "PIP_MEMORY_ADAPTER"
	// TrustEnvVar declares the trust role's adapter name.
	TrustEnvVar = "PIP_TRUST_ADAPTER"
)

// AdapterSet is PIP's declared adapter set: the declared adapter name
// filling each role.
type AdapterSet struct {
	// Inference is the declared adapter name for the inference role.
	Inference string
	// Memory is the declared adapter name for the memory role.
	Memory string
	// Trust is the declared adapter name for the trust/provenance role.
	Trust string
}

// DefaultAdapterSet returns PIP's default declared adapter set over the
// public jai_org family: inference over jai_inference, memory over
// Rhizoma, trust/provenance over jai_istari.
func DefaultAdapterSet() AdapterSet {
	return AdapterSet{
		Inference: DefaultInferenceAdapter,
		Memory:    DefaultMemoryAdapter,
		Trust:     DefaultTrustAdapter,
	}
}

// DeclaredAdapterSet applies the declaration precedence per role:
// every adapter is replaceable by declaration alone — a declared name,
// never a code change in the agent loop. The inference role keeps the
// existing DeclaredName precedence (the -provider flag wins over env
// PIP_PROVIDER, which wins over the default; a declared-but-empty flag is
// a declared empty name and fails resolution, R3-EMPTY-PROVIDER-FLAG-
// IGNORED); the memory and trust roles are declared by env name
// (PIP_MEMORY_ADAPTER, PIP_TRUST_ADAPTER) over the jai_org defaults.
func DeclaredAdapterSet(inferenceFlagSet bool, inferenceFlagValue string) AdapterSet {
	return AdapterSet{
		Inference: DeclaredName(inferenceFlagSet, inferenceFlagValue, DeclaredFromEnv()),
		Memory:    declaredRoleName(MemoryEnvVar, DefaultMemoryAdapter),
		Trust:     declaredRoleName(TrustEnvVar, DefaultTrustAdapter),
	}
}

// declaredRoleName reads one role's env declaration: the env name wins
// over the jai_org default; an empty env value is not a declaration.
func declaredRoleName(envVar, defaultName string) string {
	if v := os.Getenv(envVar); v != "" {
		return v
	}
	return defaultName
}

// ResolvedAdapterSet is the resolved declared adapter set: the inference
// role resolves to the agent.Provider the loop speaks (through the
// connector registry — the loop's interface stays intact), the memory role
// resolves to the memory.Adapter the declared adapter set speaks (through
// the memory adapter registry — the real transport),
// and the trust role resolves to the trust.Adapter the declared adapter
// set speaks (through the trust adapter registry — the real transport).
type ResolvedAdapterSet struct {
	// Provider is the agent.Provider the loop speaks for the inference
	// role.
	Provider agent.Provider
	// Memory is the declared memory adapter: the real transport for the
	// default backend (the Rhizoma CLI over `rhiz`) and for any other
	// registered backend, declared by env PIP_MEMORY_ADAPTER.
	Memory memory.Adapter
	// Trust is the declared trust/provenance adapter: the real transport
	// for the default backend (the jai_istari CLI over
	// `python3 -m istari.saruman`, PYTHONPATH from env PIP_ISTARI_ROOT)
	// and for any other registered backend, declared by env
	// PIP_TRUST_ADAPTER.
	Trust trust.Adapter
}

// Seam is a declared adapter seam for a role whose transport has not landed
// yet (the memory and trust seams stood here until their transports
// replaced their failures). Using a seam fails honestly naming the adapter
// and the missing backend: never a silent fallback to another adapter,
// never a fake success.
type Seam struct {
	// Role is the role the seam fills.
	Role Role
	// Name is the declared adapter name (e.g. "jai_istari").
	Name string
	// Backend is the backend the adapter speaks over (e.g. "jai_istari").
	Backend string
}

// Use reports the declared adapter's backend availability. A role whose
// transport has not landed yet fails with an *UnavailableBackendError
// naming the adapter and the backend — the honest declared behavior, never
// a fake success. A transport unit replaces the seam's failure with a real
// transport without changing the declaration surface, exactly as the memory
// and trust roles' transports did.
func (s Seam) Use() error {
	return &UnavailableBackendError{
		Role:    s.Role,
		Adapter: s.Name,
		Backend: s.Backend,
		Reason:  seamUnavailableReason(s.Role),
	}
}

// seamUnavailableReason names why a role's backend is unavailable for a
// declared-only seam: the transport is a future unit, so PIP has no way to
// reach the backend yet.
func seamUnavailableReason(role Role) string {
	return "the adapter transport is not wired in PIP yet"
}

// UnavailableBackendError is the honest failure of a declared adapter
// whose backend is unavailable: it names the adapter and the missing
// backend — never a silent fallback to another adapter, never a fake
// success.
type UnavailableBackendError struct {
	// Role is the role the adapter fills.
	Role Role
	// Adapter is the declared adapter name.
	Adapter string
	// Backend is the missing backend.
	Backend string
	// Reason explains why the backend is unavailable.
	Reason string
}

func (e *UnavailableBackendError) Error() string {
	return fmt.Sprintf("%s adapter %q: backend %s unavailable: %s", e.Role, e.Adapter, e.Backend, e.Reason)
}

// UnknownAdapterError is the honest failure of a declaration naming an
// unknown adapter: it names the unknown name and lists the declared
// adapters for the role — never a silent default substitution.
type UnknownAdapterError struct {
	// Role is the role the declaration names an adapter for.
	Role Role
	// Declared is the unknown declared adapter name.
	Declared string
	// Known lists the declared adapters for the role.
	Known []string
}

func (e *UnknownAdapterError) Error() string {
	return fmt.Sprintf("%s adapter %q is not declared (declared %s adapters: %s)", e.Role, e.Declared, e.Role, strings.Join(e.Known, ", "))
}

// ResolveSet resolves the declared adapter set: the inference role
// resolves through the connector registry — an unknown declared connector
// fails naming it (the existing contract, never a silent fallback) —
// the memory role resolves through the memory adapter registry to the real
// transport (a declaration naming an unregistered adapter fails naming
// that name), and the trust role resolves through the trust adapter
// registry to the real transport (a declaration naming an unregistered
// adapter fails naming that name, never a silent default substitution).
func (r *Registry) ResolveSet(set AdapterSet) (ResolvedAdapterSet, error) {
	provider, err := r.Resolve(set.Inference)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	memAdapter, err := resolveMemory(set.Memory)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	trustAdapter, err := resolveTrust(set.Trust)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	return ResolvedAdapterSet{Provider: provider, Memory: memAdapter, Trust: trustAdapter}, nil
}

// resolveMemory resolves the memory role's declared adapter name through
// the memory adapter registry: the declared name must be registered (the
// default "rhizoma" to the Rhizoma CLI transport, any other registered
// backend by declaration alone); an unregistered name fails naming it with
// the declared adapter list, never a silent default substitution.
func resolveMemory(declared string) (memory.Adapter, error) {
	reg := memory.Default()
	if _, ok := reg.Get(declared); !ok {
		return nil, &UnknownAdapterError{Role: RoleMemory, Declared: declared, Known: reg.Names()}
	}
	adapter, err := reg.Resolve(declared)
	if err != nil {
		return nil, err
	}
	return adapter, nil
}

// resolveTrust resolves the trust role's declared adapter name through
// the trust adapter registry: the declared name must be registered (the
// default "jai_istari" to the jai_istari CLI transport, any other
// registered backend by declaration alone); an unregistered name fails
// naming it with the declared adapter list, never a silent default
// substitution.
func resolveTrust(declared string) (trust.Adapter, error) {
	reg := trust.Default()
	if _, ok := reg.Get(declared); !ok {
		return nil, &UnknownAdapterError{Role: RoleTrust, Declared: declared, Known: reg.Names()}
	}
	adapter, err := reg.Resolve(declared)
	if err != nil {
		return nil, err
	}
	return adapter, nil
}
