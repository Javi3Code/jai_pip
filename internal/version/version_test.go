package version

import (
	"regexp"
	"testing"
)

// TestPinnedBaseVersions pins the base versions PIP is built on. If a base
// version is bumped, this test must fail until the bump is a deliberate,
// documented request (see docs/versions-policy.md) — never a silent drift.
func TestPinnedBaseVersions(t *testing.T) {
	t.Run("jai_faust", func(t *testing.T) {
		if got, want := FaustVersion, "v1.9.0"; got != want {
			t.Errorf("FaustVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("Rhizoma", func(t *testing.T) {
		if got, want := RhizomaVersion, "v0.8.0"; got != want {
			t.Errorf("RhizomaVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("jai_istari", func(t *testing.T) {
		if got, want := IstariVersion, "v1.3.0"; got != want {
			t.Errorf("IstariVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
}

// TestPinnedVersionFormat keeps the pins in `vMAJOR.MINOR.PATCH` form so a
// half-edited or malformed pin is caught even before the exact-value check.
func TestPinnedVersionFormat(t *testing.T) {
	for _, tc := range []struct{ name, value string }{
		{"FaustVersion", FaustVersion},
		{"RhizomaVersion", RhizomaVersion},
		{"IstariVersion", IstariVersion},
	} {
		if !vTagPattern.MatchString(tc.value) {
			t.Errorf("%s = %q is not a vMAJOR.MINOR.PATCH tag", tc.name, tc.value)
		}
	}
}

var vTagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
