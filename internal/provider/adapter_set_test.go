package provider

import (
	"errors"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// TestDefaultAdapterSetDeclaresJaiOrgFamily pins S1 (feature
// odd/tasks/pip-adapter-set.md): PIP's default wiring declares the three
// jai_org family adapters — the inference adapter over jai_inference, the
// memory adapter over Rhizoma, and the trust/provenance adapter over
// jai_istari.
func TestDefaultAdapterSetDeclaresJaiOrgFamily(t *testing.T) {
	set := DefaultAdapterSet()
	if set.Inference != DefaultName {
		t.Errorf("default inference adapter = %q, want the jai_inference default (%q)", set.Inference, DefaultName)
	}
	if DefaultName != "jai_inference" {
		t.Errorf("DefaultName = %q, want %q", DefaultName, "jai_inference")
	}
	if set.Memory != "rhizoma" {
		t.Errorf("default memory adapter = %q, want %q (the Rhizoma default)", set.Memory, "rhizoma")
	}
	if set.Trust != "jai_istari" {
		t.Errorf("default trust adapter = %q, want %q (the jai_istari default)", set.Trust, "jai_istari")
	}
}

// TestDeclaredAdapterSetPrecedence pins S2: every adapter is replaceable by
// declaration alone — a declared name, never a code change in the agent
// loop. The inference role keeps the existing declaration precedence (the
// -provider flag wins over env PIP_PROVIDER, which wins over the default);
// the memory and trust roles are declared by env name over the jai_org
// defaults. An empty env value is not a declaration (it falls through to
// the default, the same as env PIP_PROVIDER).
func TestDeclaredAdapterSetPrecedence(t *testing.T) {
	cases := []struct {
		name        string
		flagSet     bool
		flagValue   string
		envProvider string
		envMemory   string
		envTrust    string
		want        AdapterSet
	}{
		{
			name:      "nothing declared: the jai_org defaults",
			flagSet:   false,
			flagValue: DefaultName,
			want: AdapterSet{
				Inference: DefaultName,
				Memory:    DefaultMemoryAdapter,
				Trust:     DefaultTrustAdapter,
			},
		},
		{
			name:      "memory env declares the memory role",
			flagSet:   false,
			flagValue: DefaultName,
			envMemory: "rhizoma-alt",
			want: AdapterSet{
				Inference: DefaultName,
				Memory:    "rhizoma-alt",
				Trust:     DefaultTrustAdapter,
			},
		},
		{
			name:      "trust env declares the trust role",
			flagSet:   false,
			flagValue: DefaultName,
			envTrust:  "istari-alt",
			want: AdapterSet{
				Inference: DefaultName,
				Memory:    DefaultMemoryAdapter,
				Trust:     "istari-alt",
			},
		},
		{
			name:        "inference flag beats env",
			flagSet:     true,
			flagValue:   "stub",
			envProvider: "echo",
			want: AdapterSet{
				Inference: "stub",
				Memory:    DefaultMemoryAdapter,
				Trust:     DefaultTrustAdapter,
			},
		},
		{
			name:        "inference env beats the default",
			flagSet:     false,
			flagValue:   DefaultName,
			envProvider: "echo",
			want: AdapterSet{
				Inference: "echo",
				Memory:    DefaultMemoryAdapter,
				Trust:     DefaultTrustAdapter,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvVar, tc.envProvider)
			t.Setenv(MemoryEnvVar, tc.envMemory)
			t.Setenv(TrustEnvVar, tc.envTrust)
			got := DeclaredAdapterSet(tc.flagSet, tc.flagValue)
			if got != tc.want {
				t.Errorf("DeclaredAdapterSet(%v, %q) = %+v, want %+v", tc.flagSet, tc.flagValue, got, tc.want)
			}
		})
	}
}

// TestResolveSetDeclaresReplaceableInference pins S2 at the resolution
// seam: the resolved set's inference adapter fills the loop's interface —
// swapping the declared name swaps the agent.Provider, with no change to
// the loop, which keeps speaking only its interfaces. The memory and trust
// roles resolve to their declared seams.
func TestResolveSetDeclaresReplaceableInference(t *testing.T) {
	reg := Default()
	resolved, err := reg.ResolveSet(AdapterSet{
		Inference: "echo",
		Memory:    DefaultMemoryAdapter,
		Trust:     DefaultTrustAdapter,
	})
	if err != nil {
		t.Fatalf("ResolveSet: %v", err)
	}
	// The inference role resolves through the connector registry to the
	// agent.Provider the loop speaks.
	var p agent.Provider = resolved.Provider
	if p == nil || p.Name() != "echo" {
		t.Errorf("ResolveSet inference provider = %v, want the echo provider (declaration swapped it)", resolved.Provider)
	}
	if resolved.Memory.Name != DefaultMemoryAdapter || resolved.Memory.Role != RoleMemory {
		t.Errorf("ResolveSet memory seam = %+v, want the rhizoma memory seam", resolved.Memory)
	}
	if resolved.Memory.Backend != "Rhizoma" {
		t.Errorf("ResolveSet memory backend = %q, want %q", resolved.Memory.Backend, "Rhizoma")
	}
	if resolved.Trust.Name != DefaultTrustAdapter || resolved.Trust.Role != RoleTrust {
		t.Errorf("ResolveSet trust seam = %+v, want the jai_istari trust seam", resolved.Trust)
	}
	if resolved.Trust.Backend != "jai_istari" {
		t.Errorf("ResolveSet trust backend = %q, want %q", resolved.Trust.Backend, "jai_istari")
	}
}

// TestDeclaredSeamsFailHonestlyNamingAdapterAndBackend pins S3: a declared
// adapter whose backend is unavailable fails naming the adapter and the
// missing backend — never a silent fallback to another adapter, never a
// fake success. PIP-12 declares the memory and trust seams only (their
// transports are future units), so their Use fails honestly.
func TestDeclaredSeamsFailHonestlyNamingAdapterAndBackend(t *testing.T) {
	resolved, err := Default().ResolveSet(DefaultAdapterSet())
	if err != nil {
		t.Fatalf("ResolveSet: %v", err)
	}
	cases := []struct {
		name string
		seam Seam
		want []string
	}{
		{
			name: "memory seam over Rhizoma",
			seam: resolved.Memory,
			want: []string{"memory", "rhizoma", "Rhizoma", "unavailable"},
		},
		{
			name: "trust seam over jai_istari",
			seam: resolved.Trust,
			want: []string{"trust", "jai_istari", "unavailable"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.seam.Use()
			if err == nil {
				t.Fatal("seam Use: expected an honest failure, got nil (a fake success)")
			}
			var unavail *UnavailableBackendError
			if !errors.As(err, &unavail) {
				t.Errorf("seam Use error is not an *UnavailableBackendError: %v", err)
			}
			for _, want := range tc.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("seam Use error does not contain %q:\n%s", want, err)
				}
			}
		})
	}
}

// TestResolveSetUnknownAdapterFailsNamingIt pins S4: a declaration naming
// an unknown adapter fails naming the unknown name — never a silent
// default substitution. The memory and trust roles fail with the declared
// adapter list; the inference role keeps the existing registry contract
// (the error names the missing connector and lists the registered ones).
func TestResolveSetUnknownAdapterFailsNamingIt(t *testing.T) {
	reg := Default()
	t.Run("unknown memory adapter", func(t *testing.T) {
		_, err := reg.ResolveSet(AdapterSet{
			Inference: DefaultName,
			Memory:    "bogus-memory",
			Trust:     DefaultTrustAdapter,
		})
		if err == nil {
			t.Fatal("ResolveSet with an unknown memory adapter: expected error, got nil")
		}
		var unknown *UnknownAdapterError
		if !errors.As(err, &unknown) {
			t.Errorf("error is not an *UnknownAdapterError: %v", err)
		}
		if !strings.Contains(err.Error(), "bogus-memory") {
			t.Errorf("error does not name the unknown adapter:\n%s", err)
		}
		if !strings.Contains(err.Error(), DefaultMemoryAdapter) {
			t.Errorf("error does not list the declared memory adapters:\n%s", err)
		}
	})
	t.Run("unknown trust adapter", func(t *testing.T) {
		_, err := reg.ResolveSet(AdapterSet{
			Inference: DefaultName,
			Memory:    DefaultMemoryAdapter,
			Trust:     "bogus-trust",
		})
		if err == nil {
			t.Fatal("ResolveSet with an unknown trust adapter: expected error, got nil")
		}
		var unknown *UnknownAdapterError
		if !errors.As(err, &unknown) {
			t.Errorf("error is not an *UnknownAdapterError: %v", err)
		}
		if !strings.Contains(err.Error(), "bogus-trust") {
			t.Errorf("error does not name the unknown adapter:\n%s", err)
		}
	})
	t.Run("unknown inference connector keeps the registry contract", func(t *testing.T) {
		_, err := reg.ResolveSet(AdapterSet{
			Inference: "bogus-inference",
			Memory:    DefaultMemoryAdapter,
			Trust:     DefaultTrustAdapter,
		})
		if err == nil {
			t.Fatal("ResolveSet with an unknown inference connector: expected error, got nil")
		}
		if !strings.Contains(err.Error(), "bogus-inference") {
			t.Errorf("error does not name the unknown connector:\n%s", err)
		}
		if !strings.Contains(err.Error(), "no registered transport") {
			t.Errorf("error does not carry the registry's missing-transport explanation:\n%s", err)
		}
	})
}
