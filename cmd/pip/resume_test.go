package main

// Tests for the durable session state store and the `pip resume`
// subcommand (S3/S4): the CLI run path persists a resumable record when
// PIP_SESSION_DIR is declared, `pip resume` skips the completed steps and
// re-gates every re-executed command through the faust guard (no verdict
// cached or skipped), and the reference failures — unknown session,
// completed session, store disabled — are honest named errors. Hermetic:
// the fake jai_faust harness (fausttest) serves the contract and counts the
// guard verdicts; the real built binary runs against fresh temp state — no
// real faust binary, no network, no machine state.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// declaredCommands builds a fake faust show document declaring the given
// command lines (name -> cmd), in declaration order.
func declaredCommands(cmds [][2]string) string {
	var b strings.Builder
	b.WriteString(`{"name":"fixture-repo","purpose":"fixture","commands":{`)
	for i, c := range cmds {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "%q:{\"cmd\":%q,\"cwd\":\"\",\"timeout_s\":30,\"env\":{}}", c[0], c[1])
	}
	b.WriteString(`}}`)
	return b.String()
}

// runPip runs the built binary with the given extra env and args, returning
// the exit code, stdout and stderr.
func runPip(t *testing.T, bin string, extraEnv []string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	cmd.Env = append(os.Environ(), extraEnv...)
	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exit := 0
	if err != nil {
		exitErr, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("run pip: %v", err)
		}
		exit = exitErr.ExitCode()
	}
	return exit, stdout.String(), stderr.String()
}

// guardCallCount counts the guard invocations recorded in the fake
// harness's call log.
func guardCallCount(t *testing.T, calls []string) int {
	t.Helper()
	count := 0
	for _, line := range calls {
		if strings.HasPrefix(line, "guard ") {
			count++
		}
	}
	return count
}

// onlySessionID returns the single session id recorded in the state
// directory (the record file's base name).
func onlySessionID(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	var ids []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") {
			ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	if len(ids) != 1 {
		t.Fatalf("state dir holds %d record file(s), want 1: %v", len(ids), entries)
	}
	return ids[0]
}

// TestRunPersistsSessionWhenDeclared pins S3 at the CLI level: with
// PIP_SESSION_DIR declared, a successful run writes exactly one session
// record — completed, every step preserved — and announces the session id
// on stderr (the handle `pip resume` takes). Default off is covered by
// TestRunDefaultOffWritesNoSessionState.
func TestRunPersistsSessionWhenDeclared(t *testing.T) {
	bin := buildPipBinary(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredCommands([][2]string{
		{"a-step-one", "echo one"},
		{"b-step-two", "echo two"},
	}), 0), 0)

	repo := t.TempDir()
	stateDir := t.TempDir()
	exit, stdout, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0"},
		"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin(), "-provider", "commands")
	if exit != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", exit, stderr)
	}
	if !strings.Contains(stdout, "PIP report") || !strings.Contains(stdout, "status: ok") {
		t.Errorf("stdout does not carry the report:\n%s", stdout)
	}
	if !strings.Contains(stderr, "session") {
		t.Errorf("stderr does not announce the session id:\n%s", stderr)
	}
	sid := onlySessionID(t, stateDir)
	if !strings.Contains(stderr, sid) {
		t.Errorf("stderr does not carry the recorded session id %q:\n%s", sid, stderr)
	}
	rec, err := session.NewStore(stateDir).Load(sid)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if rec.Status != session.StatusCompleted || rec.LastCompleted != 1 || len(rec.Results) != 2 {
		t.Errorf("record = %+v, want completed/1/2 results", rec)
	}
	if rec.Repo != filepath.Clean(repo) || rec.Prompt != "p" {
		t.Errorf("record identity wrong: repo=%q prompt=%q", rec.Repo, rec.Prompt)
	}
	if len(rec.Plan) != 2 {
		t.Errorf("record plan = %q, want the 2 declared commands", rec.Plan)
	}
}

// TestResumeSkipsCompletedStepsAndRegatesReExecuted pins S4 end to end: a
// run that failed at its second step leaves a resumable record; `pip
// resume` skips the completed first step (its observation preserved, never
// re-run), re-runs the remaining steps through the faust guard — the guard
// is consulted exactly once per re-executed step, no verdict cached or
// skipped — and the resumed report never carries the old failed result as
// new.
func TestResumeSkipsCompletedStepsAndRegatesReExecuted(t *testing.T) {
	bin := buildPipBinary(t)
	f, _ := fausttest.New(t)
	// Phase 1: step b fails (exit 3) while the marker file is absent — the
	// run fails at the second step. The recorded plan keeps the step's
	// command line; phase 2 creates the marker so the SAME recorded line
	// succeeds on resume (the plan is rehydrated, never re-planned).
	repo := t.TempDir()
	stateDir := t.TempDir()
	allowB := filepath.Join(t.TempDir(), "allow-b")
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredCommands([][2]string{
		{"a-step-one", "echo one"},
		{"b-step-two", fmt.Sprintf("test -f '%s' && echo two || exit 3", allowB)},
		{"c-step-three", "echo three"},
	}), 0), 0)

	exit, stdout, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0"},
		"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin(), "-provider", "commands")
	if exit != 2 {
		t.Fatalf("phase 1 exit code = %d, want 2 (the failing step; stderr: %s)", exit, stderr)
	}
	sid := onlySessionID(t, stateDir)
	rec, err := session.NewStore(stateDir).Load(sid)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if rec.Status != session.StatusFailed || rec.LastCompleted != 0 || len(rec.Results) != 1 {
		t.Fatalf("phase 1 record = %+v, want failed/0/1 result (the completed step preserved)", rec)
	}
	guardsAfterPhase1 := guardCallCount(t, f.Calls(t))
	if guardsAfterPhase1 != 2 {
		t.Fatalf("phase 1 guard calls = %d, want 2 (steps a and b)", guardsAfterPhase1)
	}

	// Phase 2: the marker file now exists — the recorded step b succeeds on
	// resume. Resume the session.
	if err := os.WriteFile(allowB, []byte("x"), 0o644); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	exit, stdout, stderr = runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0"},
		"resume", "-faust-bin", f.Bin(), "-provider", "commands", sid)
	if exit != 0 {
		t.Fatalf("resume exit code = %d, want 0 (stderr: %s)", exit, stderr)
	}
	if guards := guardCallCount(t, f.Calls(t)); guards != guardsAfterPhase1+2 {
		t.Errorf("guard calls after resume = %d, want %d (steps b and c re-gated; the completed step a never re-gated — no verdict cached or skipped)", guards, guardsAfterPhase1+2)
	}
	if !strings.Contains(stdout, "resumed: "+sid) {
		t.Errorf("the resumed report is not marked with the session id:\n%s", stdout)
	}
	if strings.Contains(stdout, "failed") {
		t.Errorf("the resumed report carries the old failed result as new:\n%s", stdout)
	}
	// The re-executed steps carry their NEW observations, and the completed
	// step's preserved observation is in the report (plan steps are the
	// declared command lines).
	if !strings.Contains(stdout, "&& echo two || exit 3 => two") || !strings.Contains(stdout, "echo three => three") {
		t.Errorf("the re-executed steps did not run:\n%s", stdout)
	}
	if !strings.Contains(stdout, "echo one => one") {
		t.Errorf("the preserved completed step is missing from the resumed report:\n%s", stdout)
	}
	rec, err = session.NewStore(stateDir).Load(sid)
	if err != nil {
		t.Fatalf("Load after resume: %v", err)
	}
	if rec.Status != session.StatusCompleted || rec.LastCompleted != 2 || len(rec.Results) != 3 {
		t.Errorf("record after resume = %+v, want completed/2/3 results", rec)
	}
}

// TestResumeUnknownSessionFailsHonest pins the honest reference failure: a
// session id with no record fails with the named unknown-session error —
// exit 1, never a fake success.
func TestResumeUnknownSessionFailsHonest(t *testing.T) {
	bin := buildPipBinary(t)
	stateDir := t.TempDir()
	exit, stdout, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS="},
		"resume", "pip-nope")
	if exit != 1 {
		t.Fatalf("exit code = %d, want 1 (the honest reference failure; stderr: %s)", exit, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout is not empty on a failed resume (never a fake success):\n%s", stdout)
	}
	if !strings.Contains(stderr, "unknown session") || !strings.Contains(stderr, "pip-nope") {
		t.Errorf("stderr does not carry the named unknown-session error:\n%s", stderr)
	}
}

// TestResumeCompletedSessionIsHonestNoOp pins the completed-session policy
// (documented choice): resuming a completed session is a named error — the
// session has nothing left to resume, and a silent success would pretend
// work was done. Exit 1.
func TestResumeCompletedSessionIsHonestNoOp(t *testing.T) {
	bin := buildPipBinary(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredCommands([][2]string{
		{"a-step-one", "echo one"},
	}), 0), 0)

	repo := t.TempDir()
	stateDir := t.TempDir()
	exit, stdout, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0"},
		"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin(), "-provider", "commands")
	if exit != 0 {
		t.Fatalf("setup run exit code = %d, want 0 (stderr: %s)", exit, stderr)
	}
	sid := onlySessionID(t, stateDir)

	exit, stdout, stderr = runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS="},
		"resume", "-faust-bin", f.Bin(), "-provider", "commands", sid)
	if exit != 1 {
		t.Fatalf("resume of a completed session: exit code = %d, want 1 (the named error; stderr: %s)", exit, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout is not empty on a refused resume:\n%s", stdout)
	}
	if !strings.Contains(stderr, "already completed") || !strings.Contains(stderr, sid) {
		t.Errorf("stderr does not carry the named completed-session error:\n%s", stderr)
	}
}

// TestResumeWithoutSessionDirIsUsageError pins the declaration contract:
// with PIP_SESSION_DIR unset the state store is disabled — resume fails
// honestly with the named disabled error (exit 1), never an invented
// session.
func TestResumeWithoutSessionDirIsUsageError(t *testing.T) {
	bin := buildPipBinary(t)
	exit, stdout, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=", "PIP_EVENTS="},
		"resume", "pip-anything")
	if exit != 1 {
		t.Fatalf("exit code = %d, want 1 (the disabled-store error; stderr: %s)", exit, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout is not empty on a refused resume:\n%s", stdout)
	}
	if !strings.Contains(stderr, "PIP_SESSION_DIR") {
		t.Errorf("stderr does not name the missing declaration:\n%s", stderr)
	}
}

// TestResumeUsageErrors pins the resume argument contract: exactly one
// session id is required — no id and two ids are usage errors (exit 1).
func TestResumeUsageErrors(t *testing.T) {
	bin := buildPipBinary(t)
	for _, args := range [][]string{
		{"resume"},
		{"resume", "pip-a", "pip-b"},
	} {
		exit, _, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=", "PIP_EVENTS="}, args...)
		if exit != 1 {
			t.Errorf("%v: exit code = %d, want 1 (usage; stderr: %s)", args, exit, stderr)
		}
	}
}

// TestRunDefaultOffWritesNoSessionState pins the opt-in declaration at the
// CLI level: with PIP_SESSION_DIR unset the run behaves exactly as before —
// exit 0, the report on stdout, no session announcement, no state written.
func TestRunDefaultOffWritesNoSessionState(t *testing.T) {
	bin := buildPipBinary(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredCommands([][2]string{
		{"a-step-one", "echo one"},
	}), 0), 0)

	repo := t.TempDir()
	exit, stdout, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=", "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0"},
		"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin(), "-provider", "commands")
	if exit != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", exit, stderr)
	}
	if !strings.Contains(stdout, "PIP report") || !strings.Contains(stdout, "status: ok") {
		t.Errorf("stdout does not carry the report:\n%s", stdout)
	}
	if strings.Contains(stdout, "resumed") {
		t.Errorf("a fresh run is marked as resumed:\n%s", stdout)
	}
	if strings.Contains(stderr, "session") {
		t.Errorf("a default-off run announces a session:\n%s", stderr)
	}
}

// TestResumeRecordJSONShape pins the on-disk record the CLI writes: valid
// JSON carrying the S3 fields (the record is a declared artifact).
func TestResumeRecordJSONShape(t *testing.T) {
	bin := buildPipBinary(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredCommands([][2]string{
		{"a-step-one", "echo one"},
	}), 0), 0)

	repo := t.TempDir()
	stateDir := t.TempDir()
	if exit, _, stderr := runPip(t, bin, []string{"PIP_SESSION_DIR=" + stateDir, "PIP_EVENTS=", "PIP_EXEC_SANDBOX=0"},
		"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin(), "-provider", "commands"); exit != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", exit, stderr)
	}
	sid := onlySessionID(t, stateDir)
	data, err := os.ReadFile(filepath.Join(stateDir, sid+".json"))
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("record is not valid JSON: %v", err)
	}
	for _, key := range []string{"session_id", "repo", "prompt", "provider", "plan", "results", "last_completed", "status"} {
		if _, ok := rec[key]; !ok {
			t.Errorf("record lacks the %q field: %s", key, data)
		}
	}
}
