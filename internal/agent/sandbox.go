package agent

// Isolated execution: the opt-out switch and the sandbox executor that
// runs every guarded command line through the jai_sandbox CLI boundary
// (internal/sandboxmcp, the `jai-sandbox exec` CLI — the MCP stdio surface
// was retired by the sibling) instead of the local shell. Isolated
// execution is the DEFAULT: every command the gated loop executes runs
// sandboxed unless the owner explicitly opts out. The faust guard remains
// the PDP and runs first (GatedExecutor); the sandbox adds isolation at the
// PEP. Fail-closed everywhere: any sandbox failure is a named error, never
// a silent fallback to the local shell.

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/Javi3Code/jai_pip/internal/sandboxmcp"
)

// SandboxExecEnvVar is the explicit opt-out switch for isolated execution:
// the sandbox is the DEFAULT. Unset (or "1") enables the jai-sandbox CLI
// boundary for every command line the gated loop executes; "0" or "off"
// disables it explicitly (the local shell executor); any other value is a
// named configuration error (ErrSandboxExecConfig) surfaced to the caller —
// never a silent fallback to the local shell.
const SandboxExecEnvVar = "PIP_EXEC_SANDBOX"

// ErrSandboxExecConfig is the named configuration error for an invalid
// PIP_EXEC_SANDBOX value: the switch accepts unset or "1" (sandbox on, the
// default), "0" or "off" (explicitly off), and nothing else. An invalid
// value fails the wiring honestly — PIP never guesses the owner's intent
// and never silently falls back to the local shell.
var ErrSandboxExecConfig = errors.New("invalid PIP_EXEC_SANDBOX configuration")

// SandboxExecEnabled reports whether isolated execution is enabled by the
// PIP_EXEC_SANDBOX opt-out switch: unset or "1" → true (the sandbox runs by
// default), "0" or "off" → false (explicitly disabled), any other value →
// false plus the named ErrSandboxExecConfig error (the value is named in
// the error; the caller must surface it, never fall back silently).
func SandboxExecEnabled() (bool, error) {
	switch v := os.Getenv(SandboxExecEnvVar); v {
	case "", "1":
		return true, nil
	case "0", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%w: %s=%q is not a valid value (accepted: unset or %q to enable the sandbox — the default — or %q / %q to disable it explicitly); refusing to guess, and never a silent fallback to the local shell",
			ErrSandboxExecConfig, SandboxExecEnvVar, v, "1", "0", "off")
	}
}

// The named fail-closed errors of the sandbox exec path.
var (
	// ErrSandboxExec is the named error for every sandbox execution
	// failure: CLI invocation failure, missing binary, timeout, malformed
	// result, usage error, abnormal CLI exit. It never falls back to the
	// local shell.
	ErrSandboxExec = errors.New("sandbox execution failed")
	// ErrSandboxDenied is the named error for the boundary's fail-closed
	// deny verdict (exit 1 {isError:true, denied}) — a verdict, not a
	// transport error: the command is blocked, never executed.
	ErrSandboxDenied = errors.New("sandbox denied the command")
	// ErrSandboxAttrsUnsupported is the named error for a declared
	// command carrying cwd/env attributes across the sandbox boundary:
	// the jai-sandbox CLI exec surface carries only the command argv and
	// the guest timeout, so the attributes cannot be honored. The command
	// does not run — silently dropping a declared cwd or env would
	// execute it in the wrong place, so the boundary fails closed.
	ErrSandboxAttrsUnsupported = errors.New("sandbox execution cannot honor declared cwd/env attributes")
)

// SandboxExecutor executes a command line through the jai_sandbox CLI
// boundary: one isolated exec per command, fail-closed. It is the inner
// executor of the gated production wiring by DEFAULT (isolated execution is
// on unless PIP_EXEC_SANDBOX=0/off opts out); the faust guard verdict still
// precedes every command (GatedExecutor), unchanged.
type SandboxExecutor struct {
	// Client is the jai_sandbox CLI boundary client (`jai-sandbox exec`).
	// A nil client fails
	// closed with a named error — never a fallback to the local shell.
	Client *sandboxmcp.Client
}

// Execute implements Executor: the command line runs as one isolated exec
// through the sandbox boundary (`jai-sandbox exec -- sh -c <cmdline>`). The
// declared timeout_s rides as the guest --timeout-ms; declared cwd/env
// attributes are rejected fail-closed (ErrSandboxAttrsUnsupported) because
// the CLI surface cannot carry them.
func (s SandboxExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("%w: sandbox executor has no client: the command does not run (fail closed, never a local-shell fallback)", ErrSandboxExec)
	}
	if attrs.Cwd != "" || len(attrs.Env) > 0 {
		// The jai-sandbox CLI exec surface carries only the command argv
		// and the guest timeout: a declared cwd or env cannot be honored
		// across the boundary. Silently dropping them would execute the
		// command in the wrong place with the wrong environment, so the
		// boundary fails closed with a named error.
		return "", fmt.Errorf("%w: declared cwd %q / env %v cannot be honored across the sandbox boundary; the command does not run (fail closed)",
			ErrSandboxAttrsUnsupported, attrs.Cwd, attrs.Env)
	}
	// Declared timeout_s rides as the guest timeout (--timeout-ms); zero
	// means the CLI default applies (the client's session timeout bounds
	// the CLI invocation itself).
	var timeoutMs int
	if attrs.TimeoutS > 0 {
		timeoutMs = attrs.TimeoutS * 1000
	}
	// The command line runs as one isolated exec: sh -c preserves the
	// command line's shell semantics inside the sandbox, exactly as the
	// local executor runs it through the system shell.
	outcome, err := s.Client.Exec(ctx, []string{"sh", "-c", cmdline}, timeoutMs)
	if err != nil {
		// CLI failure, missing binary, timeout, malformed result, usage
		// error, abnormal exit: the named fail-closed error. Never a
		// silent fallback to the local shell.
		return "", fmt.Errorf("%w: %q: %w", ErrSandboxExec, cmdline, err)
	}
	switch outcome.Kind {
	case sandboxmcp.KindDenied:
		// The boundary's fail-closed deny verdict: a verdict, not a
		// transport error — the command is blocked, never executed.
		return "", fmt.Errorf("%w %q: %s", ErrSandboxDenied, cmdline, outcome.Denied)
	case sandboxmcp.KindSuccess:
		res := outcome.Result
		output := res.Stdout + res.Stderr
		if len(output) > maxCommandOutputBytes {
			return "", fmt.Errorf("%q: %w (%d bytes)", cmdline, ErrCommandOutputBound, maxCommandOutputBytes)
		}
		if res.Signal != nil {
			return output, fmt.Errorf("%q: sandbox exec killed by signal %d", cmdline, *res.Signal)
		}
		if res.ExitCode == nil {
			return output, fmt.Errorf("%q: sandbox exec exit status unknown", cmdline)
		}
		if *res.ExitCode != 0 {
			// A non-zero exit code is data inside a well-formed
			// success result — but at the executor seam it is a failed
			// command, named honestly with its output.
			return output, fmt.Errorf("%q: sandbox exec exited with code %d", cmdline, *res.ExitCode)
		}
		return output, nil
	default:
		// An unknown outcome kind is a malformed boundary result: fail
		// closed, never a success.
		return "", fmt.Errorf("%w: %q: unknown sandbox outcome kind %v (fail closed)", ErrSandboxExec, cmdline, outcome.Kind)
	}
}

// GatedInnerExecutor returns the inner executor of the gated production
// wiring: the sandbox executor by DEFAULT (isolated execution is on unless
// the owner opts out), and the local shell executor only on the explicit
// opt-out (env PIP_EXEC_SANDBOX=0 or "off"). An invalid PIP_EXEC_SANDBOX
// value is the named configuration error (ErrSandboxExecConfig) — surfaced
// to the caller here, at wiring time, before any command runs; PIP never
// guesses and never silently falls back to the local shell. The faust guard
// gate wraps whichever executor is returned — the guard verdict always
// precedes execution.
//
// The sandbox construction is explicit and pinned (advisory A7): the
// session bound is set explicitly to the documented DefaultTimeout, so
// the timeout guarantee never rests on an unpinned zero value. Bin is
// deliberately left empty: the client resolves it at call time per the
// documented convention (Bin → PIP_SANDBOX_BIN → PATH jai-sandbox), and an
// unresolvable binary is an honest fail-closed *sandboxmcp.BinaryError
// naming the resolution surface and the retired MCP seam — never a silent
// fallback to the local shell. Both guarantees are pinned by the
// TestProductionSandboxWiring* tests in sandbox_test.go, which exercise
// this exact construction (the wiring cmd/pip uses), not injected
// fully-configured clients.
func GatedInnerExecutor(dir string) (Executor, error) {
	enabled, err := SandboxExecEnabled()
	if err != nil {
		return nil, err
	}
	if enabled {
		return SandboxExecutor{Client: &sandboxmcp.Client{Timeout: sandboxmcp.DefaultTimeout}}, nil
	}
	return ShellExecutor{Dir: dir}, nil
}
