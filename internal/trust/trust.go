// Package trust implements PIP's trust/provenance adapter: trust and
// provenance checks through a declared adapter whose default backend is
// jai_istari.
//
// The adapter speaks an interface, not a backend: the Adapter seam is what
// the declared adapter set resolves the trust role to (the declaration
// surface — the role, the declared name "jai_istari", env
// PIP_TRUST_ADAPTER), and a different backend plugs in by declaration
// alone: it registers under its own declared name in the registry and the
// declaration names it. No change to the agent loop or the core is involved
// — they keep speaking only the interface, never the backend. Unlike the
// earlier seam-only placeholder (which declared the seam and failed
// honestly until a transport landed), the declared adapter actually
// resolves and runs here.
//
// The default backend is jai_istari, consumed only through its public CLI
// surface — `python3 -m istari.saruman sbom <dir> --out <manifest>` and
// `python3 -m istari.saruman verify <dir> --manifest <manifest>`, invoked
// with PYTHONPATH pointing at the istari repo root declared by env
// PIP_ISTARI_ROOT — never by importing jai_istari's Python modules, and
// never over the network. When the CLI is unavailable the adapter fails
// honestly naming the backend and the missing binary — never a silent
// fallback, never a fake success.
//
// Fail-closed: a verify mismatch (exit 5) is a trust failure (a named
// *TrustMismatchError), never a pass; a usage/tooling error (exit 2), a
// transport error, a missing PIP_ISTARI_ROOT, a missing python3 or a
// malformed JSON artifact all fail with named honest errors — never a
// silent fallback, never a fake success.
package trust

import "context"

// ManifestEnvVar is the declaration env naming the manifest file a run
// verifies the working repo against (S4): with the trust adapter resolved
// and PIP_TRUST_MANIFEST naming a manifest file, the loop calls the
// adapter's Verify before executing any command — fail-closed: a mismatch
// (*TrustMismatchError) or any adapter failure stops the run before the
// first command and surfaces the named error. Unset means no manifest was
// declared: an honest skip (TRUST_VERIFIED outcome skipped), never a
// silent verification claim. The manifest itself is produced by the trust
// backend's record (`pip trust record --out <manifest>`) — PIP never
// fabricates or grants one.
const ManifestEnvVar = "PIP_TRUST_MANIFEST"

// Adapter is the trust-role seam: how PIP reaches a trust/provenance
// backend. The declared adapter set resolves the trust role's declared name
// to an Adapter; the loop and the CLI speak only this interface, never a
// backend — a different backend plugs in by declaration alone (registered
// under a declared name, declared via env PIP_TRUST_ADAPTER), with no
// change to the agent loop or the core.
//
// Honesty: every method fails with an error naming the backend when the
// backend is unavailable or the call fails — never a silent fallback, never
// a fake success, never a partial or invented answer. A verify mismatch is
// a trust failure (*TrustMismatchError), never a pass.
type Adapter interface {
	// Name identifies the declared adapter (e.g. "jai_istari").
	Name() string
	// Record builds the provenance record for dir and returns the backend's
	// public manifest document. The jai_istari backend runs
	// `istari.saruman sbom <dir> --out <manifestPath>` and returns the
	// manifest artifact the backend wrote to manifestPath — validated as a
	// well-formed istari.saruman.sbom/v1 document.
	Record(ctx context.Context, dir, manifestPath string) (string, error)
	// Verify checks dir against the manifest artifact at manifestPath and
	// returns the backend's public result document. The jai_istari backend
	// runs `istari.saruman verify <dir> --manifest <manifestPath>`: exit 0
	// is a pass; a mismatch (exit 5) fails with *TrustMismatchError — never
	// a pass.
	Verify(ctx context.Context, dir, manifestPath string) (string, error)
}
