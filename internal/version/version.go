// Package version holds the pinned base versions PIP is built on.
//
// PIP consumes jai_faust as a separate binary; the memory adapter
// (internal/memory) consumes Rhizoma through its public `rhiz` CLI
// (`rhiz search` / `rhiz context`); the trust adapter (internal/trust)
// consumes jai_istari through its public CLI (`python3 -m istari.saruman
// sbom` / `verify`); the provider adapter (internal/provider) consumes
// jai-inference through its public `omlx-client` CLI (`chat --envelope`,
// the loopback forwarder on 127.0.0.1:8082); the isolated-exec seam
// consumes jai_sandbox through its `jai-sandbox` CLI (`exec [flags] --
// <argv...>`, one JSON result on stdout, exit codes 0/1/2, deny-by-default
// egress) — jai_sandbox retired its MCP stdio surface by user decision, and
// the adapter seam is being adapted to the CLI surface as a separate work
// unit; until it lands, the current MCP path cannot resolve its server
// binary at the pinned commit and fails honestly with a named error. The
// pins below are the versions those surfaces were verified against. A pin
// is a deliberate request: it is updated only by a future wave that
// re-checks the consumption surfaces, per the upgrade/readaptation policy
// in docs/versions-policy.md — never silently. The README "Built on"
// section mirrors these values and must be updated in the same deliberate
// change.
package version

const (
	// FaustVersion is the pinned jai_faust version PIP's harness is built
	// against (faust/v1 envelopes, exit codes 0-5, guard --stage pre-tool).
	// Tag v2.1.5 = 034d06d. The v2.1.3-v2.1.5 delta on the consumed
	// surfaces is additive or faust-side only: the composition→profiles
	// chain adds `--profile` faces PIP does not invoke, and the /v2 module
	// path move and the committed faust.lock are faust-side (Go semantic
	// import versioning), with no behavior, flag, exit code, fingerprint or
	// schema change. Re-check record: docs/versions-policy.md.
	FaustVersion = "v2.1.5"

	// RhizomaVersion is the pinned Rhizoma version. The memory adapter
	// (internal/memory) consumes Rhizoma through its public `rhiz` CLI; this
	// pin is the version that consumption surface was verified against.
	// Rhizoma is a Rust workspace (rhizoma-cli builds the `rhiz` binary);
	// the consumed surface (`rhiz search --query`, `rhiz context --query
	// --max-tokens`, one JSON document on stdout, exit codes 0/1/2) is
	// unchanged — the v2.1.0..v2.5.0 delta adds the usage-ledger subcommands
	// and leaves the exit-code contract and the search/context flags and
	// envelopes untouched. Tag v2.5.0 = 7f29107.
	RhizomaVersion = "v2.5.0"

	// IstariVersion is the pinned jai_istari version. The trust adapter
	// (internal/trust) consumes jai_istari through its public CLI
	// (`python3 -m istari.saruman sbom` / `verify`); this pin is the
	// version that consumption surface was verified against. jai_istari is
	// a stdlib-only Python package with no binary — the CLI is its module
	// entry point. The v1.3.0..v1.4.0 delta on the consumed surface is
	// additive only (the `resolved-sbom` subcommand); `sbom` / `verify` and
	// the `istari.saruman.sbom/v1` manifest schema are unchanged.
	// Tag v1.4.0.
	IstariVersion = "v1.4.0"

	// SandboxVersion is the pinned jai_sandbox commit. jai_sandbox is
	// pre-tag (no remote), so the pin is the commit sha. Honest note: at
	// this commit the MCP stdio surface PIP's current sandbox adapter
	// (internal/sandboxmcp) consumes was retired from jai_sandbox by user
	// decision — only the `cmd/jai-sandbox` CLI remains (jai_sandbox
	// README/ROADMAP, commit 35f75e6) — so the isolated-exec consumption
	// seam is being adapted to the CLI surface as a separate follow-up work
	// unit; until that seam lands, the current MCP path cannot resolve its
	// server binary at this commit and fails honestly with a named error,
	// never a fake success. The pin records the locally
	// installed/checked-out state (S2); re-check record:
	// docs/versions-policy.md.
	SandboxVersion = "a723904"

	// InferenceVersion is the pinned jai-inference version. The provider
	// adapter (internal/provider) consumes jai-inference's public
	// omlx-client CLI (chat --envelope, the loopback forwarder on
	// 127.0.0.1:8082); this pin is the version that consumption surface
	// was verified against. v0.4.0 is the latest release tag (the local
	// checkout is untagged commits ahead of it; the pin stays the tag).
	// The omlx-client crate version (0.1.0, what `omlx-client --version`
	// prints) is internal to the repo and not a pin surface.
	InferenceVersion = "v0.4.0"
)
