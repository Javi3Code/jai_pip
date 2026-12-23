package version

import (
	"regexp"
	"testing"
)

// TestPinnedBaseVersions pins the base versions PIP is built on (spec S4,
// task T4; verified in odd/tasks/pip-core.md Log L4, bumped in
// odd/tasks/pip-base-versions.md). If a base version is
// bumped, this test must fail until the bump is a deliberate, documented
// request (see docs/versions-policy.md) — never a silent drift.
func TestPinnedBaseVersions(t *testing.T) {
	t.Run("jai_faust", func(t *testing.T) {
		if got, want := FaustVersion, "v1.7.1"; got != want {
			t.Errorf("FaustVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("Rhizoma", func(t *testing.T) {
		if got, want := RhizomaVersion, "v0.7.0"; got != want {
			t.Errorf("RhizomaVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
}

// TestPinnedVersionFormat keeps the pins in `vMAJOR.MINOR.PATCH` form so a
// half-edited or malformed pin is caught even before the exact-value check.
func TestPinnedVersionFormat(t *testing.T) {
	for _, tc := range []struct{ name, value string }{
		{"FaustVersion", FaustVersion},
		{"RhizomaVersion", RhizomaVersion},
	} {
		if !vTagPattern.MatchString(tc.value) {
			t.Errorf("%s = %q is not a vMAJOR.MINOR.PATCH tag", tc.name, tc.value)
		}
	}
}

var vTagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
