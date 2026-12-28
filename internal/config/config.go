// Package config is PIP's faust config expertise flow: it inspects a repo
// through jai_faust's public surface (`validate`, `show --json`,
// `plan --json`), proposes a deterministic jai_faust.yml skeleton
// iteratively until it validates, and walks the owner through the grant
// boundary propose-only.
//
// PIP never creates a grant: for the capabilities the proposed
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
	"time"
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

// DefaultCallTimeout bounds every jai_faust subprocess call of the config
// flow when the caller's context carries no deadline of its own (the
// rhizoma/jai_inference convention): a hung jai_faust cannot pin the flow
// forever. Rationale: faust reads (validate/show/plan) and grant --propose
// are local process invocations, so a minute is generous headroom while
// keeping every call honestly bounded. Options.CallTimeout injects a shorter
// bound (tests may shorten it; the CLI never does).
const DefaultCallTimeout = 60 * time.Second

// GrantProposeAttempts bounds the retries of a transient `grant --propose`
// failure (R4-grant-not-retryable): only failures the faust envelope marks
// retryable are retried, at most this many attempts, with no sleep — the
// retries are deterministic. A non-retryable failure, or a transient one
// that persists, fails honestly naming the failure and the attempts — the
// flow never fakes a proposal.
const GrantProposeAttempts = 3

// Options configures the config flow.
type Options struct {
	// Repo is the target repo path (must be an existing directory).
	Repo string
	// Client is the jai_faust binary client (the flow consumes jai_faust
	// strictly as a separate binary).
	Client *faust.Client
	// CallTimeout bounds each jai_faust subprocess call of the flow when the
	// caller's context carries no deadline of its own; 0 uses
	// DefaultCallTimeout. Injectable in tests (R4-no-subprocess-deadline).
	CallTimeout time.Duration
	// Stdout receives the flow report.
	Stdout io.Writer
	// Stderr receives honest failure messages.
	Stderr io.Writer
}

// Result reports what the flow did.
type Result struct {
	// ManifestPath is <repo>/jai_faust.yml.
	ManifestPath string
	// WroteManifest is true when the flow leaves a manifest it wrote (the
	// propose path's happy path); false when an existing manifest was only
	// inspected, and false when the flow failed and rolled its write back —
	// a failed flow stands behind no manifest (R4-propose-no-rollback).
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
	// ManifestWrites counts the manifest writes the flow performed: the
	// propose path writes once per validate iteration (the happy path writes
	// exactly once — no duplicate first write); the inspect path writes none.
	ManifestWrites int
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
	cause := "violation(s) the iteration loop does not know how to fix"
	if e.Exhausted {
		cause = fmt.Sprintf("iteration budget exhausted (%d iterations) without a validating manifest", MaxValidateIterations)
	}
	return fmt.Sprintf("jai_faust validate: %s: %s", cause, strings.Join(parts, "; "))
}

// Run executes the config flow against the repo in opts.Repo:
//
//  1. Inspect: `validate`, `show --json` and `plan --json` through the
//     client. A repo without a manifest makes validate exit 3 (not_found) —
//     the propose path, not an error. An existing manifest is inspected and
//     never overwritten; an existing manifest that does not validate fails
//     honestly naming the violations (it is the owner's, never rewritten).
//  2. Propose: the deterministic skeleton (skeleton.go) is written to the
//     repo as jai_faust.yml only when absent — the validate iteration
//     writes it before each validate; the happy path writes it exactly once
//     (no separate initial write). A failed validate iteration rolls the
//     manifest back: the flow removes only what this run wrote, never
//     stranding a half-written state (R4-propose-no-rollback).
//  3. Validate iteration: `validate --manifest <path> --json`; on exit 2 the
//     envelope's error violations are parsed and known patterns fixed in a
//     bounded loop (MaxValidateIterations); unknown violations or budget
//     exhaustion fail honestly.
//  4. Grant propose: for the capabilities the proposed manifest
//     declares, `grant --propose` records the request — transient failures
//     the envelope marks retryable are retried, bounded by
//     GrantProposeAttempts; the proposal path and the exact owner command
//     are printed. PIP NEVER runs `grant --allow`. A grant failure after
//     the manifest validated is repaired, not rolled back: the validated
//     manifest is not half-written state, so it stays and the honest
//     failure names the owner's direct propose command.
//
// Every jai_faust subprocess call runs under a bounded per-call deadline
// (DefaultCallTimeout, or Options.CallTimeout when injected): a hung binary
// fails the flow with a clear honest timeout error, never a fake success.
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
	timeout := opts.CallTimeout
	if timeout <= 0 {
		timeout = DefaultCallTimeout
	}

	// The filesystem is the authority on manifest presence: the propose
	// path writes only when absent, and an existing manifest is never
	// overwritten. Through the real binary the same fact surfaces as
	// `validate` exit 3 (not_found) — the propose path, not an error — and
	// the propose branch below tolerates not_found on the read surface.
	if _, statErr := os.Stat(manifestPath); statErr == nil {
		// Existing manifest: inspect it (validate/show/plan), never overwrite.
		if err := inspectExisting(ctx, opts.Client, repo, manifestPath, timeout); err != nil {
			return Result{ManifestPath: manifestPath}, err
		}
		fmt.Fprintf(opts.Stdout, "pip config: repo %s\n", repo)
		fmt.Fprintf(opts.Stdout, "pip config: manifest %s already exists — inspected, never overwritten\n", manifestPath)
		return Result{ManifestPath: manifestPath, Existing: true}, nil
	}

	// Propose path: no manifest on disk. Exercise the read surface —
	// through the real binary show/plan report not_found (exit 3), the
	// propose path, not an error — then propose the deterministic skeleton.
	if err := exerciseReadSurface(ctx, opts.Client, repo, timeout); err != nil {
		return Result{ManifestPath: manifestPath}, err
	}
	doc := Propose(repo)

	// 3. Validate iteration: bounded loop fixing known violations. The loop
	// writes the manifest before each validate — the flow's only manifest
	// write; the happy path writes it exactly once (R2-duplicate-manifest-
	// write / R3-redundant-first-write: no separate initial write).
	//
	// R4-propose-no-rollback (recorded rule: «rollback or repair on propose
	// failure»): a failed validate iteration rolls the manifest back — the
	// loop removes only what this run wrote (the propose path reached here
	// because the manifest was absent at run start, and rollbackManifest
	// refuses anything that is no longer this run's write). The failure stays
	// honest and unchanged: the violations are named, exit 2 at the CLI.
	writes := 0
	lastWrite := ""
	if err := iterateValidate(ctx, opts.Client, repo, manifestPath, doc, filepath.Base(repo), timeout, &writes, &lastWrite); err != nil {
		if rollbackManifest(manifestPath, lastWrite) {
			fmt.Fprintf(opts.Stderr, "pip config: rolled back %s — the flow failed, so nothing was proposed; the repo is back to its pre-run state\n", manifestPath)
		}
		return Result{ManifestPath: manifestPath, ManifestWrites: writes}, err
	}
	fmt.Fprintf(opts.Stdout, "pip config: repo %s\n", repo)
	fmt.Fprintf(opts.Stdout, "pip config: manifest %s proposed and validates\n", manifestPath)

	// 4. Grant propose: propose-only; PIP never runs grant --allow.
	caps := doc.DeclaredCapabilities()
	if len(caps) == 0 {
		fmt.Fprintf(opts.Stdout, "pip config: capabilities declared: none (commands are guard-gated, boundaries and budgets are declarative — never grant-gated)\n")
		fmt.Fprintf(opts.Stdout, "pip config: nothing to propose — no grant proposal was written\n")
		return Result{ManifestPath: manifestPath, WroteManifest: true, ManifestWrites: writes}, nil
	}
	fmt.Fprintf(opts.Stdout, "pip config: capabilities declared: %s\n", strings.Join(caps, ", "))
	res := Result{ManifestPath: manifestPath, WroteManifest: true, ManifestWrites: writes, ProposedCaps: caps}
	for _, cap := range caps {
		env, err := proposeGrant(ctx, opts.Client, repo, cap, timeout)
		if err != nil {
			// Repair (R4-propose-no-rollback, recorded rule «rollback or
			// repair»): the manifest validated before the grant step — it is
			// not half-written state — so it stays, and the honest failure
			// names the grant step (the exhaustion error also names the
			// owner's direct propose command). No proposal was recorded:
			// proposeGrant failed, so nothing was faked.
			return res, err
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

// inspectExisting inspects an existing manifest through the full surface:
// `validate` must pass — an invalid manifest fails honestly naming the
// violations, and the owner's document is never rewritten — then `show` and
// `plan` exercise the read surface. Every call runs under the bounded
// per-call deadline.
func inspectExisting(ctx context.Context, client *faust.Client, repo, manifestPath string, timeout time.Duration) error {
	env, err := callWithDeadline(ctx, timeout, func(callCtx context.Context) (*faust.Envelope, error) {
		return client.Validate(callCtx, repo, manifestPath)
	})
	if err != nil {
		return fmt.Errorf("validate: %w", err)
	}
	if !env.OK {
		return &ViolationError{Violations: envViolations(env)}
	}
	if _, err := callWithDeadline(ctx, timeout, func(callCtx context.Context) (*faust.Envelope, error) {
		return client.Show(callCtx, repo)
	}); err != nil {
		return fmt.Errorf("show: %w", err)
	}
	if _, err := callWithDeadline(ctx, timeout, func(callCtx context.Context) (*faust.Envelope, error) {
		return client.Plan(callCtx, repo)
	}); err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	return nil
}

// exerciseReadSurface runs the read surface (`show --json`, `plan --json`)
// on a repo without a manifest. Through the real binary both report not_found
// (exit 3) — the propose path, not an error — and that is tolerated; any
// other failure is reported honestly. Every call runs under the bounded
// per-call deadline.
func exerciseReadSurface(ctx context.Context, client *faust.Client, repo string, timeout time.Duration) error {
	for _, read := range []func(context.Context, string) (*faust.Envelope, error){client.Show, client.Plan} {
		_, err := callWithDeadline(ctx, timeout, func(callCtx context.Context) (*faust.Envelope, error) {
			return read(callCtx, repo)
		})
		if err != nil {
			var notFound *faust.NotFoundError
			if !errors.As(err, &notFound) {
				return fmt.Errorf("inspect: %w", err)
			}
		}
	}
	return nil
}

// callWithDeadline runs one jai_faust call under the flow's bounded per-call
// deadline (R4-no-subprocess-deadline): the binary runs under a context that
// expires at timeout — a caller deadline earlier than timeout wins (context
// semantics) — and an expiry fails the flow with a clear honest timeout
// error naming the bound, never a fake success. Any other error passes
// through unchanged for the caller to name.
func callWithDeadline[T any](ctx context.Context, timeout time.Duration, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := fn(callCtx)
	if err != nil && errors.Is(err, context.DeadlineExceeded) {
		// Honesty rule (the rhizoma/jai_inference lineage): the failure names
		// the bound even when the cause is the call deadline — never a bare
		// ctx.Err() and never a fake success.
		return zero, fmt.Errorf("jai_faust call timed out after %s: %w", timeout, err)
	}
	return out, err
}

// proposeGrant runs `grant --propose` for one capability with bounded honest
// retries (R4-grant-not-retryable): the faust envelope's error.retryable flag
// is the transient-failure signal — only retryable failures are retried, at
// most GrantProposeAttempts attempts, with no sleep. A non-retryable failure,
// or a transient one that persists, fails honestly naming the failure and the
// attempts; the flow never fakes a proposal. PIP NEVER runs `grant --allow`:
// propose-only.
func proposeGrant(ctx context.Context, client *faust.Client, repo, cap string, timeout time.Duration) (*faust.Envelope, error) {
	var lastErr error
	for attempt := 1; attempt <= GrantProposeAttempts; attempt++ {
		env, err := callWithDeadline(ctx, timeout, func(callCtx context.Context) (*faust.Envelope, error) {
			return client.GrantPropose(callCtx, repo, []string{cap}, "pip", "pip config flow")
		})
		if err == nil {
			return env, nil
		}
		lastErr = err
		if !retryableFailure(err) {
			return nil, fmt.Errorf("grant --propose %s: %w", cap, err)
		}
	}
	return nil, fmt.Errorf("grant --propose %s: %w — no proposal was recorded after %d attempts; the owner may run `jai_faust grant --propose %s --requested-by pip --context \"pip config flow\"` directly", cap, lastErr, GrantProposeAttempts, cap)
}

// retryableFailure reports whether a faust failure is transient per the
// envelope's honest retryable flag (faust/v1 SPEC §4.2): only those
// failures are retried. Local conditions (a missing binary, a call-deadline
// expiry) carry no envelope flag and are never retried blindly.
func retryableFailure(err error) bool {
	var fe faust.FaustError
	if errors.As(err, &fe) {
		env := fe.Envelope()
		return env != nil && env.Error != nil && env.Error.Retryable
	}
	return false
}

// iterateValidate runs the bounded validate-iteration loop: render, write,
// validate; on exit 2 parse the envelope's error violations and fix known
// patterns; unknown violations or budget exhaustion fail honestly. The write
// before each validate is the flow's only manifest write (no separate initial
// write); writes counts the manifest writes performed and lastWrite receives
// the bytes of the most recent successful write — the rollback's proof of
// what this run wrote (R4-propose-no-rollback). Every validate call runs
// under the bounded per-call deadline.
func iterateValidate(ctx context.Context, client *faust.Client, repo, manifestPath string, doc *Manifest, repoBase string, timeout time.Duration, writes *int, lastWrite *string) error {
	var last []faust.Violation
	for i := 0; i < MaxValidateIterations; i++ {
		rendered, err := writeManifest(manifestPath, doc)
		if err != nil {
			return err
		}
		*writes++
		*lastWrite = rendered
		env, err := callWithDeadline(ctx, timeout, func(callCtx context.Context) (*faust.Envelope, error) {
			return client.Validate(callCtx, repo, manifestPath)
		})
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
//   - invalid_purpose: truncate the purpose to 1000 characters when it
//     exceeds the limit — the real fix, the real progress; a purpose that
//     already fits 1-1000 is NOT fixable by truncation and the loop stops
//     honestly here (R3-INVALID-PURPOSE-NOOP-LOOP: the old no-op burned the
//     budget and reported exhaustion instead of the real violation);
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
			// Real handling (R3-INVALID-PURPOSE-NOOP-LOOP): the real binary
			// emits invalid_purpose only when the purpose exceeds 1000
			// characters (jai_faust internal/validate/validate.go: «purpose
			// must be 1-1000 characters»), so truncation is the fix and it
			// makes real progress. A purpose that already fits 1-1000 cannot
			// be fixed by truncation — the old no-op loop burned the budget
			// and reported exhaustion instead of the real violation; now the
			// loop stops honestly here instead.
			if utf8.RuneCountInString(doc.Purpose) > 1000 {
				doc.Purpose = truncateRunes(doc.Purpose, 1000)
			} else {
				fixed = false
			}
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
// It returns the rendered bytes — the caller's proof of what was written,
// for the rollback's content check (R4-propose-no-rollback).
func writeManifest(path string, doc *Manifest) (string, error) {
	rendered := doc.Render()
	if err := os.WriteFile(path, []byte(rendered), 0o644); err != nil {
		return "", err
	}
	return rendered, nil
}

// rollbackManifest removes the manifest a failed propose run wrote
// (R4-propose-no-rollback): the flow must never strand its half-written
// state. Only what this run wrote is removed — the propose path reaches
// here only because the manifest was absent at run start, and the file is
// removed only when it still carries exactly the bytes this run last wrote
// (lastWrite), never anything else; a file that no longer matches — or a
// failed write that left nothing to compare — is the run's own partial
// artifact and is removed as such. It reports whether it removed the file.
func rollbackManifest(manifestPath, lastWrite string) bool {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return false // already gone: nothing to roll back
	}
	if lastWrite != "" && string(data) != lastWrite {
		// The file no longer carries this run's last write (it changed
		// between the write and the rollback): never touch it.
		return false
	}
	return os.Remove(manifestPath) == nil
}

// truncateRunes truncates s to at most max runes.
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}
