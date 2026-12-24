// Package version holds the pinned base versions PIP is built on (spec S4).
//
// PIP consumes jai_faust as a separate binary; the adapter that will consume
// Rhizoma is a future unit, so until it lands the Rhizoma pin is
// documentation-only. The pins below are the versions those surfaces were
// verified against. A pin is a deliberate request: it is updated only by a
// future wave that re-checks the consumption surfaces, per the
// upgrade/readaptation policy in docs/versions-policy.md — never silently.
// The README "Built on" section mirrors these values and must be updated in
// the same deliberate change.
package version

const (
	// FaustVersion is the pinned jai_faust version PIP's harness is built
	// against (faust/v1 envelopes, exit codes 0-5, guard --stage pre-tool).
	// Tag v1.9.0 = HEAD 9edfbf5 (odd/tasks/pip-version-bump-v19.md).
	FaustVersion = "v1.9.0"

	// RhizomaVersion is the pinned Rhizoma version. The adapter that will
	// consume Rhizoma is a future unit — no adapter code exists in the repo
	// yet — so until it lands this pin is documentation-only. Tag v0.8.0 =
	// HEAD c73fe52 (odd/tasks/pip-version-bump-v18.md).
	RhizomaVersion = "v0.8.0"
)
