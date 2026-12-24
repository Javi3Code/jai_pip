package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// ---- faust-backed ContractResolver ------------------------------------------

func TestFaustResolverReadsContractFromShowAndSession(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{
		"name":"fixture-repo","short":"fixture","purpose":"the fixture contract",
		"commands":{"build":{"cmd":"echo built","cwd":"","timeout_s":30,"env":{}},
		            "test":{"cmd":"echo tested","cwd":"","timeout_s":30,"env":{}}},
		"context":{"links":[],"docs":[]}}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{
		"repo_root":"/repo","rules":{},"tools":{},"subagents":[],"prompts":[],
		"capabilities":[{"id":"checks/declared","type":"checks","name":"declared","fingerprint":"sha256:x","status":"granted","source":{"repo":"nearest","path":"/repo/jai_faust.yml"}}],
		"contract_generation":"gen-1"}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["guard-rules","build"]}`, 0), 0)

	repo := t.TempDir()
	contract, err := FaustResolver{Client: c}.Resolve(context.Background(), repo)
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if contract.Name != "fixture-repo" {
		t.Errorf("Name = %q, want fixture-repo", contract.Name)
	}
	if contract.Purpose != "the fixture contract" {
		t.Errorf("Purpose = %q", contract.Purpose)
	}
	if strings.Join(contract.Tasks, ",") != "guard-rules,build" {
		t.Errorf("Tasks = %q, want [guard-rules build]", contract.Tasks)
	}
	if len(contract.Capabilities) != 1 || contract.Capabilities[0] != "checks/declared:granted" {
		t.Errorf("Capabilities = %q, want [checks/declared:granted]", contract.Capabilities)
	}
	if contract.Commands["build"].Cmd != "echo built" || contract.Commands["test"].Cmd != "echo tested" {
		t.Errorf("Commands = %v", contract.Commands)
	}
	// The declared attributes travel with the command (R3-declared-command-attrs-dropped).
	if contract.Commands["build"].TimeoutS != 30 {
		t.Errorf("Commands[build].TimeoutS = %d, want 30", contract.Commands["build"].TimeoutS)
	}
	calls := f.Calls(t)
	joined := strings.Join(calls, "|")
	for _, want := range []string{"show --json", "session --json", "plan --json"} {
		if !strings.Contains(joined, want) {
			t.Errorf("calls = %q, missing %q", calls, want)
		}
	}
}

func TestFaustResolverMapsTypedErrors(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", "", 3) // not found: no manifest
	_, err := FaustResolver{Client: c}.Resolve(context.Background(), t.TempDir())
	var nf *faust.NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("error = %v (%T), want wrapped *faust.NotFoundError", err, err)
	}
}

func TestFaustResolverRejectsMissingRepo(t *testing.T) {
	_, c := fausttest.New(t)
	if _, err := (FaustResolver{Client: c}).Resolve(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("Resolve on missing repo: expected error, got nil")
	}
}

// ---- guard gate: deny blocks, allow passes, failures fail closed -------------

// recordingExecutor records every command line it was asked to execute.
type recordingExecutor struct{ ran []string }

func (e *recordingExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	e.ran = append(e.ran, cmdline)
	return "ran: " + cmdline, nil
}

func TestGatedExecutorDenyBlocksExecution(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	_, err := gx.Execute(context.Background(), "cat secret/keys.txt", DeclaredCommand{})
	if err == nil {
		t.Fatal("Execute on deny: expected error, got nil")
	}
	if len(inner.ran) != 0 {
		t.Fatalf("denied command was executed: %q", inner.ran)
	}
	if !strings.Contains(err.Error(), "denied") {
		t.Errorf("error = %q, want it to name the deny", err)
	}
	if !strings.Contains(err.Error(), "this path is denied") {
		t.Errorf("error = %q, want the violation reason", err)
	}
}

func TestGatedExecutorAllowPassesThrough(t *testing.T) {
	_, c := fausttest.New(t) // default guard: allow
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	out, err := gx.Execute(context.Background(), "go test ./...", DeclaredCommand{})
	if err != nil {
		t.Fatalf("Execute on allow: %v", err)
	}
	if out != "ran: go test ./..." {
		t.Errorf("output = %q", out)
	}
	if len(inner.ran) != 1 || inner.ran[0] != "go test ./..." {
		t.Errorf("inner ran = %q, want [go test ./...]", inner.ran)
	}
}

func TestGatedExecutorFailsClosedOnGuardError(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", "", 2) // guard itself fails: invalid config
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	_, err := gx.Execute(context.Background(), "go test ./...", DeclaredCommand{})
	if err == nil {
		t.Fatal("Execute with failing guard: expected error (fail closed), got nil")
	}
	if len(inner.ran) != 0 {
		t.Fatalf("command executed despite guard failure: %q", inner.ran)
	}
	if !strings.Contains(err.Error(), "fail closed") {
		t.Errorf("error = %q, want it to say fail closed", err)
	}
}

// TestGatedExecutorFailsClosedOnNotOkAllowEnvelope pins the envelope ok
// check at the gate (R3-guard-envelope-ok-unchecked / R4-guard-ok-flag-
// unchecked): a guard response with exit 0 but envelope ok=false is an
// inconsistent document — the gate fails closed and the command never runs.
func TestGatedExecutorFailsClosedOnNotOkAllowEnvelope(t *testing.T) {
	f, c := fausttest.New(t)
	doc := `{"schema":"faust/v1","command":"guard","ok":false,"data":{"stage":"pre-tool","decision":"allow","violations":[],"limits":[],"next":[],"provenance":"declared"},"warnings":[],"error":{"code":"guard_violations","message":"inconsistent envelope","retryable":false},"meta":{"exit_code":0},"next":[]}`
	f.Set(t, "guard", doc, 0)
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	_, err := gx.Execute(context.Background(), "go test ./...", DeclaredCommand{})
	if err == nil {
		t.Fatal("Execute with not-ok guard envelope: expected fail-closed error, got nil")
	}
	if len(inner.ran) != 0 {
		t.Fatalf("command executed despite not-ok guard envelope: %q", inner.ran)
	}
	if !strings.Contains(err.Error(), "guard") {
		t.Errorf("error = %q, want it to name the guard", err)
	}
}

// ---- the gated loop end-to-end on the fixture repo ----------------------------

func TestRunGatedEndToEndOnFixtureRepo(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["fixture-task"]}`, 0), 0)

	// Run against a copy of the committed fixture (R4-fixture-mutation-
	// nondeterminism): the committed fixture stays pristine even when a
	// declared command has side effects.
	repo := copyFixture(t)
	run := func() (Report, error) {
		gx := GatedExecutor{
			Guard: FaustGuard{Client: c, Dir: repo},
			Inner: ShellExecutor{Dir: repo},
		}
		return RunGated(context.Background(), "add a greeting", repo, CommandProvider{}, FaustResolver{Client: c}, gx)
	}
	a, err := run()
	if err != nil {
		t.Fatalf("RunGated: %v", err)
	}
	b, err := run()
	if err != nil {
		t.Fatalf("RunGated (second): %v", err)
	}
	if a.Render() != b.Render() {
		t.Fatalf("output not byte-identical:\n--- first ---\n%s\n--- second ---\n%s", a.Render(), b.Render())
	}
	if a.Contract.Name != "fixture-repo" {
		t.Errorf("Contract.Name = %q", a.Contract.Name)
	}
	if len(a.Results) != 1 {
		t.Fatalf("Results = %q, want one", a.Results)
	}
	if !strings.Contains(a.Results[0], "hello-from-fixture") {
		t.Errorf("Results[0] = %q, want the gated command output", a.Results[0])
	}
	// One guard verdict per executed command line: the loop ran twice
	// (determinism check), so two verdicts for the same command.
	guardCalls := 0
	for _, call := range f.Calls(t) {
		if strings.HasPrefix(call, "guard --stage pre-tool --json") {
			guardCalls++
		}
	}
	if guardCalls != 2 {
		t.Errorf("guard calls = %d, want 2 (one verdict per executed command, loop ran twice)", guardCalls)
	}
	if got := f.GuardStdin(t); got != "echo hello-from-fixture\n" {
		t.Errorf("guard stdin = %q", got)
	}
}

func TestRunGatedDenyBlocksTheCommand(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"mark":{"cmd":"touch gated-marker","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)

	repo := t.TempDir()
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: repo},
		Inner: ShellExecutor{Dir: repo},
	}
	_, err := RunGated(context.Background(), "p", repo, CommandProvider{}, FaustResolver{Client: c}, gx)
	if err == nil {
		t.Fatal("RunGated on deny: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "denied") {
		t.Errorf("error = %q, want it to name the deny", err)
	}
	if _, statErr := os.Stat(filepath.Join(repo, "gated-marker")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("denied command ran anyway: gated-marker exists (stat err: %v)", statErr)
	}
}

// ---- partial progress and bounded output ------------------------------------

// failingExecutor succeeds on every command line except failOn, which it
// fails.
type failingExecutor struct{ failOn string }

func (e failingExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	if cmdline == e.failOn {
		return "", fmt.Errorf("boom")
	}
	return "ok: " + cmdline, nil
}

// twoCmdResolver resolves a contract with two declared commands.
type twoCmdResolver struct{}

func (twoCmdResolver) Resolve(ctx context.Context, repoPath string) (Contract, error) {
	return Contract{
		Name: "two-cmds",
		Commands: map[string]DeclaredCommand{
			"a": {Cmd: "step-a"},
			"b": {Cmd: "step-b"},
		},
	}, nil
}

// TestRunGatedPreservesCompletedStepsOnFailure pins R4-partial-progress-
// lost: when a later step fails, the report still carries the observations
// of the steps that ran, plus the failure — completed progress is never
// discarded.
func TestRunGatedPreservesCompletedStepsOnFailure(t *testing.T) {
	repo := t.TempDir()
	rep, err := RunGated(context.Background(), "p", repo, CommandProvider{}, twoCmdResolver{}, failingExecutor{failOn: "step-b"})
	if err == nil {
		t.Fatal("RunGated with a failing later step: expected error, got nil")
	}
	joined := strings.Join(rep.Results, "\n")
	if !strings.Contains(joined, "step-a => ok: step-a") {
		t.Errorf("report lost the completed step:\nResults = %q\nerr = %v", rep.Results, err)
	}
	if !strings.Contains(joined, "step-b") {
		t.Errorf("report does not carry the failure:\nResults = %q\nerr = %v", rep.Results, err)
	}
}

// TestShellExecutorBoundsCommandOutput pins R4-unbounded-command-output:
// command output beyond the ingestion bound fails with a named error
// instead of growing PIP's memory without bound.
func TestShellExecutorBoundsCommandOutput(t *testing.T) {
	s := ShellExecutor{Dir: t.TempDir()}
	// 2 MiB of 'x' — beyond the 1 MiB ingestion bound.
	out, err := s.Execute(context.Background(), "head -c 2097153 /dev/zero | tr '\\0' 'x'", DeclaredCommand{})
	if err == nil {
		t.Fatalf("over-bound command output: expected error, got nil (%d bytes ingested)", len(out))
	}
	if !errors.Is(err, ErrCommandOutputBound) {
		t.Errorf("error = %v, want it to wrap ErrCommandOutputBound", err)
	}
	if !strings.Contains(err.Error(), "bound") {
		t.Errorf("error = %q, want it to name the ingestion bound", err)
	}
}

// TestShellExecutorAppliesDefaultDeadline pins R4-no-exec-deadline: a
// command still running after the default deadline is killed and the run
// fails honestly with the deadline named.
func TestShellExecutorAppliesDefaultDeadline(t *testing.T) {
	s := ShellExecutor{Dir: t.TempDir(), timeout: 50 * time.Millisecond}
	start := time.Now()
	_, err := s.Execute(context.Background(), "sleep 5", DeclaredCommand{})
	if err == nil {
		t.Fatal("hung command: expected deadline error, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("deadline took %v; the default deadline did not bound the command", elapsed)
	}
}

// TestShellExecutorCallerDeadlineWins pins the deadline precedence: a
// caller deadline wins over the executor default.
func TestShellExecutorCallerDeadlineWins(t *testing.T) {
	s := ShellExecutor{Dir: t.TempDir(), timeout: time.Hour}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := s.Execute(ctx, "sleep 5", DeclaredCommand{})
	if err == nil {
		t.Fatal("hung command: expected caller deadline error, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("deadline took %v; the caller deadline did not win", elapsed)
	}
}

// TestShellExecutorHonorsDeclaredTimeoutS pins the per-command deadline:
// timeout_s bounds the command even when the executor default is far
// longer (R3-declared-command-attrs-dropped / R4-no-exec-deadline).
func TestShellExecutorHonorsDeclaredTimeoutS(t *testing.T) {
	s := ShellExecutor{Dir: t.TempDir(), timeout: time.Hour}
	start := time.Now()
	_, err := s.Execute(context.Background(), "sleep 5", DeclaredCommand{TimeoutS: 1})
	if err == nil {
		t.Fatal("command over its timeout_s: expected deadline error, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 4*time.Second {
		t.Errorf("deadline took %v; timeout_s did not bound the command", elapsed)
	}
}

// TestShellExecutorHonorsDeclaredCwd pins the cwd attribute: the command
// runs in the declared directory, not the executor's (R3-declared-command-
// attrs-dropped). The declared cwd is inside the repo: an absolute declared
// cwd outside the repo root is rejected fail-closed (see
// TestShellExecutorRejectsEscapingDeclaredCwd), so the honored-cwd case has
// to live inside the boundary.
func TestShellExecutorHonorsDeclaredCwd(t *testing.T) {
	repo := t.TempDir()
	declared := filepath.Join(repo, "sub")
	if err := os.MkdirAll(declared, 0o755); err != nil {
		t.Fatalf("MkdirAll sub: %v", err)
	}
	s := ShellExecutor{Dir: repo}
	out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: declared})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	got := strings.TrimSpace(out)
	want, err := filepath.EvalSymlinks(declared)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", got, err)
	}
	if gotResolved != want {
		t.Errorf("pwd = %q (%q), want the declared cwd %q", got, gotResolved, want)
	}
}

// TestShellExecutorResolvesDeclaredCwdAgainstRepo pins the declared-cwd
// resolution rule (verification handoff L5 advisory): a declared non-empty
// cwd resolves against the repo root the executor was configured with (the
// repo PIP was given), not against the pip process cwd. The process cwd
// (the package directory during tests) differs from the repo, so a relative
// declared cwd resolved against the process cwd lands in the wrong place —
// or fails outright (exit 127-style chdir failure).
func TestShellExecutorResolvesDeclaredCwdAgainstRepo(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/sub: %v", err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.MkdirAll(escape, 0o755); err != nil {
		t.Fatalf("MkdirAll escape: %v", err)
	}
	s := ShellExecutor{Dir: repo}

	resolved := func(t *testing.T, p string) string {
		t.Helper()
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatalf("EvalSymlinks(%q): %v", p, err)
		}
		return r
	}
	cwdOf := func(t *testing.T, declared string) string {
		t.Helper()
		out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: declared})
		if err != nil {
			t.Fatalf("Execute(cwd=%q): %v", declared, err)
		}
		return resolved(t, strings.TrimSpace(out))
	}

	// "." runs at the repo root (faust normalizes the declared cwd to ".").
	if got := cwdOf(t, "."); got != resolved(t, repo) {
		t.Errorf(`cwd "." ran at %q, want the repo root %q`, got, resolved(t, repo))
	}
	// A subdirectory runs at repo/sub.
	if got := cwdOf(t, "sub"); got != resolved(t, filepath.Join(repo, "sub")) {
		t.Errorf(`cwd "sub" ran at %q, want %q`, got, resolved(t, filepath.Join(repo, "sub")))
	}
	// An absolute declared cwd inside the repo is used as-is.
	absInside := filepath.Join(repo, "sub")
	if got := cwdOf(t, absInside); got != resolved(t, absInside) {
		t.Errorf(`absolute cwd %q ran at %q, want %q`, absInside, got, resolved(t, absInside))
	}
	// An empty declared cwd keeps its current behavior: the executor's own
	// directory applies.
	if got := cwdOf(t, ""); got != resolved(t, repo) {
		t.Errorf(`cwd "" ran at %q, want the executor dir %q (unchanged behavior)`, got, resolved(t, repo))
	}
	// A declared cwd that escapes the repo is rejected fail-closed:
	// the command does not run.
	out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: "../escape"})
	if err == nil {
		t.Errorf(`cwd "../escape": expected fail-closed rejection, got nil error (out=%q)`, out)
	} else if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf(`cwd "../escape": error = %v, want it to wrap ErrCwdEscapesRepo`, err)
	}
}

// TestShellExecutorRejectsEscapingDeclaredCwd pins the fail-closed
// boundary: a declared cwd that resolves outside the repo root — relative
// ("../…") or absolute outside the repo root — is rejected with a named
// error naming the boundary and the offending cwd, and the command does not
// run.
func TestShellExecutorRejectsEscapingDeclaredCwd(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/sub: %v", err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.MkdirAll(escape, 0o755); err != nil {
		t.Fatalf("MkdirAll escape: %v", err)
	}
	s := ShellExecutor{Dir: repo}

	cases := []struct {
		name     string
		declared string
	}{
		{"relative escape", "../escape"},
		{"relative parent", ".."},
		{"absolute outside", escape},
		{"absolute parent", root},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := s.Execute(context.Background(), "touch escape-ran-marker", DeclaredCommand{Cwd: tc.declared})
			if err == nil {
				t.Fatalf("cwd %q: expected fail-closed rejection, got nil error (out=%q)", tc.declared, out)
			}
			if !errors.Is(err, ErrCwdEscapesRepo) {
				t.Errorf("cwd %q: error = %v, want it to wrap ErrCwdEscapesRepo", tc.declared, err)
			}
			if out != "" {
				t.Errorf("cwd %q: output = %q, want empty (the command must not run)", tc.declared, out)
			}
			// No execution: the marker must not appear wherever the command
			// could have landed (the escape dir, the repo, or their parent).
			for _, dir := range []string{escape, root, repo} {
				if _, statErr := os.Stat(filepath.Join(dir, "escape-ran-marker")); !errors.Is(statErr, os.ErrNotExist) {
					t.Errorf("cwd %q: the command executed (marker %q: %v)", tc.declared, filepath.Join(dir, "escape-ran-marker"), statErr)
				}
			}
			// The rejection names the boundary (the repo root) and the
			// offending declared cwd.
			for _, want := range []string{tc.declared, repo} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error = %q, want it to name %q", err, want)
				}
			}
		})
	}
}

// TestRunGatedDeclaredCwdResolvesAgainstRepo pins the same rule end to end
// through the gated loop: a declared command whose cwd is "." runs at the
// repo root even when the pip process cwd is elsewhere (the L5 advisory,
// reproduced through the public loop interface).
func TestRunGatedDeclaredCwdResolvesAgainstRepo(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"where":{"cmd":"pwd","cwd":".","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["fixture-task"]}`, 0), 0)

	repo := t.TempDir()
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: repo},
		Inner: ShellExecutor{Dir: repo},
	}
	rep, err := RunGated(context.Background(), "p", repo, CommandProvider{}, FaustResolver{Client: c}, gx)
	if err != nil {
		t.Fatalf("RunGated: %v", err)
	}
	want, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	if len(rep.Results) != 1 {
		t.Fatalf("Results = %q, want one", rep.Results)
	}
	// Extract the command's reported cwd ("pwd => <path>") and resolve it
	// the same way the executor test does (macOS /var -> /private/var).
	const prefix = "pwd => "
	if !strings.HasPrefix(rep.Results[0], prefix) {
		t.Fatalf("Results[0] = %q, want it to start with %q", rep.Results[0], prefix)
	}
	got, err := filepath.EvalSymlinks(strings.TrimSpace(strings.TrimPrefix(rep.Results[0], prefix)))
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", rep.Results[0], err)
	}
	if got != want {
		t.Errorf("Results[0] = %q, want the command to have run at the repo root %q", rep.Results[0], want)
	}
}

// TestShellExecutorHonorsDeclaredEnv pins the env attribute: the declared
// variables reach the command on top of the inherited environment
// (R3-declared-command-attrs-dropped).
func TestShellExecutorHonorsDeclaredEnv(t *testing.T) {
	s := ShellExecutor{Dir: t.TempDir()}
	out, err := s.Execute(context.Background(), "echo $PIP_TEST_VAR", DeclaredCommand{
		Env: map[string]string{"PIP_TEST_VAR": "hello"},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got := strings.TrimSpace(out); got != "hello" {
		t.Errorf("output = %q, want %q (declared env var reached the command)", got, "hello")
	}
}

// copyFixture copies the committed fixture repo into a fresh temp dir so
// tests can run mutating commands against a copy and the committed fixture
// stays pristine (R4-fixture-mutation-nondeterminism).
func copyFixture(t *testing.T) string {
	t.Helper()
	dst := t.TempDir()
	if err := copyDir(fixtureRepo, dst); err != nil {
		t.Fatalf("copy fixture repo: %v", err)
	}
	return dst
}

func copyDir(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		s := filepath.Join(src, e.Name())
		d := filepath.Join(dst, e.Name())
		if e.IsDir() {
			if err := os.MkdirAll(d, 0o755); err != nil {
				return err
			}
			if err := copyDir(s, d); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(s)
		if err != nil {
			return err
		}
		if err := os.WriteFile(d, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// TestRunGatedDoesNotMutateCommittedFixture pins R4-fixture-mutation-
// nondeterminism end to end: a declared command with side effects runs
// against the copy, and the committed fixture stays pristine.
func TestRunGatedDoesNotMutateCommittedFixture(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"mark":{"cmd":"touch pip-mutation-marker","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["fixture-task"]}`, 0), 0)

	repo := copyFixture(t)
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: repo},
		Inner: ShellExecutor{Dir: repo},
	}
	if _, err := RunGated(context.Background(), "p", repo, CommandProvider{}, FaustResolver{Client: c}, gx); err != nil {
		t.Fatalf("RunGated: %v", err)
	}
	// The side effect landed in the copy...
	if _, err := os.Stat(filepath.Join(repo, "pip-mutation-marker")); err != nil {
		t.Errorf("declared command did not run in the fixture copy: %v", err)
	}
	// ...and the committed fixture stayed pristine.
	if _, err := os.Stat(filepath.Join(fixtureRepo, "pip-mutation-marker")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the committed fixture was mutated: pip-mutation-marker exists (stat err: %v)", err)
	}
}

// ---- CommandProvider -----------------------------------------------------------

// TestCommandProviderActRefusesHonestNamedError pins R2-MISLEADING-
// PROVIDER-ACT: CommandProvider has no execution path of its own — its
// steps are the repo's declared command lines, and executing them requires
// the faust guard gate that only the gated loop provides. Act must refuse
// with a clear, named error saying exactly that (never a misleading
// "executes through the loop executor" claim, never a fake success).
func TestCommandProviderActRefusesHonestNamedError(t *testing.T) {
	_, err := CommandProvider{}.Act(context.Background(), "p", "echo hi")
	if err == nil {
		t.Fatal("Act: expected error, got nil")
	}
	if !errors.Is(err, ErrCommandProviderCannotAct) {
		t.Errorf("error = %v, want it to wrap ErrCommandProviderCannotAct", err)
	}
	for _, want := range []string{"guard", "RunGated"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to name %q (why the commands provider cannot act)", err, want)
		}
	}
}

// ---- cwd boundary hardening: the five advisory findings of review-3aa29d9b637492e5

// TestShellExecutorRejectsDanglingSymlinkDeclaredCwd pins the dangling-
// symlink rule: a declared cwd whose final component is a dangling
// symlink must not pass the fail-closed boundary. The walk-up branch used to re-
// append the unresolved final component to the resolved ancestor, so the
// verdict was computed on the symlink path rather than its target — a
// manifest could declare a repo-local symlink pointing outside the repo and
// execute outside it if the target were created between the check and the
// child's chdir. A dangling symlink has no target to compare on, so the
// boundary fails closed.
func TestShellExecutorRejectsDanglingSymlinkDeclaredCwd(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("MkdirAll repo: %v", err)
	}
	// A repo-local symlink whose target does not exist (dangling): the
	// manifest could create the target after the check (TOCTOU).
	dangling := filepath.Join(repo, "dangling")
	if err := os.Symlink(filepath.Join(root, "target-not-yet-created"), dangling); err != nil {
		t.Skipf("symlinks unavailable on this filesystem: %v", err)
	}

	s := ShellExecutor{Dir: repo}
	out, err := s.Execute(context.Background(), "touch dangling-marker", DeclaredCommand{Cwd: dangling})
	if err == nil {
		t.Fatalf("dangling symlink cwd: expected fail-closed rejection, got nil error (out=%q)", out)
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf("error = %v, want it to wrap ErrCwdEscapesRepo", err)
	}
	if out != "" {
		t.Errorf("output = %q, want empty (the command must not run)", out)
	}
	// No execution anywhere the command could have landed.
	for _, dir := range []string{root, repo} {
		if _, statErr := os.Stat(filepath.Join(dir, "dangling-marker")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("the command executed (marker %q: %v)", filepath.Join(dir, "dangling-marker"), statErr)
		}
	}
}

// TestRunGatedEscapingCwdWrapsSentinel pins R3-cli-boundary-exit-code-
// unproven at the loop level: the error the gated loop returns for an
// escaping declared cwd wraps ErrCwdEscapesRepo (errors.Is), so the CLI's
// exit-2 mapping is pinned through the sentinel — the CLI maps any loop
// failure to exit 2, and the sentinel is what distinguishes the cwd
// boundary from a generic loop failure.
func TestRunGatedEscapingCwdWrapsSentinel(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"mark":{"cmd":"touch loop-marker","cwd":"../escape","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["fixture-task"]}`, 0), 0)

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("MkdirAll repo: %v", err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.MkdirAll(escape, 0o755); err != nil {
		t.Fatalf("MkdirAll escape: %v", err)
	}

	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: repo},
		Inner: ShellExecutor{Dir: repo},
	}
	_, err := RunGated(context.Background(), "p", repo, CommandProvider{}, FaustResolver{Client: c}, gx)
	if err == nil {
		t.Fatal("RunGated with an escaping declared cwd: expected error, got nil")
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Fatalf("loop error = %v, want it to wrap ErrCwdEscapesRepo (the sentinel the CLI exit-2 mapping is pinned through)", err)
	}
	for _, dir := range []string{escape, root, repo} {
		if _, statErr := os.Stat(filepath.Join(dir, "loop-marker")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("the escaping command ran anyway (marker %q: %v)", filepath.Join(dir, "loop-marker"), statErr)
		}
	}
}

// hostIsCaseInsensitive probes the HOST filesystem's case sensitivity for
// the test's own skip decision (create a temp file, stat it under a
// different case). It is test-local and does not touch the production
// probe; the production probe examines the filesystem holding the repo
// root, not a temp volume.
func hostIsCaseInsensitive(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "CaseProbe.txt")
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile probe: %v", err)
	}
	_, err := os.Stat(filepath.Join(dir, "caseprobe.txt"))
	return err == nil
}

// setCaseSensitivityProbe installs a case-sensitivity probe through the
// injection seam (the unexported package-level caseSensitivityProbe func
// var) for the duration of the test and restores the production probe on
// cleanup. This lets case-sensitive hosts exercise the case-insensitive
// allow branch without skipping.
func setCaseSensitivityProbe(t *testing.T, insensitive bool) {
	t.Helper()
	saved := caseSensitivityProbe
	t.Cleanup(func() { caseSensitivityProbe = saved })
	caseSensitivityProbe = func(string) (bool, error) { return insensitive, nil }
}

// TestShellExecutorAllowsCaseDifferingDeclaredCwd pins the case-folding
// boundary rule: a manifest that declares a cwd differing only in
// case from the repo root path names a directory inside the repo and must
// not be false-rejected. The case-insensitive verdict is injected through
// the probe seam so the case-folding branch is exercised on every host
// (including case-sensitive ones) without skipping; on a case-insensitive
// filesystem the command also executes at the in-repo directory.
func TestShellExecutorAllowsCaseDifferingDeclaredCwd(t *testing.T) {
	// Probe seam: force the case-insensitive verdict so the case-folding
	// branch runs on case-sensitive hosts too (no skip).
	setCaseSensitivityProbe(t, true)
	root := t.TempDir()
	// The repo root carries uppercase; the declared cwd differs only in
	// case from the repo root path.
	repo := filepath.Join(root, "Repo")
	if err := os.MkdirAll(filepath.Join(repo, "Sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/Sub: %v", err)
	}
	s := ShellExecutor{Dir: repo}
	declared := filepath.Join(root, "repo", "sub")
	out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: declared})
	// The boundary must not reject a case-differing in-repo cwd.
	if errors.Is(err, ErrCwdEscapesRepo) {
		t.Fatalf("case-differing in-repo cwd %q was rejected as an escape: %v", declared, err)
	}
	if err != nil {
		// On a case-sensitive host the declared cwd does not resolve to the
		// in-repo directory, so the chdir fails — an execution failure, not a
		// boundary escape. The boundary itself allowed the cwd (no
		// ErrCwdEscapesRepo above), which is the boundary contract.
		t.Logf("host filesystem is case-sensitive: chdir of %q failed: %v", declared, err)
		return
	}
	// Case-insensitive host: the command ran at the in-repo directory.
	got := strings.TrimSpace(out)
	want, err := filepath.EvalSymlinks(filepath.Join(repo, "Sub"))
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", got, err)
	}
	if !strings.EqualFold(gotResolved, want) {
		t.Errorf("pwd = %q (%q), want the in-repo directory %q (case-insensitive match)", got, gotResolved, want)
	}
}

// TestShellExecutorAllowsAbsoluteCwdWithRelativeRepoRoot pins the
// relative-repo-root boundary rule: a relative ShellExecutor.Dir combined with
// an absolute declared cwd inside the repo produced an unrelatable pair for
// filepath.Rel and was false-rejected with ErrCwdEscapesRepo. Both sides
// are absolutized before the comparison, so the in-repo absolute cwd is
// allowed. The relative repo root is constructed with filepath.Rel against
// the process working directory, so the test needs no os.Chdir and leaks no
// global cwd state.
func TestShellExecutorAllowsAbsoluteCwdWithRelativeRepoRoot(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "repo", "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/sub: %v", err)
	}
	// A relative repo root (the repo PIP was given through a relative -repo
	// path): Rel against the process working directory resolves back to the
	// absolute test root through filepath.Abs, with no os.Chdir.
	procCwd := cwdOf(t)
	relRoot, err := filepath.Rel(procCwd, root)
	if err != nil {
		t.Skipf("process working directory %q and test root %q are not on the same drive: %v", procCwd, root, err)
	}
	// Relative executor dir, absolute declared cwd inside the repo.
	s := ShellExecutor{Dir: relRoot}
	abs := filepath.Join(root, "repo", "sub")
	out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: abs})
	if err != nil {
		t.Fatalf("absolute in-repo cwd %q with relative repo root: expected allow, got %v", abs, err)
	}
	got := strings.TrimSpace(out)
	want, err := filepath.EvalSymlinks(abs)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", got, err)
	}
	if gotResolved != want {
		t.Errorf("pwd = %q (%q), want the declared cwd %q", got, gotResolved, want)
	}
}

// cwdOf returns the process working directory, resolved.
func cwdOf(t *testing.T) string {
	t.Helper()
	d, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	r, err := filepath.EvalSymlinks(d)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", d, err)
	}
	return r
}

// TestShellExecutorSymlinkedRepoRootAllowsInRepoCwd pins the first symlink
// direction of R3-cwd-boundary-symlink-coverage: the repo root reached
// through a symlink with an in-repo declared cwd must be allowed — a
// symlinked repo root must not produce a false escape verdict.
func TestShellExecutorSymlinkedRepoRootAllowsInRepoCwd(t *testing.T) {
	root := t.TempDir()
	real := filepath.Join(root, "real-repo")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll real-repo/sub: %v", err)
	}
	link := filepath.Join(root, "repo-link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable on this filesystem: %v", err)
	}
	// The executor is configured with the symlinked repo root; the declared
	// cwd is an in-repo directory (through the symlink).
	s := ShellExecutor{Dir: link}
	declared := filepath.Join(link, "sub")
	out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: declared})
	if err != nil {
		t.Fatalf("in-repo cwd through a symlinked repo root: expected allow, got %v", err)
	}
	got := strings.TrimSpace(out)
	want, err := filepath.EvalSymlinks(declared)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	gotResolved, err := filepath.EvalSymlinks(got)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", got, err)
	}
	if gotResolved != want {
		t.Errorf("pwd = %q (%q), want the declared cwd %q", got, gotResolved, want)
	}
}

// TestShellExecutorSymlinkedPwdDoesNotFalseRejectInRepoCwd pins the
// symlinked-PWD rule: pip launched from a shell whose PWD contains a
// symlink component must not
// false-reject a declared in-repo cwd. os.Getwd trusts the logical PWD (the
// symlinked path) while the declared cwd resolves through EvalSymlinks (the
// real path); unless both sides are compared on the same resolved footing,
// the symlinked launch path diverges from the resolved declared cwd and an
// in-repo cwd is rejected. A true escape remains fail-closed
// (ErrCwdEscapesRepo).
func TestShellExecutorSymlinkedPwdDoesNotFalseRejectInRepoCwd(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real-repo")
	if err := os.MkdirAll(filepath.Join(real, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll real-repo/sub: %v", err)
	}
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("MkdirAll outside: %v", err)
	}
	// The repo root reached through a symlink: `link` -> `real`.
	link := filepath.Join(base, "repo-link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable on this filesystem: %v", err)
	}
	// Launch geometry: the process cwd is the repo root (`real`), and the
	// shell's logical PWD names the symlink `link` (same directory), so
	// os.Getwd returns the logical symlinked path.
	prev, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	if err := os.Chdir(real); err != nil {
		t.Fatalf("Chdir(%q): %v", real, err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(prev); err != nil {
			t.Errorf("restore process cwd: %v", err)
		}
	})
	t.Setenv("PWD", link)
	if wd, err := os.Getwd(); err != nil || wd != link {
		t.Skipf("os.Getwd does not trust the logical PWD on this host (got %q, err %v)", wd, err)
	}
	// The repo root is the cwd itself ("."), reached through the symlinked
	// PWD.
	s := ShellExecutor{Dir: "."}

	// An absolute in-repo declared cwd (through the symlink) must be allowed:
	// the resolved declared cwd and the resolved repo root must not diverge.
	declared := filepath.Join(link, "sub")
	out, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: declared})
	if err != nil {
		t.Fatalf("absolute in-repo cwd %q with symlinked PWD: expected allow, got %v", declared, err)
	}
	want, err := filepath.EvalSymlinks(declared)
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", declared, err)
	}
	gotResolved, err := filepath.EvalSymlinks(strings.TrimSpace(out))
	if err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", out, err)
	}
	if gotResolved != want {
		t.Errorf("pwd = %q (%q), want the declared cwd %q", out, gotResolved, want)
	}

	// A relative in-repo declared cwd stays allowed under the symlinked PWD.
	out, err = s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: "sub"})
	if err != nil {
		t.Fatalf(`relative in-repo cwd "sub" with symlinked PWD: expected allow, got %v`, err)
	}
	if gotResolved, err := filepath.EvalSymlinks(strings.TrimSpace(out)); err != nil {
		t.Fatalf("EvalSymlinks(%q): %v", out, err)
	} else if gotResolved != want {
		t.Errorf(`pwd = %q (%q), want the in-repo cwd %q`, out, gotResolved, want)
	}

	// A true escape remains fail-closed: the command does not run.
	out, err = s.Execute(context.Background(), "touch escape-ran-marker", DeclaredCommand{Cwd: outside})
	if err == nil {
		t.Fatalf("cwd %q: expected fail-closed rejection, got nil error (out=%q)", outside, out)
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf("cwd %q: error = %v, want it to wrap ErrCwdEscapesRepo", outside, err)
	}
	if out != "" {
		t.Errorf("cwd %q: output = %q, want empty (the command must not run)", outside, out)
	}
	if _, statErr := os.Stat(filepath.Join(outside, "escape-ran-marker")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("the command executed outside the repo (marker: %v)", statErr)
	}

	// E-boundary (an independent-verifier follow-up): a ..-traversal out of
	// a symlinked root stays fail-closed — the
	// resolved declared cwd (the real parent, outside the repo) must not be
	// allowed just because the symlinked path lexically contains it.
	traversal := filepath.Join(link, "..", "outside")
	out, err = s.Execute(context.Background(), "touch traversal-marker", DeclaredCommand{Cwd: traversal})
	if err == nil {
		t.Fatalf("cwd %q: expected fail-closed rejection, got nil error (out=%q)", traversal, out)
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf("cwd %q: error = %v, want it to wrap ErrCwdEscapesRepo", traversal, err)
	}
	if out != "" {
		t.Errorf("cwd %q: output = %q, want empty (the command must not run)", traversal, out)
	}
	if _, statErr := os.Stat(filepath.Join(outside, "traversal-marker")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("the command executed outside the repo via ..-traversal (marker: %v)", statErr)
	}
}

// TestShellExecutorRejectsInRepoSymlinkPointingOutside pins the second
// symlink direction of R3-cwd-boundary-symlink-coverage: an in-repo symlink
// pointing outside used as the declared cwd must be rejected — the boundary
// compares resolved paths, not the symlink path.
func TestShellExecutorRejectsInRepoSymlinkPointingOutside(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("MkdirAll repo: %v", err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("MkdirAll outside: %v", err)
	}
	// A resolvable in-repo symlink whose target is outside the repo.
	link := filepath.Join(repo, "out-link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks unavailable on this filesystem: %v", err)
	}
	s := ShellExecutor{Dir: repo}
	out, err := s.Execute(context.Background(), "touch symlink-marker", DeclaredCommand{Cwd: link})
	if err == nil {
		t.Fatalf("in-repo symlink pointing outside: expected fail-closed rejection, got nil error (out=%q)", out)
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf("error = %v, want it to wrap ErrCwdEscapesRepo", err)
	}
	if out != "" {
		t.Errorf("output = %q, want empty (the command must not run)", out)
	}
	if _, statErr := os.Stat(filepath.Join(outside, "symlink-marker")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("the command executed outside the repo (marker: %v)", statErr)
	}
}

// TestCaseSensitivityProbeUsesRepoRootNotTempDir pins the repo-root probe
// rule: the case-sensitivity determination probes the filesystem holding
// the repo root, never TMPDIR. The probe is consulted with the repo root path, so a
// host whose temp volume differs in case sensitivity from the repo volume
// cannot get a stale cross-volume verdict.
func TestCaseSensitivityProbeUsesRepoRootNotTempDir(t *testing.T) {
	var probed string
	saved := caseSensitivityProbe
	t.Cleanup(func() { caseSensitivityProbe = saved })
	caseSensitivityProbe = func(p string) (bool, error) {
		probed = p
		return false, nil // case-sensitive: exact comparison applies
	}
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/sub: %v", err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.MkdirAll(escape, 0o755); err != nil {
		t.Fatalf("MkdirAll escape: %v", err)
	}
	s := ShellExecutor{Dir: repo}
	// An escaping declared cwd reaches the case-sensitivity probe (the exact
	// comparison fails first, then the probe is consulted).
	if _, err := s.Execute(context.Background(), "pwd", DeclaredCommand{Cwd: "../escape"}); err == nil {
		t.Fatal("escaping cwd: expected fail-closed rejection, got nil")
	}
	if probed == "" {
		t.Fatal("the case-sensitivity probe was never consulted")
	}
	// The probe must examine the filesystem holding the repo root, not a
	// temp-dir probe path.
	wantRepo, err := filepath.EvalSymlinks(repo)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	if probed != wantRepo {
		t.Errorf("probe examined %q, want the repo root filesystem %q (not TMPDIR)", probed, wantRepo)
	}
	if strings.Contains(probed, "pip-fs-probe") {
		t.Errorf("probe examined %q, want the repo root filesystem, not a TMPDIR probe path", probed)
	}
}

// TestShellExecutorNamesProbeDegradationOnEscape pins the probe-
// degradation rule: when the case-sensitivity probe cannot run, the
// boundary falls back to the exact comparison and the resulting
// ErrCwdEscapesRepo names the degradation — no silent degradation.
func TestShellExecutorNamesProbeDegradationOnEscape(t *testing.T) {
	// Inject a failing probe.
	probeErr := errors.New("probe unavailable: stat of repo root failed")
	saved := caseSensitivityProbe
	t.Cleanup(func() { caseSensitivityProbe = saved })
	caseSensitivityProbe = func(string) (bool, error) { return false, probeErr }

	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("MkdirAll repo: %v", err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.MkdirAll(escape, 0o755); err != nil {
		t.Fatalf("MkdirAll escape: %v", err)
	}
	s := ShellExecutor{Dir: repo}
	out, err := s.Execute(context.Background(), "touch degradation-marker", DeclaredCommand{Cwd: "../escape"})
	if err == nil {
		t.Fatalf("probe degraded + escaping cwd: expected fail-closed rejection, got nil (out=%q)", out)
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf("error = %v, want it to wrap ErrCwdEscapesRepo", err)
	}
	// The error must name the degradation (the probe error).
	if !strings.Contains(err.Error(), "probe unavailable") {
		t.Errorf("error = %q, want it to name the probe degradation %q", err, probeErr)
	}
	if out != "" {
		t.Errorf("output = %q, want empty (the command must not run)", out)
	}
	for _, dir := range []string{escape, root, repo} {
		if _, statErr := os.Stat(filepath.Join(dir, "degradation-marker")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("the command executed (marker %q: %v)", filepath.Join(dir, "degradation-marker"), statErr)
		}
	}
}

// TestProbeCaseSensitivityReachableWithoutCasedRunes pins the cased-free
// reachability rule (pip-advisory-followups): on a case-insensitive host
// the case-fold allow branch must be reachable even when the repo-root path
// contains no cased runes. The probe derives the comparison from case-folded forms rather
// than from cased runes present in the path: a cased-free path folds to
// itself and resolves to the same directory, so the probe reports
// case-insensitive instead of degrading ("cannot derive a case-variant"),
// which used to make the case-fold allow branch unreachable.
func TestProbeCaseSensitivityReachableWithoutCasedRunes(t *testing.T) {
	if !hostIsCaseInsensitive(t) {
		t.Skip("S3 is about the case-fold allow branch on case-insensitive hosts")
	}
	// A path string with no cased runes (only dots and separators) that
	// resolves to an existing directory: the repo-root path contains no
	// cased runes, so the old probe degraded and the case-fold allow branch
	// was unreachable. Derived dynamically against the process cwd so the
	// test needs no os.Chdir.
	procCwd := cwdOf(t)
	casedFree, err := filepath.Rel(procCwd, string(filepath.Separator))
	if err != nil {
		t.Skipf("cannot derive a cased-free relative path from %q: %v", procCwd, err)
	}
	for _, r := range casedFree {
		if r != '.' && r != filepath.Separator {
			t.Fatalf("derived path %q is not cased-free", casedFree)
		}
	}
	insensitive, err := probeCaseSensitivity(casedFree)
	if err != nil {
		t.Fatalf("probeCaseSensitivity(%q): unexpected degradation: %v (S3: the case-fold branch must stay reachable without cased runes)", casedFree, err)
	}
	if !insensitive {
		t.Errorf("probeCaseSensitivity(%q) = false, want true (case-insensitive host: the case-folded form resolves to the same directory)", casedFree)
	}
}

// TestShellExecutorRejectsDegradedCorroborationStatError pins the
// degraded-corroboration rule (pip-advisory-followups) end to end: a
// declared cwd whose stat fails with
// an error other than ErrNotExist must not be silently classified as
// non-existence (which would corroborate the case-folded allow). The
// degraded verdict falls back to the exact comparison and the resulting
// ErrCwdEscapesRepo names the degradation.
func TestShellExecutorRejectsDegradedCorroborationStatError(t *testing.T) {
	if hostIsCaseInsensitive(t) {
		t.Skip("case-sensitive filesystem required: the declared cwd must be a case-differing path that case-folds into the repo while failing stat with a non-ErrNotExist error")
	}
	// Force the case-insensitive verdict through the probe seam so the
	// case-fold branch (and its corroboration) is reached.
	setCaseSensitivityProbe(t, true)
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/sub: %v", err)
	}
	// A regular file whose name case-folds to the repo root's name: the
	// declared cwd through it fails stat with ENOTDIR — a stat error other
	// than ErrNotExist. (Impossible on a case-insensitive filesystem, where
	// the case-differing name would collide with the repo directory — hence
	// the skip above.)
	file := filepath.Join(root, "REPO")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile REPO: %v", err)
	}
	declared := filepath.Join(file, "sub")
	s := ShellExecutor{Dir: repo}
	out, err := s.Execute(context.Background(), "touch degraded-corr-marker", DeclaredCommand{Cwd: declared})
	if err == nil {
		t.Fatalf("cwd %q with a non-ErrNotExist stat error: expected fail-closed rejection, got nil (out=%q)", declared, out)
	}
	if !errors.Is(err, ErrCwdEscapesRepo) {
		t.Errorf("error = %v, want it to wrap ErrCwdEscapesRepo", err)
	}
	// The error must name the degraded stat, not a silent
	// non-existence verdict.
	if !strings.Contains(err.Error(), "stat declared cwd") {
		t.Errorf("error = %q, want it to name the degraded stat %q", err, "stat declared cwd")
	}
	if out != "" {
		t.Errorf("output = %q, want empty (the command must not run)", out)
	}
	for _, dir := range []string{root, repo} {
		if _, statErr := os.Stat(filepath.Join(dir, "degraded-corr-marker")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("the command executed (marker %q: %v)", filepath.Join(dir, "degraded-corr-marker"), statErr)
		}
	}
}

// TestCaseFoldCorroborated pins the corroboration rule: a case-folded
// containment allow is corroborated by directory identity. A declared cwd that names a different
// directory than the in-repo path it case-folds to is not corroborated
// (rejected fail-closed); a declared cwd that is the same directory is.
func TestCaseFoldCorroborated(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "a")
	dirB := filepath.Join(root, "b")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatalf("MkdirAll a: %v", err)
	}
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatalf("MkdirAll b: %v", err)
	}
	// Same directory: corroborated.
	if ok, err := caseFoldCorroborated(dirA, dirA); !ok || err != nil {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (true, nil) (same directory)", dirA, dirA, ok, err)
	}
	// Different directories: not corroborated (the false-allow guard).
	if ok, err := caseFoldCorroborated(dirA, dirB); ok || err != nil {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (false, nil) (different directories)", dirA, dirB, ok, err)
	}
	// Declared cwd does not exist: it names no directory, so there is no
	// different-directory false-allow; the case-folded containment stands.
	missing := filepath.Join(root, "missing")
	if ok, err := caseFoldCorroborated(missing, dirA); !ok || err != nil {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (true, nil) (declared cwd does not exist, names no directory)", missing, dirA, ok, err)
	}
	// Declared cwd exists but the in-repo path does not: they are not the
	// same directory — not corroborated.
	if ok, err := caseFoldCorroborated(dirA, missing); ok || err != nil {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (false, nil) (in-repo path does not exist)", dirA, missing, ok, err)
	}
}

// TestCaseFoldCorroboratedClassifiesStatErrors pins the stat-error
// classification rule (pip-advisory-followups): only "not exist" is treated
// as non-existence.
// A stat error other than ErrNotExist must never be silently classified as
// a non-existence verdict (which would corroborate the case-folded allow);
// it surfaces as an error so the boundary falls back to the exact
// comparison and names the degradation in ErrCwdEscapesRepo.
func TestCaseFoldCorroboratedClassifiesStatErrors(t *testing.T) {
	root := t.TempDir()
	dirA := filepath.Join(root, "a")
	if err := os.MkdirAll(dirA, 0o755); err != nil {
		t.Fatalf("MkdirAll a: %v", err)
	}
	// A regular file: a path through it fails stat with ENOTDIR — a stat
	// error other than ErrNotExist, constructible on any host and any
	// filesystem (no permissions, no case collision, no skip).
	file := filepath.Join(root, "file")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(file, "sub")); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("test construction: stat through a regular file must fail with a non-ErrNotExist error, got %v", err)
	}
	notDir := filepath.Join(file, "sub")

	// A non-ErrNotExist stat error on the declared cwd is not a silent
	// non-existence verdict: it surfaces as an error (degradation) and does
	// not corroborate the case-folded allow.
	if ok, err := caseFoldCorroborated(notDir, dirA); err == nil || ok {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (false, error) (S2: only not-exist is non-existence)", notDir, dirA, ok, err)
	}
	// A non-ErrNotExist stat error on the in-repo path likewise surfaces
	// as an error rather than a silent not-corroborated verdict.
	if ok, err := caseFoldCorroborated(dirA, notDir); err == nil || ok {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (false, error) (S2: only not-exist is non-existence)", dirA, notDir, ok, err)
	}

	// PRESERVE: ErrNotExist on the declared cwd remains non-existence — it
	// names no directory, so the case-folded containment stands.
	missing := filepath.Join(root, "missing")
	if ok, err := caseFoldCorroborated(missing, dirA); !ok || err != nil {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (true, nil) (declared cwd does not exist)", missing, dirA, ok, err)
	}
	// PRESERVE: ErrNotExist on the in-repo path remains not-corroborated.
	if ok, err := caseFoldCorroborated(dirA, missing); ok || err != nil {
		t.Errorf("caseFoldCorroborated(%q, %q) = (%v, %v), want (false, nil) (in-repo path does not exist)", dirA, missing, ok, err)
	}
}

// TestCwdEscapesRepoRejectsCaseDifferingPathOutsideRepo pins the
// fail-closed rejection end to end on a case-sensitive filesystem: a
// declared cwd that differs only in case
// from an in-repo path but names a different directory OUTSIDE the repo is
// rejected fail-closed even when case-folded containment would allow it.
// The case-insensitive verdict is forced through the probe seam to
// reproduce the cross-volume mis-probe on a case-sensitive host.
func TestCwdEscapesRepoRejectsCaseDifferingPathOutsideRepo(t *testing.T) {
	if hostIsCaseInsensitive(t) {
		t.Skip("case-sensitive filesystem required: a case-differing path naming a different directory outside the repo cannot be constructed on a case-insensitive filesystem")
	}
	setCaseSensitivityProbe(t, true) // force the mis-probe
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatalf("MkdirAll repo/sub: %v", err)
	}
	// A real directory outside the repo whose path case-folds to the in-repo
	// path repo/sub. On a case-sensitive filesystem these are different
	// directories.
	outside := filepath.Join(root, "REPO", "sub")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatalf("MkdirAll REPO/sub: %v", err)
	}
	escapes, err := cwdEscapesRepo(repo, outside)
	if err != nil {
		t.Fatalf("cwdEscapesRepo: unexpected probe error: %v", err)
	}
	if !escapes {
		t.Errorf("cwdEscapesRepo(%q, %q) = false, want true (case-differing path naming a different directory outside the repo must be rejected, S2)", repo, outside)
	}
}

func TestCommandProviderPlansDeclaredCommandsDeterministically(t *testing.T) {
	c := Contract{Commands: map[string]DeclaredCommand{
		"test":  {Cmd: "echo t"},
		"build": {Cmd: "echo b"},
	}}
	p1, err := CommandProvider{}.Plan(context.Background(), "prompt", c)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	p2, err := CommandProvider{}.Plan(context.Background(), "prompt", c)
	if err != nil {
		t.Fatalf("Plan (second): %v", err)
	}
	if strings.Join(p1, "|") != strings.Join(p2, "|") {
		t.Fatalf("Plan not deterministic: %q vs %q", p1, p2)
	}
	if strings.Join(p1, "|") != "echo b|echo t" {
		t.Errorf("Plan = %q, want [echo b echo t] (sorted by command name)", p1)
	}
}
