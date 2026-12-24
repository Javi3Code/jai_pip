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
// PIP-12 declares the memory and trust seams only: their transports are
// future units (the memory adapter transport lands with roadmap PIP-11),
// so a declared seam fails honestly naming the adapter and the backend
// until its transport lands. The declaration surface — the role, the
// declared name and the backend — is the contract a future transport unit
// plugs into without touching the loop.

import (
	"fmt"
	"os"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/agent"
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
	// Rhizoma. PIP-12 declares the seam only; the transport lands with the
	// memory adapter unit (roadmap PIP-11).
	DefaultMemoryAdapter = "rhizoma"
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
// connector registry — the loop's interface stays intact), and the memory
// and trust roles resolve to their declared seams.
type ResolvedAdapterSet struct {
	// Provider is the agent.Provider the loop speaks for the inference
	// role.
	Provider agent.Provider
	// Memory is the declared memory seam.
	Memory Seam
	// Trust is the declared trust/provenance seam.
	Trust Seam
}

// Seam is a declared adapter seam (PIP-12): the role, the declared name
// and the backend the adapter speaks over. PIP-12 declares the seam only —
// the transport lands with a future unit — so using a seam fails honestly
// naming the adapter and the missing backend (S3): never a silent fallback
// to another adapter, never a fake success.
type Seam struct {
	// Role is the role the seam fills.
	Role Role
	// Name is the declared adapter name (e.g. "rhizoma").
	Name string
	// Backend is the backend the adapter speaks over (e.g. "Rhizoma").
	Backend string
}

// Use reports the declared adapter's backend availability. In PIP-12 the
// Rhizoma and jai_istari transports are not wired (future units), so Use
// fails with an *UnavailableBackendError naming the adapter and the
// backend — the honest declared behavior, never a fake success. A future
// transport unit (roadmap PIP-11 for memory) replaces the seam's failure
// with a real transport without changing the declaration surface.
func (s Seam) Use() error {
	return &UnavailableBackendError{
		Role:    s.Role,
		Adapter: s.Name,
		Backend: s.Backend,
		Reason:  seamUnavailableReason(s.Role),
	}
}

// seamUnavailableReason names why a role's backend is unavailable in
// PIP-12: the transport is a future unit, so PIP has no way to reach the
// backend yet.
func seamUnavailableReason(role Role) string {
	switch role {
	case RoleMemory:
		return "no Rhizoma transport is wired in PIP yet — the memory adapter transport lands with roadmap PIP-11"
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
// and the memory and trust roles resolve to their declared seams; a
// declaration naming an unknown adapter fails naming that name (S4), never
// a silent default substitution.
func (r *Registry) ResolveSet(set AdapterSet) (ResolvedAdapterSet, error) {
	provider, err := r.Resolve(set.Inference)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	memory, err := resolveSeam(RoleMemory, set.Memory)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	trust, err := resolveSeam(RoleTrust, set.Trust)
	if err != nil {
		return ResolvedAdapterSet{}, err
	}
	return ResolvedAdapterSet{Provider: provider, Memory: memory, Trust: trust}, nil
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
// for a role.
func declaredRole(role Role) (name, backend string) {
	switch role {
	case RoleMemory:
		return DefaultMemoryAdapter, "Rhizoma"
	case RoleTrust:
		return DefaultTrustAdapter, "jai_istari"
	default:
		return "", ""
	}
}
