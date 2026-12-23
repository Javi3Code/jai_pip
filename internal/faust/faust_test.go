package faust

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeScript is the fake jai_faust binary: a shell script under testdata that
// emits canned faust/v1 documents and exit codes. Committed tests never
// depend on the real jai_faust binary.
const fakeScript = "testdata/fake_faust.sh"

// envelope builds one faust/v1 document (SPEC §4.2): every member present.
func envelope(command string, ok bool, data string, exitCode int) string {
	errPart := "null"
	if !ok {
		errPart = `{"code":"` + errorCodeFor(exitCode) + `","message":"faust failure","retryable":false}`
	}
	return fmt.Sprintf(
		`{"schema":"faust/v1","command":%q,"ok":%v,"data":%s,"warnings":[],"error":%s,"meta":{"exit_code":%d},"next":[]}`,
		command, ok, data, errPart, exitCode,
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

// fakeDir is the fake binary's response directory.
type fakeDir struct{ dir string }

// newFake prepares the fake binary: response files for every command
// (default: a valid ok envelope, exit 0) and a fresh call log.
func newFake(t *testing.T) (*fakeDir, *Client) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_FAUST_DIR", dir)
	f := &fakeDir{dir: dir}
	f.set(t, "show", envelope("show", true, `{"name":"demo"}`, 0), 0)
	f.set(t, "session", envelope("session", true, `{"capabilities":[]}`, 0), 0)
	f.set(t, "plan", envelope("plan", true, `{"context_routes":[]}`, 0), 0)
	f.set(t, "show_task", envelope("show", true, `{"task":"t","route":"none"}`, 0), 0)
	f.set(t, "guard", guardEnvelope("allow", 0), 0)
	bin := fakeBin(t)
	return f, &Client{Bin: bin}
}

// set writes one canned response: stdout document and exit code.
func (f *fakeDir) set(t *testing.T, cmd, stdout string, exit int) {
	t.Helper()
	mustWrite(t, filepath.Join(f.dir, cmd+".out"), stdout)
	mustWrite(t, filepath.Join(f.dir, cmd+".exit"), fmt.Sprint(exit))
}

func (f *fakeDir) calls(t *testing.T) []string {
	t.Helper()
	return readLines(t, filepath.Join(f.dir, "calls.log"))
}

func (f *fakeDir) pwd(t *testing.T) string {
	t.Helper()
	lines := readLines(t, filepath.Join(f.dir, "pwd.log"))
	if len(lines) == 0 {
		t.Fatal("fake binary was never called")
	}
	return lines[0]
}

func (f *fakeDir) guardStdin(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.dir, "guard.stdin"))
	if err != nil {
		t.Fatalf("guard stdin not recorded: %v", err)
	}
	return string(data)
}

func fakeBin(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(fakeScript)
	if err != nil {
		t.Fatalf("resolve fake script: %v", err)
	}
	if err := os.Chmod(abs, 0o755); err != nil {
		t.Fatalf("chmod fake script: %v", err)
	}
	return abs
}

func mustWrite(t *testing.T, path, content string) {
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

func guardEnvelope(decision string, exitCode int) string {
	violations := "[]"
	next := "[]"
	if decision == "deny" {
		violations = `[{"code":"deny_path","pattern":"odd/**","input":"odd/x.md","boundary":"boundaries.deny_paths[0]","rule":"deny_paths[0]","reason":"this path is denied"}]`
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

// ---- envelope parsing -----------------------------------------------------

func TestShowParsesValidEnvelope(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "show", envelope("show", true, `{"name":"demo","short":"d"}`, 0), 0)
	env, err := c.Show(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Show: %v", err)
	}
	if env.Schema != "faust/v1" {
		t.Errorf("Schema = %q, want faust/v1", env.Schema)
	}
	if env.Command != "show" {
		t.Errorf("Command = %q, want show", env.Command)
	}
	if !env.OK {
		t.Error("OK = false, want true")
	}
	var data struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.Name != "demo" {
		t.Errorf("data.name = %q, want demo", data.Name)
	}
}

func TestShowRunsInRepoDirAndSendsJSONFlag(t *testing.T) {
	f, c := newFake(t)
	repo := t.TempDir()
	if _, err := c.Show(context.Background(), repo); err != nil {
		t.Fatalf("Show: %v", err)
	}
	calls := f.calls(t)
	if len(calls) != 1 || calls[0] != "show --json" {
		t.Errorf("calls = %q, want [show --json]", calls)
	}
	if got := f.pwd(t); got != repo {
		t.Errorf("fake ran in %q, want repo dir %q", got, repo)
	}
}

func TestMalformedEnvelopeIsTypedError(t *testing.T) {
	cases := []struct {
		name   string
		stdout string
	}{
		{"not json", "this is not json at all"},
		{"wrong schema", `{"schema":"faust/v2","command":"show","ok":true,"data":{},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`},
		{"not an object", `["not","an","envelope"]`},
		{"empty stdout", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, c := newFake(t)
			f.set(t, "show", tc.stdout, 0)
			_, err := c.Show(context.Background(), t.TempDir())
			var malformed *MalformedError
			if !errors.As(err, &malformed) {
				t.Fatalf("Show error = %v (%T), want *MalformedError", err, err)
			}
		})
	}
}

// ---- exit-code mapping 0-5 -------------------------------------------------

func TestExitCodeMapping(t *testing.T) {
	cases := []struct {
		exit int
		want any // typed error to errors.As against
	}{
		{1, &UsageError{}},
		{2, &ConfigInvalidError{}},
		{3, &NotFoundError{}},
		{4, &ExternalFailureError{}},
		{5, &CapabilityNotGrantedError{}},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("exit-%d", tc.exit), func(t *testing.T) {
			f, c := newFake(t)
			f.set(t, "show", envelope("show", false, "null", tc.exit), tc.exit)
			_, err := c.Show(context.Background(), t.TempDir())
			if err == nil {
				t.Fatalf("Show: expected error for exit %d", tc.exit)
			}
			got := fmt.Sprintf("%T", err)
			want := fmt.Sprintf("%T", tc.want)
			if got != want {
				t.Fatalf("error type = %s, want %s (err: %v)", got, want, err)
			}
			fe, ok := err.(FaustError)
			if !ok {
				t.Fatalf("error %v does not implement FaustError", err)
			}
			if fe.ExitCode() != tc.exit {
				t.Errorf("ExitCode() = %d, want %d", fe.ExitCode(), tc.exit)
			}
			if fe.Envelope() == nil {
				t.Error("Envelope() = nil, want the parsed failure envelope")
			}
		})
	}
}

func TestExitCodeMappingWithoutParseableEnvelope(t *testing.T) {
	// Failure paths must still map by exit code even when stdout carries no
	// parseable document (the typed error carries a nil envelope).
	f, c := newFake(t)
	f.set(t, "show", "", 3)
	_, err := c.Show(context.Background(), t.TempDir())
	var nf *NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("error = %v (%T), want *NotFoundError", err, err)
	}
	if nf.Envelope() != nil {
		t.Errorf("Envelope() = %v, want nil", nf.Envelope())
	}
}

func TestExitZeroIsNotAnError(t *testing.T) {
	_, c := newFake(t)
	if _, err := c.Show(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("Show on exit 0: %v", err)
	}
}

func TestBinaryMissingIsNotAnExitCodeError(t *testing.T) {
	t.Setenv("FAKE_FAUST_DIR", t.TempDir())
	c := &Client{Bin: filepath.Join(t.TempDir(), "no-such-jai_faust")}
	_, err := c.Show(context.Background(), t.TempDir())
	var binErr *BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error = %v (%T), want *BinaryError", err, err)
	}
	// A missing binary is a local condition: it must never masquerade as a
	// faust exit code inside 0-5.
	var fe FaustError
	if errors.As(err, &fe) {
		t.Fatalf("BinaryError must not implement FaustError: %v", err)
	}
}

// TestMapExitRejectsOutOfRangeCode pins the 0-5 contract (SPEC §4.4,
// invariant 2): no code is ever invented inside 0-5, and a code outside the
// range is a local anomaly — an error naming the unknown code and the 0-5
// contract, never a typed exit error and never a silent acceptance.
func TestMapExitRejectsOutOfRangeCode(t *testing.T) {
	for _, exit := range []int{-1, 6, 99} {
		err := MapExit(exit, nil)
		if err == nil {
			t.Fatalf("MapExit(%d, nil) = nil, want an error", exit)
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("unknown exit code %d", exit)) {
			t.Errorf("MapExit(%d) error = %q, want it to name the unknown code", exit, err)
		}
		if !strings.Contains(err.Error(), "0-5") {
			t.Errorf("MapExit(%d) error = %q, want it to mention the 0-5 contract", exit, err)
		}
		var fe FaustError
		if errors.As(err, &fe) {
			t.Errorf("MapExit(%d) error %v must not be a FaustError (no code inside 0-5 is invented)", exit, err)
		}
	}
}

// ---- show --task ------------------------------------------------------------

func TestShowTaskPassesTaskAndJSON(t *testing.T) {
	f, c := newFake(t)
	_, err := c.ShowTask(context.Background(), t.TempDir(), "build the thing")
	if err != nil {
		t.Fatalf("ShowTask: %v", err)
	}
	calls := f.calls(t)
	if len(calls) != 1 || calls[0] != "show --task build the thing --json" {
		t.Errorf("calls = %q, want [show --task build the thing --json]", calls)
	}
}

// ---- guard --stage pre-tool -------------------------------------------------

func TestGuardAllowVerdict(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "guard", guardEnvelope("allow", 0), 0)
	v, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./...")
	if err != nil {
		t.Fatalf("GuardPreTool: %v", err)
	}
	if v.Decision != "allow" {
		t.Errorf("Decision = %q, want allow", v.Decision)
	}
	if v.Stage != "pre-tool" {
		t.Errorf("Stage = %q, want pre-tool", v.Stage)
	}
	if len(v.Violations) != 0 {
		t.Errorf("Violations = %v, want none on allow", v.Violations)
	}
	calls := f.calls(t)
	if len(calls) != 1 || calls[0] != "guard --stage pre-tool --json" {
		t.Errorf("calls = %q, want [guard --stage pre-tool --json]", calls)
	}
	if got := f.guardStdin(t); got != "go test ./...\n" {
		t.Errorf("guard stdin = %q, want %q", got, "go test ./...\n")
	}
}

func TestGuardDenyVerdictIsNotAnError(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "guard", guardEnvelope("deny", 5), 5)
	v, err := c.GuardPreTool(context.Background(), t.TempDir(), "cat odd/tasks/feature.md")
	if err != nil {
		t.Fatalf("GuardPreTool on deny: %v (deny is a verdict, not an error)", err)
	}
	if v.Decision != "deny" {
		t.Fatalf("Decision = %q, want deny", v.Decision)
	}
	if len(v.Violations) != 1 {
		t.Fatalf("Violations = %v, want 1", v.Violations)
	}
	viol := v.Violations[0]
	if viol.Rule != "deny_paths[0]" || viol.Code != "deny_path" {
		t.Errorf("Violation = %+v, want rule deny_paths[0] code deny_path", viol)
	}
	if !strings.Contains(v.Reason(), "this path is denied") {
		t.Errorf("Reason() = %q, want the violation reason", v.Reason())
	}
}

func TestGuardNonVerdictExitIsTypedError(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "guard", envelope("guard", false, "null", 2), 2)
	_, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./...")
	var ci *ConfigInvalidError
	if !errors.As(err, &ci) {
		t.Fatalf("error = %v (%T), want *ConfigInvalidError", err, err)
	}
}

// TestGuardAllowPathWithNotOkEnvelopeFailsClosed pins the envelope ok
// check (R3-guard-envelope-ok-unchecked / R4-guard-ok-flag-unchecked): the
// allow path (exit 0) must carry ok=true. An allow verdict served on a
// not-ok envelope is an inconsistent document — the gate fails closed and
// never serves an allow it cannot trust.
func TestGuardAllowPathWithNotOkEnvelopeFailsClosed(t *testing.T) {
	f, c := newFake(t)
	doc := `{"schema":"faust/v1","command":"guard","ok":false,"data":{"stage":"pre-tool","decision":"allow","violations":[],"limits":[],"next":[],"provenance":"declared"},"warnings":[],"error":{"code":"guard_violations","message":"inconsistent envelope","retryable":false},"meta":{"exit_code":0},"next":[]}`
	f.set(t, "guard", doc, 0)
	_, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./...")
	if err == nil {
		t.Fatal("GuardPreTool with exit 0 and envelope ok=false: expected fail-closed error, got nil")
	}
	var malformed *MalformedError
	if !errors.As(err, &malformed) {
		t.Fatalf("error = %v (%T), want *MalformedError", err, err)
	}
	if !strings.Contains(err.Error(), "guard") {
		t.Errorf("error = %q, want it to name the guard", err)
	}
}

// TestGuardDenyPathWithOkEnvelopeFailsClosed pins the symmetric invariant:
// the deny path (exit 5) carries ok=false with the guard_violations error.
// A deny verdict served on an ok envelope is inconsistent — fail closed.
func TestGuardDenyPathWithOkEnvelopeFailsClosed(t *testing.T) {
	f, c := newFake(t)
	doc := `{"schema":"faust/v1","command":"guard","ok":true,"data":{"stage":"pre-tool","decision":"deny","violations":[],"limits":[],"next":[],"provenance":"declared"},"warnings":[],"error":null,"meta":{"exit_code":5},"next":[]}`
	f.set(t, "guard", doc, 5)
	if _, err := c.GuardPreTool(context.Background(), t.TempDir(), "cat secret/x"); err == nil {
		t.Fatal("GuardPreTool with exit 5 and envelope ok=true: expected fail-closed error, got nil")
	}
}

func TestGuardInconsistentVerdictFailsClosed(t *testing.T) {
	// exit 0 but decision deny: inconsistent — the client must not serve an
	// allow verdict; the gate fails closed on the error.
	f, c := newFake(t)
	f.set(t, "guard", guardEnvelope("deny", 0), 0)
	if _, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./..."); err == nil {
		t.Fatal("expected error for exit 0 with decision deny, got nil")
	}
	// exit 5 but decision allow: same discipline.
	f.set(t, "guard", guardEnvelope("allow", 5), 5)
	if _, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./..."); err == nil {
		t.Fatal("expected error for exit 5 with decision allow, got nil")
	}
}

// ---- binary resolution (PATH branch) ---------------------------------------

// TestBinaryResolvedFromPathWhenBinEmpty proves the LookPath branch of the
// faust binary resolution (R3-path-faust-bin-unproved): with Bin empty, the
// client resolves "jai_faust" from PATH at call time and runs it.
func TestBinaryResolvedFromPathWhenBinEmpty(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("FAKE_FAUST_DIR", dir)
	src, err := filepath.Abs(fakeScript)
	if err != nil {
		t.Fatalf("resolve fake script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake script: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust"), data, 0o755); err != nil {
		t.Fatalf("install fake jai_faust on PATH: %v", err)
	}
	// Canned show response for the fake binary.
	if err := os.WriteFile(filepath.Join(dir, "show.out"), []byte(`{"schema":"faust/v1","command":"show","ok":true,"data":{"name":"demo"},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}`), 0o644); err != nil {
		t.Fatalf("write show.out: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "show.exit"), []byte("0"), 0o644); err != nil {
		t.Fatalf("write show.exit: %v", err)
	}
	// The fake dir wins; the rest of PATH stays intact for the shell
	// utilities the fake script needs (cat, etc.).
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	c := &Client{Bin: ""} // empty Bin: resolve from PATH
	env, err := c.Show(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Show via PATH-resolved binary: %v", err)
	}
	if !env.OK {
		t.Error("envelope ok = false, want true")
	}
	calls := readLines(t, filepath.Join(dir, "calls.log"))
	if len(calls) != 1 || calls[0] != "show --json" {
		t.Errorf("calls = %q, want [show --json] (the PATH-resolved binary really ran)", calls)
	}
}

// TestBinaryMissingFromPathIsBinaryError proves the honest failure of the
// PATH branch (R3-path-faust-bin-unproved): with no jai_faust on PATH, the
// client fails with *BinaryError — never a faust exit code inside 0-5.
func TestBinaryMissingFromPathIsBinaryError(t *testing.T) {
	t.Setenv("FAKE_FAUST_DIR", t.TempDir())
	t.Setenv("PATH", t.TempDir()) // hermetic: no jai_faust anywhere
	c := &Client{Bin: ""}
	_, err := c.Show(context.Background(), t.TempDir())
	var binErr *BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error = %v (%T), want *BinaryError", err, err)
	}
	if !strings.Contains(binErr.Path, "jai_faust") {
		t.Errorf("BinaryError.Path = %q, want it to name jai_faust", binErr.Path)
	}
	var fe FaustError
	if errors.As(err, &fe) {
		t.Errorf("BinaryError must not implement FaustError: %v", err)
	}
}

// ---- session / plan ----------------------------------------------------------

func TestSessionAndPlanConsumeEnvelope(t *testing.T) {
	f, c := newFake(t)
	f.set(t, "session", envelope("session", true, `{"capabilities":[{"id":"checks/declared","status":"granted"}]}`, 0), 0)
	f.set(t, "plan", envelope("plan", true, `{"context_routes":["guard-rules"]}`, 0), 0)
	sess, err := c.Session(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	if sess.Command != "session" {
		t.Errorf("session Command = %q", sess.Command)
	}
	plan, err := c.Plan(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if plan.Command != "plan" {
		t.Errorf("plan Command = %q", plan.Command)
	}
	calls := f.calls(t)
	want := []string{"session --json", "plan --json"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}
