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
		if got, want := FaustVersion, "v2.1.2"; got != want {
			t.Errorf("FaustVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("Rhizoma", func(t *testing.T) {
		if got, want := RhizomaVersion, "v2.1.0"; got != want {
			t.Errorf("RhizomaVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("jai_istari", func(t *testing.T) {
		if got, want := IstariVersion, "v1.3.0"; got != want {
			t.Errorf("IstariVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("jai_sandbox", func(t *testing.T) {
		if got, want := SandboxVersion, "6dc57e0"; got != want {
			t.Errorf("SandboxVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
	t.Run("jai-inference", func(t *testing.T) {
		if got, want := InferenceVersion, "v0.4.0"; got != want {
			t.Errorf("InferenceVersion drifted: got %q, want %q (bump it deliberately per docs/versions-policy.md)", got, want)
		}
	})
}

// TestPinnedVersionFormat keeps the pins in a well-formed form so a
// half-edited or malformed pin is caught even before the exact-value check:
// version pins are `vMAJOR.MINOR.PATCH` tags; the jai_sandbox pin is a
// pre-tag commit sha (the repo has no tags), held in short-sha form.
func TestPinnedVersionFormat(t *testing.T) {
	for _, tc := range []struct{ name, value string }{
		{"FaustVersion", FaustVersion},
		{"RhizomaVersion", RhizomaVersion},
		{"IstariVersion", IstariVersion},
		{"InferenceVersion", InferenceVersion},
	} {
		if !vTagPattern.MatchString(tc.value) {
			t.Errorf("%s = %q is not a vMAJOR.MINOR.PATCH tag", tc.name, tc.value)
		}
	}
	if !vCommitPattern.MatchString(SandboxVersion) {
		t.Errorf("SandboxVersion = %q is not a commit sha", SandboxVersion)
	}
}

var vTagPattern = regexp.MustCompile(`^v\d+\.\d+\.\d+$`)
var vCommitPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
