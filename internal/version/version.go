// Package version holds the pinned base versions PIP is built on.
//
// PIP consumes jai_faust as a separate binary; the memory adapter
// (internal/memory) consumes Rhizoma through its public `rhiz` CLI
// (`rhiz search` / `rhiz context`); the trust adapter (internal/trust)
// consumes jai_istari through its public CLI (`python3 -m istari.saruman
// sbom` / `verify`); the provider adapter (internal/provider) consumes
// jai-inference through its public `omlx-client` CLI (`chat --envelope`,
// the loopback forwarder on 127.0.0.1:8082); the sandbox adapter
// (internal/sandboxmcp) consumes jai_sandbox through the MCP server it
// builds (protocol 2025-06-18, `sandbox_exec`). The pins below are the
// versions those surfaces were verified against. A pin is a deliberate
// request: it is updated only by a future wave that re-checks the
// consumption surfaces, per the upgrade/readaptation policy in
// docs/versions-policy.md — never silently. The README "Built on" section
// mirrors these values and must be updated in the same deliberate change.
package version

const (
	// FaustVersion is the pinned jai_faust version PIP's harness is built
	// against (faust/v1 envelopes, exit codes 0-5, guard --stage pre-tool).
	// Tag v2.1.2 = a96bcfda.
	FaustVersion = "v2.1.2"

	// RhizomaVersion is the pinned Rhizoma version. The memory adapter
	// (internal/memory) consumes Rhizoma through its public `rhiz` CLI; this
	// pin is the version that consumption surface was verified against.
	// Since v2.1.0 Rhizoma is a Rust workspace (rhizoma-cli builds the
	// `rhiz` binary); the consumed surface (`rhiz search --query`,
	// `rhiz context --query --max-tokens`, one JSON document on stdout,
	// exit codes 0/1/2) is unchanged.
	// Tag v2.1.0 = 58287d1.
	RhizomaVersion = "v2.1.0"

	// IstariVersion is the pinned jai_istari version. The trust adapter
	// (internal/trust) consumes jai_istari through its public CLI
	// (`python3 -m istari.saruman sbom` / `verify`); this pin is the
	// version that consumption surface was verified against. jai_istari is
	// a stdlib-only Python package with no binary — the CLI is its module
	// entry point.
	// Tag v1.3.0.
	IstariVersion = "v1.3.0"

	// SandboxVersion is the pinned jai_sandbox commit. jai_sandbox is
	// pre-tag (0.1.0, no remote), so the pin is the commit sha; the sandbox
	// adapter (internal/sandboxmcp) consumes the MCP server it builds
	// (cmd/jai-sandbox-mcp, protocol 2025-06-18, sandbox_exec).
	SandboxVersion = "6dc57e0"

	// InferenceVersion is the pinned jai-inference version. The provider
	// adapter (internal/provider) consumes jai-inference's public
	// omlx-client CLI (chat --envelope, the loopback forwarder on
	// 127.0.0.1:8082); this pin is the version that consumption surface
	// was verified against.
	InferenceVersion = "v0.4.0"
)
