package main

// Hermetic packaging tests:
// the packaged artifact — the single static binary scripts/package.sh
// produces — must run from an arbitrary directory against an arbitrary repo
// with an empty PATH and only -faust-bin pointing at the fake faust
// harness, writing nothing outside the fixture repo (the exit criterion:
// "a single artifact runs from an arbitrary directory against an arbitrary
// repo without installing anything into the host").
//
// The isolation invariants verified in the audit are pinned here too:
// the only configuration surface is -provider/PIP_PROVIDER,
// -faust-bin/PIP_FAUST_BIN and jai_faust's own FAUST_STATE_DIR — asserted
// by running the binary with a scrubbed/hostile environment.

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

const hermeticFakeScriptRel = "../../internal/faust/testdata/fake_faust_hermetic.sh"
const packageScriptRel = "../../scripts/package.sh"

// buildPackagedBinary builds the artifact through scripts/package.sh — the
// packaged artifact is what ships, so the hermetic tests exercise
// exactly what the packaging script produces (CGO_ENABLED=0, -trimpath,
// stripped). It returns the binary path and the sha256 the script printed.
func buildPackagedBinary(t *testing.T, dir string) (string, string) {
	t.Helper()
	script, err := filepath.Abs(packageScriptRel)
	if err != nil {
		t.Fatalf("resolve package script path: %v", err)
	}
	out := filepath.Join(dir, "pip")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", script, out)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("scripts/package.sh %s: %v\nstdout: %s\nstderr: %s", out, err, stdout.String(), stderr.String())
	}
	// The script prints "<sha256>  <path>"; verify the printed checksum
	// matches the artifact on disk.
	fields := strings.Fields(stdout.String())
	if len(fields) != 2 || fields[1] != out {
		t.Fatalf("package.sh stdout does not carry the sha256 of the artifact: %q", stdout.String())
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatalf("read built artifact: %v", err)
	}
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	if sum != fields[0] {
		t.Errorf("package.sh printed sha256 %s, artifact hashes to %s", fields[0], sum)
	}
	return out, sum
}

// hermeticFake prepares the builtin-only fake jai_faust harness (runs with
// an empty PATH) with a contract that declares no commands, and returns the
// script path plus the response directory.
func hermeticFake(t *testing.T) (string, string) {
	t.Helper()
	src, err := filepath.Abs(hermeticFakeScriptRel)
	if err != nil {
		t.Fatalf("resolve hermetic fake script: %v", err)
	}
	if err := os.Chmod(src, 0o755); err != nil {
		t.Fatalf("chmod hermetic fake script: %v", err)
	}
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	// The contract declares no commands: with an empty PATH the gated
	// executor cannot resolve `sh`, so a hermetic exit-0 run resolves the
	// contract, plans the (empty) declared commands and reports.
	write("show.out", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","purpose":"fixture","commands":{}}`, 0))
	write("show.exit", "0")
	write("session.out", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0))
	write("session.exit", "0")
	write("plan.out", fausttest.EnvDoc("plan", true, `{"context_routes":[]}`, 0))
	write("plan.exit", "0")
	write("guard.out", fausttest.GuardDoc("allow", 0))
	write("guard.exit", "0")
	return src, dir
}

// copyTree copies src into dst (a fresh subdirectory of dst's parent).
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode())
	})
	if err != nil {
		t.Fatalf("copy %s to %s: %v", src, dst, err)
	}
}

// snapshotTree maps every path under root (relative, dirs suffixed with
// "/") to a content hash (files) or "dir".
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if info.IsDir() {
			snap[rel+"/"] = "dir"
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snap[rel] = fmt.Sprintf("%x", sha256.Sum256(data))
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", root, err)
	}
	return snap
}

// diffSnapshots returns the differences between two snapshots as
// deterministic strings.
func diffSnapshots(before, after map[string]string) []string {
	var diffs []string
	for k, v := range before {
		if after[k] != v {
			diffs = append(diffs, fmt.Sprintf("changed or removed: %s", k))
		}
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			diffs = append(diffs, fmt.Sprintf("added: %s", k))
		}
	}
	sort.Strings(diffs)
	return diffs
}

// runPackaged runs the packaged binary from an arbitrary cwd with a
// scrubbed environment: empty PATH, sentinel HOME/TMPDIR, and only
// FAKE_FAUST_DIR for the fake harness. It returns the exit code, stdout and
// stderr.
func runPackaged(t *testing.T, bin, cwd, home, tmp, fakeDir string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = cwd
	cmd.Env = append([]string{
		"PATH=",
		"HOME=" + home,
		"TMPDIR=" + tmp,
		"FAKE_FAUST_DIR=" + fakeDir,
	}, extraEnv...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		var exitErr *exec.ExitError
		if !asExitError(err, &exitErr) {
			t.Fatalf("run packaged binary: %v", err)
		}
		exit = exitErr.ExitCode()
	}
	return exit, stdout.String(), stderr.String()
}

func asExitError(err error, target **exec.ExitError) bool {
	if e, ok := err.(*exec.ExitError); ok {
		*target = e
		return true
	}
	return false
}

// emptyTree is the snapshot of an empty directory: only its own root
// entry, which every fresh t.TempDir() carries.
var emptyTree = map[string]string{"./": "dir"}

// TestPackagedBinaryRunsHermetic pins the hermetic exit criterion at the
// artifact
// level: the packaged binary runs from an arbitrary directory against an
// arbitrary repo (a copy of the committed fixture repo) with an empty PATH
// and only -faust-bin pointing at the fake faust harness; it exits 0, and
// nothing was written outside the fixture repo — not the cwd, not HOME, not
// TMPDIR, not the fake harness directory (beyond the harness's own call
// log), and not the repo itself.
func TestPackagedBinaryRunsHermetic(t *testing.T) {
	binDir := t.TempDir()
	bin, _ := buildPackagedBinary(t, binDir)

	// An arbitrary repo: a copy of the committed fixture repo in a fresh
	// location, so the run's writes (if any) are observable and the
	// committed fixture is never mutated.
	repo := filepath.Join(t.TempDir(), "fixture-repo")
	copyTree(t, fixtureRepo, repo)

	fakeBin, fakeDir := hermeticFake(t)
	home := t.TempDir()
	cwd := t.TempDir()
	tmp := t.TempDir()

	beforeRepo := snapshotTree(t, repo)
	beforeFake := snapshotTree(t, fakeDir)

	exit, stdout, stderr := runPackaged(t, bin, cwd, home, tmp, fakeDir,
		[]string{"PIP_EXEC_SANDBOX=0"}, // explicit opt-out: the fixture command runs through the local shell
		"-prompt", "p", "-repo", repo, "-resolver", "faust", "-provider", "commands", "-faust-bin", fakeBin)

	if exit != 0 {
		t.Fatalf("exit code = %d, want 0 (stdout: %s, stderr: %s)", exit, stdout, stderr)
	}
	if !strings.Contains(stdout, "PIP report") || !strings.Contains(stdout, "status: ok") {
		t.Errorf("stdout does not carry the report:\n%s", stdout)
	}
	// The contract really resolved through the fake faust harness.
	calls, err := os.ReadFile(filepath.Join(fakeDir, "calls.log"))
	if err != nil {
		t.Fatalf("read faust calls.log: %v", err)
	}
	for _, want := range []string{"show --json", "session --json", "plan --json"} {
		if !strings.Contains(string(calls), want) {
			t.Errorf("the contract did not resolve through the fake faust: calls.log lacks %q:\n%s", want, calls)
		}
	}

	// Nothing written outside the fixture repo.
	if diffs := diffSnapshots(beforeRepo, snapshotTree(t, repo)); len(diffs) > 0 {
		t.Errorf("the fixture repo changed:\n%s", strings.Join(diffs, "\n"))
	}
	if diffs := diffSnapshots(emptyTree, snapshotTree(t, cwd)); len(diffs) > 0 {
		t.Errorf("the cwd (arbitrary directory) was written:\n%s", strings.Join(diffs, "\n"))
	}
	if diffs := diffSnapshots(emptyTree, snapshotTree(t, home)); len(diffs) > 0 {
		t.Errorf("HOME was written (hidden host state):\n%s", strings.Join(diffs, "\n"))
	}
	if diffs := diffSnapshots(emptyTree, snapshotTree(t, tmp)); len(diffs) > 0 {
		t.Errorf("TMPDIR was written:\n%s", strings.Join(diffs, "\n"))
	}
	// The fake harness directory may only have gained its own call log.
	allowed := map[string]bool{"calls.log": true, "pwd.log": true, "guard.stdin": true}
	for _, d := range diffSnapshots(beforeFake, snapshotTree(t, fakeDir)) {
		name, added := strings.CutPrefix(d, "added: ")
		if !added || !allowed[name] {
			t.Errorf("unexpected write outside the fixture repo: %s", d)
		}
	}
}

// TestPackagedBinaryScrubbedEnvReadsNoHiddenState pins the isolation
// invariants from the audit at the artifact level: the only configuration
// surface is -provider/PIP_PROVIDER and -faust-bin/PIP_FAUST_BIN (plus
// jai_faust's own FAUST_STATE_DIR, which PIP never touches). With a
// hostile environment poisoning both documented variables, the explicit
// flags win and the run succeeds; with a fully scrubbed environment the
// run succeeds; and with no -faust-bin and an empty PATH the run fails
// honestly (exit 2) — PIP never discovers a faust binary from hidden host
// state.
func TestPackagedBinaryScrubbedEnvReadsNoHiddenState(t *testing.T) {
	binDir := t.TempDir()
	bin, _ := buildPackagedBinary(t, binDir)

	repo := filepath.Join(t.TempDir(), "fixture-repo")
	copyTree(t, fixtureRepo, repo)
	fakeBin, fakeDir := hermeticFake(t)
	home := t.TempDir()
	cwd := t.TempDir()
	tmp := t.TempDir()

	// Hostile documented env: the flags must win, and nothing else may be
	// consulted (the run succeeds with a minimal environment). PIP_EXEC_SANDBOX=0
	// is the documented explicit opt-out of the default sandbox — part of the
	// configuration surface, never hidden host state.
	hostile := []string{
		"PIP_PROVIDER=bogus-connector",
		"PIP_FAUST_BIN=/nonexistent/jai_faust",
		"PIP_EXEC_SANDBOX=0",
	}
	beforeRepo := snapshotTree(t, repo)
	exit, stdout, stderr := runPackaged(t, bin, cwd, home, tmp, fakeDir, hostile,
		"-prompt", "p", "-repo", repo, "-resolver", "faust", "-provider", "commands", "-faust-bin", fakeBin)
	if exit != 0 {
		t.Fatalf("hostile-env run exit code = %d, want 0 (stdout: %s, stderr: %s)", exit, stdout, stderr)
	}
	if !strings.Contains(stdout, "status: ok") {
		t.Errorf("hostile-env run did not complete:\n%s", stdout)
	}
	if diffs := diffSnapshots(beforeRepo, snapshotTree(t, repo)); len(diffs) > 0 {
		t.Errorf("the fixture repo changed:\n%s", strings.Join(diffs, "\n"))
	}
	if diffs := diffSnapshots(emptyTree, snapshotTree(t, home)); len(diffs) > 0 {
		t.Errorf("HOME was written (hidden host state):\n%s", strings.Join(diffs, "\n"))
	}

	// No -faust-bin and an empty PATH: PIP must not discover a faust
	// binary from hidden host state — it fails honestly with exit 2
	// naming the unrunnable binary.
	exit, _, stderr = runPackaged(t, bin, cwd, home, tmp, fakeDir, nil,
		"-prompt", "p", "-repo", repo, "-resolver", "faust", "-provider", "commands")
	if exit != 2 {
		t.Fatalf("no-faust-bin run exit code = %d, want 2 (stderr: %s)", exit, stderr)
	}
	if !strings.Contains(stderr, "jai_faust") {
		t.Errorf("stderr does not name the faust binary condition:\n%s", stderr)
	}
}

// TestPackageScriptRelativeOutputPath pins R3/R4: a relative <output-path> resolves against the caller's cwd, not the repo root.
func TestPackageScriptRelativeOutputPath(t *testing.T) {
	script, _ := filepath.Abs(packageScriptRel)
	cwd, rel := t.TempDir(), "sub/pip"
	for i, wantErr := range []bool{false, true} {
		cmd := &exec.Cmd{Path: "/bin/sh", Args: []string{"sh", script, rel}, Dir: cwd}
		if err := cmd.Run(); (err != nil) != wantErr {
			t.Fatalf("run %d: err = %v, wantErr = %v", i, err, wantErr)
		}
	}
	if _, err := os.Stat(filepath.Join(cwd, rel)); err != nil {
		t.Fatalf("artifact not at the requested relative path: %v", err)
	}
}

// TestPackageScriptRefusesOverwriteWithoutForce pins the packaging
// script's overwrite guard: an existing artifact is refused (non-zero
// exit) unless --force is given.
func TestPackageScriptRefusesOverwriteWithoutForce(t *testing.T) {
	script, err := filepath.Abs(packageScriptRel)
	if err != nil {
		t.Fatalf("resolve package script path: %v", err)
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "pip")

	first, _ := buildPackagedBinary(t, dir)
	if first != out {
		t.Fatalf("buildPackagedBinary produced %q, want %q", first, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", script, out)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err == nil {
		t.Fatal("package.sh overwrote an existing artifact without --force")
	}
	if !strings.Contains(stderr.String(), "--force") {
		t.Errorf("stderr does not point at --force:\n%s", stderr.String())
	}

	// With --force the overwrite is allowed.
	cmd = exec.CommandContext(ctx, "sh", script, out, "--force")
	if out2, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("package.sh --force: %v\n%s", err, out2)
	}
}
