// Package memory implements PIP's memory adapter (roadmap PIP-11, feature
// odd/tasks/pip-memory-adapter.md, T1, S1-S4): memory access through a
// declared adapter whose default backend is Rhizoma (Q1: "Adaptador sobre
// rizoma, pero dejaremos que puedan usar otra cosa").
//
// The adapter speaks an interface, not a backend (S2): the Adapter seam is
// what the declared adapter set resolves the memory role to (the PIP-12
// declaration surface — the role, the declared name, env PIP_MEMORY_ADAPTER),
// and a different backend plugs in by declaration alone: it registers under
// its own declared name in the registry and the declaration names it. No
// change to the agent loop or the core is involved — they keep speaking only
// the interface, never the backend. Unlike the PIP-12 placeholder (which
// declared the seam and failed honestly until a transport landed), a
// declared non-default backend actually resolves and runs here.
//
// The default backend is Rhizoma (S1), consumed only through its public CLI
// surface — the `rhiz` binary (`rhiz search`, `rhiz context`, ...) — never
// by importing Rhizoma's Python modules (S3). When the CLI is unavailable
// the adapter fails honestly naming the backend and the missing binary —
// never a silent fallback, never a fake success. A failed backend call
// surfaces as an error naming the backend with no partial or invented answer
// (S4); the exit code follows PIP's existing contract (an unavailable
// backend surfaces as a loop/run failure, exit 2).
package memory

import "context"

// Adapter is the memory-role seam: how PIP reaches a memory backend. The
// declared adapter set resolves the memory role's declared name to an
// Adapter; the loop and the CLI speak only this interface, never a backend —
// a different backend plugs in by declaration alone (registered under a
// declared name, declared via env PIP_MEMORY_ADAPTER), with no change to the
// agent loop or the core (S2).
//
// Honesty (S3/S4): every method fails with an error naming the backend when
// the backend is unavailable or the call fails — never a silent fallback,
// never a fake success, never a partial or invented answer.
type Adapter interface {
	// Name identifies the declared adapter (e.g. "rhizoma").
	Name() string
	// Search ranks the backend's memory for a query and returns the
	// backend's public result document. The Rhizoma backend returns the
	// `rhiz search --query` document verbatim — the one stable JSON
	// document the public CLI emits.
	Search(ctx context.Context, query string) (string, error)
	// Context returns a token-budgeted context bundle for a query under the
	// caller's strict maxTokens budget, as the backend's public document.
	// The Rhizoma backend returns the `rhiz context --query --max-tokens`
	// bundle document verbatim.
	Context(ctx context.Context, query string, maxTokens int) (string, error)
}
