package provider

// The declared default adapter set (roadmap PIP-12, feature
// odd/tasks/pip-adapter-set.md, T1, S1-S4): PIP's default wiring declares
// the public jai_org family — inference over jai_inference, memory over
// Rhizoma, trust/provenance over jai_istari — while every adapter stays
// replaceable by declaration alone (a declared name, never a code change
// in the agent loop, which keeps speaking only its interfaces).
//
// Honesty (S3): a declared adapter whose backend is unavailable fails
// naming the adapter and the missing backend — never a silent fallback to
// another adapter, never a fake success. The inference adapter keeps the
// existing jai_inference behavior (exit 2 when omlx-client is unavailable).
// A declaration naming an unknown adapter fails naming that name (S4) —
// never a silent default substitution.
//
// PIP-12 declared the memory and trust seams only. The memory seam's
// honest failure was replaced by the real transport with roadmap PIP-11
// (feature odd/tasks/pip-memory-adapter.md): the memory role resolves
// through the memory adapter registry — the default "rhizoma" name to the
// Rhizoma transport over the public `rhiz` CLI, and any other registered
// backend by declaration alone — while the trust seam stays declared-only
// until its transport lands. The declaration surface — the role, the
// declared name and the backend — is the contract the transports plug into
// without touching the loop.

import (
	"fmt"
	"os"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/memory"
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

// The declared default adapter names — the jai_org family (S1).
const (
	// DefaultInferenceAdapter is the default declared inference adapter:
	// the existing jai_inference connector (DefaultName), resolving to the
	// omlx-client transport adapter. An unavailable omlx-client fails the
	// run honestly (exit 2), never a silent fallback.
	DefaultInferenceAdapter = DefaultName
	// DefaultMemoryAdapter is the default declared memory adapter over
	// Rhizoma. The transport landed with roadmap PIP-11: the name resolves
	// through the memory adapter registry to the Rhizoma CLI transport.
	DefaultMemoryAdapter = memory.DefaultAdapterName
	// DefaultTrustAdapter is the default declared trust/provenance adapter
	// over jai_istari. PIP-12 declares the seam only; the transport is a
	// future unit.
	DefaultTrustAdapter = "jai_istari"
)

// Declaration environment variables (S2): the memory and trust roles are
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
// public jai_org family (S1): inference over jai_inference, memory over
// Rhizoma, trust/provenance over jai_istari.
func DefaultAdapterSet() AdapterSet {
	return AdapterSet{
		Inference: DefaultInferenceAdapter,
		Memory:    DefaultMemoryAdapter,
		Trust:     DefaultTrustAdapter,
	}
}

// DeclaredAdapterSet applies the declaration precedence per role (S2):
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
// the memory adapter registry — the real transport since roadmap PIP-11),
// and the trust role resolves to its declared seam.
type ResolvedAdapterSet struct {
	// Provider is the agent.Provider the loop speaks for the inference
	// role.
	Provider agent.Provider
	// Memory is the declared memory adapter: the real transport for the
	// default backend (the Rhizoma CLI over `rhiz`) and for any other
	// registered backend, declared by env PIP_MEMORY_ADAPTER.
	Memory memory.Adapter
	// Trust is the declared trust/provenance seam.
	Trust Seam
}

// Seam is a declared adapter seam for a role whose transport has not landed
// yet (the trust role today; PIP-12 declared the memory and trust seams,
// and roadmap PIP-11 replaced the memory seam's failure with the real
// transport). Using a seam fails honestly naming the adapter and the
// missing backend (S3): never a silent fallback to another adapter, never a
// fake success.
type Seam struct {
	// Role is the role the seam fills.
	Role Role
	// Name is the declared adapter name (e.g. "jai_istari").
	Name string
	// Backend is the backend the adapter speaks over (e.g. "jai_istari").
	Backend string
}

// Use reports the declared adapter's backend availability. A role whose
// transport has not landed yet (the trust role) fails with an
// *UnavailableBackendError naming the adapter and the backend — the honest
// declared behavior, never a fake success. A future transport unit replaces
// the seam's failure with a real transport without changing the declaration
// surface, exactly as roadmap PIP-11 did for the memory role.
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
	switch role {
	case RoleTrust:
		return "no jai_istari transport is wired in PIP yet — the trust/provenance adapter transport is a future unit"
	default:
		return "the adapter transport is not wired in PIP yet"
	}
}

// UnavailableBackendError is the honest failure of a declared adapter
// whose backend is unavailable (S3): it names the adapter and the missing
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
// unknown adapter (S4): it names the unknown name and lists the declared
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

// ResolveSet resolves the declared adapter set (S3/S4): the inference role
// resolves through the connector registry — an unknown declared connector
// fails naming it (the existing S4 contract, never a silent fallback) —
// the memory role resolves through the memory adapter registry to the real
// transport (roadmap PIP-11; a declaration naming an unregistered adapter
// fails naming that name, S4), and the trust role resolves to its declared
// seam; a declaration naming an unknown adapter fails naming that name
// (S4), never a silent default substitution.
func (r *Registry) ResolveSet(set AdapterSet) (ResolvedAdapterSet, error) {
	provider, err := r.Resolve(set.Inference)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	memAdapter, err := resolveMemory(set.Memory)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	trust, err := resolveSeam(RoleTrust, set.Trust)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	return ResolvedAdapterSet{Provider: provider, Memory: memAdapter, Trust: trust}, nil
}

// resolveMemory resolves the memory role's declared adapter name through
// the memory adapter registry: the declared name must be registered (the
// default "rhizoma" to the Rhizoma CLI transport, any other registered
// backend by declaration alone — S2); an unregistered name fails naming it
// with the declared adapter list (S4), never a silent default substitution.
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

// resolveSeam resolves one role's declared adapter name to its seam: the
// declared name must be the role's declared adapter; an unknown name fails
// naming it (S4).
func resolveSeam(role Role, declared string) (Seam, error) {
	name, backend := declaredRole(role)
	if declared != name {
		return Seam{}, &UnknownAdapterError{Role: role, Declared: declared, Known: []string{name}}
	}
	return Seam{Role: role, Name: declared, Backend: backend}, nil
}

// declaredRole returns the declared default adapter name and the backend
// for a declared-only role.
func declaredRole(role Role) (name, backend string) {
	switch role {
	case RoleTrust:
		return DefaultTrustAdapter, "jai_istari"
	default:
		return "", ""
	}
}
