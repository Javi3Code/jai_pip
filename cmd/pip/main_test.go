package main

import (
	"bytes"
	"strings"
	"testing"
)

const fixtureRepo = "../../internal/agent/testdata/fixture-repo"

func TestRunSuccess(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo}, &out, &errBuf)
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
	code := run([]string{"-prompt", "p", "-repo", "../testdata/does-not-exist"}, &out, &errBuf)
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
	code1 := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo}, &out1, &err1)
	if code1 != 0 {
		t.Fatalf("first run exit code = %d, want 0 (stderr: %s)", code1, err1.String())
	}
	var out2, err2 bytes.Buffer
	code2 := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo}, &out2, &err2)
	if code2 != 0 {
		t.Fatalf("second run exit code = %d, want 0 (stderr: %s)", code2, err2.String())
	}
	if out1.String() != out2.String() {
		t.Errorf("stdout not byte-identical:\n--- first ---\n%s\n--- second ---\n%s", out1.String(), out2.String())
	}
}
