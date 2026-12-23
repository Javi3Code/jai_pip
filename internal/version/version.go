// Package version holds the pinned base versions PIP is built on (spec S4).
//
// PIP consumes jai_faust as a separate binary and Rhizoma through an adapter;
// the pins below are the versions those surfaces were verified against. A pin
// is a deliberate request: it is updated only by a future wave that re-checks
// the consumption surfaces, per the upgrade/readaptation policy in
// docs/versions-policy.md — never silently. The README "Built on" section
// mirrors these values and must be updated in the same deliberate change.
package version

const (
	// FaustVersion is the pinned jai_faust version PIP's harness is built
	// against (faust/v1 envelopes, exit codes 0-5, guard --stage pre-tool).
	FaustVersion = "v1.6.1"

	// RhizomaVersion is the pinned Rhizoma version PIP's adapter is built
	// against.
	RhizomaVersion = "v0.6.7"
)
