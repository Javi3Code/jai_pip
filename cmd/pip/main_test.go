package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtureRepo = "../../internal/agent/testdata/fixture-repo"
const fakeScriptRel = "../../internal/faust/testdata/fake_faust.sh"

func TestRunSuccess(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "PIP report") {
		t.Errorf("stdout does not contain the report:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "add a greeting") {
		t.Errorf("stdout does not contain the prompt:\n%s", out.String())
	}
}

func TestRunUsageErrorOnNoArgs(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run(nil, &out, &errBuf)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "Usage: pip") {
		t.Errorf("stderr does not document usage:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

func TestRunUsageErrorOnMissingPrompt(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-repo", fixtureRepo}, &out, &errBuf)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

func TestRunLoopFailureOnMissingRepo(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", "../testdata/does-not-exist", "-resolver", "stub"}, &out, &errBuf)
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

// TestRunDeterministicStdout pins the S1 exit criterion at the CLI level:
// same input must produce byte-identical stdout.
func TestRunDeterministicStdout(t *testing.T) {
	var out1, err1 bytes.Buffer
	code1 := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub"}, &out1, &err1)
	if code1 != 0 {
		t.Fatalf("first run exit code = %d, want 0 (stderr: %s)", code1, err1.String())
	}
	var out2, err2 bytes.Buffer
	code2 := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub"}, &out2, &err2)
	if code2 != 0 {
		t.Fatalf("second run exit code = %d, want 0 (stderr: %s)", code2, err2.String())
	}
	if out1.String() != out2.String() {
		t.Errorf("stdout not byte-identical:\n--- first ---\n%s\n--- second ---\n%s", out1.String(), out2.String())
	}
}

// ---- faust wiring (T2, S3) ----------------------------------------------------

// fakeFaust prepares the fake jai_faust binary and returns its path.
func fakeFaust(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_FAUST_DIR", dir)
	abs, err := filepath.Abs(fakeScriptRel)
	if err != nil {
		t.Fatalf("resolve fake script: %v", err)
	}
	if err := os.Chmod(abs, 0o755); err != nil {
		t.Fatalf("chmod fake script: %v", err)
	}
	// Default responses: a fixture contract with one declared command.
	set(t, dir, "show", `{"schema":"faust/v1","command":"show","ok":true,"data":{"name":"fixture-repo","purpose":"fixture","commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "session", `{"schema":"faust/v1","command":"session","ok":true,"data":{"capabilities":[]},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "plan", `{"schema":"faust/v1","command":"plan","ok":true,"data":{"context_routes":["fixture-task"]},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "show_task", `{"schema":"faust/v1","command":"show","ok":true,"data":{},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "guard", `{"schema":"faust/v1","command":"guard","ok":true,"data":{"stage":"pre-tool","decision":"allow","violations":[],"limits":[],"provenance":"declared"},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	return abs
}

func set(t *testing.T, dir, cmd, stdout string, exit int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, cmd+".out"), []byte(stdout), 0o644); err != nil {
		t.Fatalf("write %s.out: %v", cmd, err)
	}
	if err := os.WriteFile(filepath.Join(dir, cmd+".exit"), []byte(fmt.Sprint(exit)), 0o644); err != nil {
		t.Fatalf("write %s.exit: %v", cmd, err)
	}
}

func TestRunFaustResolverEndToEnd(t *testing.T) {
	bin := fakeFaust(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", bin}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "hello-from-fixture") {
		t.Errorf("stdout does not contain the gated command output:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "provider: commands") {
		t.Errorf("stdout does not name the command provider:\n%s", out.String())
	}
}

func TestRunFaustResolverIsDefault(t *testing.T) {
	bin := fakeFaust(t)
	var out, errBuf bytes.Buffer
	// No -resolver flag: the faust wiring is the production default.
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", bin}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "PIP report") {
		t.Errorf("stdout does not contain the report:\n%s", out.String())
	}
}

func TestRunFaustBinEnvVar(t *testing.T) {
	bin := fakeFaust(t)
	t.Setenv("PIP_FAUST_BIN", bin)
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
}

func TestRunGuardDenyBlocksCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FAKE_FAUST_DIR", dir)
	abs, err := filepath.Abs(fakeScriptRel)
	if err != nil {
		t.Fatalf("resolve fake script: %v", err)
	}
	if err := os.Chmod(abs, 0o755); err != nil {
		t.Fatalf("chmod fake script: %v", err)
	}
	set(t, dir, "show", `{"schema":"faust/v1","command":"show","ok":true,"data":{"name":"fixture-repo","commands":{"mark":{"cmd":"touch pip-deny-marker","cwd":"","timeout_s":30,"env":{}}}},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "session", `{"schema":"faust/v1","command":"session","ok":true,"data":{"capabilities":[]},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "plan", `{"schema":"faust/v1","command":"plan","ok":true,"data":{"context_routes":[]},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`, 0)
	set(t, dir, "guard", `{"schema":"faust/v1","command":"guard","ok":false,"data":{"stage":"pre-tool","decision":"deny","violations":[{"code":"deny_path","pattern":"**","input":"touch pip-deny-marker","boundary":"boundaries.deny_paths[0]","rule":"deny_paths[0]","reason":"this path is denied"}],"limits":[],"provenance":"declared"},"warnings":[],"error":{"code":"guard_violations","message":"pre-tool: 1 violation(s) detected","retryable":false},"meta":{"exit_code":5},"next":[]}`, 5)

	repo := t.TempDir()
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", repo, "-faust-bin", abs}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure on deny; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "denied") {
		t.Errorf("stderr does not name the deny:\n%s", errBuf.String())
	}
	if _, statErr := os.Stat(filepath.Join(repo, "pip-deny-marker")); !os.IsNotExist(statErr) {
		t.Fatalf("denied command ran anyway: marker exists (stat err: %v)", statErr)
	}
}

func TestRunFaustResolverMissingBinary(t *testing.T) {
	t.Setenv("FAKE_FAUST_DIR", t.TempDir())
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", filepath.Join(t.TempDir(), "no-such-jai_faust")}, &out, &errBuf)
	if code != 2 {
		t.Errorf("exit code = %d, want 2 (loop failure)", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

func TestRunInvalidResolverValue(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "bogus"}, &out, &errBuf)
	if code != 1 {
		t.Errorf("exit code = %d, want 1 (usage)", code)
	}
	if !strings.Contains(errBuf.String(), "resolver") {
		t.Errorf("stderr does not mention the resolver flag:\n%s", errBuf.String())
	}
}
