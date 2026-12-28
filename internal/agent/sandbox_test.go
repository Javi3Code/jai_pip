package agent

// Tests for the sandbox exec path (odd/tasks/pip-synergy-refresh S3).
//
// Hermetic: the fake jai-sandbox CLI is a shell script written into a temp
// dir that emits exactly the documented CLI contract — stdout carries ONLY
// one JSON result document, exit 0 = the boundary answered (the guest exit
// code is INSIDE the JSON), exit 1 = denied {"isError":true,"denied"},
// exit 2 = usage — so no test requires the real jai-sandbox binary, msb, or
// the network. The guard side uses the shared fake jai_faust harness
// (internal/faust/fausttest).
//
// Coverage (S3): allow → sandbox exec through the CLI seam, deny → blocked
// before the sandbox, CLI failure / missing binary / timeout → named error
// (never a silent fallback to the local shell), the sandbox on by default
// with the explicit opt-out (PIP_EXEC_SANDBOX=0/off) back to the local
// path — the opt-out semantics are unchanged by the CLI adaptation.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/sandboxmcp"
)

// fakeCLIModeEnv selects the fake CLI's behavior mode.
const fakeCLIModeEnv = "AGENT_TEST_SANDBOX_CLI_MODE"

// fakeCLICaptureEnv names the file the fake CLI writes its raw argv to, so
// tests can assert the exact invocation (exec [--timeout-ms N] -- sh -c
// <cmdline>, no --allow — deny-by-default egress).
const fakeCLICaptureEnv = "AGENT_TEST_SANDBOX_CLI_CAPTURE"

// fakeSandboxCLI writes the fake jai-sandbox CLI script into a fresh temp
// dir and wires the mode/capture env vars. It returns the script path
// (usable as Client.Bin or as a PATH binary) and the capture path.
func fakeSandboxCLI(t *testing.T, mode string) (bin, capture string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "jai-sandbox")
	script := `#!/bin/sh
if [ -n "$` + fakeCLICaptureEnv + `" ]; then printf '%s\n' "$@" > "$` + fakeCLICaptureEnv + `"; fi
case "$` + fakeCLIModeEnv + `" in
success) printf '%s\n' '{"exitCode":0,"signal":null,"stdout":"hi\n","stderr":""}'; exit 0 ;;
exit-7) printf '%s\n' '{"exitCode":7,"signal":null,"stdout":"seven\n","stderr":""}'; exit 0 ;;
deny) printf '%s\n' '{"isError":true,"denied":"egress policy denied the spawn"}'; exit 1 ;;
usage) printf '%s\n' '{"isError":true,"denied":"usage: unknown flag --policy"}'; exit 2 ;;
malformed) printf '%s\n' 'this is not JSON'; exit 0 ;;
empty) exit 0 ;;
abnormal) printf '%s\n' '{"exitCode":0,"signal":null,"stdout":"hi\n","stderr":""}'; exit 3 ;;
timeout) sleep 30 ;;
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

// readCapture reads the fake CLI's captured argv (one argument per line).
func readCapture(t *testing.T, capture string) []string {
	t.Helper()
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured argv: %v", err)
	}
	return strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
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

// TestSandboxExecOptOutSwitch pins the contract (unchanged by the CLI
// adaptation): env PIP_EXEC_SANDBOX is an explicit OPT-OUT, not an opt-in.
// Unset (or "1") enables the sandbox executor for the gated wiring by
// default; "0" or "off" disables it explicitly; any other value is a named
// configuration error surfaced to the caller — never a silent fallback to
// the shell executor.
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
// command line runs as one isolated exec through the jai-sandbox CLI seam —
// `exec -- sh -c <cmdline>` on the invocation, NEVER --allow (deny-by-
// default egress) — and the sandbox stdout is the executor's output.
func TestSandboxExecutorAllowRunsThroughSandbox(t *testing.T) {
	bin, capture := fakeSandboxCLI(t, "success")
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}

	out, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out != "hi\n" {
		t.Errorf("output = %q, want %q", out, "hi\n")
	}

	args := readCapture(t, capture)
	want := []string{"exec", "--", "sh", "-c", "echo hi"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v", args, want)
	}
	for _, a := range args {
		if a == "--allow" || strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
			t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
		}
	}
}

// TestSandboxExecutorHonorsDeclaredTimeoutS pins the declared timeout_s
// attribute: it rides as the guest timeout --timeout-ms on the invocation.
func TestSandboxExecutorHonorsDeclaredTimeoutS(t *testing.T) {
	bin, capture := fakeSandboxCLI(t, "success")
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}

	if _, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{TimeoutS: 3}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	args := readCapture(t, capture)
	if len(args) < 4 || args[0] != "exec" || args[1] != "--timeout-ms" || args[2] != "3000" || args[3] != "--" {
		t.Errorf("argv = %v, want [exec --timeout-ms 3000 -- sh -c echo hi]", args)
	}
}

// ---- S1: the guard deny still precedes the sandbox -----------------------

// TestGatedSandboxGuardDenyBlocksBeforeSandbox pins the PDP ordering: a
// faust guard deny blocks the command BEFORE the sandbox is reached — the
// fake CLI is never invoked (no captured argv).
func TestGatedSandboxGuardDenyBlocksBeforeSandbox(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	bin, capture := fakeSandboxCLI(t, "success")
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: t.TempDir()},
		Inner: SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}},
	}
	_, err := gx.Execute(context.Background(), "echo hi", DeclaredCommand{})
	if err == nil {
		t.Fatal("Execute on guard deny: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "guard denied") {
		t.Errorf("error does not name the guard deny: %v", err)
	}
	if _, statErr := os.Stat(capture); statErr == nil {
		t.Error("the sandbox CLI was invoked despite the guard deny (capture file written)")
	}
}

// TestGatedSandboxAllowReachesSandbox pins the wired allow path end to end
// through the gate: guard allow → the command runs through the sandbox
// boundary and its output flows back.
func TestGatedSandboxAllowReachesSandbox(t *testing.T) {
	_, c := fausttest.New(t) // default guard: allow
	bin, _ := fakeSandboxCLI(t, "success")
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: t.TempDir()},
		Inner: SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}},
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

// TestSandboxExecutorCLIErrorFailsClosed pins the fail-closed rule: a CLI
// invocation that fails (exit 0 with malformed or empty stdout, usage
// error, abnormal exit) fails with the named ErrSandboxExec error; the
// command never runs through the local shell.
func TestSandboxExecutorCLIErrorFailsClosed(t *testing.T) {
	for _, mode := range []string{"malformed", "empty", "usage", "abnormal"} {
		t.Run(mode, func(t *testing.T) {
			cmdline, marker := markerCmdline(t)
			bin, _ := fakeSandboxCLI(t, mode)
			s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			out, err := s.Execute(context.Background(), cmdline, DeclaredCommand{})
			if err == nil {
				t.Fatal("CLI failure returned no error")
			}
			if !errors.Is(err, ErrSandboxExec) {
				t.Errorf("error does not wrap ErrSandboxExec: %v", err)
			}
			if out != "" {
				t.Errorf("output = %q, want empty on failure", out)
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("silent fallback: the command ran through the local shell despite the CLI failure")
			}
		})
	}
}

// TestSandboxExecutorMissingBinaryFailsClosed pins the missing-binary rule:
// an unresolvable jai-sandbox CLI binary fails with the named ErrSandboxExec
// error (wrapping the client's BinaryError naming the resolution surface and
// the retired MCP seam); the command never runs through the local shell.
func TestSandboxExecutorMissingBinaryFailsClosed(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: filepath.Join(t.TempDir(), "no-such-cli")}}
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

// TestSandboxExecutorTimeoutFailsClosed pins the timeout rule: a CLI that
// never answers fires the session timeout as the named ErrSandboxExec
// error; the command never runs through the local shell.
func TestSandboxExecutorTimeoutFailsClosed(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	bin, _ := fakeSandboxCLI(t, "timeout")
	client := &sandboxmcp.Client{Bin: bin, Timeout: 300 * time.Millisecond}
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
// GUEST exit code inside a well-formed exit-0 result is data — the command
// is reported as failed with the code named, and the sandbox output flows
// back with the error.
func TestSandboxExecutorNonZeroExitFails(t *testing.T) {
	bin, _ := fakeSandboxCLI(t, "exit-7")
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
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

// TestSandboxExecutorDeniedVerdictBlocks pins the CLI deny rule: the
// boundary's fail-closed deny verdict (exit 1 {isError:true, denied}) blocks
// the command with the named ErrSandboxDenied error — never executed, never
// a local-shell fallback.
func TestSandboxExecutorDeniedVerdictBlocks(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	bin, _ := fakeSandboxCLI(t, "deny")
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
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
// a declared cwd or env cannot be honored across the CLI exec surface
// (command + timeout only — no cwd/env flags), so the command is rejected
// fail-closed with the named ErrSandboxAttrsUnsupported error — never
// executed in the wrong place, never through the local shell.
func TestSandboxExecutorRejectsDeclaredAttrs(t *testing.T) {
	cmdline, marker := markerCmdline(t)
	bin, _ := fakeSandboxCLI(t, "success")
	s := SandboxExecutor{Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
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

// ---- production construction: the exact wiring the CLI uses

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
// surface (PIP_SANDBOX_BIN unset, PATH clean), the sandbox-on path fails
// with the named honest error — a *sandboxmcp.BinaryError naming the
// resolution surface and the retired MCP seam, wrapped in ErrSandboxExec —
// and the command never runs through the local shell.
func TestProductionSandboxWiringMissingBinFailsClosed(t *testing.T) {
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default
	t.Setenv(sandboxmcp.BinEnvVar, "")
	t.Setenv("PATH", t.TempDir()) // no sandbox CLI binary on PATH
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
	for _, want := range []string{sandboxmcp.BinEnvVar, "jai-sandbox", "MCP"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing-binary error does not name %q: %v", want, err)
		}
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Error("silent fallback: the command ran through the local shell despite the missing binary")
	}
}

// TestProductionSandboxWiringRunsThroughConfiguredBin pins the production
// execution path end to end: with the declaration on and the resolution env
// PIP_SANDBOX_BIN pointing at the fake jai-sandbox CLI, the exact
// production construction — GatedInnerExecutor, zero-value Bin resolved at
// call time per the documented convention — executes the command through
// the boundary and the sandbox output flows back.
func TestProductionSandboxWiringRunsThroughConfiguredBin(t *testing.T) {
	t.Setenv(SandboxExecEnvVar, "") // unset: the sandbox is the default
	t.Setenv(sandboxmcp.BinEnvVar, "")
	bin, _ := fakeSandboxCLI(t, "success")
	t.Setenv(sandboxmcp.BinEnvVar, bin)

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
// blocks the command before the sandbox executor is reached — the fake CLI
// is never invoked (no captured argv), and the named guard error surfaces.
func TestProductionWiringGuardDenyNeverReachesSandbox(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	bin, capture := fakeSandboxCLI(t, "success")
	t.Setenv(sandboxmcp.BinEnvVar, bin)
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
// sandbox executor — the command crosses the boundary and its output flows
// back.
func TestProductionWiringGuardAllowReachesSandbox(t *testing.T) {
	_, c := fausttest.New(t) // default guard: allow
	bin, capture := fakeSandboxCLI(t, "success")
	t.Setenv(sandboxmcp.BinEnvVar, bin)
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
		t.Errorf("the guard allow did not reach the sandbox executor (no captured argv): %v", statErr)
	}
}
