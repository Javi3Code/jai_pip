// Package fausttest is the shared fake jai_faust harness for PIP's tests
// (R2-DUP-TESTHARNESS): one implementation of the fake-binary wiring used
// by the internal/faust, internal/agent and cmd/pip tests. It never
// touches the real jai_faust binary, the network or any machine state: the
// fake script (internal/faust/testdata/fake_faust.sh) emits canned faust/v1
// documents and exit codes from $FAKE_FAUST_DIR, and records every call
// (argv, working directory, guard stdin) for the tests to assert on.
package fausttest

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust"
)

// Dir is the fake binary's response directory.
type Dir struct {
	dir string
	bin string
}

// New prepares the fake harness: a fresh response directory, canned
// responses for every command (defaults: a demo contract with no declared
// commands, empty capabilities and context routes, an allow guard verdict)
// and a fresh call log. The returned client points at the fake binary.
func New(t *testing.T) (*Dir, *faust.Client) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_FAUST_DIR", dir)
	d := &Dir{dir: dir, bin: Script(t)}
	d.Set(t, "show", EnvDoc("show", true, `{"name":"demo","purpose":"demo purpose","commands":{}}`, 0), 0)
	d.Set(t, "session", EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)
	d.Set(t, "plan", EnvDoc("plan", true, `{"context_routes":[]}`, 0), 0)
	d.Set(t, "show_task", EnvDoc("show", true, `{}`, 0), 0)
	d.Set(t, "guard", GuardDoc("allow", 0), 0)
	d.Set(t, "validate", EnvDoc("validate", true, `{"valid":true}`, 0), 0)
	d.Set(t, "grant", EnvDoc("grant --propose", true, `{"changed":true,"wrote":true,"proposals_path":"grant-proposals.yml","proposals":[]}`, 0), 0)
	return d, &faust.Client{Bin: d.bin}
}

// Bin returns the absolute path of the fake jai_faust script, made
// executable.
func (d *Dir) Bin() string { return d.bin }

// Script returns the absolute path of the committed fake jai_faust script
// (internal/faust/testdata/fake_faust.sh), made executable.
func Script(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("fausttest: cannot resolve its own source path")
	}
	abs, err := filepath.Abs(filepath.Join(filepath.Dir(thisFile), "..", "testdata", "fake_faust.sh"))
	if err != nil {
		t.Fatalf("resolve fake script: %v", err)
	}
	if err := os.Chmod(abs, 0o755); err != nil {
		t.Fatalf("chmod fake script: %v", err)
	}
	return abs
}

// Set writes one canned response: the stdout document and the exit code
// the fake binary serves for the given command.
func (d *Dir) Set(t *testing.T, cmd, stdout string, exit int) {
	t.Helper()
	writeFile(t, filepath.Join(d.dir, cmd+".out"), stdout)
	writeFile(t, filepath.Join(d.dir, cmd+".exit"), fmt.Sprint(exit))
}

// SetSeq writes one numbered response for a command: the i-th invocation
// (0-based) serves the numbered response <cmd>.<i>.out/.exit when it exists;
// invocations beyond the numbered ones serve the base response set by Set.
// The fake script tracks the per-command call count. This is how a test
// serves a failing response once and an accepting one after (the validate
// iteration loop).
func (d *Dir) SetSeq(t *testing.T, cmd string, i int, stdout string, exit int) {
	t.Helper()
	writeFile(t, filepath.Join(d.dir, fmt.Sprintf("%s.%d.out", cmd, i)), stdout)
	writeFile(t, filepath.Join(d.dir, fmt.Sprintf("%s.%d.exit", cmd, i)), fmt.Sprint(exit))
}

// Calls returns the recorded invocation argv lines, one per call.
func (d *Dir) Calls(t *testing.T) []string {
	t.Helper()
	return readLines(t, filepath.Join(d.dir, "calls.log"))
}

// Pwd returns the working directory the fake binary's first call ran in.
func (d *Dir) Pwd(t *testing.T) string {
	t.Helper()
	lines := readLines(t, filepath.Join(d.dir, "pwd.log"))
	if len(lines) == 0 {
		t.Fatal("fake binary was never called")
	}
	return lines[0]
}

// GuardStdin returns the exact stdin bytes the guard call received.
func (d *Dir) GuardStdin(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(d.dir, "guard.stdin"))
	if err != nil {
		t.Fatalf("guard stdin not recorded: %v", err)
	}
	return string(data)
}

// EnvDoc builds one faust/v1 envelope document (SPEC §4.2): every member
// present. The failure error code follows the exit code (the typed-error
// mapping's code); ok envelopes carry a null error.
func EnvDoc(command string, ok bool, data string, exitCode int) string {
	errPart := "null"
	if !ok {
		errPart = fmt.Sprintf(`{"code":%q,"message":"faust failure","retryable":false}`, errorCodeFor(exitCode))
	}
	return fmt.Sprintf(
		`{"schema":"faust/v1","command":%q,"ok":%v,"data":%s,"warnings":[],"error":%s,"meta":{"exit_code":%d},"next":[]}`,
		command, ok, data, errPart, exitCode,
	)
}

// GuardDoc builds a `guard --stage pre-tool` verdict envelope: the allow
// path (exit 0) carries ok=true; the deny path (exit 5) carries ok=false
// with the guard_violations error and one named violation.
func GuardDoc(decision string, exitCode int) string {
	violations := "[]"
	next := "[]"
	if decision == "deny" {
		violations = `[{"code":"deny_path","pattern":"secret/**","input":"secret/x","boundary":"boundaries.deny_paths[0]","rule":"deny_paths[0]","reason":"this path is denied"}]`
		next = `["this path is denied"]`
	}
	data := fmt.Sprintf(
		`{"stage":"pre-tool","decision":%q,"violations":%s,"limits":[],"next":%s,"provenance":"declared"}`,
		decision, violations, next,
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

// RetryableFailureDoc builds a failure envelope whose error.retryable is
// true — jai_faust's honest transient-failure flag (faust/v1 SPEC §4.2).
// Tests use it to serve a transient failure the consumer is expected to
// retry (the grant-propose retry semantics).
func RetryableFailureDoc(command string, exitCode int) string {
	return fmt.Sprintf(
		`{"schema":"faust/v1","command":%q,"ok":false,"data":null,"warnings":[],"error":{"code":%q,"message":"transient failure","retryable":true},"meta":{"exit_code":%d},"next":[]}`,
		command, errorCodeFor(exitCode), exitCode,
	)
}

// ValidateViolationDoc builds a `validate` exit-2 envelope carrying the
// given error.violations array (the jai_faust internal/manifest.Issue wire
// shape: {code,message,field} objects). The violations parameter is the raw
// JSON array, e.g. `[{"code":"invalid_name",...}]`.
func ValidateViolationDoc(violations string) string {
	return fmt.Sprintf(
		`{"schema":"faust/v1","command":"validate","ok":false,"data":null,"warnings":[],"error":{"code":"config_invalid","message":"violation(s) in jai_faust.yml","path":"jai_faust.yml","retryable":false,"violations":%s},"meta":{"exit_code":2},"next":[]}`,
		violations,
	)
}

func errorCodeFor(exitCode int) string {
	switch exitCode {
	case 1:
		return "usage"
	case 2:
		return "config_invalid"
	case 3:
		return "not_found"
	case 4:
		return "external_failure"
	case 5:
		return "capability_not_granted"
	}
	return "unknown"
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	s := string(data)
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimRight(s, "\n"), "\n")
}
