package config_test

// Config-flow tests:
// offline with the fausttest harness and fixture repos with and without a
// manifest. The fake jai_faust never touches the real binary, the network
// or any machine state.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/config"
	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// goRepo prepares a Go fixture repo (go.mod, no manifest).
func goRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	return dir
}

// emptyRepo prepares a repo with no detectable ecosystem (no manifest).
func emptyRepo(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func readManifest(t *testing.T, repo string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, "jai_faust.yml"))
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	return string(data)
}

// TestProposePathProducesValidatingManifest pins the propose path: a repo
// without a manifest gets a deterministic jai_faust.yml that the faust
// validate accepts (the fake serves exit 0), with the required fields, the
// detected commands, the deny boundaries and the default budgets.
func TestProposePathProducesValidatingManifest(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	if !res.WroteManifest {
		t.Errorf("WroteManifest = false, want true on the propose path")
	}
	if res.Existing {
		t.Errorf("Existing = true, want false on the propose path")
	}

	manifest := readManifest(t, repo)
	for _, want := range []string{
		"version: 1",
		"name: " + filepath.Base(repo), // t.TempDir base is already lowercase-safe; sanitized identity preserved
		"purpose:",
		`path: "."`,
		`test: "go test ./..."`,
		`x-vet: "go vet ./..."`,
		`checks:`,
		`- "go test ./..."`,
		`".git/**"`,
		`"secrets/**"`,
		`"**/*.pem"`,
		`"**/*.key"`,
		"max_tokens:",
		"max_commands:",
		"max_wall_seconds:",
		"max_writes_bytes:",
	} {
		if !strings.Contains(manifest, want) {
			t.Errorf("manifest does not contain %q:\n%s", want, manifest)
		}
	}

	// The inspect step really ran validate against the repo.
	calls := strings.Join(f.Calls(t), "\n")
	if !strings.Contains(calls, "validate --manifest") {
		t.Errorf("validate never ran; faust calls:\n%s", calls)
	}
}

// TestProposePathSanitizesNameAndShort pins the deterministic sanitization:
// a repo dir with uppercase and invalid characters yields a name matching
// ^[a-z0-9][a-z0-9._-]{1,62}$ and a short matching ^[a-z0-9][a-z0-9-]{0,15}$.
func TestProposePathSanitizesNameAndShort(t *testing.T) {
	_, client := fausttest.New(t)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	// Rename the repo dir to a name with invalid characters.
	weird := filepath.Join(filepath.Dir(repo), "My_Great.Repo!")
	if err := os.Rename(repo, weird); err != nil {
		t.Fatalf("rename repo: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(weird) })

	var out, errBuf strings.Builder
	if _, err := config.Run(context.Background(), config.Options{Repo: weird, Client: client, Stdout: &out, Stderr: &errBuf}); err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	manifest := readManifest(t, weird)
	name := extractValue(t, manifest, "name:")
	short := extractValue(t, manifest, "short:")
	if !validName(name) {
		t.Errorf("name %q does not match ^[a-z0-9][a-z0-9._-]{1,62}$", name)
	}
	if !validShort(short) {
		t.Errorf("short %q does not match ^[a-z0-9][a-z0-9-]{0,15}$", short)
	}
}

// TestIterationFixesKnownViolation pins the bounded validate-iteration loop:
// the first validate serves an invalid_name violation; the loop re-sanitizes
// the name from the violation and re-validates; the second response accepts.
func TestIterationFixesKnownViolation(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.SetSeq(t, "validate", 0, fausttest.ValidateViolationDoc(
		`[{"code":"invalid_name","message":"name \"Bad_Name\" does not match ^[a-z0-9][a-z0-9._-]{1,62}$","field":"name"}]`,
	), 2)
	f.SetSeq(t, "validate", 1, fausttest.EnvDoc("validate", true, `{"valid":true}`, 0), 0)

	var out, errBuf strings.Builder
	if _, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf}); err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	manifest := readManifest(t, repo)
	// Underscores are valid in a manifest name (^[a-z0-9][a-z0-9._-]{1,62}$):
	// the fix lowercases "Bad_Name" to "bad_name".
	if !strings.Contains(manifest, "name: bad_name") {
		t.Errorf("the invalid_name violation was not fixed (name still not re-sanitized):\n%s", manifest)
	}
	// Two validate calls: the failing one and the accepting one.
	var validateCalls int
	for _, call := range f.Calls(t) {
		if strings.HasPrefix(call, "validate ") {
			validateCalls++
		}
	}
	if validateCalls != 2 {
		t.Errorf("validate calls = %d, want 2 (fail, then accept): %v", validateCalls, f.Calls(t))
	}
}

// TestIterationFixesMissingRequiredField pins the required-field fix: a
// missing_field violation for purpose is fixed from the derived default.
func TestIterationFixesMissingRequiredField(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.SetSeq(t, "validate", 0, fausttest.ValidateViolationDoc(
		`[{"code":"missing_field","message":"purpose is required","field":"purpose"}]`,
	), 2)
	f.SetSeq(t, "validate", 1, fausttest.EnvDoc("validate", true, `{"valid":true}`, 0), 0)

	var out, errBuf strings.Builder
	if _, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf}); err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	manifest := readManifest(t, repo)
	if !strings.Contains(manifest, "purpose:") {
		t.Errorf("the missing_field violation was not fixed:\n%s", manifest)
	}
}

// TestUnknownViolationFailsHonestly pins the honesty rule: a violation the
// loop does not know how to fix fails the flow (exit 2 at the CLI), naming
// the violation — never a fake success.
func TestUnknownViolationFailsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"unknown_section","message":"unknown section: frobnicator","field":""}]`,
	), 2)

	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on an unknown violation; want an honest failure")
	}
	if !strings.Contains(err.Error(), "unknown_section") {
		t.Errorf("the failure does not name the violation code:\n%v", err)
	}
}

// TestIterationBudgetExhaustionFailsHonestly pins the bounded loop: a known
// violation that never resolves exhausts the iteration budget and fails
// honestly naming the violations — never an infinite loop, never a fake
// success.
func TestIterationBudgetExhaustionFailsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	// Every validate call serves the same invalid_name violation.
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"invalid_name","message":"name \"Bad_Name\" does not match ^[a-z0-9][a-z0-9._-]{1,62}$","field":"name"}]`,
	), 2)

	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on an unresolvable violation; want an honest failure")
	}
	if !strings.Contains(err.Error(), "invalid_name") {
		t.Errorf("the failure does not name the violation:\n%v", err)
	}
	var validateCalls int
	for _, call := range f.Calls(t) {
		if strings.HasPrefix(call, "validate ") {
			validateCalls++
		}
	}
	if validateCalls != config.MaxValidateIterations {
		t.Errorf("validate calls = %d, want the bounded budget %d: %v", validateCalls, config.MaxValidateIterations, f.Calls(t))
	}
}

// TestGrantProposalRecordedAndNoAllow pins the propose-only boundary: the
// capabilities the proposed manifest declares are proposed via
// `grant --propose`, the proposal path and the exact owner command are
// printed, and NO `grant --allow` invocation ever happens.
func TestGrantProposalRecordedAndNoAllow(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t) // go.mod → test command → verification.checks → checks/declared

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	if len(res.ProposedCaps) != 1 || res.ProposedCaps[0] != "checks/declared" {
		t.Errorf("ProposedCaps = %v, want [checks/declared]", res.ProposedCaps)
	}

	calls := strings.Join(f.Calls(t), "\n")
	if !strings.Contains(calls, "grant --propose checks/declared --requested-by pip --context pip config flow --json") {
		t.Errorf("the grant proposal call is missing or malformed; faust calls:\n%s", calls)
	}
	if strings.Contains(calls, "--allow") {
		t.Errorf("PIP ran grant --allow — the propose-only boundary is broken; faust calls:\n%s", calls)
	}

	stdout := out.String()
	if !strings.Contains(stdout, "grant-proposals.yml") {
		t.Errorf("stdout does not print the proposal path:\n%s", stdout)
	}
	if !strings.Contains(stdout, "jai_faust grant --allow checks/declared --from-proposal") {
		t.Errorf("stdout does not print the exact owner command:\n%s", stdout)
	}
	if !strings.Contains(stdout, "it grants nothing") {
		t.Errorf("stdout does not carry the propose-only statement:\n%s", stdout)
	}
}

// TestZeroCapabilitiesReportsHonestly pins the zero-proposal honesty rule: a
// repo whose proposed manifest declares NO capabilities (commands and
// boundaries are guard-gated, never grant-gated) reports zero proposals —
// never a faked one — and grant is never invoked.
func TestZeroCapabilitiesReportsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := emptyRepo(t) // no go.mod, no Makefile, no package.json, no Cargo.toml

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	if len(res.ProposedCaps) != 0 {
		t.Errorf("ProposedCaps = %v, want none", res.ProposedCaps)
	}
	calls := strings.Join(f.Calls(t), "\n")
	if strings.Contains(calls, "grant ") {
		t.Errorf("grant was invoked on a manifest with no capabilities; faust calls:\n%s", calls)
	}
	if !strings.Contains(out.String(), "capabilities declared: none") {
		t.Errorf("stdout does not report zero capabilities honestly:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "nothing to propose") {
		t.Errorf("stdout does not report that no proposal was written:\n%s", out.String())
	}
}

// TestExistingManifestNeverOverwritten pins the never-overwrite rule: a repo
// that already carries a jai_faust.yml is inspected, reported, and its
// manifest is left byte-identical; no proposal is written.
func TestExistingManifestNeverOverwritten(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	original := "version: 1\nname: existing\nshort: existing\npurpose: An existing manifest.\npath: \".\"\n"
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte(original), 0o644); err != nil {
		t.Fatalf("write existing manifest: %v", err)
	}

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	if !res.Existing {
		t.Errorf("Existing = false, want true for a repo with a manifest")
	}
	if res.WroteManifest {
		t.Errorf("WroteManifest = true, want false: an existing manifest must never be overwritten")
	}
	if res.ManifestWrites != 0 {
		t.Errorf("ManifestWrites = %d, want 0: the inspect path writes nothing", res.ManifestWrites)
	}
	after := readManifest(t, repo)
	if after != original {
		t.Errorf("the existing manifest was modified:\n--- before ---\n%s\n--- after ---\n%s", original, after)
	}
	calls := strings.Join(f.Calls(t), "\n")
	if strings.Contains(calls, "grant ") {
		t.Errorf("grant was invoked on an existing manifest; faust calls:\n%s", calls)
	}
}

// TestExistingInvalidManifestFailsHonestly pins the honesty rule for an
// existing manifest that does not validate: the flow reports the violations
// and fails (exit 2 at the CLI) — it never rewrites the owner's manifest.
func TestExistingInvalidManifestFailsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "jai_faust.yml"), []byte("version: 1\nname: \"Bad Name\"\n"), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"invalid_name","message":"name \"Bad Name\" does not match ^[a-z0-9][a-z0-9._-]{1,62}$","field":"name"}]`,
	), 2)

	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on an invalid existing manifest; want an honest failure")
	}
	if !strings.Contains(err.Error(), "invalid_name") {
		t.Errorf("the failure does not name the violation:\n%v", err)
	}
}

// TestMissingRepoIsAnError pins the usage-adjacent guard: a repo path that
// is not a directory fails the flow.
func TestMissingRepoIsAnError(t *testing.T) {
	_, client := fausttest.New(t)
	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: filepath.Join(t.TempDir(), "nope"), Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on a missing repo; want an error")
	}
}

// ---- grant-propose retry semantics (R4-grant-not-retryable) ----------------

// TestGrantTransientFailureIsRetriedAndRecovered pins the honest retry
// semantics of the grant-propose step: a transient failure the faust
// envelope marks retryable is retried (bounded, deterministic — no sleep)
// and recovered — the proposal is eventually recorded, no `grant --allow`
// ever runs, and no success is faked before the proposal lands.
func TestGrantTransientFailureIsRetriedAndRecovered(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t) // go.mod → verification.checks → checks/declared
	// The first grant invocation serves a retryable transient failure; the
	// second serves the default success response.
	f.SetSeq(t, "grant", 0, fausttest.RetryableFailureDoc("grant --propose", 4), 4)

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s) — a retryable transient grant failure must be retried, not strand the flow", err, errBuf.String())
	}
	if len(res.ProposedCaps) != 1 || res.ProposedCaps[0] != "checks/declared" {
		t.Errorf("ProposedCaps = %v, want [checks/declared]", res.ProposedCaps)
	}
	var grantCalls int
	for _, call := range f.Calls(t) {
		if strings.HasPrefix(call, "grant ") {
			grantCalls++
		}
	}
	if grantCalls != 2 {
		t.Errorf("grant calls = %d, want 2 (transient failure, then success): %v", grantCalls, f.Calls(t))
	}
	calls := strings.Join(f.Calls(t), "\n")
	if strings.Contains(calls, "--allow") {
		t.Errorf("PIP ran grant --allow — the propose-only boundary is broken; faust calls:\n%s", calls)
	}
	if !strings.Contains(out.String(), "grant-proposals.yml") {
		t.Errorf("stdout does not print the proposal path:\n%s", out.String())
	}
}

// TestGrantNonRetryableFailureFailsHonestly pins the other half of the
// honest retry semantics: a failure NOT marked retryable is never retried —
// it fails immediately, honestly, naming the failure, and the grant call
// runs exactly once.
func TestGrantNonRetryableFailureFailsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.SetSeq(t, "grant", 0, fausttest.EnvDoc("grant --propose", false, `null`, 4), 4)

	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on a non-retryable grant failure; want an honest failure")
	}
	if !strings.Contains(err.Error(), "grant --propose") {
		t.Errorf("the failure does not name the grant step:\n%v", err)
	}
	var grantCalls int
	for _, call := range f.Calls(t) {
		if strings.HasPrefix(call, "grant ") {
			grantCalls++
		}
	}
	if grantCalls != 1 {
		t.Errorf("grant calls = %d, want 1 (a non-retryable failure is never retried): %v", grantCalls, f.Calls(t))
	}
}

// ---- propose rollback (R4-propose-no-rollback) -----------------------------

// TestFailedValidateIterationRollsBackManifest pins the rollback rule: a
// failed validate iteration must not strand the manifest this run wrote.
// The propose path reached here only because the manifest was absent at run
// start, so the failure removes exactly what this run wrote — the repo is
// back to its pre-run state — while the failure stays honest (the violation
// is named) and the exit code contract is unchanged (loop failure, exit 2 at
// the CLI).
func TestFailedValidateIterationRollsBackManifest(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"unknown_section","message":"unknown section: frobnicator","field":""}]`,
	), 2)

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on an unknown violation; want an honest failure")
	}
	if !strings.Contains(err.Error(), "unknown_section") {
		t.Errorf("the failure does not name the violation:\n%v", err)
	}
	// The manifest this run wrote is rolled back: no stranded state.
	if _, statErr := os.Stat(filepath.Join(repo, config.ManifestFileName)); !os.IsNotExist(statErr) {
		t.Errorf("the failed propose stranded the manifest (stat err = %v); want it rolled back — only what this run wrote is removed", statErr)
	}
	if res.WroteManifest {
		t.Errorf("WroteManifest = true, want false: the flow failed and rolled its write back — it stands behind no manifest")
	}
	if res.ManifestWrites != 1 {
		t.Errorf("ManifestWrites = %d, want 1: the write happened (honestly counted) before the rollback", res.ManifestWrites)
	}
	if !strings.Contains(errBuf.String(), "rolled back") {
		t.Errorf("stderr does not report the rollback honestly:\n%s", errBuf.String())
	}
}

// TestGrantFailureKeepsValidManifestAndFailsHonestly pins the repair branch
// of the recorded rule («rollback or repair on propose failure»): when the
// grant --propose step fails AFTER the manifest validated, the manifest is
// not half-written state — it validated exit 0 — so it stays (repair), the
// failure is honest and names the grant step, and no proposal is faked.
func TestGrantFailureKeepsValidManifestAndFailsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t) // go.mod → verification.checks → checks/declared
	// A non-retryable grant failure: never retried, fails immediately.
	f.SetSeq(t, "grant", 0, fausttest.EnvDoc("grant --propose", false, `null`, 4), 4)

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on a non-retryable grant failure; want an honest failure")
	}
	if !strings.Contains(err.Error(), "grant --propose checks/declared") {
		t.Errorf("the failure does not name the grant step:\n%v", err)
	}
	// Repair: the validated manifest stays — nothing half-written remains.
	if _, statErr := os.Stat(filepath.Join(repo, config.ManifestFileName)); statErr != nil {
		t.Errorf("the validated manifest was removed on a grant failure; the repair branch keeps it: %v", statErr)
	}
	if !res.WroteManifest {
		t.Errorf("WroteManifest = false, want true: the proposed manifest validated and stays")
	}
	if res.ProposalsPath != "" {
		t.Errorf("ProposalsPath = %q, want empty: the proposal was never recorded", res.ProposalsPath)
	}
	calls := strings.Join(f.Calls(t), "\n")
	if strings.Contains(calls, "--allow") {
		t.Errorf("PIP ran grant --allow — the propose-only boundary is broken; faust calls:\n%s", calls)
	}
}

// ---- invalid_purpose no-op loop (R3-INVALID-PURPOSE-NOOP-LOOP) -------------

// TestInvalidPurposeAlreadyInRangeStopsHonestly pins the real invalid_purpose
// handling: the real binary emits invalid_purpose only when the purpose
// exceeds 1000 characters (jai_faust internal/validate/validate.go), so a
// purpose that already fits 1-1000 cannot be fixed by truncation. The loop
// must stop honestly naming the real violation — never burn the iteration
// budget on a no-op fix and never report budget exhaustion instead.
func TestInvalidPurposeAlreadyInRangeStopsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	// The skeleton's purpose always fits 1-1000, so this violation can never
	// be fixed by truncation: the old handler no-op'd, burned the budget and
	// reported exhaustion instead of the real violation.
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"invalid_purpose","message":"purpose must be 1-1000 characters","field":"purpose"}]`,
	), 2)

	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on an unfixable invalid_purpose violation; want an honest failure")
	}
	if !strings.Contains(err.Error(), "invalid_purpose") {
		t.Errorf("the failure does not name the real violation:\n%v", err)
	}
	if strings.Contains(err.Error(), "exhausted") {
		t.Errorf("the failure reports budget exhaustion instead of the real violation:\n%v", err)
	}
	var validateCalls int
	for _, call := range f.Calls(t) {
		if strings.HasPrefix(call, "validate ") {
			validateCalls++
		}
	}
	if validateCalls != 1 {
		t.Errorf("validate calls = %d, want 1: an unfixable violation must stop at once, not burn the iteration budget on a no-op fix", validateCalls)
	}
	// The failed flow rolls its write back (R4-propose-no-rollback): no
	// stranded manifest.
	if _, statErr := os.Stat(filepath.Join(repo, config.ManifestFileName)); !os.IsNotExist(statErr) {
		t.Errorf("the failed propose stranded the manifest (stat err = %v); want it rolled back", statErr)
	}
}

// ---- read surface not_found tolerance (R3-READ-SURFACE-NOTFOUND-UNTESTED) ---

// TestReadSurfaceNotFoundIsTolerated pins the propose-path tolerance: on a
// repo without a manifest the read surface (`show --json`, `plan --json`)
// reports not_found (exit 3) through the real binary — the propose path, not
// an error — and the flow proceeds to propose. This branch had no test.
func TestReadSurfaceNotFoundIsTolerated(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.Set(t, "show", fausttest.EnvDoc("show", false, `null`, 3), 3)
	f.Set(t, "plan", fausttest.EnvDoc("plan", false, `null`, 3), 3)

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s) — read-surface not_found is the propose path, not an error", err, errBuf.String())
	}
	if !res.WroteManifest {
		t.Errorf("WroteManifest = false, want true: the propose path must proceed after a tolerated not_found")
	}
}

// TestReadSurfaceOtherFailureFailsHonestly pins the honesty boundary of the
// same branch: only not_found is tolerated on the read surface; any other
// failure (here exit 4) fails the flow honestly naming it.
func TestReadSurfaceOtherFailureFailsHonestly(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t)
	f.Set(t, "show", fausttest.EnvDoc("show", false, `null`, 4), 4)

	var out, errBuf strings.Builder
	_, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err == nil {
		t.Fatalf("Run succeeded on a read-surface failure that is not not_found; want an honest failure")
	}
	if !strings.Contains(err.Error(), "inspect") {
		t.Errorf("the failure does not name the inspect step:\n%v", err)
	}
}

// ---- bounded per-call deadline (R4-no-subprocess-deadline) ------------------

// TestCallDeadlineBoundsFaustCalls pins the bounded per-call deadline: every
// jai_faust subprocess call of the flow runs under a deadline the flow
// injects. A binary that hangs past the injected deadline fails the flow
// with a clear honest timeout error naming the bound — never an unbounded
// hang, never a fake success.
func TestCallDeadlineBoundsFaustCalls(t *testing.T) {
	repo := goRepo(t)
	bin := filepath.Join(t.TempDir(), "hang.sh")
	script := "#!/bin/sh\n# hangs far past any test budget\nsleep 60\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub binary: %v", err)
	}
	client := &faust.Client{Bin: bin}
	var out, errBuf strings.Builder
	start := time.Now()
	_, err := config.Run(context.Background(), config.Options{
		Repo: repo, Client: client, CallTimeout: 100 * time.Millisecond, Stdout: &out, Stderr: &errBuf,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Run succeeded against a hanging jai_faust binary; want an honest timeout failure")
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("the failure is not a clear honest timeout error:\n%v", err)
	}
	if elapsed > 10*time.Second {
		t.Errorf("Run took %s — the per-call deadline did not bound the flow", elapsed)
	}
}

// ---- manifest write counting (R2-duplicate-manifest-write, ------------------
// R3-redundant-first-write) ---------------------------------------------------

// TestManifestWrittenExactlyOnceOnProposePath pins the write fix: on the
// propose path the manifest is written exactly once per validate iteration —
// the happy path writes it once, not twice (no redundant initial write plus
// the iteration loop's write).
func TestManifestWrittenExactlyOnceOnProposePath(t *testing.T) {
	_, client := fausttest.New(t)
	repo := goRepo(t)

	var out, errBuf strings.Builder
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, errBuf.String())
	}
	if res.ManifestWrites != 1 {
		t.Errorf("ManifestWrites = %d, want 1: the propose path writes the manifest once (no duplicate first write)", res.ManifestWrites)
	}
}

// ---- helpers ----------------------------------------------------------------

func extractValue(t *testing.T, manifest, key string) string {
	t.Helper()
	for _, line := range strings.Split(manifest, "\n") {
		if strings.HasPrefix(line, key) {
			return strings.TrimSpace(strings.TrimPrefix(line, key))
		}
	}
	t.Fatalf("manifest has no %s line:\n%s", key, manifest)
	return ""
}

func validName(s string) bool {
	if len(s) < 2 || len(s) > 63 {
		return false
	}
	if !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !isAlnum(c) && c != '.' && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

func validShort(s string) bool {
	if len(s) < 1 || len(s) > 16 {
		return false
	}
	if !isAlnum(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !isAlnum(c) && c != '-' {
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
}
