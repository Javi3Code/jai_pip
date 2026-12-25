package agent

// Isolated execution: the declaration switch and the sandbox executor that
// runs every guarded command line through the jai_sandbox MCP boundary
// (internal/sandboxmcp) instead of the local shell. The faust guard remains
// the PDP and runs first (GatedExecutor); the sandbox adds isolation at the
// PEP. Fail-closed everywhere: any sandbox failure is a named error, never a
// silent fallback to the local shell.

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/Javi3Code/jai_pip/internal/sandboxmcp"
)

// SandboxExecEnvVar is the declaration switch for isolated execution: when
// set to "1", every command line the gated loop executes runs through the
// jai_sandbox MCP boundary instead of the local shell. Unset (or any other
// value) keeps the default local shell executor — byte-identical behavior.
const SandboxExecEnvVar = "PIP_EXEC_SANDBOX"

// SandboxExecDeclared reports whether isolated execution is declared on:
// env PIP_EXEC_SANDBOX=1.
func SandboxExecDeclared() bool {
	return os.Getenv(SandboxExecEnvVar) == "1"
}

// The named fail-closed errors of the sandbox exec path.
var (
	// ErrSandboxExec is the named error for every sandbox execution
	// failure: transport error, missing binary, timeout, malformed
	// response, abnormal server exit. It never falls back to the local
	// shell.
	ErrSandboxExec = errors.New("sandbox execution failed")
	// ErrSandboxDenied is the named error for the sandbox server's
	// fail-closed deny verdict {isError:true, denied} — a verdict, not a
	// transport error: the command is blocked, never executed.
	ErrSandboxDenied = errors.New("sandbox denied the command")
	// ErrSandboxAttrsUnsupported is the named error for a declared
	// command carrying cwd/env attributes across the sandbox boundary:
	// the sandbox_exec wire surface carries only command and timeoutMs,
	// so the attributes cannot be honored. The command does not run —
	// silently dropping a declared cwd or env would execute it in the
	// wrong place, so the boundary fails closed.
	ErrSandboxAttrsUnsupported = errors.New("sandbox execution cannot honor declared cwd/env attributes")
)

// SandboxExecutor executes a command line through the jai_sandbox MCP
// boundary: one isolated exec per command, fail-closed. It is the inner
// executor of the gated production wiring when isolated execution is
// declared on (PIP_EXEC_SANDBOX=1); the faust guard verdict still precedes
// every command (GatedExecutor), unchanged.
type SandboxExecutor struct {
	// Client is the jai_sandbox MCP boundary client. A nil client fails
	// closed with a named error — never a fallback to the local shell.
	Client *sandboxmcp.Client
}

// Execute implements Executor: the command line runs as one isolated exec
// through the sandbox boundary. Declared timeout_s rides as the guest
// timeoutMs; declared cwd/env attributes are rejected fail-closed
// (ErrSandboxAttrsUnsupported) because the wire surface cannot carry them.
func (s SandboxExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("%w: sandbox executor has no client: the command does not run (fail closed, never a local-shell fallback)", ErrSandboxExec)
	}
	if attrs.Cwd != "" || len(attrs.Env) > 0 {
		// The sandbox_exec wire surface carries only command and
		// timeoutMs: a declared cwd or env cannot be honored across the
		// boundary. Silently dropping them would execute the command in
		// the wrong place with the wrong environment, so the boundary
		// fails closed with a named error.
		return "", fmt.Errorf("%w: declared cwd %q / env %v cannot be honored across the sandbox boundary; the command does not run (fail closed)",
			ErrSandboxAttrsUnsupported, attrs.Cwd, attrs.Env)
	}
	// Declared timeout_s rides as the guest timeout; zero means the
	// server default applies (the client's session timeout bounds the
	// MCP session itself).
	var timeoutMs int
	if attrs.TimeoutS > 0 {
		timeoutMs = attrs.TimeoutS * 1000
	}
	// The command line runs as one isolated exec: sh -c preserves the
	// command line's shell semantics inside the sandbox, exactly as the
	// local executor runs it through the system shell.
	outcome, err := s.Client.Exec(ctx, []string{"sh", "-c", cmdline}, timeoutMs)
	if err != nil {
		// Transport error, missing binary, timeout, malformed response,
		// abnormal server exit: the named fail-closed error. Never a
		// silent fallback to the local shell.
		return "", fmt.Errorf("%w: %q: %w", ErrSandboxExec, cmdline, err)
	}
	switch outcome.Kind {
	case sandboxmcp.KindDenied:
		// The server's fail-closed deny verdict: a verdict, not a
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
// wiring: the local shell executor by default (byte-identical to the
// behavior before isolated execution existed), and the sandbox executor
// when isolated execution is declared on (env PIP_EXEC_SANDBOX=1). The
// faust guard gate wraps whichever executor is returned — the guard
// verdict always precedes execution.
//
// The sandbox construction is explicit and pinned (advisory A7): the
// session bound is set explicitly to the documented DefaultTimeout, so
// the timeout guarantee never rests on an unpinned zero value. Bin is
// deliberately left empty: the client resolves it at call time per the
// documented convention (PIP_SANDBOX_MCP_BIN → JAI_SANDBOX_MCP_BIN →
// PATH), and an unresolvable binary is an honest fail-closed
// *sandboxmcp.BinaryError naming the resolution surface — never a silent
// fallback to the local shell. Both guarantees are pinned by the
// TestProductionSandboxWiring* tests in sandbox_test.go, which exercise
// this exact construction (the wiring cmd/pip uses), not injected
// fully-configured clients.
func GatedInnerExecutor(dir string) Executor {
	if SandboxExecDeclared() {
		return SandboxExecutor{Client: &sandboxmcp.Client{Timeout: sandboxmcp.DefaultTimeout}}
	}
	return ShellExecutor{Dir: dir}
}
