package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust"
)

// The fake jai_faust binary lives under internal/faust/testdata; committed
// tests never depend on the real binary.

const fakeScriptRel = "../faust/testdata/fake_faust.sh"

type fakeDir struct{ dir string }

func newFake(t *testing.T) (*fakeDir, *faust.Client) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_FAUST_DIR", dir)
	f := &fakeDir{dir: dir}
	f.set(t, "show", envDoc("show", true, `{"name":"demo","purpose":"demo purpose","commands":{}}`, 0), 0)
	f.set(t, "session", envDoc("session", true, `{"capabilities":[]}`, 0), 0)
	f.set(t, "plan", envDoc("plan", true, `{"context_routes":[]}`, 0), 0)
	f.set(t, "show_task", envDoc("show", true, `{}`, 0), 0)
	f.set(t, "guard", guardDoc("allow", 0), 0)
	abs, err := filepath.Abs(fakeScriptRel)
	if err != nil {
		t.Fatalf("resolve fake script: %v", err)
	}
	if err := os.Chmod(abs, 0o755); err != nil {
		t.Fatalf("chmod fake script: %v", err)
	}
	return f, &faust.Client{Bin: abs}
}

func (f *fakeDir) set(t *testing.T, cmd, stdout string, exit int) {
	t.Helper()
	mustWrite(t, filepath.Join(f.dir, cmd+".out"), stdout)
	mustWrite(t, filepath.Join(f.dir, cmd+".exit"), fmt.Sprint(exit))
}

func (f *fakeDir) calls(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "calls.log"))
	if err != nil {
		return nil
	}
	return strings.Split(strings.TrimRight(string(data), "\n"), "\n")
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func envDoc(command string, ok bool, data string, exitCode int) string {
	errPart := "null"
	if !ok {
		errPart = `{"code":"faust_failure","message":"faust failure","retryable":false}`
	}
	return fmt.Sprintf(
		`{"schema":"faust/v1","command":%q,"ok":%v,"data":%s,"warnings":[],"error":%s,"meta":{"exit_code":%d},"next":[]}`,
		command, ok, data, errPart, exitCode,
	)
}

func guardDoc(decision string, exitCode int) string {
	violations := "[]"
	if decision == "deny" {
		violations = `[{"code":"deny_path","pattern":"secret/**","input":"secret/x","boundary":"boundaries.deny_paths[0]","rule":"deny_paths[0]","reason":"this path is denied"}]`
	}
	data := fmt.Sprintf(
		`{"stage":"pre-tool","decision":%q,"violations":%s,"limits":[],"provenance":"declared"}`,
		decision, violations,
	)
	ok := decision == "allow"
	errPart := "null"
	if !ok {
		errPart = `{"code":"guard_violations","message":"pre-tool: 1 violation(s) detected","retryable":false}`
	}
	return fmt.Sprintf(
		`{"schema":"faust/v1","command":"guard","ok":%v,"data":%s,"warnings":[],"error":%s,"meta":{"exit_code":%d},"next":[]}`,
		ok, data, errPart, exitCode,
	)
}

// ---- faust-backed ContractResolver ------------------------------------------

func TestFaustResolverReadsContractFromShowAndSession(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "show", envDoc("show", true, `{
		"name":"fixture-repo","short":"fixture","purpose":"the fixture contract",
		"commands":{"build":{"cmd":"echo built","cwd":"","timeout_s":30,"env":{}},
		            "test":{"cmd":"echo tested","cwd":"","timeout_s":30,"env":{}}},
		"context":{"links":[],"docs":[]}}`, 0), 0)
	f.set(t, "session", envDoc("session", true, `{
		"repo_root":"/repo","rules":{},"tools":{},"subagents":[],"prompts":[],
		"capabilities":[{"id":"checks/declared","type":"checks","name":"declared","fingerprint":"sha256:x","status":"granted","source":{"repo":"nearest","path":"/repo/jai_faust.yml"}}],
		"contract_generation":"gen-1"}`, 0), 0)
	f.set(t, "plan", envDoc("plan", true, `{"context_routes":["guard-rules","build"]}`, 0), 0)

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
	if contract.Commands["build"] != "echo built" || contract.Commands["test"] != "echo tested" {
		t.Errorf("Commands = %q", contract.Commands)
	}
	calls := f.calls(t)
	joined := strings.Join(calls, "|")
	for _, want := range []string{"show --json", "session --json", "plan --json"} {
		if !strings.Contains(joined, want) {
			t.Errorf("calls = %q, missing %q", calls, want)
		}
	}
}

func TestFaustResolverMapsTypedErrors(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "show", "", 3) // not found: no manifest
	_, err := FaustResolver{Client: c}.Resolve(context.Background(), t.TempDir())
	var nf *faust.NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("error = %v (%T), want wrapped *faust.NotFoundError", err, err)
	}
}

func TestFaustResolverRejectsMissingRepo(t *testing.T) {
	_, c := newFake(t)
	if _, err := (FaustResolver{Client: c}).Resolve(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("Resolve on missing repo: expected error, got nil")
	}
}

// ---- guard gate: deny blocks, allow passes, failures fail closed -------------

// recordingExecutor records every command line it was asked to execute.
type recordingExecutor struct{ ran []string }

func (e *recordingExecutor) Execute(ctx context.Context, cmdline string) (string, error) {
	e.ran = append(e.ran, cmdline)
	return "ran: " + cmdline, nil
}

func TestGatedExecutorDenyBlocksExecution(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "guard", guardDoc("deny", 5), 5)
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	_, err := gx.Execute(context.Background(), "cat secret/keys.txt")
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
	_, c := newFake(t) // default guard: allow
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	out, err := gx.Execute(context.Background(), "go test ./...")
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
	f, c := newFake(t)
	f.set(t, "guard", "", 2) // guard itself fails: invalid config
	inner := &recordingExecutor{}
	gx := GatedExecutor{Guard: FaustGuard{Client: c, Dir: t.TempDir()}, Inner: inner}
	_, err := gx.Execute(context.Background(), "go test ./...")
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

// ---- the gated loop end-to-end on the fixture repo ----------------------------

func TestRunGatedEndToEndOnFixtureRepo(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "show", envDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.set(t, "plan", envDoc("plan", true, `{"context_routes":["fixture-task"]}`, 0), 0)

	repo := fixtureRepo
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
	for _, call := range f.calls(t) {
		if strings.HasPrefix(call, "guard --stage pre-tool --json") {
			guardCalls++
		}
	}
	if guardCalls != 2 {
		t.Errorf("guard calls = %d, want 2 (one verdict per executed command, loop ran twice)", guardCalls)
	}
	if got := readGuardStdin(t, f); got != "echo hello-from-fixture\n" {
		t.Errorf("guard stdin = %q", got)
	}
}

func TestRunGatedDenyBlocksTheCommand(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "show", envDoc("show", true, `{
		"name":"fixture-repo","purpose":"fixture",
		"commands":{"mark":{"cmd":"touch gated-marker","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.set(t, "guard", guardDoc("deny", 5), 5)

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

func readGuardStdin(t *testing.T, f *fakeDir) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "guard.stdin"))
	if err != nil {
		t.Fatalf("guard stdin not recorded: %v", err)
	}
	return string(data)
}

// ---- CommandProvider -----------------------------------------------------------

func TestCommandProviderPlansDeclaredCommandsDeterministically(t *testing.T) {
	c := Contract{Commands: map[string]string{"test": "echo t", "build": "echo b"}}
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
