package serve

// Tests for the serve wiring of the environment declarations the CLI
// already honors: isolated execution (on by DEFAULT — the jai_sandbox MCP
// boundary as the gated wiring's inner executor, with the explicit opt-out
// PIP_EXEC_SANDBOX=0/off) and the session event stream (PIP_EVENT_LOG /
// PIP_EVENTS). Hermetic: the fake MCP server is this test binary
// re-executed in server mode (the pattern of internal/agent/sandbox_test.go
// — TestMain intercepts the mode env var), and the faust side uses the
// shared fake jai_faust harness (internal/faust/fausttest) — no real
// binary, network or machine state is touched.

import (
	"bufio"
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

// fakeSandboxServerEnv selects the fake-server mode when this test binary is
// re-executed as the fake MCP server (TestMain).
const fakeSandboxServerEnv = "SERVE_TEST_SANDBOX_SERVER"

// fakeSandboxCaptureEnv names the file the fake server writes the raw
// tools/call params to, so tests can assert the exact wire envelope.
const fakeSandboxCaptureEnv = "SERVE_TEST_SANDBOX_CAPTURE"

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeSandboxServerEnv); mode != "" {
		os.Exit(fakeSandboxServer(mode))
	}
	os.Exit(m.Run())
}

// fakeSandboxServer is the fake MCP server: newline-delimited JSON-RPC 2.0
// on stdio, flush-after-every-response, like the real server. The mode
// selects the tools/call behavior.
func fakeSandboxServer(mode string) int {
	respond := func(line string) { fmt.Fprintln(os.Stdout, line) }
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			respond(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}`)
			continue
		}
		id := string(msg.ID)
		switch msg.Method {
		case "initialize":
			respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{"listChanged":false}},"serverInfo":{"name":"jai_sandbox","version":"0.1.0"}}}`)
		case "notifications/initialized":
			// A notification owes no response.
		case "tools/call":
			if path := os.Getenv(fakeSandboxCaptureEnv); path != "" {
				if err := os.WriteFile(path, msg.Params, 0o644); err != nil {
					fmt.Fprintf(os.Stderr, "fake server: capture: %v\n", err)
				}
			}
			switch mode {
			case "success":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":0,"signal":null,"stdout":"","stderr":""}}`)
			default:
				fmt.Fprintf(os.Stderr, "fake server: unknown mode %q\n", mode)
				os.Exit(2)
			}
		default:
			respond(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"method":"%s","message":"method not found"}}`, id, msg.Method))
		}
	}
	return 0
}

// declareSandboxServer points the sandbox client at this test binary
// re-executed as the fake MCP server in the given mode. The gated wiring's
// zero-value sandboxmcp.Client resolves its binary from env
// (PIP_SANDBOX_MCP_BIN), so the wiring travels through the same env
// surface production uses. It returns the capture file path the fake server
// writes the raw tools/call params to.
func declareSandboxServer(t *testing.T, mode string) string {
	t.Helper()
	t.Setenv(fakeSandboxServerEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary: %v", err)
	}
	t.Setenv("PIP_SANDBOX_MCP_BIN", exe)
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(fakeSandboxCaptureEnv, capture)
	return capture
}

// newFaustHandler builds a faust-wiring handler against the fixture repo
// with the fake jai_faust harness serving the canned responses.
func newFaustHandler(t *testing.T, f *fausttest.Dir) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: agent.CommandProvider{},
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
// on by default) the gated wiring's inner executor is the jai_sandbox MCP
// boundary — the declared command crosses the sandbox wire (sandbox_exec,
// sh -c <cmdline>, allow [] deny-by-default), the fake server's success is
// the step's outcome, and the command never runs through the local shell
// (the marker file stays absent).
func TestServeHonorsSandboxExecDeclaration(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	capture := declareSandboxServer(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "") // unset: the sandbox is the default

	h := newFaustHandler(t, f)
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	// The command ran through the sandbox boundary, not the local shell:
	// the marker the declared command would create locally is absent.
	if _, err := os.Stat(marker); err == nil {
		t.Error("the declared command ran through the local shell despite the sandbox default (marker file exists)")
	}
	// The sandbox wire carried the command: sandbox_exec, sh -c <cmdline>,
	// allow [] (deny-by-default).
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("the sandbox boundary was never reached (no captured tools/call params): %v", err)
	}
	var params struct {
		Name      string `json:"name"`
		Arguments struct {
			Command []string `json:"command"`
			Allow   []string `json:"allow"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("captured params are not JSON: %v", err)
	}
	if params.Name != "sandbox_exec" {
		t.Errorf("params.name = %q, want sandbox_exec", params.Name)
	}
	want := []string{"sh", "-c", "touch '" + marker + "'"}
	if len(params.Arguments.Command) != 3 ||
		params.Arguments.Command[0] != want[0] ||
		params.Arguments.Command[1] != want[1] ||
		params.Arguments.Command[2] != want[2] {
		t.Errorf("arguments.command = %v, want %v", params.Arguments.Command, want)
	}
	if params.Arguments.Allow == nil || len(params.Arguments.Allow) != 0 {
		t.Errorf("arguments.allow = %v, want an explicit empty list (deny-by-default)", params.Arguments.Allow)
	}
}

// TestServeGuardDenyPrecedesSandbox pins the PDP ordering in the serve
// wiring: the faust guard verdict still precedes execution — a deny blocks
// the command before the sandbox boundary is reached (no captured wire
// params, no local execution), and the loop failure is served honestly
// (502, exitCode 2, the guard error).
func TestServeGuardDenyPrecedesSandbox(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	capture := declareSandboxServer(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "") // unset: the sandbox is the default

	h := newFaustHandler(t, f)
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, "guard denied") {
		t.Errorf("error does not name the guard deny: %q", pr.Error)
	}
	if _, err := os.Stat(capture); err == nil {
		t.Error("the sandbox boundary was reached despite the guard deny (capture file written)")
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran despite the guard deny (marker file exists)")
	}
}

// TestServeSandboxOptOutRunsLocalShell pins the explicit opt-out at the
// serve seam: with PIP_EXEC_SANDBOX=0 the gated wiring falls back to the
// local shell executor — the declared command runs locally (the marker file
// exists) and the sandbox boundary is never reached (no captured wire
// params). The opt-out is explicit: it is the only way off the sandbox.
func TestServeSandboxOptOutRunsLocalShell(t *testing.T) {
	showDoc, marker := markerCommand(t)
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, showDoc, 0), 0)
	capture := declareSandboxServer(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "0")

	h := newFaustHandler(t, f)
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Errorf("the declared command did not run through the local shell despite PIP_EXEC_SANDBOX=0 (marker missing): %v", err)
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
	declareSandboxServer(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "maybe")

	h := newFaustHandler(t, f)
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
	h := newFaustHandler(t, f)

	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Response, "hello-from-fixture") {
		t.Errorf("response does not carry the gated command output:\n%s", pr.Response)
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
		"SESSION_STARTED", "CONTEXT_RESOLVED", "MEMORY_RETRIEVED", "PLAN_CREATED",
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
// and the response carries the loop's report.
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
	if !strings.Contains(pr.Response, "PIP report") {
		t.Errorf("response does not carry the loop report:\n%s", pr.Response)
	}
}
