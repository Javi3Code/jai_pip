package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

// fakeRhizScriptRel is the fake rhiz binary (same pattern as the fake
// omlx-client): it emits the documented `rhiz search`/`rhiz context`
// document from $FAKE_RHIZ_DIR and never touches the real binary, the
// network or any machine state.
const fakeRhizScriptRel = "testdata/fake_rhiz.sh"

// fakeRhizOnPath prepares the fake rhiz binary and puts it on PATH, so the
// declared default memory adapter (which resolves "rhiz" from PATH at call
// time) finds it. It returns the response directory.
func fakeRhizOnPath(t *testing.T, searchDoc string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_RHIZ_DIR", dir)
	src, err := filepath.Abs(fakeRhizScriptRel)
	if err != nil {
		t.Fatalf("resolve fake rhiz script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake rhiz script: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rhiz"), data, 0o755); err != nil {
		t.Fatalf("write fake rhiz: %v", err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("search.out", searchDoc)
	write("search.exit", "0")
	write("context.out", searchDoc)
	write("context.exit", "0")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// fakeIstariScriptRel is the fake istari CLI stub (same pattern as the
// fake rhiz binary): it emits the documented sbom/verify artifacts and exit
// codes from $FAKE_ISTARI_DIR and never touches the real istari repo, real
// python3, the network or any machine state.
const fakeIstariScriptRel = "testdata/fake_istari.sh"

// fakeIstariOnPath prepares the fake istari CLI stub as a fake `python3` on
// PATH (the transport resolves "python3" from PATH at call time) and
// declares PIP_ISTARI_ROOT, so the declared default trust adapter finds the
// fake backend. It returns the response directory.
func fakeIstariOnPath(t *testing.T, sbomDoc string, sbomExit int, verifyDoc string, verifyExit int) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_ISTARI_DIR", dir)
	src, err := filepath.Abs(fakeIstariScriptRel)
	if err != nil {
		t.Fatalf("resolve fake istari script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake istari script: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "python3"), data, 0o755); err != nil {
		t.Fatalf("write fake python3: %v", err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("sbom.out", sbomDoc)
	write("sbom.exit", fmt.Sprintf("%d", sbomExit))
	write("verify.out", verifyDoc)
	write("verify.exit", fmt.Sprintf("%d", verifyExit))
	t.Setenv("PIP_ISTARI_ROOT", dir)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// staticMemoryAdapter is a deterministic stand-in backend for the
// plug-in-by-declaration tests: it speaks only the memory.Adapter
// interface, proving a declared non-default backend resolves and runs.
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

// TestDefaultAdapterSetDeclaresJaiOrgFamily pins the default declared set:
// PIP's default wiring declares the three jai_org family adapters — the
// inference adapter over jai_inference, the memory adapter over Rhizoma,
// and the trust/provenance adapter over jai_istari.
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

// TestDeclaredAdapterSetPrecedence pins the declaration precedence: every
// adapter is replaceable by declaration alone — a declared name, never a
// code change in the agent loop. The inference role keeps the existing
// declaration precedence (the -provider flag wins over env PIP_PROVIDER,
// which wins over the default); the memory and trust roles are declared by
// env name over the jai_org defaults. An empty env value is not a
// declaration (it falls through to the default, the same as env
// PIP_PROVIDER).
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

// TestResolveSetDeclaresReplaceableInference pins the replaceable-inference
// rule at the resolution seam: the resolved set's inference adapter fills
// the loop's interface — swapping the declared name swaps the
// agent.Provider, with no change to the loop, which keeps speaking only its
// interfaces. The memory role resolves to its declared adapter (the real
// Rhizoma transport); the trust role resolves to its declared adapter (the
// real jai_istari transport).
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
	// The memory role resolves to the declared memory adapter, speaking the
	// memory.Adapter interface — never a backend-specific type.
	var mem memory.Adapter = resolved.Memory
	if mem == nil || mem.Name() != DefaultMemoryAdapter {
		t.Errorf("ResolveSet memory adapter = %v, want the rhizoma memory adapter", resolved.Memory)
	}
	var tr trust.Adapter = resolved.Trust
	if tr == nil || tr.Name() != DefaultTrustAdapter {
		t.Errorf("ResolveSet trust adapter = %v, want the jai_istari trust adapter", resolved.Trust)
	}
}

// TestResolvedMemoryIsTheRealTransport pins the seam replacement at the
// resolution seam: the memory role's honest seam UnavailableBackendError
// is replaced by the real transport for the default backend — the resolved
// memory adapter is the Rhizoma CLI transport, and with `rhiz` unavailable
// its call fails honestly naming the backend and the missing binary (the
// exit-2 contract), returning no answer — never a fake success, never a
// partial or invented answer.
func TestResolvedMemoryIsTheRealTransport(t *testing.T) {
	t.Run("with rhiz available the transport runs", func(t *testing.T) {
		fakeRhizOnPath(t, `{"results":[{"id":"m1","score":0.9}]}`)
		resolved, err := Default().ResolveSet(DefaultAdapterSet())
		if err != nil {
			t.Fatalf("ResolveSet: %v", err)
		}
		got, err := resolved.Memory.Search(t.Context(), "deployment")
		if err != nil {
			t.Fatalf("resolved memory Search: %v", err)
		}
		if got != `{"results":[{"id":"m1","score":0.9}]}` {
			t.Errorf("resolved memory Search document = %q, want the backend's public document", got)
		}
	})
	t.Run("with rhiz unavailable the call fails honestly", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir()) // hermetic: no rhiz anywhere
		resolved, err := Default().ResolveSet(DefaultAdapterSet())
		if err != nil {
			t.Fatalf("ResolveSet: %v", err)
		}
		got, err := resolved.Memory.Search(t.Context(), "deployment")
		if err == nil {
			t.Fatal("resolved memory Search with no rhiz: expected error, got nil (a fake success)")
		}
		if got != "" {
			t.Errorf("resolved memory Search returned an invented answer: %q", got)
		}
		for _, want := range []string{"rhizoma", "Rhizoma", "rhiz"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error does not name %q:\n%s", want, err)
			}
		}
	})
}

// TestResolveSetDeclaredNonDefaultBackendResolves pins the non-default
// backend resolution at the resolution seam, unlike the seam-only
// placeholder: a declared non-default backend actually resolves and runs.
// A different backend plugs in by declaration alone — it registers under
// its own declared name, the role is declared by env PIP_MEMORY_ADAPTER,
// and the loop and the core keep speaking only the memory.Adapter interface
// (no change to either).
func TestResolveSetDeclaredNonDefaultBackendResolves(t *testing.T) {
	const declared = "pip-test-memory-backend"
	reg := memory.Default()
	if _, exists := reg.Get(declared); !exists {
		if err := reg.Register(memory.Connector{
			Name: declared,
			New:  func() memory.Adapter { return &staticMemoryAdapter{name: declared, doc: `{"results":[{"id":"alt"}]}`} },
		}); err != nil {
			t.Fatalf("register the test memory backend: %v", err)
		}
	}
	// The declaration alone — env PIP_MEMORY_ADAPTER over the declared set —
	// resolves the non-default backend.
	t.Setenv(MemoryEnvVar, declared)
	set := DeclaredAdapterSet(false, DefaultName)
	if set.Memory != declared {
		t.Fatalf("declared memory adapter = %q, want %q (the env declaration)", set.Memory, declared)
	}
	resolved, err := Default().ResolveSet(set)
	if err != nil {
		t.Fatalf("ResolveSet with a declared non-default memory backend: %v", err)
	}
	if resolved.Memory == nil || resolved.Memory.Name() != declared {
		t.Fatalf("ResolveSet memory adapter = %v, want the declared non-default backend", resolved.Memory)
	}
	got, err := resolved.Memory.Search(t.Context(), "q")
	if err != nil {
		t.Fatalf("declared non-default backend Search: %v", err)
	}
	if got != `{"results":[{"id":"alt"}]}` {
		t.Errorf("declared non-default backend answer = %q, want the backend's own answer", got)
	}
}

// TestResolvedTrustIsTheRealTransport pins the seam replacement at the
// resolution seam: the trust role's honest seam UnavailableBackendError is
// replaced by the real transport for the default backend — the resolved
// trust adapter is the jai_istari CLI transport, and with the istari CLI
// unavailable its call fails honestly naming the backend and the missing
// binary (the exit-2 contract), returning no answer — never a fake success,
// never a partial or invented answer.
func TestResolvedTrustIsTheRealTransport(t *testing.T) {
	const sbomDoc = `{"schema":"istari.saruman.sbom/v1","tool":"saruman","file_count":1,"files":[{"path":"a.txt","size":2,"sha256":"2bd806c97f0e00af1a1fc5371d28688862b6c6f1bfda515336fb9cd8d0d84b08"}]}`
	t.Run("with the istari CLI available the transport runs", func(t *testing.T) {
		dir := fakeIstariOnPath(t, sbomDoc, 0, `{"status":"ok"}`, 0)
		resolved, err := Default().ResolveSet(DefaultAdapterSet())
		if err != nil {
			t.Fatalf("ResolveSet: %v", err)
		}
		manifest := filepath.Join(t.TempDir(), "manifest.json")
		doc, err := resolved.Trust.Record(t.Context(), dir, manifest)
		if err != nil {
			t.Fatalf("resolved trust Record: %v", err)
		}
		if doc != sbomDoc {
			t.Errorf("resolved trust Record document = %q, want the backend's manifest artifact", doc)
		}
		if _, err := resolved.Trust.Verify(t.Context(), dir, manifest); err != nil {
			t.Fatalf("resolved trust Verify: %v", err)
		}
	})
	t.Run("with the istari CLI unavailable the call fails honestly", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir()) // hermetic: no python3 anywhere
		t.Setenv("PIP_ISTARI_ROOT", t.TempDir())
		resolved, err := Default().ResolveSet(DefaultAdapterSet())
		if err != nil {
			t.Fatalf("ResolveSet: %v", err)
		}
		got, err := resolved.Trust.Record(t.Context(), "repo", filepath.Join(t.TempDir(), "manifest.json"))
		if err == nil {
			t.Fatal("resolved trust Record with no python3: expected error, got nil (a fake success)")
		}
		if got != "" {
			t.Errorf("resolved trust Record returned an invented answer: %q", got)
		}
		for _, want := range []string{"jai_istari", "python3"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error does not name %q:\n%s", want, err)
			}
		}
	})
}

// TestDeclaredUnknownTrustAdapterFailsAtResolutionSeam pins the A12 rule
// as an externally observable assertion at the resolution seam: declaring
// an unregistered trust adapter name (env PIP_TRUST_ADAPTER over the
// declared set) fails with an *UnknownAdapterError naming the declared
// name — never a silent default substitution, never a fake success.
func TestDeclaredUnknownTrustAdapterFailsAtResolutionSeam(t *testing.T) {
	const declared = "no-such-trust-backend"
	t.Setenv(TrustEnvVar, declared)
	set := DeclaredAdapterSet(false, DefaultName)
	if set.Trust != declared {
		t.Fatalf("declared trust adapter = %q, want %q (the env declaration)", set.Trust, declared)
	}
	resolved, err := Default().ResolveSet(set)
	if err == nil {
		t.Fatalf("ResolveSet with an unregistered trust adapter %q: expected an error, got nil (a fake success), resolved trust %v", declared, resolved.Trust)
	}
	var unknown *UnknownAdapterError
	if !errors.As(err, &unknown) {
		t.Fatalf("error is not an *UnknownAdapterError: %v", err)
	}
	if unknown.Role != RoleTrust {
		t.Errorf("error role = %q, want %q", unknown.Role, RoleTrust)
	}
	if unknown.Declared != declared {
		t.Errorf("error declared name = %q, want %q", unknown.Declared, declared)
	}
	if !strings.Contains(err.Error(), declared) {
		t.Errorf("error does not name the declared adapter %q:\n%s", declared, err)
	}
	if !strings.Contains(err.Error(), DefaultTrustAdapter) {
		t.Errorf("error does not list the declared trust adapters:\n%s", err)
	}
	// No silent default substitution: the resolved set carries no trust
	// adapter at all.
	if resolved.Trust != nil {
		t.Errorf("resolved trust adapter = %v, want nil (no silent default substitution)", resolved.Trust)
	}
}

// TestSeamUseFailsHonestly pins the honest seam failure of the Seam type
// itself: a declared adapter seam whose backend is unavailable fails
// naming the adapter and the missing backend — never a silent fallback to
// another adapter, never a fake success. The memory and trust roles' seam
// failures were replaced by their real transports (see
// TestResolvedMemoryIsTheRealTransport and
// TestResolvedTrustIsTheRealTransport); the Seam type stays the honest
// shape for any future declared-only role.
func TestSeamUseFailsHonestly(t *testing.T) {
	seam := Seam{Role: RoleTrust, Name: DefaultTrustAdapter, Backend: "jai_istari"}
	err := seam.Use()
	if err == nil {
		t.Fatal("seam Use: expected an honest failure, got nil (a fake success)")
	}
	var unavail *UnavailableBackendError
	if !errors.As(err, &unavail) {
		t.Errorf("seam Use error is not an *UnavailableBackendError: %v", err)
	}
	for _, want := range []string{"trust", "jai_istari", "unavailable"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("seam Use error does not contain %q:\n%s", want, err)
		}
	}
}

// TestResolveSetUnknownAdapterFailsNamingIt pins the unknown-adapter
// contract: a declaration naming an unknown adapter fails naming the
// unknown name — never a silent default substitution. The memory and trust
// roles fail with the declared adapter list; the inference role keeps the
// existing registry contract (the error names the missing connector and
// lists the registered ones).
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
