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
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/sandboxmcp"
)

// SandboxExecEnvVar is the explicit opt-out switch for isolated execution:
// the sandbox is the DEFAULT. Unset (or "1") enables the jai-sandbox CLI
// boundary for every command line the gated loop executes; "0" or "off"
// disables it explicitly (the local shell executor); any other value is a
// named configuration error (ErrSandboxExecConfig) surfaced to the caller —
// never a silent fallback to the local shell.
const SandboxExecEnvVar = "PIP_EXEC_SANDBOX"

// SandboxImageEnvVar is the owner-declared sandbox image adapter: the
// guest image every sandbox exec runs in, as a container image reference
// (e.g. "golang:1.27"). When declared non-empty, the image rides as the
// `--image <IMG>` flag+value pair on the jai-sandbox exec argv (after the
// optional --timeout-ms, before the --mount pairs and the `--` terminator)
// for sandbox runs WITH and WITHOUT declared attrs. When unset, no --image
// is rendered at all: the CLI default image applies and the argv stays
// byte-identical to the pre-adapter invocation. Image selection is
// OPERATOR-OWNED — never fabricated, never passed unless declared — and a
// non-empty declaration is validated fail closed (ErrSandboxImageInvalid)
// BEFORE any spawn. The image is a guest-environment surface, never an
// egress-policy surface: the client still never passes --allow (deny-by-
// default egress), and the read-only repo mount and the guard-before-
// execution ordering are unchanged.
const SandboxImageEnvVar = "PIP_SANDBOX_IMAGE"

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
	// result, usage error, abnormal CLI exit, a CLI mount denial (whose
	// denial text — naming the JAI_SANDBOX_MOUNT_ROOTS owner action —
	// surfaces verbatim inside it). It never falls back to the local shell.
	ErrSandboxExec = errors.New("sandbox execution failed")
	// ErrSandboxDenied is the named error for the boundary's fail-closed
	// deny verdict (exit 1 {isError:true, denied}) — a verdict, not a
	// transport error: the command is blocked, never executed.
	ErrSandboxDenied = errors.New("sandbox denied the command")
	// ErrSandboxRepoDirMissing is the named fail-closed error for a
	// declared cwd/env that requires the repo-root mount when the executor
	// has no existing repo root directory to mount: the command does not
	// run — an unmountable boundary fails closed, never a host-shell
	// fallback.
	ErrSandboxRepoDirMissing = errors.New("sandbox execution requires an existing repo root directory to mount")
	// ErrSandboxEnvInvalid is the named fail-closed error for a declared
	// env key that is not a valid POSIX identifier
	// (^[A-Za-z_][A-Za-z0-9_]*$): the guest wrapper exports keys verbatim
	// and a non-identifier cannot be exported honestly, so the command does
	// not run.
	ErrSandboxEnvInvalid = errors.New("declared env key is not a valid POSIX identifier")
	// ErrSandboxCwdUnrepresentable is the named fail-closed error for a
	// declared cwd that passed the containment boundary but cannot be
	// mapped to a guest path under the read-only repo mount: the command
	// does not run rather than guess the mapping.
	ErrSandboxCwdUnrepresentable = errors.New("declared cwd cannot be represented inside the sandbox guest")
	// ErrSandboxImageInvalid is the named fail-closed error for an invalid
	// PIP_SANDBOX_IMAGE declaration: the image is one argv value
	// (`--image <IMG>`), so it must carry no whitespace, no control
	// characters, and must not start with '-' (a leading '-' would let the
	// value be parsed as a CLI flag — an image is data, never a flag). An
	// invalid declaration fails closed BEFORE any spawn — the command does
	// not run rather than guess (it wraps the client's named
	// sandboxmcp.ErrImageInvalid).
	ErrSandboxImageInvalid = fmt.Errorf("%w: %s declaration is invalid", sandboxmcp.ErrImageInvalid, SandboxImageEnvVar)
)

// guestRepoMountDst is the guest path the repo root is mounted at when a
// declared cwd/env crosses the sandbox boundary (S2): the repo root is
// mounted READ-ONLY there and the in-guest wrapper cds into the mapped
// directory before the unchanged command line.
const guestRepoMountDst = "/work"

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
	// Dir is the repo root the executor was configured with: it anchors
	// the declared cwd resolution exactly like ShellExecutor.Dir and is
	// the host directory mounted READ-ONLY at the guest /work when a
	// declared cwd/env crosses the boundary. Empty or not an existing
	// directory fails closed (ErrSandboxRepoDirMissing) when the declared
	// attrs require the mount.
	Dir string
}

// Execute implements Executor: the command line runs as one isolated exec
// through the sandbox boundary. The declared timeout_s rides as the guest
// --timeout-ms. Declared cwd/env attributes are HONORED across the boundary
// (S2): the repo root is mounted read-only at the guest /work and the
// guarded command line runs inside the guest shell from the mapped
// directory with the declared env exported (POSIX-safe quoting; env keys
// validated). Commands with NO declared cwd/env keep the plain argv path
// (no mount, no wrapper). The owner-declared image (env
// PIP_SANDBOX_IMAGE, when non-empty) rides as --image <IMG> on every
// sandbox exec, with or without declared attrs — validated fail closed
// (ErrSandboxImageInvalid) BEFORE any spawn; unset keeps the argv
// byte-identical (no --image). The guard verdict still precedes execution;
// the command line itself is never rewritten on the host. Every failure
// fails closed with a named error — never a fallback to the host shell.
func (s SandboxExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	if s.Client == nil {
		err := fmt.Errorf("%w: sandbox executor has no client: the command does not run (fail closed, never a local-shell fallback)", ErrSandboxExec)
		recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
		return "", err
	}
	// The operator-declared image adapter (S2): the env declaration is
	// read at exec time (operator-owned, never fabricated) and validated
	// fail closed BEFORE any spawn — on every sandbox exec, with or without
	// declared attrs. An invalid declaration fails the command with the
	// named error; an unset/empty declaration leaves the argv byte-identical
	// (no --image; the CLI default image applies).
	var opts sandboxmcp.ExecOptions
	if image := os.Getenv(SandboxImageEnvVar); image != "" {
		if err := sandboxmcp.ValidateImage(image); err != nil {
			err := fmt.Errorf("%w: %s=%q: the command does not run (fail closed)", ErrSandboxImageInvalid, SandboxImageEnvVar, image)
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
		opts.Image = image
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
	command := []string{"sh", "-c", cmdline}
	if attrs.Cwd != "" || len(attrs.Env) > 0 {
		// Declared attrs cross the boundary honestly (S2): the repo root
		// is mounted read-only at the guest /work and the guest wrapper
		// cds into the mapped directory with the declared env exported.
		// The guard verdict already preceded; only the in-guest wrapper
		// differs — the command line itself is unchanged. Every failure
		// below fails closed with a named error, never a host-shell
		// fallback.
		if s.Dir == "" {
			err := fmt.Errorf("%w: the sandbox executor has no repo root directory; the declared cwd/env cannot be mounted into the guest; the command does not run (fail closed)", ErrSandboxRepoDirMissing)
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
		if fi, statErr := os.Stat(s.Dir); statErr != nil {
			err := fmt.Errorf("%w: repo root %q: %v; the command does not run (fail closed)", ErrSandboxRepoDirMissing, s.Dir, statErr)
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		} else if !fi.IsDir() {
			err := fmt.Errorf("%w: repo root %q is not a directory; the command does not run (fail closed)", ErrSandboxRepoDirMissing, s.Dir)
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
		// Resolve the repo root to an absolute, symlink-resolved path before
		// mount/containment: a relative repo path (the usual invocation) is
		// anchored on the same footing the containment rule resolves on, so
		// the mount source is absolute and clean and the containment verdict
		// and the guest cwd mapping all agree on one real path. A root that
		// cannot be resolved honestly fails closed — never a silent fallback.
		repoRoot, err := resolveRepoRootForSandbox(s.Dir)
		if err != nil {
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
		guestCwd, err := sandboxGuestCwd(repoRoot, attrs.Cwd)
		if err != nil {
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
		exports, err := sandboxEnvExports(attrs.Env)
		if err != nil {
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
		command = []string{"sh", "-c", wrapGuestCommand(guestCwd, exports, cmdline)}
		opts.Mounts = []sandboxmcp.Mount{{Src: repoRoot, Dst: guestRepoMountDst, ReadOnly: true}}
	}
	outcome, err := s.Client.ExecWithOptions(ctx, command, timeoutMs, opts)
	if err != nil {
		// CLI failure, missing binary, timeout, malformed result, usage
		// error (including a CLI mount denial — its text naming
		// JAI_SANDBOX_MOUNT_ROOTS surfaces verbatim inside), abnormal exit:
		// the named fail-closed error. Never a silent fallback to the local
		// shell.
		err = fmt.Errorf("%w: %q: %w", ErrSandboxExec, cmdline, err)
		recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
		return "", err
	}
	switch outcome.Kind {
	case sandboxmcp.KindDenied:
		// The boundary's fail-closed deny verdict: a verdict, not a
		// transport error — the command is blocked, never executed.
		err := fmt.Errorf("%w %q: %s", ErrSandboxDenied, cmdline, outcome.Denied)
		recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
		return "", err
	case sandboxmcp.KindSuccess:
		res := outcome.Result
		output := res.Stdout + res.Stderr
		if len(output) > maxCommandOutputBytes {
			err := fmt.Errorf("%q: %w (%d bytes)", cmdline, ErrCommandOutputBound, maxCommandOutputBytes)
			recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: knownExitCode(res.ExitCode), failed: true, reason: err.Error()})
			return "", err
		}
		if res.Signal != nil {
			err := fmt.Errorf("%q: sandbox exec killed by signal %d", cmdline, *res.Signal)
			recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: knownExitCode(res.ExitCode), failed: true, reason: err.Error(), output: output})
			return output, err
		}
		if res.ExitCode == nil {
			err := fmt.Errorf("%q: sandbox exec exit status unknown", cmdline)
			recordExecResult(ctx, execRecord{seen: true, ran: true, failed: true, reason: err.Error(), output: output})
			return output, err
		}
		if *res.ExitCode != 0 {
			// A non-zero exit code is data inside a well-formed
			// success result — but at the executor seam it is a failed
			// command, named honestly with its output. The guest stderr
			// detail rides too (S3): a missing guest toolchain (a bare
			// alpine guest has no gofmt: exit 127, `sh: gofmt: not
			// found`) must be visible and actionable — never hidden, never
			// a fake success.
			if detail := strings.TrimSpace(res.Stderr); detail != "" {
				err := fmt.Errorf("%q: sandbox exec exited with code %d (stderr: %s)", cmdline, *res.ExitCode, truncateErrorDetail(detail))
				recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: exitCodePtr(*res.ExitCode), failed: true, reason: err.Error(), output: output})
				return output, err
			}
			err := fmt.Errorf("%q: sandbox exec exited with code %d", cmdline, *res.ExitCode)
			recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: exitCodePtr(*res.ExitCode), failed: true, reason: err.Error(), output: output})
			return output, err
		}
		recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: exitCodePtr(0), output: output})
		return output, nil
	default:
		// An unknown outcome kind is a malformed boundary result: fail
		// closed, never a success.
		err := fmt.Errorf("%w: %q: unknown sandbox outcome kind %v (fail closed)", ErrSandboxExec, cmdline, outcome.Kind)
		recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
		return "", err
	}
}

// knownExitCode copies an observed sandbox exit code for the structured
// execution observation: nil (unknown) stays nil, a known code is reported
// honestly. The card never invents an exit code.
func knownExitCode(code *int) *int {
	if code == nil {
		return nil
	}
	return exitCodePtr(*code)
}

// truncateErrorDetail caps a guest stderr detail in an error message so a
// runaway stderr cannot bloat the surfaced error.
func truncateErrorDetail(s string) string {
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}

// sandboxEnvKeyPattern is the valid declared env key shape: a POSIX
// identifier (^[A-Za-z_][A-Za-z0-9_]*$). Any other key fails closed — the
// guest wrapper exports keys verbatim and a non-identifier cannot be
// exported honestly.
var sandboxEnvKeyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// sandboxEnvExports renders the declared env as POSIX-safe exports for the
// guest wrapper shell: keys sorted deterministically, values single-quoted
// with the POSIX embedded-quote escape (each quote becomes quote,
// backslash, quote, quote) — a value is never injected unquoted and the
// host shell never interpolates it. Empty env → empty string (no export
// segment in the wrapper).
func sandboxEnvExports(env map[string]string) (string, error) {
	if len(env) == 0 {
		return "", nil
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys) // deterministic export order
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		if !sandboxEnvKeyPattern.MatchString(k) {
			return "", fmt.Errorf("%w: %q; the command does not run (fail closed)", ErrSandboxEnvInvalid, k)
		}
		parts = append(parts, "export "+k+"="+posixSingleQuote(env[k]))
	}
	return strings.Join(parts, " && "), nil
}

// posixSingleQuote quotes s for POSIX sh: single quotes with the embedded-
// quote escape (each quote becomes quote, backslash, quote, quote). The
// result is always single-quoted, so the content is literal — never
// host-shell interpolation.
func posixSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// wrapGuestCommand builds the in-guest wrapper: cd into the mapped
// directory, export the declared env, then the UNCHANGED guarded command
// line. The cd is always present — explicit even at the repo root (/work).
func wrapGuestCommand(guestCwd, exports, cmdline string) string {
	parts := []string{"cd " + posixSingleQuote(guestCwd)}
	if exports != "" {
		parts = append(parts, exports)
	}
	parts = append(parts, cmdline)
	return strings.Join(parts, " && ")
}

// resolveRepoRootForSandbox makes the repo root an absolute, symlink-
// resolved path on the same footing the cwd containment rule resolves on:
// a relative root anchors to the process cwd (the same anchor the shell
// executor's chdir of a relative Dir gets — the exec resolves it against
// the process cwd), and symlink components resolve so the mount source,
// the containment verdict, and the guest cwd mapping all agree on one
// real path. A root that cannot be resolved honestly fails closed with the
// named error — never a silent fallback.
func resolveRepoRootForSandbox(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("%w: repo root %q cannot be made absolute (%v); the command does not run (fail closed)", ErrSandboxRepoDirMissing, dir, err)
	}
	resolved, ok := resolveExistingPath(abs)
	if !ok {
		return "", fmt.Errorf("%w: repo root %q cannot be resolved (dangling symlink); the command does not run (fail closed)", ErrSandboxRepoDirMissing, dir)
	}
	return resolved, nil
}

// sandboxGuestCwd resolves a declared cwd against the repo root exactly
// like ShellExecutor (rel against the repo root, abs used as-is; the same
// symlink-resolving containment rule with ErrCwdEscapesRepo BEFORE any
// sandbox spawn) and maps it to its guest path under the read-only repo
// mount: the repo root → /work, an in-repo directory → /work/<rel>.
func sandboxGuestCwd(repoRoot, declared string) (string, error) {
	dir := declared
	if !filepath.IsAbs(declared) {
		dir = filepath.Join(repoRoot, declared)
	}
	// Fail-closed containment boundary, mirroring ShellExecutor: an
	// escaping declared cwd is rejected with the named error BEFORE any
	// sandbox spawn.
	escapes, probeErr := cwdEscapesRepo(repoRoot, dir)
	if escapes {
		if probeErr != nil {
			return "", fmt.Errorf("%w: declared cwd %q resolves to %q, outside the repo root %q (case-sensitivity probe degraded, exact comparison applied: %v)",
				ErrCwdEscapesRepo, declared, dir, repoRoot, probeErr)
		}
		return "", fmt.Errorf("%w: declared cwd %q resolves to %q, outside the repo root %q",
			ErrCwdEscapesRepo, declared, dir, repoRoot)
	}
	if filepath.Clean(dir) == filepath.Clean(repoRoot) {
		return guestRepoMountDst, nil
	}
	rel, err := inRepoRel(repoRoot, dir)
	if err != nil {
		return "", fmt.Errorf("%w: declared cwd %q resolves to %q inside the repo root %q but cannot be mapped to a guest path (%v); the command does not run (fail closed)",
			ErrSandboxCwdUnrepresentable, declared, dir, repoRoot, err)
	}
	return path.Join(guestRepoMountDst, filepath.ToSlash(rel)), nil
}

// inRepoRel computes the in-repo relative path of dir under repoRoot on
// three footings, in order: the exact cleaned paths; the symlink-resolved
// paths (a symlinked component must not break the mapping); and the
// case-folded paths (a case-insensitive filesystem may allow a
// case-differing in-repo cwd — cwdEscapesRepo corroborated directory
// identity when it allowed via case folding; on a case-sensitive guest the
// folded path may not exist and the guest fails honestly). The first
// footing that does not escape wins; none → fail closed.
func inRepoRel(repoRoot, dir string) (string, error) {
	if rel, err := filepath.Rel(filepath.Clean(repoRoot), filepath.Clean(dir)); err == nil && !relEscapes(rel) {
		return rel, nil
	}
	rRoot, rootOK := resolveExistingPath(repoRoot)
	rDir, dirOK := resolveExistingPath(dir)
	if rootOK && dirOK {
		if rel, err := filepath.Rel(rRoot, rDir); err == nil && !relEscapes(rel) {
			return rel, nil
		}
	}
	fRel, err := filepath.Rel(strings.ToLower(filepath.Clean(repoRoot)), strings.ToLower(filepath.Clean(dir)))
	if err == nil && !relEscapes(fRel) {
		return fRel, nil
	}
	return "", errors.New("no non-escaping relative path on any footing")
}

// relEscapes reports whether rel points above its base.
func relEscapes(rel string) bool {
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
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
		// The repo root rides as Dir: it anchors the declared cwd
		// resolution and is the host directory mounted read-only at the
		// guest /work when declared attrs cross the boundary.
		return SandboxExecutor{Dir: dir, Client: &sandboxmcp.Client{Timeout: sandboxmcp.DefaultTimeout}}, nil
	}
	return ShellExecutor{Dir: dir}, nil
}
