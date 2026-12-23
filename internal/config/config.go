// Package config is PIP's faust config expertise flow (roadmap PIP-04,
// feature odd/tasks/pip-config-flow.md T1, S1-S4): it inspects a repo
// through jai_faust's public surface (`validate`, `show --json`,
// `plan --json`), proposes a deterministic jai_faust.yml skeleton
// iteratively until it validates, and walks the owner through the grant
// boundary propose-only.
//
// PIP never creates a grant (S4): for the capabilities the proposed
// manifest declares it runs `jai_faust grant --propose <cap-id> --requested-by
// pip --context "pip config flow"`, prints the proposal path and the exact
// owner command `jai_faust grant --allow <cap> --from-proposal`, and never
// runs `grant --allow` itself. A repo without a manifest makes `validate`
// exit 3 (not_found) — that is the propose path, not an error; an existing
// manifest is never overwritten.
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Javi3Code/jai_pip/internal/faust"
)

// MaxValidateIterations bounds the validate-iteration loop. Rationale: each
// iteration applies at most one class of known fixes (name/short
// re-sanitization, missing required field, purpose truncation); five covers
// the known pattern set with headroom while keeping the loop bounded — a
// manifest that still fails after five rewrites is not fixable by known
// patterns, and the flow fails honestly instead of looping forever.
const MaxValidateIterations = 5

// Options configures the config flow.
type Options struct {
	// Repo is the target repo path (must be an existing directory).
	Repo string
	// Client is the jai_faust binary client (the flow consumes jai_faust
	// strictly as a separate binary, S3).
	Client *faust.Client
	// Stdout receives the flow report.
	Stdout io.Writer
	// Stderr receives honest failure messages.
	Stderr io.Writer
}

// Result reports what the flow did.
type Result struct {
	// ManifestPath is <repo>/jai_faust.yml.
	ManifestPath string
	// WroteManifest is true when the flow wrote a new manifest (propose
	// path); false when an existing manifest was only inspected.
	WroteManifest bool
	// Existing is true when the repo already carried a manifest (the flow
	// inspected it and never overwrote it).
	Existing bool
	// ProposedCaps are the capability ids proposed via `grant --propose`
	// (empty when the manifest declares no capabilities).
	ProposedCaps []string
	// ProposalsPath is the pending-proposal file path jai_faust reported
	// ("" when no proposal was written).
	ProposalsPath string
}

// ViolationError is the honest failure of the validate iteration: the
// manifest still carries violations the loop does not know how to fix, or
// the iteration budget was exhausted. It names every violation — never a
// fake success.
type ViolationError struct {
	Violations []faust.Violation
	// Exhausted is true when the iteration budget ran out rather than an
	// unknown violation stopping the loop.
	Exhausted bool
}

func (e *ViolationError) Error() string {
	parts := make([]string, 0, len(e.Violations))
	for _, v := range e.Violations {
		if v.Field != "" {
			parts = append(parts, fmt.Sprintf("%s: %s (field: %s)", v.Code, v.Message, v.Field))
		} else {
			parts = append(parts, fmt.Sprintf("%s: %s", v.Code, v.Message))
		}
	}
	cause := "unknown violation(s) the iteration loop does not know how to fix"
	if e.Exhausted {
		cause = fmt.Sprintf("iteration budget exhausted (%d iterations) without a validating manifest", MaxValidateIterations)
	}
	return fmt.Sprintf("jai_faust validate: %s: %s", cause, strings.Join(parts, "; "))
}

// Run executes the config flow (S1-S4) against the repo in opts.Repo:
//
//  1. Inspect: `validate`, `show --json` and `plan --json` through the
//     client. A repo without a manifest makes validate exit 3 (not_found) —
//     the propose path, not an error. An existing manifest is inspected and
//     never overwritten; an existing manifest that does not validate fails
//     honestly naming the violations (it is the owner's, never rewritten).
//  2. Propose: the deterministic skeleton (skeleton.go) is written to the
//     repo as jai_faust.yml only when absent.
//  3. Validate iteration: `validate --manifest <path> --json`; on exit 2 the
//     envelope's error violations are parsed and known patterns fixed in a
//     bounded loop (MaxValidateIterations); unknown violations or budget
//     exhaustion fail honestly.
//  4. Grant propose (S4): for the capabilities the proposed manifest
//     declares, `grant --propose` records the request; the proposal path
//     and the exact owner command are printed. PIP NEVER runs `grant
//     --allow`.
//
// Every error returned is a loop failure (exit 2 at the CLI); usage errors
// are the CLI's responsibility.
func Run(ctx context.Context, opts Options) (Result, error) {
	repo, err := filepath.Abs(opts.Repo)
	if err != nil {
		return Result{}, fmt.Errorf("repo path: %w", err)
	}
	if st, err := os.Stat(repo); err != nil || !st.IsDir() {
		return Result{}, fmt.Errorf("repo %q is not a directory", opts.Repo)
	}
	manifestPath := filepath.Join(repo, ManifestFileName)

	// The filesystem is the authority on manifest presence: the propose
	// path writes only when absent, and an existing manifest is never
	// overwritten. Through the real binary the same fact surfaces as
	// `validate` exit 3 (not_found) — the propose path, not an error — and
	// the propose branch below tolerates not_found on the read surface.
	if _, statErr := os.Stat(manifestPath); statErr == nil {
		// Existing manifest: inspect it (validate/show/plan), never overwrite.
		if err := inspectExisting(ctx, opts.Client, repo, manifestPath); err != nil {
			return Result{ManifestPath: manifestPath}, err
		}
		fmt.Fprintf(opts.Stdout, "pip config: repo %s\n", repo)
		fmt.Fprintf(opts.Stdout, "pip config: manifest %s already exists — inspected, never overwritten\n", manifestPath)
		return Result{ManifestPath: manifestPath, Existing: true}, nil
	}

	// Propose path (S2): no manifest on disk. Exercise the read surface —
	// through the real binary show/plan report not_found (exit 3), the
	// propose path, not an error — then propose the deterministic skeleton.
	if err := exerciseReadSurface(ctx, opts.Client, repo); err != nil {
		return Result{ManifestPath: manifestPath}, err
	}
	doc := Propose(repo)
	if err := writeManifest(manifestPath, doc); err != nil {
		return Result{ManifestPath: manifestPath, WroteManifest: true}, err
	}

	// 3. Validate iteration (S1): bounded loop fixing known violations.
	if err := iterateValidate(ctx, opts.Client, repo, manifestPath, doc, filepath.Base(repo)); err != nil {
		return Result{ManifestPath: manifestPath, WroteManifest: true}, err
	}
	fmt.Fprintf(opts.Stdout, "pip config: repo %s\n", repo)
	fmt.Fprintf(opts.Stdout, "pip config: manifest %s proposed and validates\n", manifestPath)

	// 4. Grant propose (S4): propose-only; PIP never runs grant --allow.
	caps := doc.DeclaredCapabilities()
	if len(caps) == 0 {
		fmt.Fprintf(opts.Stdout, "pip config: capabilities declared: none (commands are guard-gated, boundaries and budgets are declarative — never grant-gated)\n")
		fmt.Fprintf(opts.Stdout, "pip config: nothing to propose — no grant proposal was written\n")
		return Result{ManifestPath: manifestPath, WroteManifest: true}, nil
	}
	fmt.Fprintf(opts.Stdout, "pip config: capabilities declared: %s\n", strings.Join(caps, ", "))
	res := Result{ManifestPath: manifestPath, WroteManifest: true, ProposedCaps: caps}
	for _, cap := range caps {
		env, err := opts.Client.GrantPropose(ctx, repo, []string{cap}, "pip", "pip config flow")
		if err != nil {
			return res, fmt.Errorf("grant --propose %s: %w", cap, err)
		}
		if path := proposalsPath(env); path != "" {
			res.ProposalsPath = path
		}
		fmt.Fprintf(opts.Stdout, "pip config: grant proposal recorded for %s: %s\n", cap, res.ProposalsPath)
		fmt.Fprintf(opts.Stdout, "pip config: owner command: jai_faust grant --allow %s --from-proposal\n", cap)
	}
	fmt.Fprintf(opts.Stdout, "pip config: PIP never grants — the proposal records what was requested and by whom; it grants nothing: every consumption point keeps refusing (exit 5) until the owner runs `grant --allow`\n")
	return res, nil
}

// inspectExisting inspects an existing manifest through the full surface
// (S1): `validate` must pass — an invalid manifest fails honestly naming the
// violations, and the owner's document is never rewritten — then `show` and
// `plan` exercise the read surface.
func inspectExisting(ctx context.Context, client *faust.Client, repo, manifestPath string) error {
	env, err := client.Validate(ctx, repo, manifestPath)
	if err != nil {
		return fmt.Errorf("validate: %w", err)
	}
	if !env.OK {
		return &ViolationError{Violations: envViolations(env)}
	}
	if _, err := client.Show(ctx, repo); err != nil {
		return fmt.Errorf("show: %w", err)
	}
	if _, err := client.Plan(ctx, repo); err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	return nil
}

// exerciseReadSurface runs the read surface (`show --json`, `plan --json`)
// on a repo without a manifest. Through the real binary both report not_found
// (exit 3) — the propose path, not an error — and that is tolerated; any
// other failure is reported honestly.
func exerciseReadSurface(ctx context.Context, client *faust.Client, repo string) error {
	for _, read := range []func(context.Context, string) (*faust.Envelope, error){client.Show, client.Plan} {
		if _, err := read(ctx, repo); err != nil {
			var notFound *faust.NotFoundError
			if !errors.As(err, &notFound) {
				return fmt.Errorf("inspect: %w", err)
			}
		}
	}
	return nil
}

// iterateValidate runs the bounded validate-iteration loop: render, write,
// validate; on exit 2 parse the envelope's error violations and fix known
// patterns; unknown violations or budget exhaustion fail honestly.
func iterateValidate(ctx context.Context, client *faust.Client, repo, manifestPath string, doc *Manifest, repoBase string) error {
	var last []faust.Violation
	for i := 0; i < MaxValidateIterations; i++ {
		if err := writeManifest(manifestPath, doc); err != nil {
			return err
		}
		env, err := client.Validate(ctx, repo, manifestPath)
		if err != nil {
			return fmt.Errorf("validate: %w", err)
		}
		if env.OK {
			return nil
		}
		viols := envViolations(env)
		last = viols
		if !applyKnownFixes(doc, repoBase, viols) {
			return &ViolationError{Violations: viols}
		}
	}
	return &ViolationError{Violations: last, Exhausted: true}
}

var (
	quotedNameRe  = regexp.MustCompile(`name "([^"]*)" does not match`)
	quotedShortRe = regexp.MustCompile(`short "([^"]*)" does not match`)
)

// applyKnownFixes applies the known violation patterns to the document and
// reports whether EVERY violation was a known pattern:
//
//   - invalid_name (field name): re-sanitize the name the violation names;
//   - invalid_short (field short): re-sanitize the short the violation names;
//   - invalid_purpose: truncate the purpose to 1000 characters;
//   - missing_field (name/short/purpose/path): set the field from the
//     derived defaults.
//
// Unknown violations are never guessed at: the flow fails honestly instead.
func applyKnownFixes(doc *Manifest, repoBase string, viols []faust.Violation) bool {
	fixed := true
	for _, v := range viols {
		switch {
		case v.Code == "invalid_name" && v.Field == "name":
			if m := quotedNameRe.FindStringSubmatch(v.Message); m != nil {
				doc.Name = SanitizeName(m[1])
			} else {
				fixed = false
			}
		case v.Code == "invalid_short" && v.Field == "short":
			if m := quotedShortRe.FindStringSubmatch(v.Message); m != nil {
				doc.Short = SanitizeShort(m[1])
			} else {
				fixed = false
			}
		case v.Code == "invalid_purpose":
			doc.Purpose = truncateRunes(doc.Purpose, 1000)
		case v.Code == "missing_field":
			switch v.Field {
			case "name":
				doc.Name = SanitizeName(repoBase)
			case "short":
				doc.Short = SanitizeShort(repoBase)
			case "purpose":
				doc.Purpose = defaultPurpose(doc.Name)
			case "path":
				doc.Path = "."
			default:
				fixed = false
			}
		default:
			fixed = false
		}
	}
	return fixed
}

// envViolations extracts the envelope's error violations.
func envViolations(env *faust.Envelope) []faust.Violation {
	if env == nil || env.Error == nil {
		return nil
	}
	return env.Error.Violations
}

// proposalsPath extracts the pending-proposal file path from a
// `grant --propose` envelope (data.proposals_path).
func proposalsPath(env *faust.Envelope) string {
	if env == nil || len(env.Data) == 0 {
		return ""
	}
	var data struct {
		ProposalsPath string `json:"proposals_path"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return ""
	}
	return data.ProposalsPath
}

// writeManifest renders the document and writes it to the manifest path.
func writeManifest(path string, doc *Manifest) error {
	return os.WriteFile(path, []byte(doc.Render()), 0o644)
}

// truncateRunes truncates s to at most max runes.
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
