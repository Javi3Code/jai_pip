package provider

import (
	"os"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/version"
)

// readmePath is the repo README, relative to this package's directory (go
// test runs each package with its own directory as the working directory).
const readmePath = "../../README.md"

// TestReadmeDeclaredSetConsistentWithPins pins S5 (feature
// odd/tasks/pip-adapter-set.md): the README "Built on" section and the
// declared-set wording stay consistent with the pinned versions in
// internal/version and with the declared adapter set. A pin bump or a
// renamed declared adapter that leaves the README behind fails this test —
// never a silent drift. The wording is pinned with literals on purpose:
// the README is the contract surface, so a rename must be reflected there
// deliberately.
func TestReadmeDeclaredSetConsistentWithPins(t *testing.T) {
	data, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("read README: %v", err)
	}
	readme := string(data)

	// The "Built on" table rows carry the pinned versions from
	// internal/version — the README mirrors the pins, never drifts from
	// them.
	rows := map[string]string{
		"| jai_faust |": version.FaustVersion,
		"| Rhizoma |":   version.RhizomaVersion,
	}
	for prefix, pin := range rows {
		line := findLine(readme, prefix)
		if line == "" {
			t.Errorf("README has no Built-on row starting with %q", prefix)
			continue
		}
		if !strings.Contains(line, pin) {
			t.Errorf("README Built-on row %q does not carry the pinned version %q: %q", prefix, pin, line)
		}
	}

	// The declared-set wording: the README declares the jai_org family
	// adapter set (S1) and its declaration surface (S2).
	for _, want := range []string{
		"## Declared adapter set",
		"jai_inference",
		"rhizoma",
		"jai_istari",
		"PIP_MEMORY_ADAPTER",
		"PIP_TRUST_ADAPTER",
		// S6 (roadmap PIP-11): the memory role's transport is wired — the
		// README states the real consumption surface, the public `rhiz` CLI
		// — so a wording drift back to "documentation-only" fails here.
		"rhiz search",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("README declared-set wording does not mention %q", want)
		}
	}

	// The Rhizoma "Built on" row carries the real consumption surface (S6):
	// the pinned version the public `rhiz` CLI surface was verified against.
	rhizRow := findLine(readme, "| Rhizoma |")
	if rhizRow != "" && !strings.Contains(rhizRow, "`rhiz`") {
		t.Errorf("README Built-on Rhizoma row does not carry the `rhiz` consumption surface: %q", rhizRow)
	}
}

// findLine returns the first line of s that starts with prefix, or "" when
// no line does.
func findLine(s, prefix string) string {
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}
