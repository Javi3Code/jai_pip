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
// path — the opt-out semantics are unchanged by the CLI adaptation. The
// operator-declared image adapter (PIP_SANDBOX_IMAGE → `--image <IMG>` on
// the exec argv, validated fail closed before any spawn) is pinned here
// too, together with the unset-env byte-identical argv (no --image).

import (
	"context"
	"errors"
	"os"
	"os/exec"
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
exit-127) printf '%s\n' '{"exitCode":127,"signal":null,"stdout":"","stderr":"sh: gofmt: not found\n"}'; exit 0 ;;
mount-denied) printf '%s\n' '{"isError":true,"denied":"usage: --mount requires JAI_SANDBOX_MOUNT_ROOTS to include the mount source"}'; exit 2 ;;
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

// resolvedTempDir returns the symlink-resolved real path of dir: the
// footing the executor lands on for the mount source and the guest cwd
// mapping (relative/absolute Dir resolution both end on the same real
// path). macOS temp dirs live under the /var → /private/var symlink, so
// the resolved path differs from the given one.
func resolvedTempDir(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("resolve %q: %v", dir, err)
	}
	return resolved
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
	t.Setenv(SandboxImageEnvVar, "") // hermetic: pin the unset env so an ambient image never rides the argv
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
	t.Setenv(SandboxImageEnvVar, "") // hermetic: pin the unset env so an ambient image never rides the argv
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

// ---- S2: declared attrs are honored across the sandbox boundary ---------

// TestSandboxExecutorHonorsDeclaredCwd pins the cwd honoring (S2): the repo
// root is mounted read-only at the guest /work (`--mount <repo>:/work:ro`
// between the optional --timeout-ms and the `--` terminator, NEVER
// --allow), and the guest wrapper cds into the mapped directory before the
// UNCHANGED guarded command line. The containment rule mirrors
// ShellExecutor (symlink-resolved; ErrCwdEscapesRepo before any spawn).
func TestSandboxExecutorHonorsDeclaredCwd(t *testing.T) {
	t.Setenv(SandboxImageEnvVar, "") // hermetic: pin the unset env so an ambient image never rides the argv
	repo := t.TempDir()
	cases := []struct {
		name     string
		cwd      string
		guestCwd string
	}{
		{"repo root", ".", "/work"},
		{"subdir", "sub", "/work/sub"},
		{"absolute in-repo", filepath.Join(repo, "sub"), "/work/sub"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmdline, marker := markerCmdline(t)
			bin, capture := fakeSandboxCLI(t, "success")
			s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			out, err := s.Execute(context.Background(), cmdline, DeclaredCommand{Cwd: tc.cwd})
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out != "hi\n" {
				t.Errorf("output = %q, want %q", out, "hi\n")
			}
			args := readCapture(t, capture)
			want := []string{"exec", "--mount", resolvedTempDir(t, repo) + ":/work:ro", "--", "sh", "-c",
				"cd '" + tc.guestCwd + "' && " + cmdline}
			if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("argv = %v, want %v", args, want)
			}
			for _, a := range args {
				if a == "--allow" || strings.HasPrefix(a, "--allow=") {
					t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
				}
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("the command ran through the local shell instead of the sandbox")
			}
		})
	}
}

// TestSandboxExecutorHonorsRelativeRepoDir pins the relative-repo-root
// rule (the usual `-repo .` invocation): a relative Dir is resolved to an
// absolute, symlink-resolved path BEFORE mount/containment — the mount
// source is absolute and the declared attrs are honored exactly as with an
// absolute Dir, never the fail-closed ErrMountInvalid of an unresolved
// relative source.
func TestSandboxExecutorHonorsRelativeRepoDir(t *testing.T) {
	t.Setenv(SandboxImageEnvVar, "") // hermetic: pin the unset env so an ambient image never rides the argv
	repo := t.TempDir()
	procCwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("process cwd: %v", err)
	}
	relRepo, err := filepath.Rel(procCwd, repo)
	if err != nil {
		t.Fatalf("relative repo path: %v", err)
	}
	cases := []struct {
		name    string
		dir     string
		wantSrc string
	}{
		{"dot", ".", resolvedTempDir(t, procCwd)},
		{"relative temp dir", relRepo, resolvedTempDir(t, repo)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmdline, marker := markerCmdline(t)
			bin, capture := fakeSandboxCLI(t, "success")
			s := SandboxExecutor{Dir: tc.dir, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			out, err := s.Execute(context.Background(), cmdline, DeclaredCommand{Cwd: "."})
			if err != nil {
				t.Fatalf("Execute with relative Dir %q: %v", tc.dir, err)
			}
			if out != "hi\n" {
				t.Errorf("output = %q, want %q", out, "hi\n")
			}
			args := readCapture(t, capture)
			want := []string{"exec", "--mount", tc.wantSrc + ":/work:ro", "--", "sh", "-c",
				"cd '/work' && " + cmdline}
			if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("argv = %v, want %v", args, want)
			}
			for _, a := range args {
				if a == "--allow" || strings.HasPrefix(a, "--allow=") {
					t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
				}
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("the command ran through the local shell instead of the sandbox")
			}
		})
	}
}

// TestSandboxExecutorHonorsDeclaredEnv pins the env honoring (S2): the
// declared env is exported inside the guest wrapper shell with POSIX-safe
// single-quote escaping (each embedded quote becomes quote, backslash,
// quote, quote) — the value is never injected unquoted and the host shell
// never interpolates it. Cwd and env combine: cd first, then the exports,
// then the unchanged command line.
func TestSandboxExecutorHonorsDeclaredEnv(t *testing.T) {
	t.Setenv(SandboxImageEnvVar, "") // hermetic: pin the unset env so an ambient image never rides the argv
	repo := t.TempDir()
	cases := []struct {
		name    string
		cwd     string
		wrapped string
	}{
		{"cwd default + env", "",
			`cd '/work' && export PIP_TEST='va'\''l ue' && echo hi`},
		{"cwd subdir + env", "sub",
			`cd '/work/sub' && export PIP_TEST='va'\''l ue' && echo hi`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, capture := fakeSandboxCLI(t, "success")
			s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			attrs := DeclaredCommand{Cwd: tc.cwd, Env: map[string]string{"PIP_TEST": "va'l ue"}}
			out, err := s.Execute(context.Background(), "echo hi", attrs)
			if err != nil {
				t.Fatalf("Execute: %v", err)
			}
			if out != "hi\n" {
				t.Errorf("output = %q, want %q", out, "hi\n")
			}
			args := readCapture(t, capture)
			want := []string{"exec", "--mount", resolvedTempDir(t, repo) + ":/work:ro", "--", "sh", "-c", tc.wrapped}
			if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
				t.Errorf("argv = %v, want %v", args, want)
			}
		})
	}
}

// TestSandboxExecutorInvalidEnvKeyFailsClosed pins the env-key rule (S3): a
// declared env key that is not a POSIX identifier (^[A-Za-z_][A-Za-z0-9_]*$)
// fails closed with the named ErrSandboxEnvInvalid BEFORE any spawn — the
// guest wrapper cannot export it honestly.
func TestSandboxExecutorInvalidEnvKeyFailsClosed(t *testing.T) {
	repo := t.TempDir()
	for _, key := range []string{"9BAD", "BAD-KEY", "", "A B", "a.b"} {
		t.Run("key "+key, func(t *testing.T) {
			cmdline, marker := markerCmdline(t)
			bin, capture := fakeSandboxCLI(t, "success")
			s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{Env: map[string]string{key: "v"}})
			if err == nil {
				t.Fatal("invalid env key returned no error")
			}
			if !errors.Is(err, ErrSandboxEnvInvalid) {
				t.Errorf("error does not wrap ErrSandboxEnvInvalid: %v", err)
			}
			if _, statErr := os.Stat(capture); statErr == nil {
				t.Error("the CLI was spawned despite the invalid env key")
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("the command ran despite the invalid env key")
			}
		})
	}
}

// TestSandboxExecutorCwdEscapeFailsClosed pins the containment rule (S2):
// a declared cwd that resolves outside the repo root — relative or
// absolute — fails closed with ErrCwdEscapesRepo BEFORE any sandbox spawn
// (the fake CLI is never invoked), and the command never runs.
func TestSandboxExecutorCwdEscapeFailsClosed(t *testing.T) {
	repo := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside")
	for _, tc := range []struct{ name, cwd string }{
		{"relative escape", ".."},
		{"absolute outside", outside},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmdline, marker := markerCmdline(t)
			bin, capture := fakeSandboxCLI(t, "success")
			s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{Cwd: tc.cwd})
			if err == nil {
				t.Fatal("escaping declared cwd returned no error")
			}
			if !errors.Is(err, ErrCwdEscapesRepo) {
				t.Errorf("error does not wrap ErrCwdEscapesRepo: %v", err)
			}
			if _, statErr := os.Stat(capture); statErr == nil {
				t.Error("the CLI was spawned despite the escaping declared cwd (the escape must be caught BEFORE any sandbox spawn)")
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("the command ran despite the escaping declared cwd")
			}
		})
	}
}

// TestSandboxExecutorMissingRepoDirFailsClosed pins the mount precondition
// (S3): a declared cwd/env that requires the repo-root mount fails closed
// with the named ErrSandboxRepoDirMissing when the executor has no existing
// repo root directory — never a spawn, never a host-shell fallback.
func TestSandboxExecutorMissingRepoDirFailsClosed(t *testing.T) {
	notDir := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(notDir, []byte("x"), 0o644); err != nil {
		t.Fatalf("write not-a-directory fixture: %v", err)
	}
	for _, tc := range []struct{ name, dir string }{
		{"missing dir", filepath.Join(t.TempDir(), "no-such-repo")},
		{"empty dir", ""},
		{"not a directory", notDir},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmdline, marker := markerCmdline(t)
			bin, capture := fakeSandboxCLI(t, "success")
			s := SandboxExecutor{Dir: tc.dir, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{Cwd: "."})
			if err == nil {
				t.Fatal("missing repo dir returned no error")
			}
			if !errors.Is(err, ErrSandboxRepoDirMissing) {
				t.Errorf("error does not wrap ErrSandboxRepoDirMissing: %v", err)
			}
			if _, statErr := os.Stat(capture); statErr == nil {
				t.Error("the CLI was spawned despite the missing repo dir")
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("the command ran despite the missing repo dir")
			}
		})
	}
}

// TestSandboxExecutorMountDenialSurfacesHonest pins the CLI mount-denial
// rule (S3): when the sandbox CLI denies the mount (usage exit 2), the
// denial text — naming the JAI_SANDBOX_MOUNT_ROOTS owner action — surfaces
// verbatim inside the named ErrSandboxExec error; never hidden, never a
// fallback to the host shell.
func TestSandboxExecutorMountDenialSurfacesHonest(t *testing.T) {
	repo := t.TempDir()
	bin, _ := fakeSandboxCLI(t, "mount-denied")
	s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
	_, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("mount denial returned no error")
	}
	if !errors.Is(err, ErrSandboxExec) {
		t.Errorf("error does not wrap ErrSandboxExec: %v", err)
	}
	for _, want := range []string{"usage", "JAI_SANDBOX_MOUNT_ROOTS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q (the owner action must be visible): %v", want, err)
		}
	}
}

// TestSandboxExecutorGuestNonZeroExitIncludesStderr pins the honest guest
// exit rule (S3): a non-zero GUEST exit carries the guest code AND its
// stderr detail — the missing-toolchain truth (a bare alpine guest has no
// gofmt: exit 127, `sh: gofmt: not found`) is visible and actionable, never
// hidden, never a fake success.
func TestSandboxExecutorGuestNonZeroExitIncludesStderr(t *testing.T) {
	bin, _ := fakeSandboxCLI(t, "exit-127")
	s := SandboxExecutor{Dir: t.TempDir(), Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
	out, err := s.Execute(context.Background(), "gofmt -l .", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("guest 127 exit returned no error")
	}
	if !strings.Contains(err.Error(), "127") {
		t.Errorf("error does not name the guest exit code: %v", err)
	}
	if !strings.Contains(err.Error(), "sh: gofmt: not found") {
		t.Errorf("error does not carry the guest stderr detail (the missing toolchain must be visible): %v", err)
	}
	if out != "sh: gofmt: not found\n" {
		t.Errorf("output = %q, want the guest stderr", out)
	}
}

// TestGatedSandboxGuardDenyBlocksWithDeclaredAttrs pins the PDP ordering
// with declared attrs: a faust guard deny blocks the command BEFORE the
// sandbox executor is reached — the mount/wrapper path is never built and
// the fake CLI is never invoked (no captured argv).
func TestGatedSandboxGuardDenyBlocksWithDeclaredAttrs(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	repo := t.TempDir()
	bin, capture := fakeSandboxCLI(t, "success")
	gx := GatedExecutor{
		Guard: FaustGuard{Client: c, Dir: repo},
		Inner: SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}},
	}
	_, err := gx.Execute(context.Background(), "echo hi", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("Execute on guard deny with declared attrs: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "guard denied") {
		t.Errorf("error does not name the guard deny: %v", err)
	}
	if _, statErr := os.Stat(capture); statErr == nil {
		t.Error("the sandbox CLI was invoked despite the guard deny (capture file written)")
	}
}

// ---- S2: the operator-declared image adapter (PIP_SANDBOX_IMAGE) ---------

// TestSandboxExecutorImageEnvPassedThrough pins the image adapter (S2): the
// operator-declared env PIP_SANDBOX_IMAGE rides as `--image <IMG>` on the
// exec argv — deterministically after the optional --timeout-ms and before
// the --mount pairs and the `--` terminator — for sandbox runs WITH and
// WITHOUT declared attrs, NEVER --allow (deny-by-default egress: an image
// is a guest-environment surface, never an egress-policy surface). The
// value is the operator's declaration, passed verbatim: never fabricated,
// never rewritten.
func TestSandboxExecutorImageEnvPassedThrough(t *testing.T) {
	t.Setenv(SandboxImageEnvVar, "golang:1.27")

	t.Run("without declared attrs", func(t *testing.T) {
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
		want := []string{"exec", "--image", "golang:1.27", "--", "sh", "-c", "echo hi"}
		if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("argv = %v, want %v", args, want)
		}
		for _, a := range args {
			if a == "--allow" || strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
				t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
			}
		}
	})

	t.Run("with declared attrs (timeout + mount)", func(t *testing.T) {
		repo := t.TempDir()
		bin, capture := fakeSandboxCLI(t, "success")
		s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
		attrs := DeclaredCommand{Cwd: ".", TimeoutS: 3}
		if _, err := s.Execute(context.Background(), "echo hi", attrs); err != nil {
			t.Fatalf("Execute: %v", err)
		}
		args := readCapture(t, capture)
		want := []string{"exec", "--timeout-ms", "3000", "--image", "golang:1.27",
			"--mount", resolvedTempDir(t, repo) + ":/work:ro",
			"--", "sh", "-c", "cd '/work' && echo hi"}
		if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
			t.Errorf("argv = %v, want %v", args, want)
		}
		for _, a := range args {
			if a == "--allow" || strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
				t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
			}
		}
	})
}

// TestSandboxExecutorInvalidImageEnvFailsClosed pins the image adapter's
// fail-closed validation (S2): an invalid PIP_SANDBOX_IMAGE declaration —
// whitespace, control characters, or a leading '-' (a leading '-' would let
// the value be parsed as a CLI flag) — fails closed with the named
// ErrSandboxImageInvalid error BEFORE any spawn: the fake CLI is never
// invoked (no captured argv) and the command never runs through the local
// shell (no marker). The check holds on both exec paths (plain and
// declared attrs).
func TestSandboxExecutorInvalidImageEnvFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{"whitespace", "golang:1.27 extra"},
		{"leading whitespace", " golang:1.27"},
		{"newline control char", "golang:1.27\n"},
		{"tab control char", "golang:1.27\t"},
		{"leading dash", "--allow"},
		{"leading minus", "-image"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(SandboxImageEnvVar, tc.value)
			cmdline, marker := markerCmdline(t)
			bin, capture := fakeSandboxCLI(t, "success") // would answer fine; must never be reached
			s := SandboxExecutor{Dir: t.TempDir(), Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
			// Declared attrs ride too: the validation must precede ANY spawn,
			// on both the plain and the attrs path.
			_, err := s.Execute(context.Background(), cmdline, DeclaredCommand{Cwd: "."})
			if err == nil {
				t.Fatal("invalid image env returned no error")
			}
			if !errors.Is(err, ErrSandboxImageInvalid) {
				t.Errorf("error does not wrap ErrSandboxImageInvalid: %v", err)
			}
			if !errors.Is(err, sandboxmcp.ErrImageInvalid) {
				t.Errorf("error does not wrap the named sandboxmcp.ErrImageInvalid: %v", err)
			}
			if !strings.Contains(err.Error(), SandboxImageEnvVar) {
				t.Errorf("error does not name %s: %v", SandboxImageEnvVar, err)
			}
			if _, statErr := os.Stat(capture); statErr == nil {
				t.Error("the CLI was spawned despite the invalid image env")
			}
			if _, statErr := os.Stat(marker); statErr == nil {
				t.Error("silent fallback: the command ran through the local shell despite the invalid image env")
			}
		})
	}
}

// TestSandboxExecutorUnsetImageEnvKeepsArgv pins the PRESERVE rule of the
// image adapter (S2): with PIP_SANDBOX_IMAGE unset, the sandbox exec argv
// carries NO --image at all — byte-identical to the pre-adapter plain
// invocation (the CLI default image applies). Image selection is
// operator-owned: never fabricated, never passed unless declared.
func TestSandboxExecutorUnsetImageEnvKeepsArgv(t *testing.T) {
	t.Setenv(SandboxImageEnvVar, "") // unset: the CLI default image applies
	bin, capture := fakeSandboxCLI(t, "success")
	repo := t.TempDir()
	s := SandboxExecutor{Dir: repo, Client: &sandboxmcp.Client{Bin: bin, Timeout: 15 * time.Second}}
	if _, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{Cwd: "."}); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	args := readCapture(t, capture)
	for _, a := range args {
		if a == "--image" || strings.HasPrefix(a, "--image=") {
			t.Errorf("argv carries --image with the image env unset (never fabricate an image): %v", args)
		}
	}
	want := []string{"exec", "--mount", resolvedTempDir(t, repo) + ":/work:ro", "--", "sh", "-c", "cd '/work' && echo hi"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v (unset image env must be byte-identical to the plain argv)", args, want)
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

// ---- opt-in real-boundary probes (the verified alpine guest) ------------

// realBoundarySandbox resolves the real-boundary prerequisites and SKIPS
// CLEANLY when any is absent: the jai-sandbox CLI (PIP_SANDBOX_BIN or PATH),
// the msb microsandbox CLI, and the owner-configured JAI_SANDBOX_MOUNT_ROOTS
// (mounting is disabled without it — the CLI denies with a usage message
// naming it). A consumer skips cleanly when the boundary is absent; PIP
// never fakes isolation.
func realBoundarySandbox(t *testing.T) *sandboxmcp.Client {
	t.Helper()
	bin := os.Getenv(sandboxmcp.BinEnvVar)
	if bin == "" {
		if p, err := exec.LookPath("jai-sandbox"); err == nil {
			bin = p
		}
	}
	if bin == "" {
		t.Skipf("set %s (or put jai-sandbox on PATH) to the built CLI binary to run the real-boundary test", sandboxmcp.BinEnvVar)
	}
	if _, err := exec.LookPath("msb"); err != nil {
		t.Skip("msb not on PATH: the real boundary requires the microsandbox CLI")
	}
	if os.Getenv("JAI_SANDBOX_MOUNT_ROOTS") == "" {
		t.Skip("JAI_SANDBOX_MOUNT_ROOTS not configured: the owner must allow the mount source for real-boundary mount tests")
	}
	return &sandboxmcp.Client{Bin: bin, Timeout: 5 * time.Minute}
}

// realBoundaryRepoRoot returns this repository's root (tests run in
// internal/agent): the owner-configured JAI_SANDBOX_MOUNT_ROOTS must allow
// it (or its parent) for the mounted probes to run.
func realBoundaryRepoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

// realBoundaryMountRootsDenial reports whether err carries the boundary's
// mount-roots allowlist condition: a boundary-CONFIGURATION fact (the owner
// must allow the mount source), not a regression — the real-boundary probes
// skip honestly with it instead of hard-failing. The CLI's denial wording
// is not the literal env name: the verified text is "msb: mount source is
// outside the configured mount roots" (a usage error, exit 2), so the check
// matches the denial wording case-insensitively ("mount roots" /
// "mount_roots", which covers JAI_SANDBOX_MOUNT_ROOTS) plus the deny
// verdict itself (ErrSandboxDenied).
func realBoundaryMountRootsDenial(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrSandboxDenied) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "mount roots") || strings.Contains(msg, "mount_roots")
}

// TestRealBoundaryMountedRepoVisibleInGuest is the opt-in mounted probe:
// with the real boundary available and the mount roots configured, the
// read-only mounted repo is visible in the guest — the executor honoring a
// declared cwd runs a guest-available command (cat /work/go.mod via the
// mapped directory) and its output flows back. It SKIPS CLEANLY when the
// boundary or the mount roots are absent, and skips honestly (with the
// denial text) when the configured roots do not allow this repo.
func TestRealBoundaryMountedRepoVisibleInGuest(t *testing.T) {
	client := realBoundarySandbox(t)
	root := realBoundaryRepoRoot(t)
	s := SandboxExecutor{Dir: root, Client: client}
	out, err := s.Execute(context.Background(), "cat go.mod", DeclaredCommand{Cwd: "."})
	if err != nil {
		// A mount-roots denial is a boundary-configuration fact, not a
		// regression: skip honestly with the denial text (the owner action
		// it names stays visible).
		if realBoundaryMountRootsDenial(err) {
			t.Skipf("mount roots do not allow %q: %v", root, err)
		}
		t.Fatalf("real-boundary mounted exec failed: %v", err)
	}
	if !strings.Contains(out, "module") {
		t.Errorf("stdout = %q, want it to carry the go.mod module line (the read-only mounted repo must be visible in the guest)", out)
	}
}

// TestRealBoundaryMissingToolchainHonest127 is the opt-in toolchain probe:
// the verified jai-sandbox guest is a fresh alpine image WITHOUT a Go
// toolchain — a declared `gofmt -l .` must return the honest guest exit
// 127 with its stderr detail (sh: gofmt: not found) surfaced by the
// executor, never hidden and never a fake success. It SKIPS CLEANLY under
// the same conditions as TestRealBoundaryMountedRepoVisibleInGuest.
func TestRealBoundaryMissingToolchainHonest127(t *testing.T) {
	// Pin the UNSET image: the probe's premise is the DEFAULT guest image
	// (a fresh alpine WITHOUT a Go toolchain). With the operator-declared
	// PIP_SANDBOX_IMAGE adapter live, an ambient declaration would supply
	// the toolchain and change the premise — the probe must pin unset to
	// keep proving the honest 127 of the default image.
	t.Setenv(SandboxImageEnvVar, "")
	client := realBoundarySandbox(t)
	root := realBoundaryRepoRoot(t)
	s := SandboxExecutor{Dir: root, Client: client}
	_, err := s.Execute(context.Background(), "gofmt -l .", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("expected the honest guest failure (exit 127, missing gofmt), got success")
	}
	if realBoundaryMountRootsDenial(err) {
		t.Skipf("mount roots do not allow %q: %v", root, err)
	}
	if !strings.Contains(err.Error(), "127") {
		t.Errorf("error does not name the guest exit code 127: %v", err)
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("error does not carry the guest stderr detail (missing toolchain): %v", err)
	}
}

// TestRealBoundaryDeclaredImageToolchainSucceeds is the opt-in gap-closure
// probe (S2+S3): with the real boundary available, the owner-configured
// mount roots AND an operator-declared PIP_SANDBOX_IMAGE, a declared
// toolchain command (`gofmt -l .`) runs through the executor inside the
// guest over the read-only mounted repo and SUCCEEDS honestly — the
// declared image supplies the toolchain the default alpine guest lacks
// (the bare guest fails the same command 127, pinned by
// TestRealBoundaryMissingToolchainHonest127). It SKIPS CLEANLY when the
// image env or any boundary prerequisite is absent — PIP never fakes the
// boundary.
func TestRealBoundaryDeclaredImageToolchainSucceeds(t *testing.T) {
	if os.Getenv(SandboxImageEnvVar) == "" {
		t.Skipf("set %s (e.g. golang:1.27) to run the declared-image real-boundary probe", SandboxImageEnvVar)
	}
	client := realBoundarySandbox(t)
	root := realBoundaryRepoRoot(t)
	s := SandboxExecutor{Dir: root, Client: client}
	start := time.Now()
	_, err := s.Execute(context.Background(), "gofmt -l .", DeclaredCommand{Cwd: "."})
	if err != nil {
		// A mount-roots denial is a boundary-configuration fact, not a
		// regression: skip honestly with the denial text (the owner action
		// it names stays visible).
		if realBoundaryMountRootsDenial(err) {
			t.Skipf("mount roots do not allow %q: %v", root, err)
		}
		t.Fatalf("real-boundary declared-image exec failed after %v: %v", time.Since(start), err)
	}
	// Success is the proof: gofmt ran in the guest (exit 0) over the
	// read-only mounted repo — the declared image closed the toolchain gap.
	// (gofmt -l lists unformatted files and still exits 0, so the output
	// content is not part of the assertion.)
}

// TestRealBoundaryDeclaredImageGuestReadOnly is the opt-in read-only
// invariant probe: with the declared image and the read-only repo mount, a
// write attempt into the guest /work fails honestly — the guest stderr
// carries the read-only denial ("Read-only file system", verified guest
// exit 1) and the host repo is untouched (no probe file). On an UNEXPECTED
// success the probe file would remain in the host repo as evidence and the
// test fails loudly. It SKIPS CLEANLY when the image env or the boundary
// prerequisites are absent.
func TestRealBoundaryDeclaredImageGuestReadOnly(t *testing.T) {
	if os.Getenv(SandboxImageEnvVar) == "" {
		t.Skipf("set %s (e.g. golang:1.27) to run the declared-image real-boundary probes", SandboxImageEnvVar)
	}
	client := realBoundarySandbox(t)
	root := realBoundaryRepoRoot(t)
	s := SandboxExecutor{Dir: root, Client: client}
	_, err := s.Execute(context.Background(), "touch /work/probe-write", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("write into the read-only /work mount unexpectedly succeeded: the read-only invariant is broken")
	}
	if realBoundaryMountRootsDenial(err) {
		t.Skipf("mount roots do not allow %q: %v", root, err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "read-only file system") {
		t.Errorf("error does not carry the guest read-only denial (expected \"Read-only file system\"): %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "probe-write")); statErr == nil {
		t.Error("the probe file exists in the host repo: the mount was not read-only")
	}
}

// TestRealBoundaryDeclaredImageEgressDenied is the opt-in deny-by-default
// egress probe: with the declared image, a host lookup inside the guest is
// DENIED — the guest command fails and the executor reports the guest exit
// honestly (never a fake success, never a resolved address) — while
// guest-local name resolution still works (getent hosts localhost via
// /etc/hosts, verified in golang:1.27): the denial is egress-specific, not
// a broken guest. It SKIPS CLEANLY when the image env or the boundary
// prerequisites are absent.
func TestRealBoundaryDeclaredImageEgressDenied(t *testing.T) {
	if os.Getenv(SandboxImageEnvVar) == "" {
		t.Skipf("set %s (e.g. golang:1.27) to run the declared-image real-boundary probes", SandboxImageEnvVar)
	}
	client := realBoundarySandbox(t)
	root := realBoundaryRepoRoot(t)
	s := SandboxExecutor{Dir: root, Client: client}
	// Sanity first: guest-local name resolution works (no egress needed) —
	// a failure here would be a broken guest, not the egress denial.
	localOut, err := s.Execute(context.Background(), "getent hosts localhost", DeclaredCommand{Cwd: "."})
	if err != nil {
		if realBoundaryMountRootsDenial(err) {
			t.Skipf("mount roots do not allow %q: %v", root, err)
		}
		t.Fatalf("guest-local name resolution unexpectedly failed: %v", err)
	}
	if !strings.Contains(localOut, "localhost") {
		t.Errorf("localhost resolution output = %q, want it to carry the localhost entry", localOut)
	}
	// Deny-by-default egress: the host lookup is denied inside the guest —
	// verified in golang:1.27 the lookup fails instantly (guest exit 2,
	// getent's error exit) with the nameserver configured but unreachable.
	_, err = s.Execute(context.Background(), "getent hosts example.com", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("external host lookup succeeded inside the guest: deny-by-default egress is broken")
	}
	if realBoundaryMountRootsDenial(err) {
		t.Skipf("mount roots do not allow %q: %v", root, err)
	}
	if !strings.Contains(err.Error(), "exited with code") {
		t.Errorf("error does not report the guest exit failure (the honest non-zero guest exit): %v", err)
	}
}

// TestRealBoundaryInvalidImageFailsClosedPreSpawn is the opt-in
// real-boundary variant of the invalid-image pin: even with the real
// boundary resolvable (binary + msb + mount roots), an invalid image
// declaration fails closed BEFORE any spawn — the named
// ErrSandboxImageInvalid error (wrapping the client's named
// ErrImageInvalid) surfaces, and the failure never comes from the exec
// path (ErrSandboxExec), which would mean a spawn happened. The ambient
// PIP_SANDBOX_IMAGE is deliberately overridden by the invalid declaration:
// the probe tests the declaration itself, not the operator's. It SKIPS
// CLEANLY when the boundary prerequisites are absent.
func TestRealBoundaryInvalidImageFailsClosedPreSpawn(t *testing.T) {
	client := realBoundarySandbox(t)
	t.Setenv(SandboxImageEnvVar, "golang:1.27 extra") // invalid: whitespace
	s := SandboxExecutor{Dir: realBoundaryRepoRoot(t), Client: client}
	_, err := s.Execute(context.Background(), "echo hi", DeclaredCommand{Cwd: "."})
	if err == nil {
		t.Fatal("invalid image declaration returned no error")
	}
	if !errors.Is(err, ErrSandboxImageInvalid) {
		t.Errorf("error does not wrap ErrSandboxImageInvalid: %v", err)
	}
	if !errors.Is(err, sandboxmcp.ErrImageInvalid) {
		t.Errorf("error does not wrap the named sandboxmcp.ErrImageInvalid: %v", err)
	}
	if errors.Is(err, ErrSandboxExec) {
		t.Errorf("the failure came from the exec path (ErrSandboxExec): a spawn happened despite the invalid declaration: %v", err)
	}
}

// TestRealBoundaryEnvValuePassedLiterally is the opt-in injection-safety
// probe (verifier-recommended durable pin): a declared env VALUE crosses
// the boundary LITERALLY even when it carries shell metacharacters — the
// guest output equals the declared value exactly, and the embedded command
// text inside the value is NOT executed. This pins the wrapper's POSIX
// single-quote escaping against the REAL boundary, not only the hermetic
// argv shape. Test-first nuance: regression pin on verified behavior —
// there is no meaningful RED (the quoting landed and was verified hermeti-
// cally); non-vacuity is evident from the literal-vs-executed assertion:
// broken quoting would change the guest output (an executed `echo`
// produces a standalone INJECTED line and truncates the literal value),
// so the exact-equality + standalone-line assertions fail on any regression.
// It SKIPS CLEANLY under the same conditions as the other real-boundary
// probes (binary, msb, mount roots).
func TestRealBoundaryEnvValuePassedLiterally(t *testing.T) {
	client := realBoundarySandbox(t)
	root := realBoundaryRepoRoot(t)
	s := SandboxExecutor{Dir: root, Client: client}
	value := "va'l; echo INJECTED"
	out, err := s.Execute(context.Background(), `printf '%s' "$PIP_PROBE"`,
		DeclaredCommand{Cwd: ".", Env: map[string]string{"PIP_PROBE": value}})
	if err != nil {
		// A mount-roots denial is a boundary-configuration fact, not a
		// regression: skip honestly with the denial text.
		if realBoundaryMountRootsDenial(err) {
			t.Skipf("mount roots do not allow %q: %v", root, err)
		}
		t.Fatalf("real-boundary env probe failed: %v", err)
	}
	if out != value {
		t.Errorf("guest output = %q, want the literal declared value %q exactly (the value must not be shell-interpreted)", out, value)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == "INJECTED" {
			t.Errorf("the embedded command was executed by the guest (standalone INJECTED line): %q", out)
		}
	}
}
