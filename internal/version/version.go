// Package version holds the pinned base versions PIP is built on.
//
// PIP consumes jai_faust as a separate binary; the memory adapter
// (internal/memory) consumes Rhizoma through its public `rhiz` CLI
// (`rhiz search` / `rhiz context`); the trust adapter (internal/trust)
// consumes jai_istari through its public CLI (`python3 -m istari.saruman
// sbom` / `verify`). The pins below are the versions those
// surfaces were verified against. A pin is a deliberate request: it is
// updated only by a future wave that re-checks the consumption surfaces,
// per the upgrade/readaptation policy in docs/versions-policy.md — never
// silently. The README "Built on" section mirrors these values and must be
// updated in the same deliberate change.
package version

const (
	// FaustVersion is the pinned jai_faust version PIP's harness is built
	// against (faust/v1 envelopes, exit codes 0-5, guard --stage pre-tool).
	// Tag v1.9.0 = HEAD 9edfbf5.
	FaustVersion = "v1.9.0"

	// RhizomaVersion is the pinned Rhizoma version. The memory adapter
	// (internal/memory) consumes Rhizoma through its public `rhiz` CLI; this
	// pin is the version that consumption surface was verified against.
	// Tag v0.8.0 = HEAD c73fe52.
	RhizomaVersion = "v0.8.0"

	// IstariVersion is the pinned jai_istari version. The trust adapter
	// (internal/trust) consumes jai_istari through its public CLI
	// (`python3 -m istari.saruman sbom` / `verify`); this pin is the
	// version that consumption surface was verified against. jai_istari is
	// a stdlib-only Python package with no binary — the CLI is its module
	// entry point.
	// Tag v1.3.0.
	IstariVersion = "v1.3.0"
)
