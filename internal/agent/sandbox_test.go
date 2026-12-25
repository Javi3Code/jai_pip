package agent

// Tests for the sandbox exec path (odd/tasks/pip-sandbox-exec T1, S1-S4).
//
// Hermetic: the fake MCP server is this test binary re-executed in server
// mode (the pattern of internal/sandboxmcp/sandboxmcp_test.go — TestMain
// intercepts the mode env var), so no test requires the real jai_sandbox
// binary, msb, or the network. The guard side uses the shared fake jai_faust
// harness (internal/faust/fausttest).
//
// Coverage (S2): allow → sandbox exec, deny → blocked before sandbox,
// transport error / missing binary / timeout → named error (never a silent
// fallback to the local shell), the sandbox on by default with the explicit
// opt-out (PIP_EXEC_SANDBOX=0/off) back to the local path.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/sandboxmcp"
)

// fakeSandboxServerEnv selects the fake-server mode when this test binary is
// re-executed as the fake MCP server (TestMain).
const fakeSandboxServerEnv = "AGENT_TEST_SANDBOX_SERVER"

// fakeSandboxCaptureEnv names the file the fake server writes the raw
// tools/call params to, so tests can assert the exact wire envelope.
const fakeSandboxCaptureEnv = "AGENT_TEST_SANDBOX_CAPTURE"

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
			switch mode {
			case "eof":
				// Transport loss: exit without answering the call.
				os.Exit(0)
			case "timeout":
				// Never answer: the client's session timeout must fire.
				time.Sleep(30 * time.Second)
				continue
			}
			if path := os.Getenv(fakeSandboxCaptureEnv); path != "" {
				if err := os.WriteFile(path, msg.Params, 0o644); err != nil {
					fmt.Fprintf(os.Stderr, "fake server: capture: %v\n", err)
				}
			}
			switch mode {
			case "success":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":0,"signal":null,"stdout":"hi\n","stderr":""}}`)
			case "exit-7":
				// A non-zero exit code is data: a well-formed success
				// result carrying exitCode 7, then a clean server exit.
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":7,"signal":null,"stdout":"seven\n","stderr":""}}`)
			case "deny":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"isError":true,"denied":"egress policy denied the spawn"}}`)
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

// fakeSandboxClient returns a sandboxmcp client wired to this test binary
// re-executed as the fake MCP server in the given mode.
func fakeSandboxClient(t *testing.T, mode string) *sandboxmcp.Client {
	t.Helper()
	t.Setenv(fakeSandboxServerEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary: %v", err)
	}
	return &sandboxmcp.Client{Bin: exe, Timeout: 15 * time.Second}
}

// markerCmdline returns a command line that would create a marker file if
// it ever ran through the LOCAL shell: the fail-closed tests assert the
// marker is absent, proving no silent fallback executed the command.
func markerCmdline(t *testing.T) (string, string) {
	t.Helper()
	marker := filepath.Join(t.TempDir(), "local-shell-ran")
	return "touch " + marker, marker
}

// ---- S2: the opt-out switch — the sandbox is the default ------------------

// TestSandboxExecOptOutSwitch pins the new contract: env PIP_EXEC_SANDBOX is
// an explicit OPT-OUT, not an opt-in. Unset (or "1") enables the sandbox
// executor for the gated wiring by default; "0" or "off" disables it
// explicitly; any other value is a named configuration error surfaced to
// the caller — never a silent fallback to the shell executor.
func TestSandboxExecOptOutSwitch(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		want    Executor // expected inner executor; nil when wantErr
		wantErr bool
	}{
		{"unset", "", SandboxExecutor{}, false},
		{"explicit 1", "1", SandboxExecutor{}, false},
		{"explicit 0", "0", ShellExecutor{}, false},
		{"off", "off", ShellExecutor{}, false},
		{"bogus value", "yes", nil, true},
		{"two", "2", nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(SandboxExecEnvVar, tc.value)
			got, err := GatedInnerExecutor(t.TempDir())
			if tc.wantErr {
				if err == nil {
					t.Fatalf("value %q: expected the named configuration error, got nil (inner = %T)", tc.value, got)
				}
				if !errors.Is(err, ErrSandboxExecConfig) {
					t.Errorf("value %q: error does not wrap ErrSandboxExecConfig: %v", tc.value, err)
				}
				if !strings.Contains(err.Error(), SandboxExecEnvVar) {
					t.Errorf("value %q: error does not name %s: %v", tc.value, SandboxExecEnvVar, err)
				}
				if !strings.Contains(err.Error(), tc.value) {
					t.Errorf("value %q: error does not name the rejected value: %v", tc.value, err)
				}
				if got != nil {
					t.Errorf("value %q: rejected configuration returned an executor (%T): no silent fallback", tc.value, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("value %q: unexpected error: %v", tc.value, err)
			}
			switch tc.want.(type) {
			case SandboxExecutor:
				if _, ok := got.(SandboxExecutor); !ok {
					t.Fatalf("value %q: inner executor = %T, want SandboxExecutor (sandbox is the default)", tc.value, got)
				}
			case ShellExecutor:
				if _, ok := got.(ShellExecutor); !ok {
					t.Fatalf("value %q: inner executor = %T, want ShellExecutor (explicit opt-out)", tc.value, got)
				}
			}
		})
	}
}

// TestSandboxExecEnabledReportsTheContract pins the helper itself:
// SandboxExecEnabled mirrors the switch contract exactly — unset or "1"
// enabled, "0" or "off" disabled, anything else the named configuration
// error.
func TestSandboxExecEnabledReportsTheContract(t *testing.T) {
	for _, value := range []string{"", "1"} {
		t.Setenv(SandboxExecEnvVar, value)
		got, err := SandboxExecEnabled()
		if err != nil || !got {
			t.Errorf("value %q: SandboxExecEnabled() = %v, %v; want true, nil", value, got, err)
		}
	}
	for _, value := range []string{"0", "off"} {
		t.Setenv(SandboxExecEnvVar, value)
		got, err := SandboxExecEnabled()
		if err != nil || got {
			t.Errorf("value %q: SandboxExecEnabled() = %v, %v; want false, nil", value, got, err)
		}
	}
	t.Setenv(SandboxExecEnvVar, "maybe")
	if _, err := SandboxExecEnabled(); !errors.Is(err, ErrSandboxExecConfig) {
		t.Errorf("value %q: SandboxExecEnabled() error does not wrap ErrSandboxExecConfig: %v", "maybe", err)
	}
}

// TestSandboxExecutorAllowRunsThroughSandbox pins the wired allow path: the
// command line runs as one isolated exec through the sandbox boundary —
// sh -c <cmdline> on the wire, allow always [] (deny-by-default) — and the
// sandbox stdout is the executor's output.
func TestSandboxExecutorAllowRunsThroughSandbox(t *testing.T) {
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(fakeSandboxCaptureEnv, capture)
	s := SandboxExecutor{Client: fakeSandboxClient(t, "success")}

	out, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out != "hi\n" {
		t.Errorf("output = %q, want %q", out, "hi\n")
	}

	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured tools/call params: %v", err)
	}
	var params struct {
		Name      string `json:"name"`
		Arguments struct {
			Command []string         `json:"command"`
			Allow   []string         `json:"allow"`
			Policy  *json.RawMessage `json:"policy"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("captured params are not JSON: %v", err)
	}
	if params.Name != "sandbox_exec" {
		t.Errorf("params.name = %q, want sandbox_exec", params.Name)
	}
	if len(params.Arguments.Command) != 3 || params.Arguments.Command[0] != "sh" || params.Arguments.Command[1] != "-c" || params.Arguments.Command[2] != "echo hi" {
		t.Errorf("arguments.command = %v, want [sh -c echo hi]", params.Arguments.Command)
	}
	if params.Arguments.Allow == nil || len(params.Arguments.Allow) != 0 {
		t.Errorf("arguments.allow = %v, want an explicit empty list (deny-by-default)", params.Arguments.Allow)
	}
	if params.Arguments.Policy != nil {
		t.Errorf("arguments carries a client-supplied policy (bypass): %s", raw)
	}
}

// TestSandboxExecutorHonorsDeclaredTimeoutS pins the declared timeout_s
// attribute: it rides as the guest timeoutMs on the wire.
func TestSandboxExecutorHonorsDeclaredTimeoutS(t *testing.T) {
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(fakeSandboxCaptureEnv, capture)
	s := SandboxExecutor{Client: fakeSandboxClient(t, "success")}

	if _, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{TimeoutS: 3}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured tools/call params: %v", err)
	}
	var params struct {
		Arguments struct {
			TimeoutMs *int `json:"timeoutMs"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("captured params: %v", err)
	}
	if params.Arguments.TimeoutMs == nil || *params.Arguments.TimeoutMs != 3000 {
		t.Errorf("arguments.timeoutMs = %v, want 3000", params.Arguments.TimeoutMs)
	}
}

// ---- S1: the guard deny still precedes the sandbox -----------------------

// TestGatedSandboxGuardDenyBlocksBeforeSandbox pins the PDP ordering: a
// faust guard deny blocks the command BEFORE the sandbox is reached — the
// fake server is never contacted (no captured tools/call params).
func TestGatedSandboxGuardDenyBlocksBeforeSandbox(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(fakeSandboxCaptureEnv, capture)
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: t.TempDir()},
		Inner: SandboxExecutor{Client: fakeSandboxClient(t, "success")},
	}
	_, err := gx.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err == nil {
		t.Fatal("Execute on guard deny: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "guard denied") {
		t.Errorf("error does not name the guard deny: %v", err)
	}
	if _, statErr := os.Stat(capture); statErr == nil {
		t.Error("the sandbox server was reached despite the guard deny (capture file written)")
	}
}

// TestGatedSandboxAllowReachesSandbox pins the wired allow path end to end
// through the gate: guard allow → the command runs through the sandbox
// boundary and its output flows back.
func TestGatedSandboxAllowReachesSandbox(t *testing.T) {
	_, c := fausttest.New(t) // default guard: allow
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: t.TempDir()},
		Inner: SandboxExecutor{Client: fakeSandboxClient(t, "success")},
	}
	out, err := gx.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err != nil {
		t.Fatalf("Execute on allow: %v", err)
	}
	if out != "hi\n" {
		t.Errorf("output = %q, want %q", out, "hi\n")
	}
}

// ---- S2: fail-closed — named errors, never a local-shell fallback --------

// TestSandboxExecutorTransportErrorFailsClosed pins the transport rule: a
// server that exits without answering the call fails with the named
// ErrSandboxExec error; the command never runs through the local shell.
func TestSandboxExecutorTransportErrorFailsClosed(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	s := SandboxExecutor{Client: fakeSandboxClient(t, "eof")}
	out, err := s.Execute(context.Background(), cmdline, DeclaredCommand{})
	if err == nil {
		t.Fatal("transport error returned no error")
	}
	if !errors.Is(err, ErrSandboxExec) {
		t.Errorf("error does not wrap ErrSandboxExec: %v", err)
	}
	if out != "" {
		t.Errorf("output = %q, want empty on failure", out)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the transport failure")
	}
}

// TestSandboxExecutorMissingBinaryFailsClosed pins the missing-binary rule:
// an unresolvable jai_sandbox MCP server binary fails with the named
// ErrSandboxExec error (wrapping the client's BinaryError naming the
// resolution surface); the command never runs through the local shell.
func TestSandboxExecutorMissingBinaryFailsClosed(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: filepath.Join(t.TempDir(), "no-such-server")}}
	_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{})
	if err == nil {
		t.Fatal("missing binary returned no error")
	}
	if !errors.Is(err, ErrSandboxExec) {
		t.Errorf("error does not wrap ErrSandboxExec: %v", err)
	}
	var binErr *sandboxmcp.BinaryError
	if !errors.As(err, &binErr) {
		t.Errorf("error does not name the binary condition (*sandboxmcp.BinaryError): %T %v", err, err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the missing binary")
	}
}

// TestSandboxExecutorTimeoutFailsClosed pins the timeout rule: a server
// that never answers fires the session timeout as the named ErrSandboxExec
// error; the command never runs through the local shell.
func TestSandboxExecutorTimeoutFailsClosed(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	client := fakeSandboxClient(t, "timeout")
	client.Timeout = 300 * time.Millisecond
	s := SandboxExecutor{Client: client}
	start := time.Now()
	_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{})
	if err == nil {
		t.Fatal("timeout returned no error")
	}
	if !errors.Is(err, ErrSandboxExec) {
		t.Errorf("error does not wrap ErrSandboxExec: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("timeout took %v; the session timeout did not fire", elapsed)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the timeout")
	}
}

// TestSandboxExecutorNilClientFailsClosed pins the nil-client rule: a
// SandboxExecutor without a client fails with a named error — never a
// fallback to the local shell.
func TestSandboxExecutorNilClientFailsClosed(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	s := SandboxExecutor{}
	if _, err := s.Execute(context.Background(), cmdline, DeclaredCommand{}); err == nil {
		t.Fatal("nil client returned no error")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the nil client")
	}
}

// TestSandboxExecutorNonZeroExitFails pins the exit-code rule: a non-zero
// exit code inside a well-formed success result is data — the command is
// reported as failed with the code named, and the sandbox output flows
// back with the error.
func TestSandboxExecutorNonZeroExitFails(t *testing.T) {
	s := SandboxExecutor{Client: fakeSandboxClient(t, "exit-7")}
	out, err := s.Execute(context.Background(), "exit 7", DeclaredCommand{})
	if err == nil {
		t.Fatal("non-zero exit returned no error")
	}
	if !strings.Contains(err.Error(), "7") {
		t.Errorf("error does not name the exit code: %v", err)
	}
	if out != "seven\n" {
		t.Errorf("output = %q, want %q", out, "seven\n")
	}
}

// TestSandboxExecutorDeniedVerdictBlocks pins the server-side deny rule:
// the sandbox server's fail-closed deny verdict blocks the command with the
// named ErrSandboxDenied error — never executed, never a local-shell
// fallback.
func TestSandboxExecutorDeniedVerdictBlocks(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	s := SandboxExecutor{Client: fakeSandboxClient(t, "deny")}
	_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{})
	if err == nil {
		t.Fatal("sandbox deny verdict returned no error")
	}
	if !errors.Is(err, ErrSandboxDenied) {
		t.Errorf("error does not wrap ErrSandboxDenied: %v", err)
	}
	if !strings.Contains(err.Error(), "egress policy denied the spawn") {
		t.Errorf("error does not name the deny reason: %v", err)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the sandbox deny")
	}
}

// TestSandboxExecutorRejectsDeclaredAttrs pins the declared-attribute rule:
// a declared cwd or env cannot be honored across the sandbox_exec wire
// surface (command + timeoutMs only), so the command is rejected fail-closed
// with the named ErrSandboxAttrsUnsupported error — never executed in the
// wrong place, never through the local shell.
func TestSandboxExecutorRejectsDeclaredAttrs(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	s := SandboxExecutor{Client: fakeSandboxClient(t, "success")}
	cases := []struct {
		name  string
		attrs DeclaredCommand
	}{
		{"declared cwd", DeclaredCommand{Cwd: t.TempDir()}},
		{"declared env", DeclaredCommand{Env: map[string]string{"PIP_TEST": "1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.Execute(context.Background(), cmdline, tc.attrs)
			if err == nil {
				t.Fatal("declared attrs returned no error")
			}
			if !errors.Is(err, ErrSandboxAttrsUnsupported) {
				t.Errorf("error does not wrap ErrSandboxAttrsUnsupported: %v", err)
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("the command ran despite the unsupported declared attrs")
			}
		})
	}
}

// ---- S3: default off — the local path is untouched -----------------------

// ---- production construction (advisory A7): the exact wiring the CLI uses

// TestProductionSandboxWiringPinsSessionTimeout pins the timeout guarantee
// of the PRODUCTION construction — the exact wiring cmd/pip uses
// (GatedInnerExecutor with the sandbox on by default, which builds a
// sandboxmcp.Client): the session must be bounded by the documented
// DefaultTimeout, not left to an unpinned zero value.
func TestProductionSandboxWiringPinsSessionTimeout(t *testing.T) {
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default
	inner, err := GatedInnerExecutor(t.TempDir())
	if err != nil {
		t.Fatalf("GatedInnerExecutor: %v", err)
	}
	sx, ok := inner.(SandboxExecutor)
	if !ok {
		t.Fatalf("sandbox-on inner executor = %T, want SandboxExecutor", inner)
	}
	if sx.Client == nil {
		t.Fatal("production sandbox client is nil")
	}
	if sx.Client.Timeout != sandboxmcp.DefaultTimeout {
		t.Errorf("production client Timeout = %v, want the documented DefaultTimeout %v (the session bound must be explicit, not an unpinned zero value)", sx.Client.Timeout, sandboxmcp.DefaultTimeout)
	}
}

// TestProductionSandboxWiringMissingBinFailsClosed pins the fail-closed
// guarantee of the PRODUCTION construction through its public interface:
// with the declaration on and no binary resolvable on any resolution
// surface (PIP_SANDBOX_MCP_BIN and JAI_SANDBOX_MCP_BIN unset, PATH clean),
// the sandbox-on path fails with the named honest error — a
// *sandboxmcp.BinaryError naming the resolution surface, wrapped in
// ErrSandboxExec — and the command never runs through the local shell.
func TestProductionSandboxWiringMissingBinFailsClosed(t *testing.T) {
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default
	t.Setenv(sandboxmcp.BinEnvVar, "")
	t.Setenv(sandboxmcp.SharedBinEnvVar, "")
	t.Setenv("PATH", t.TempDir()) // no sandbox server binary on PATH
	cmdline, marker := markerCmdline(t)

	inner, err := GatedInnerExecutor(t.TempDir())
	if err != nil {
		t.Fatalf("GatedInnerExecutor: %v", err)
	}
	if _, ok := inner.(SandboxExecutor); !ok {
		t.Fatalf("sandbox-on inner executor = %T, want SandboxExecutor", inner)
	}
	_, err = inner.Execute(context.Background(), cmdline, DeclaredCommand{})
	if err == nil {
		t.Fatal("missing binary returned no error")
	}
	if !errors.Is(err, ErrSandboxExec) {
		t.Errorf("error does not wrap ErrSandboxExec: %v", err)
	}
	var binErr *sandboxmcp.BinaryError
	if !errors.As(err, &binErr) {
		t.Errorf("error does not name the binary condition (*sandboxmcp.BinaryError): %T %v", err, err)
	}
	for _, want := range []string{sandboxmcp.SharedBinEnvVar, sandboxmcp.BinEnvVar} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing-binary error does not name %s: %v", want, err)
		}
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the missing binary")
	}
}

// TestProductionSandboxWiringRunsThroughConfiguredBin pins the production
// execution path end to end: with the declaration on and the shared
// convention env JAI_SANDBOX_MCP_BIN pointing at the fake MCP server
// (this test binary re-executed in server mode), the exact production
// construction — GatedInnerExecutor, zero-value Bin resolved at call time
// per the documented convention — executes the command through the
// boundary and the sandbox output flows back.
func TestProductionSandboxWiringRunsThroughConfiguredBin(t *testing.T) {
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default
	t.Setenv(sandboxmcp.BinEnvVar, "")
	t.Setenv(fakeSandboxServerEnv, "success")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary: %v", err)
	}
	t.Setenv(sandboxmcp.SharedBinEnvVar, exe)

	inner, err := GatedInnerExecutor(t.TempDir())
	if err != nil {
		t.Fatalf("GatedInnerExecutor: %v", err)
	}
	out, err := inner.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err != nil {
		t.Fatalf("production-path Execute: %v", err)
	}
	if out != "hi\n" {
		t.Errorf("output = %q, want %q", out, "hi\n")
	}
}

// TestSandboxExplicitOptOutIsLocalPath pins the explicit opt-out: with
// PIP_EXEC_SANDBOX=0 or "off", the gated wiring's inner executor is the
// local shell executor — and it still executes commands. The default (the
// sandbox on) is pinned by TestProductionSandboxWiring*.
func TestSandboxExplicitOptOutIsLocalPath(t *testing.T) {
	for _, value := range []string{"0", "off"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(SandboxExecEnvVar, value)
			inner, err := GatedInnerExecutor(t.TempDir())
			if err != nil {
				t.Fatalf("GatedInnerExecutor: %v", err)
			}
			sh, ok := inner.(ShellExecutor)
			if !ok {
				t.Fatalf("opt-out %q inner executor = %T, want ShellExecutor", value, inner)
			}
			// The local path still executes: a trivial command runs and reports.
			out, err := sh.Execute(context.Background(), "echo local", DeclaredCommand{})
			if err != nil {
				t.Fatalf("local Execute: %v", err)
			}
			if strings.TrimSpace(out) != "local" {
				t.Errorf("local output = %q, want %q", out, "local")
			}
		})
	}
}

// ---- S2: the guard verdict still precedes the sandbox through the
// ---- production construction (default on)

// TestProductionWiringGuardDenyNeverReachesSandbox pins the PDP ordering
// through the EXACT production construction (GatedInnerExecutor with the
// sandbox on by default, the binary resolved from env): a faust guard deny
// blocks the command before the sandbox executor is reached — the fake MCP
// server is never contacted (no captured tools/call params), and the named
// guard error surfaces.
func TestProductionWiringGuardDenyNeverReachesSandbox(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(fakeSandboxCaptureEnv, capture)
	t.Setenv(fakeSandboxServerEnv, "success")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary: %v", err)
	}
	t.Setenv(sandboxmcp.BinEnvVar, exe)
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default

	inner, err := GatedInnerExecutor(t.TempDir())
	if err != nil {
		t.Fatalf("GatedInnerExecutor: %v", err)
	}
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: t.TempDir()},
		Inner: inner,
	}
	_, err = gx.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err == nil {
		t.Fatal("Execute on guard deny: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "guard denied") {
		t.Errorf("error does not name the guard deny: %v", err)
	}
	if _, statErr := os.Stat(capture); statErr == nil {
		t.Error("the sandbox executor was reached despite the guard deny (capture file written)")
	}
}

// TestProductionWiringGuardAllowReachesSandbox pins the companion ordering
// through the production construction: a guard allow then reaches the
// sandbox executor — the command crosses the wire and its output flows back.
func TestProductionWiringGuardAllowReachesSandbox(t *testing.T) {
	_, c := fausttest.New(t) // default guard: allow
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(fakeSandboxCaptureEnv, capture)
	t.Setenv(fakeSandboxServerEnv, "success")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary: %v", err)
	}
	t.Setenv(sandboxmcp.BinEnvVar, exe)
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default

	inner, err := GatedInnerExecutor(t.TempDir())
	if err != nil {
		t.Fatalf("GatedInnerExecutor: %v", err)
	}
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: t.TempDir()},
		Inner: inner,
	}
	out, err := gx.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err != nil {
		t.Fatalf("Execute on allow: %v", err)
	}
	if out != "hi\n" {
		t.Errorf("output = %q, want %q", out, "hi\n")
	}
	if _, statErr := os.Stat(capture); statErr != nil {
		t.Errorf("the guard allow did not reach the sandbox executor (no captured tools/call params): %v", statErr)
	}
}
