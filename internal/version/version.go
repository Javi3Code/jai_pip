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
	// Tag v1.7.1 = HEAD b83205b (odd/tasks/pip-base-versions.md).
	FaustVersion = "v1.7.1"

	// RhizomaVersion is the pinned Rhizoma version PIP's adapter is built
	// against. Tag v0.7.0; HEAD 4a2854f was 2 commits past the tag when
	// the wave was recorded (3 past at verification, HEAD 807ff0c) — the
	// pin is the tag (odd/tasks/pip-base-versions.md).
	RhizomaVersion = "v0.7.0"
)
