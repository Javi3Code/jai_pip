package faust_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// ---- envelope parsing -----------------------------------------------------

func TestShowParsesValidEnvelope(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","short":"d"}`, 0), 0)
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
	f, c := fausttest.New(t)
	repo := t.TempDir()
	if _, err := c.Show(context.Background(), repo); err != nil {
		t.Fatalf("Show: %v", err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 || calls[0] != "show --json" {
		t.Errorf("calls = %q, want [show --json]", calls)
	}
	if got := f.Pwd(t); got != repo {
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
			f, c := fausttest.New(t)
			f.Set(t, "show", tc.stdout, 0)
			_, err := c.Show(context.Background(), t.TempDir())
			var malformed *faust.MalformedError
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
		{1, &faust.UsageError{}},
		{2, &faust.ConfigInvalidError{}},
		{3, &faust.NotFoundError{}},
		{4, &faust.ExternalFailureError{}},
		{5, &faust.CapabilityNotGrantedError{}},
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("exit-%d", tc.exit), func(t *testing.T) {
			f, c := fausttest.New(t)
			f.Set(t, "show", fausttest.EnvDoc("show", false, "null", tc.exit), tc.exit)
			_, err := c.Show(context.Background(), t.TempDir())
			if err == nil {
				t.Fatalf("Show: expected error for exit %d", tc.exit)
			}
			got := fmt.Sprintf("%T", err)
			want := fmt.Sprintf("%T", tc.want)
			if got != want {
				t.Fatalf("error type = %s, want %s (err: %v)", got, want, err)
			}
			fe, ok := err.(faust.FaustError)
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
	f, c := fausttest.New(t)
	f.Set(t, "show", "", 3)
	_, err := c.Show(context.Background(), t.TempDir())
	var nf *faust.NotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("error = %v (%T), want *NotFoundError", err, err)
	}
	if nf.Envelope() != nil {
		t.Errorf("Envelope() = %v, want nil", nf.Envelope())
	}
}

func TestExitZeroIsNotAnError(t *testing.T) {
	_, c := fausttest.New(t)
	if _, err := c.Show(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("Show on exit 0: %v", err)
	}
}

func TestBinaryMissingIsNotAnExitCodeError(t *testing.T) {
	t.Setenv("FAKE_FAUST_DIR", t.TempDir())
	c := &faust.Client{Bin: filepath.Join(t.TempDir(), "no-such-jai_faust")}
	_, err := c.Show(context.Background(), t.TempDir())
	var binErr *faust.BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error = %v (%T), want *BinaryError", err, err)
	}
	// A missing binary is a local condition: it must never masquerade as a
	// faust exit code inside 0-5.
	var fe faust.FaustError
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
		err := faust.MapExit(exit, nil)
		if err == nil {
			t.Fatalf("MapExit(%d, nil) = nil, want an error", exit)
		}
		if !strings.Contains(err.Error(), fmt.Sprintf("unknown exit code %d", exit)) {
			t.Errorf("MapExit(%d) error = %q, want it to name the unknown code", exit, err)
		}
		if !strings.Contains(err.Error(), "0-5") {
			t.Errorf("MapExit(%d) error = %q, want it to mention the 0-5 contract", exit, err)
		}
		var fe faust.FaustError
		if errors.As(err, &fe) {
			t.Errorf("MapExit(%d) error %v must not be a FaustError (no code inside 0-5 is invented)", exit, err)
		}
	}
}

// ---- show --task ------------------------------------------------------------

func TestShowTaskPassesTaskAndJSON(t *testing.T) {
	f, c := fausttest.New(t)
	_, err := c.ShowTask(context.Background(), t.TempDir(), "build the thing")
	if err != nil {
		t.Fatalf("ShowTask: %v", err)
	}
	calls := f.Calls(t)
	if len(calls) != 1 || calls[0] != "show --task build the thing --json" {
		t.Errorf("calls = %q, want [show --task build the thing --json]", calls)
	}
}

// ---- guard --stage pre-tool -------------------------------------------------

func TestGuardAllowVerdict(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("allow", 0), 0)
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
	calls := f.Calls(t)
	if len(calls) != 1 || calls[0] != "guard --stage pre-tool --json" {
		t.Errorf("calls = %q, want [guard --stage pre-tool --json]", calls)
	}
	if got := f.GuardStdin(t); got != "go test ./...\n" {
		t.Errorf("guard stdin = %q, want %q", got, "go test ./...\n")
	}
}

func TestGuardDenyVerdictIsNotAnError(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	v, err := c.GuardPreTool(context.Background(), t.TempDir(), "cat docs/feature.md")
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
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.EnvDoc("guard", false, "null", 2), 2)
	_, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./...")
	var ci *faust.ConfigInvalidError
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
	f, c := fausttest.New(t)
	doc := `{"schema":"faust/v1","command":"guard","ok":false,"data":{"stage":"pre-tool","decision":"allow","violations":[],"limits":[],"next":[],"provenance":"declared"},"warnings":[],"error":{"code":"guard_violations","message":"inconsistent envelope","retryable":false},"meta":{"exit_code":0},"next":[]}`
	f.Set(t, "guard", doc, 0)
	_, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./...")
	if err == nil {
		t.Fatal("GuardPreTool with exit 0 and envelope ok=false: expected fail-closed error, got nil")
	}
	var malformed *faust.MalformedError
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
	f, c := fausttest.New(t)
	doc := `{"schema":"faust/v1","command":"guard","ok":true,"data":{"stage":"pre-tool","decision":"deny","violations":[],"limits":[],"next":[],"provenance":"declared"},"warnings":[],"error":null,"meta":{"exit_code":5},"next":[]}`
	f.Set(t, "guard", doc, 5)
	if _, err := c.GuardPreTool(context.Background(), t.TempDir(), "cat secret/x"); err == nil {
		t.Fatal("GuardPreTool with exit 5 and envelope ok=true: expected fail-closed error, got nil")
	}
}

func TestGuardInconsistentVerdictFailsClosed(t *testing.T) {
	// exit 0 but decision deny: inconsistent — the client must not serve an
	// allow verdict; the gate fails closed on the error.
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 0), 0)
	if _, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./..."); err == nil {
		t.Fatal("expected error for exit 0 with decision deny, got nil")
	}
	// exit 5 but decision allow: same discipline.
	f.Set(t, "guard", fausttest.GuardDoc("allow", 5), 5)
	if _, err := c.GuardPreTool(context.Background(), t.TempDir(), "go test ./..."); err == nil {
		t.Fatal("expected error for exit 5 with decision allow, got nil")
	}
}

// ---- binary resolution (PATH branch) ---------------------------------------

// TestBinaryResolvedFromPathWhenBinEmpty proves the LookPath branch of the
// faust binary resolution (R3-path-faust-bin-unproved): with Bin empty, the
// client resolves "jai_faust" from PATH at call time and runs it.
func TestBinaryResolvedFromPathWhenBinEmpty(t *testing.T) {
	// The shared harness prepares FAKE_FAUST_DIR and the canned show
	// response; install the fake script as `jai_faust` at the front of
	// PATH so the client resolves it from PATH at call time.
	f, _ := fausttest.New(t)
	dir := t.TempDir()
	data, err := os.ReadFile(fausttest.Script(t))
	if err != nil {
		t.Fatalf("read fake script: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jai_faust"), data, 0o755); err != nil {
		t.Fatalf("install fake jai_faust on PATH: %v", err)
	}
	// The fake dir wins; the rest of PATH stays intact for the shell
	// utilities the fake script needs (cat, etc.).
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	c := &faust.Client{Bin: ""} // empty Bin: resolve from PATH
	env, err := c.Show(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Show via PATH-resolved binary: %v", err)
	}
	if !env.OK {
		t.Error("envelope ok = false, want true")
	}
	calls := f.Calls(t)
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
	c := &faust.Client{Bin: ""}
	_, err := c.Show(context.Background(), t.TempDir())
	var binErr *faust.BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error = %v (%T), want *BinaryError", err, err)
	}
	if !strings.Contains(binErr.Path, "jai_faust") {
		t.Errorf("BinaryError.Path = %q, want it to name jai_faust", binErr.Path)
	}
	var fe faust.FaustError
	if errors.As(err, &fe) {
		t.Errorf("BinaryError must not implement FaustError: %v", err)
	}
}

// ---- session / plan ----------------------------------------------------------

func TestSessionAndPlanConsumeEnvelope(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[{"id":"checks/declared","status":"granted"}]}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["guard-rules"]}`, 0), 0)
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
	calls := f.Calls(t)
	want := []string{"session --json", "plan --json"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

// ---- violation wire shape ----------------------------------------------------

// TestViolationJSONEncoding pins the wire shape the Violation doc describes:
// `code` is the violation's identity and is always emitted; every other
// member is omitempty, so a producer that does not populate one emits no
// JSON for it.
func TestViolationJSONEncoding(t *testing.T) {
	bare, err := json.Marshal(faust.Violation{Code: "invalid_name"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(bare), `"code":"invalid_name"`) {
		t.Errorf("code is not always emitted: %s", bare)
	}
	if strings.Contains(string(bare), `"message"`) || strings.Contains(string(bare), `"field"`) || strings.Contains(string(bare), `"pattern"`) {
		t.Errorf("unpopulated members must be omitted (omitempty): %s", bare)
	}
	full, err := json.Marshal(faust.Violation{Code: "deny_path", Message: "m", Field: "f", Pattern: "p", Input: "i", Boundary: "b", Rule: "r", Reason: "n"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, want := range []string{`"code"`, `"message"`, `"field"`, `"pattern"`, `"input"`, `"boundary"`, `"rule"`, `"reason"`} {
		if !strings.Contains(string(full), want) {
			t.Errorf("populated member %s missing from the wire: %s", want, full)
		}
	}
}
