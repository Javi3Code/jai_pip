package config

// Deterministic jai_faust.yml skeleton proposal (feature
// odd/tasks/pip-config-flow.md T1, S1-S2): required fields, detected
// commands, deny boundaries and default budgets — offline-testable, no
// model. The skeleton is rendered to YAML text with the stdlib only (no
// YAML dependency) and re-rendered after each known-violation fix.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// ManifestFileName is the manifest file the config flow proposes and
// inspects: jai_faust.yml at the repo root.
const ManifestFileName = "jai_faust.yml"

// Manifest is the in-memory shape of the proposed jai_faust.yml.
type Manifest struct {
	Name      string            // ^[a-z0-9][a-z0-9._-]{1,62}$
	Short     string            // ^[a-z0-9][a-z0-9-]{0,15}$
	Purpose   string            // 1-1000 characters
	Path      string            // repo-relative manifest path ("." = repo root)
	Commands  map[string]string // canonical keys build/test/lint/run; others x- prefixed
	Checks    []string          // verification.checks: the detected test command
	DenyPaths []string          // boundaries.deny_paths globs
	Budgets   Budgets           // default declarative budgets
}

// Budgets are the default declarative budgets. jai_faust never enforces
// them — the host or harness loads and enforces them — so the skeleton
// declares conservative ceilings, never a lock.
type Budgets struct {
	MaxTokens      int
	MaxCommands    int
	MaxWallSeconds int
	MaxWritesBytes int
}

// DefaultBudgets are the deterministic default budgets of the skeleton.
var DefaultBudgets = Budgets{
	MaxTokens:      100000,
	MaxCommands:    500,
	MaxWallSeconds: 3600,
	MaxWritesBytes: 10485760,
}

var (
	nameRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,62}$`)
	shortRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,15}$`)
	nameBadRun  = regexp.MustCompile(`[^a-z0-9._-]+`)
	shortBadRun = regexp.MustCompile(`[^a-z0-9-]+`)
)

// SanitizeName derives a manifest name from a repo base name, matching
// ^[a-z0-9][a-z0-9._-]{1,62}$: lowercase, invalid runs collapse to "-",
// leading non-alphanumerics and trailing "-" are trimmed, a too-short
// result gains a "-repo" suffix, and anything still invalid falls back to
// "repo". Deterministic: the same base always yields the same name.
func SanitizeName(base string) string {
	s := strings.ToLower(strings.TrimSpace(base))
	s = nameBadRun.ReplaceAllString(s, "-")
	s = strings.TrimLeft(s, "-._")
	s = strings.TrimRight(s, "-")
	if s == "" {
		return "repo"
	}
	if utf8.RuneCountInString(s) < 2 {
		s += "-repo"
	}
	if utf8.RuneCountInString(s) > 63 {
		s = strings.TrimRight(string([]rune(s)[:63]), "-")
	}
	if !nameRe.MatchString(s) {
		return "repo"
	}
	return s
}

// SanitizeShort derives a manifest short from a repo base name, matching
// ^[a-z0-9][a-z0-9-]{0,15}$: lowercase, invalid runs collapse to "-",
// leading and trailing "-" are trimmed, the result is truncated to 16
// characters, and anything still invalid falls back to "repo".
func SanitizeShort(base string) string {
	s := strings.ToLower(strings.TrimSpace(base))
	s = shortBadRun.ReplaceAllString(s, "-")
	s = strings.TrimLeft(s, "-")
	s = strings.TrimRight(s, "-")
	if utf8.RuneCountInString(s) > 16 {
		s = strings.TrimRight(string([]rune(s)[:16]), "-")
	}
	if !shortRe.MatchString(s) {
		return "repo"
	}
	return s
}

// defaultPurpose is the deterministic purpose text of the skeleton.
func defaultPurpose(name string) string {
	return fmt.Sprintf("Contract manifest for %s, proposed by PIP (pip config flow). "+
		"Edit it to describe what the repository is and how agents must work with it.", name)
}

// Propose builds the deterministic skeleton for the repo at dir: required
// fields (version 1, sanitized name/short, purpose, path), the detected
// commands, the deny boundaries and the default budgets. It never reads or
// writes the manifest file — writing is the flow's decision, made only when
// the manifest is absent.
func Propose(dir string) *Manifest {
	base := filepath.Base(filepath.Clean(dir))
	name := SanitizeName(base)
	cmds := DetectCommands(dir)
	var checks []string
	if test, ok := cmds["test"]; ok {
		checks = []string{test}
	}
	return &Manifest{
		Name:      name,
		Short:     SanitizeShort(base),
		Purpose:   defaultPurpose(name),
		Path:      ".",
		Commands:  cmds,
		Checks:    checks,
		DenyPaths: []string{".git/**", "secrets/**", "**/*.pem", "**/*.key"},
		Budgets:   DefaultBudgets,
	}
}

// DetectCommands detects the repo's commands deterministically: go.mod →
// test + x-vet; Makefile targets (one command key per target, canonical
// keys kept, others x- prefixed); package.json scripts (npm run <script>);
// Cargo.toml → cargo test. First detection wins per key.
func DetectCommands(dir string) map[string]string {
	cmds := map[string]string{}
	add := func(key, cmd string) {
		if _, ok := cmds[key]; !ok {
			cmds[key] = cmd
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		add("test", "go test ./...")
		add("x-vet", "go vet ./...")
	}
	if data, err := os.ReadFile(filepath.Join(dir, "Makefile")); err == nil {
		for _, target := range makefileTargets(string(data)) {
			add(commandKey(target), "make "+target)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if json.Unmarshal(data, &pkg) == nil {
			scripts := make([]string, 0, len(pkg.Scripts))
			for name := range pkg.Scripts {
				scripts = append(scripts, name)
			}
			sort.Strings(scripts)
			for _, name := range scripts {
				add(commandKey(name), "npm run "+name)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "Cargo.toml")); err == nil {
		add("test", "cargo test")
	}
	return cmds
}

// commandKey maps a detected command name to a manifest commands key: the
// canonical keys (build/test/lint/run) are kept, every other key takes the
// documented x- prefix (jai_faust validate: invalid_command_key).
func commandKey(name string) string {
	switch name {
	case "build", "test", "lint", "run":
		return name
	}
	return "x-" + name
}

var makeTargetRe = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_-]*)\s*:`)

// makefileTargets returns the Makefile's target names in order of
// appearance, deduplicated: non-indented lines matching ^<target>: whose
// name does not start with "." (rules like .PHONY are skipped).
func makefileTargets(data string) []string {
	var targets []string
	seen := map[string]bool{}
	for _, line := range strings.Split(data, "\n") {
		if strings.HasPrefix(line, "\t") || strings.HasPrefix(line, " ") {
			continue // recipe lines and continuations
		}
		m := makeTargetRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		target := m[1]
		if strings.HasPrefix(target, ".") || seen[target] {
			continue
		}
		seen[target] = true
		targets = append(targets, target)
	}
	return targets
}

// Render renders the manifest as deterministic jai_faust.yml text: fixed
// key order, sorted command keys, double-quoted scalars. The same Manifest
// always renders byte-identically.
func (m *Manifest) Render() string {
	var b strings.Builder
	b.WriteString("version: 1\n")
	fmt.Fprintf(&b, "name: %s\n", m.Name)
	fmt.Fprintf(&b, "short: %s\n", m.Short)
	fmt.Fprintf(&b, "purpose: %s\n", yamlQuote(m.Purpose))
	fmt.Fprintf(&b, "path: %s\n", yamlQuote(m.Path))
	if len(m.Commands) > 0 {
		b.WriteString("\ncommands:\n")
		keys := make([]string, 0, len(m.Commands))
		for key := range m.Commands {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			fmt.Fprintf(&b, "  %s: %s\n", key, yamlQuote(m.Commands[key]))
		}
	}
	if len(m.Checks) > 0 {
		b.WriteString("\nverification:\n  checks:\n")
		for _, check := range m.Checks {
			fmt.Fprintf(&b, "    - %s\n", yamlQuote(check))
		}
	}
	b.WriteString("\nboundaries:\n  deny_paths:\n")
	for _, pattern := range m.DenyPaths {
		fmt.Fprintf(&b, "    - %s\n", yamlQuote(pattern))
	}
	b.WriteString("\nbudgets:\n")
	fmt.Fprintf(&b, "  max_tokens: %d\n", m.Budgets.MaxTokens)
	fmt.Fprintf(&b, "  max_commands: %d\n", m.Budgets.MaxCommands)
	fmt.Fprintf(&b, "  max_wall_seconds: %d\n", m.Budgets.MaxWallSeconds)
	fmt.Fprintf(&b, "  max_writes_bytes: %d\n", m.Budgets.MaxWritesBytes)
	return b.String()
}

// DeclaredCapabilities returns the capability ids the manifest declares,
// mirroring jai_faust's declaration source for `grant --propose`
// (internal/suite.Resolve plus the acp and memory wrappers the grant paths
// use — jai_faust internal/cli/grant.go). The proposed skeleton declares
// only verification.checks, whose capability is checks/declared; commands.*
// are guard-gated and boundaries/budgets are declarative — never grant-
// gated — so a skeleton without checks declares no capabilities and the
// flow honestly reports zero proposals instead of faking one.
func (m *Manifest) DeclaredCapabilities() []string {
	var caps []string
	if len(m.Checks) > 0 {
		caps = append(caps, "checks/declared")
	}
	return caps
}

// yamlQuote renders s as a double-quoted YAML scalar: deterministic and
// unambiguous for every command line, glob pattern and purpose string.
func yamlQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
