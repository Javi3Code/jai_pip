package serve

// Tests for the serve wiring of the environment declarations the CLI
// already honors: isolated execution (on by DEFAULT — the jai_sandbox CLI
// boundary as the gated wiring's inner executor, with the explicit opt-out
// PIP_EXEC_SANDBOX=0/off) and the session event stream (PIP_EVENT_LOG /
// PIP_EVENTS). Hermetic: the fake jai-sandbox CLI is a shell script written
// into a temp dir that emits the documented CLI contract (one JSON result
// on stdout; exit 0 answered / 1 denied / 2 usage), and the faust side uses
// the shared fake jai_faust harness (internal/faust/fausttest) — no real
// binary, network or machine state is touched.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// fakeCLIModeEnv selects the fake CLI's behavior mode.
const fakeCLIModeEnv = "SERVE_TEST_SANDBOX_CLI_MODE"

// fakeCLICaptureEnv names the file the fake CLI writes its raw argv to, so
// tests can assert the exact invocation (exec -- sh -c <cmdline>, no
// --allow — deny-by-default egress).
const fakeCLICaptureEnv = "SERVE_TEST_SANDBOX_CLI_CAPTURE"

// fakeSandboxCLI writes the fake jai-sandbox CLI script into a fresh temp
// dir and wires the mode/capture env vars. It returns the script path and
// the capture path.
func fakeSandboxCLI(t *testing.T, mode string) (bin, capture string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "jai-sandbox")
	script := `#!/bin/sh
if [ -n "$` + fakeCLICaptureEnv + `" ]; then printf '%s\n' "$@" > "$` + fakeCLICaptureEnv + `"; fi
case "$` + fakeCLIModeEnv + `" in
success) printf '%s\n' '{"exitCode":0,"signal":null,"stdout":"","stderr":""}'; exit 0 ;;
*) printf '%s\n' 'fake cli: unknown mode' >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake CLI script: %v", err)
	}
	capture = filepath.Join(dir, "args.txt")
	t.Setenv(fakeCLIModeEnv, mode)
	t.Setenv(fakeCLICaptureEnv, capture)
	return bin, capture
}

// declareSandboxCLI points the sandbox client at the fake jai-sandbox CLI.
// The gated wiring's zero-value sandboxmcp.Client resolves its binary from
// env (PIP_SANDBOX_BIN), so the wiring travels through the same env surface
// production uses. It returns the capture file path the fake CLI writes its
// raw argv to.
func declareSandboxCLI(t *testing.T, mode string) string {
	t.Helper()
	bin, capture := fakeSandboxCLI(t, mode)
	t.Setenv("PIP_SANDBOX_BIN", bin)
	return capture
}

// newFaustHandler builds a faust-wiring handler against the fixture repo
// with the fake jai_faust harness serving the canned responses. The
// provider is the conversational stand-in: the loop drives it through the
// ConversationProvider seam.
func newFaustHandler(t *testing.T, f *fausttest.Dir, p agent.Provider) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "faust",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

// markerCommand returns a declared command line that would create a marker
// file if it ever ran through the LOCAL shell, plus the marker path: the
// sandbox tests assert the marker stays absent, proving no local-shell
// execution happened.
func markerCommand(t *testing.T) (string, string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "local-shell-ran")
	return fmt.Sprintf(`{"name":"fixture-repo","purpose":"fixture","commands":{"mark":{"cmd":"touch '%s'","cwd":"","timeout_s":30,"env":{}}}}`, marker), marker
}

// TestServeHonorsSandboxExecDeclaration pins the serve wiring of the
// isolated-execution default: with PIP_EXEC_SANDBOX unset (the sandbox is
// on by default) the gated wiring's inner executor is the jai_sandbox CLI
// boundary — a proposed command crosses the boundary as one isolated
// exec (`exec [--timeout-ms N] -- sh -c <cmdline>`, NEVER --allow:
// deny-by-default egress), the fake CLI's success is the step's outcome, and
// the command never runs through the local shell (the marker file stays
// absent).
func TestServeHonorsSandboxExecDeclaration(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	capture := declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "") // unset: the sandbox is the default

	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: touch '" + marker + "'",
		"stub: done",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	// The command ran through the sandbox boundary, not the local shell:
	// the marker the proposed command would create locally is absent.
	if _, err := os.Stat(marker); err == nil {
		t.Error("the proposed command ran through the local shell despite the sandbox default (marker file exists)")
	}
	// The invocation carried the command: exec --timeout-ms 30000 --
	// sh -c <cmdline> (the fixture declares timeout_s: 30), and no
	// egress-policy surface (deny-by-default: no --allow, no policy flag).
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("the sandbox boundary was never reached (no captured argv): %v", err)
	}
	args := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	want := []string{"exec", "--timeout-ms", "30000", "--", "sh", "-c", "touch '" + marker + "'"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v", args, want)
	}
	for _, a := range args {
		if a == "--allow" || strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
			t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
		}
	}
}

// TestServeGuardDenyPrecedesSandbox pins the PDP ordering in the serve
// wiring: the faust guard verdict still precedes execution — a deny blocks
// the command before the sandbox boundary is reached (no captured argv, no
// local execution) — and the denial rides back to the model as an honest
// observation (S3): the run does not abort, the model answers, and the
// answer is the response.
func TestServeGuardDenyPrecedesSandbox(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	capture := declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "") // unset: the sandbox is the default

	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: touch '" + marker + "'",
		"Understood — the guard denied it, so I will not run it.",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — a denial is an observation, never an abort (S3) (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Errorf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if pr.Response != "Understood — the guard denied it, so I will not run it." {
		t.Errorf("response = %q, want the model's answer after the denial", pr.Response)
	}
	if _, err := os.Stat(capture); err == nil {
		t.Error("the sandbox boundary was reached despite the guard deny (capture file written)")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran despite the guard deny (marker file exists)")
	}
	// The guard gate really ran: the verdict call is recorded.
	found := false
	for _, c := range f.Calls(t) {
		if strings.Contains(c, "guard --stage pre-tool") {
			found = true
		}
	}
	if !found {
		t.Errorf("the guard gate never ran; faust calls:\n%s", strings.Join(f.Calls(t), "\n"))
	}
}

// TestServeSandboxOptOutRunsLocalShell pins the explicit opt-out at the
// serve seam: with PIP_EXEC_SANDBOX=0 the gated wiring falls back to the
// local shell executor — the proposed command runs locally (the marker
// file exists) and the sandbox boundary is never reached (no captured
// argv). The opt-out is explicit: it is the only way off the sandbox.
func TestServeSandboxOptOutRunsLocalShell(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	capture := declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "0")

	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: touch '" + marker + "'",
		"stub: done",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the proposed command did not run through the local shell despite PIP_EXEC_SANDBOX=0 (marker missing): %v", err)
	}
	if _, err := os.Stat(capture); err == nil {
		t.Error("the sandbox boundary was reached despite the explicit opt-out (capture file written)")
	}
}

// TestServeInvalidSandboxExecConfigFailsHonest pins the named configuration
// error at the serve seam: an invalid PIP_EXEC_SANDBOX value is surfaced
// honestly (502, exitCode 2, the named error) — never a silent fallback to
// the local shell, and the loop never runs (the fake faust is never
// invoked).
func TestServeInvalidSandboxExecConfigFailsHonest(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "maybe")

	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{"stub: {{prompt}}"}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, agent.SandboxExecEnvVar) {
		t.Errorf("error does not name %s: %q", agent.SandboxExecEnvVar, pr.Error)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran despite the invalid configuration (marker file exists)")
	}
	for _, c := range f.Calls(t) {
		if strings.Contains(c, "guard") || strings.Contains(c, "show") {
			t.Errorf("the loop ran despite the invalid configuration (faust call: %s)", c)
		}
	}
}

// TestServeWritesEventLogFileWhenPIPEventLogSet pins the serve wiring of
// the event stream: with PIP_EVENT_LOG naming a file, one /api/prompt run
// appends the structured JSON event stream to that file — parseable lines,
// monotonic seq, one session carrying the full vocabulary (including the
// guard verdict) — while the HTTP response is unchanged.
func TestServeWritesEventLogFileWhenPIPEventLogSet(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	t.Setenv(agent.SandboxExecEnvVar, "0") // explicit opt-out: the fixture command runs through the local shell
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","purpose":"fixture","commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: echo hello-from-fixture",
		"stub: done",
	}})

	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if pr.Response != "stub: done" {
		t.Errorf("response = %q, want the model's answer (not the gated command output)", pr.Response)
	}

	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read event log %s: %v", logPath, err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	if len(lines) == 0 {
		t.Fatal("event log is empty")
	}
	var lastSeq int64
	session := ""
	seen := map[string]bool{}
	for i, line := range lines {
		var ev struct {
			Event   string `json:"event"`
			Session string `json:"session"`
			Ts      string `json:"ts"`
			Seq     int64  `json:"seq"`
			Data    map[string]any
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("line %d is not parseable JSON (%q): %v", i, line, err)
		}
		if ev.Session == "" {
			t.Errorf("line %d: empty session id", i)
		}
		if session == "" {
			session = ev.Session
		} else if ev.Session != session {
			t.Errorf("line %d: session id %q differs from the first line's %q (one run = one session)", i, ev.Session, session)
		}
		if ev.Seq != lastSeq+1 {
			t.Errorf("line %d (%s): seq = %d, want %d", i, ev.Event, ev.Seq, lastSeq+1)
		}
		lastSeq = ev.Seq
		seen[ev.Event] = true
	}
	for _, want := range []string{
		"SESSION_STARTED", "CONTEXT_RESOLVED", "MEMORY_RETRIEVED",
		"TOOL_PROPOSED", "GUARD_ALLOWED", "TOOL_EXECUTED", "RESULT_VERIFIED", "SESSION_COMPLETED",
	} {
		if !seen[want] {
			t.Errorf("event log lacks %s:\n%s", want, data)
		}
	}
}

// TestServeBrokenEventSinkDoesNotFailRun pins S3's neutrality at the serve
// seam: an unopenable PIP_EVENT_LOG path is a broken sink — counted and
// ignored — the run succeeds exactly as it would without the declaration,
// and the response carries the model's answer.
func TestServeBrokenEventSinkDoesNotFailRun(t *testing.T) {
	t.Setenv("PIP_EVENT_LOG", filepath.Join(t.TempDir(), "no-such-dir", "events.jsonl"))
	t.Setenv("PIP_EVENTS", "")
	h := newTestHandler(t, t.TempDir()) // stub wiring
	rec := postPrompt(t, h, `{"prompt":"add a greeting"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Response, "stub: add a greeting") {
		t.Errorf("response does not carry the model's answer:\n%s", pr.Response)
	}
}
