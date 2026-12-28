// Package sandboxmcp is PIP's client for the jai_sandbox boundary: one
// isolated exec per command through the jai-sandbox CLI, in Go stdlib only.
//
// The package keeps its historical name (the seam's original home), but the
// jai_sandbox MCP stdio surface was RETIRED by user decision — consumers
// integrate by invoking the Go CLI binary `jai-sandbox` (cmd/jai-sandbox)
// with flags and reading the JSON result from stdout (jai_sandbox README,
// "CLI integration contract (consumers)"). This client spawns the CLI once
// per exec — `jai-sandbox exec [--timeout-ms N] [--image IMG]
// [--mount <src>:<dst>[:ro]]* -- <argv...>` — and maps its documented
// contract fail closed. PIP never
// builds or vendors the CLI; the runtime dependency is the microsandbox
// `msb` CLI on PATH (or JAI_SANDBOX_MSB_BIN), which the CLI itself requires.
//
// The CLI contract (jai_sandbox README): stdout carries ONLY one JSON
// result document; all diagnostics go to stderr; exit codes 0/1/2 —
//
//   - exit 0: the boundary answered — the success document
//     {exitCode, signal, stdout, stderr}; a non-zero GUEST exit code is
//     DATA inside the well-formed result (the CLI still exits 0);
//   - exit 1: denied/error — {"isError": true, "denied": "<reason>"}: a
//     verdict, not a transport error (like the faust guard deny);
//   - exit 2: usage/invalid input — {"isError": true, "denied":
//     "usage: <msg>"} on stdout (the message also on stderr): the client
//     built a bad invocation, never a success.
//
// Binary resolution mirrors pip's flag→env→PATH convention: the explicit
// Bin (a flag, when wired) wins, then env PIP_SANDBOX_BIN, then PATH
// jai-sandbox (the binary the jai_sandbox repo builds from
// cmd/jai-sandbox). The retired MCP resolution surfaces (JAI_SANDBOX_MCP_BIN,
// jai_sandbox_mcp_server, jai-sandbox-mcp) are deliberately NOT resolved —
// they name a dead surface. A missing binary is an honest *BinaryError
// naming the resolution surface, the retired MCP seam and what the owner
// must do — never a silent fallback, never a fake success.
//
// Fail-closed mapping (the contract's consumer rule: only exit 0 with a
// complete, well-formed JSON document on stdout may be trusted):
//
//   - exit 0 + complete success result {exitCode, signal, stdout, stderr}
//     → Outcome success (a non-zero guest exit code is data);
//   - exit 1 + {"isError": true, "denied"} → Outcome denied — a verdict,
//     not an error;
//   - exit 2 (usage), a non-zero CLI exit, malformed/empty stdout, a
//     deny-shaped document at exit 0, session timeout, spawn failure, or a
//     missing binary → Outcome error, NEVER success.
//
// The egress policy is derived SERVER-SIDE from the --allow flags only. This
// client NEVER passes --allow (or any policy surface): an empty allow list
// means no egress at all — deny-by-default — and there is no flag that can
// supply a policy object (an unknown flag is a usage error, never executed).
package sandboxmcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// BinEnvVar is pip's override for the jai-sandbox CLI binary path (flag →
// env → PATH). The retired MCP convention env (JAI_SANDBOX_MCP_BIN) is
// deliberately not honored: it names the retired server binary.
const BinEnvVar = "PIP_SANDBOX_BIN"

// pathBinaryName is the PATH fallback name: the binary the jai_sandbox repo
// builds from cmd/jai-sandbox. PATH is a convenience fallback only — the
// client never builds or vendors the CLI.
const pathBinaryName = "jai-sandbox"

// DefaultTimeout is the session timeout when Client.Timeout is unset: a
// cold sandbox image pull can be slow (the jai_sandbox reference client
// allows 5 minutes). It bounds the whole CLI invocation, including the
// guest timeout the CLI enforces itself.
const DefaultTimeout = 5 * time.Minute

// maxStdoutBytes bounds the CLI's stdout result document; a larger document
// is a transport anomaly and fails closed (the guest output bound the
// executor applies sits lower). maxStderrBytes bounds the captured stderr
// diagnostics the same way.
const (
	maxStdoutBytes = 4 << 20
	maxStderrBytes = 256 << 10
)

// Kind is the fail-closed outcome kind of one CLI exec.
type Kind int

const (
	// KindSuccess is a complete, well-formed success document at exit 0. A
	// non-zero guest exit code inside it is data, not a failure of the
	// boundary.
	KindSuccess Kind = iota
	// KindDenied is the boundary's fail-closed deny verdict (exit 1,
	// {"isError":true,"denied"}) — a verdict, not an error.
	KindDenied
	// KindError is every other failure: a usage error (exit 2), a non-zero
	// CLI exit, malformed or empty stdout, a deny-shaped document at exit 0,
	// a session timeout, a spawn failure, or a missing binary. Never a
	// success.
	KindError
)

func (k Kind) String() string {
	switch k {
	case KindSuccess:
		return "success"
	case KindDenied:
		return "denied"
	case KindError:
		return "error"
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// Result is the exec success payload: {exitCode, signal, stdout, stderr}.
// exitCode/signal are null when the process was signal-killed or the exit
// status is unknown.
type Result struct {
	ExitCode *int   `json:"exitCode"`
	Signal   *int   `json:"signal"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

// Outcome is the fail-closed result of one exec: exactly one of Result
// (KindSuccess), Denied (KindDenied) or Err (KindError) is populated.
type Outcome struct {
	Kind   Kind
	Result *Result
	Denied string
	Err    error
}

// BinaryError is a local condition: the jai-sandbox CLI binary could not be
// found or run. It never masquerades as a boundary verdict.
type BinaryError struct {
	Path string
	Err  error
}

func (e *BinaryError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("sandboxmcp: cannot run jai-sandbox CLI binary %q: %v", e.Path, e.Err)
	}
	return fmt.Sprintf("sandboxmcp: jai-sandbox CLI binary not found: the jai_sandbox MCP stdio surface was retired (consumers integrate by invoking the jai-sandbox CLI); set %s to the built jai-sandbox binary (build it in the jai_sandbox repo: npm run build:go) or put %q on PATH", BinEnvVar, pathBinaryName)
}

func (e *BinaryError) Unwrap() error { return e.Err }

// Client invokes the jai-sandbox CLI: one spawn per exec. Bin is the CLI
// binary path (a flag, when wired); when empty it is resolved from env
// PIP_SANDBOX_BIN, then PATH (jai-sandbox) at call time. Timeout bounds one
// invocation; zero or negative selects DefaultTimeout.
type Client struct {
	Bin     string
	Timeout time.Duration
}

// binary resolves the CLI binary: Bin → PIP_SANDBOX_BIN → PATH jai-sandbox.
// The retired MCP resolution surfaces are deliberately not consulted. A
// missing binary is an honest *BinaryError naming the resolution surface,
// the retired MCP seam and the owner action.
func (c *Client) binary() (string, error) {
	if c.Bin != "" {
		return c.Bin, nil
	}
	if v := os.Getenv(BinEnvVar); v != "" {
		return v, nil
	}
	if path, err := exec.LookPath(pathBinaryName); err == nil {
		return path, nil
	}
	return "", &BinaryError{}
}

// capBuffer is a stdout/stderr capture that fails closed past its bound: the
// writer's error propagates through cmd.Run, failing the session — a hostile
// or runaway result document never buffers without limit.
type capBuffer struct {
	buf   bytes.Buffer
	limit int
	name  string
}

// boundError names the capture-bound breach: a transport anomaly, never a
// binary condition.
type boundError struct{ name string }

func (e *boundError) Error() string {
	return fmt.Sprintf("sandboxmcp: CLI %s exceeded the bound: fail closed", e.name)
}

func (b *capBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.limit {
		return 0, &boundError{name: b.name}
	}
	return b.buf.Write(p)
}

// Mount is one host→guest directory mount for a single exec, rendered on
// the CLI invocation as its own `--mount <src>:<dst>[:ro]` flag+value pair.
// A mount exposes a host directory to the guest; consumers mount
// directories read-only when the source must not be writable from inside
// the guest. A mount is a filesystem surface, never an egress-policy
// surface: the client never passes --allow for one.
type Mount struct {
	// Src is the absolute host path.
	Src string
	// Dst is the absolute guest path.
	Dst string
	// ReadOnly mounts the source read-only (`:ro`).
	ReadOnly bool
}

// ExecOptions carries per-exec options beyond the command argv and the
// guest timeout. The zero value is the plain exec: the rendered argv is
// byte-identical to Exec without options (no --image unless Image is set).
type ExecOptions struct {
	// Mounts are the host→guest directory mounts, in order.
	Mounts []Mount
	// Image is the owner-declared guest image, rendered as the
	// `--image <IMG>` flag+value pair after the optional --timeout-ms and
	// before the --mount pairs. Empty means unset: no --image is rendered
	// and the CLI default image applies. A non-empty image is validated
	// fail closed (ErrImageInvalid) BEFORE any spawn. The image is an
	// operator-declared guest-environment surface — never an egress-policy
	// surface: the client never passes --allow for one.
	Image string
}

// ErrMountInvalid is the named fail-closed error for an invalid mount
// specification: the source and destination must both be absolute, and
// neither may carry whitespace, control characters or a colon (the
// `src:dst[:ro]` rendering is one argv element — an ambiguous path could
// not be represented honestly). An invalid mount fails closed BEFORE any
// spawn: the exec does not run rather than guess.
var ErrMountInvalid = errors.New("sandboxmcp: invalid mount specification")

// ErrImageInvalid is the named fail-closed error for an invalid guest
// image specification: an image is ONE argv value (`--image <IMG>`), so it
// must carry no whitespace, no control characters, and must not start with
// '-' (a leading '-' would let the value be parsed as a CLI flag — an image
// is data, never a flag). An invalid image fails closed BEFORE any spawn:
// the exec does not run rather than guess.
var ErrImageInvalid = errors.New("sandboxmcp: invalid sandbox image")

// ValidateImage validates one guest image specification fail closed: empty
// is unset (no --image is rendered; the CLI default image applies); a
// non-empty image must carry no whitespace, no control characters, and must
// not start with '-'. An invalid image returns the named ErrImageInvalid
// error — consumers fail closed with it BEFORE any spawn.
func ValidateImage(image string) error {
	if image == "" {
		return nil
	}
	switch {
	case strings.HasPrefix(image, "-"):
		return fmt.Errorf("%w: %q starts with '-': an image is data, never a flag", ErrImageInvalid, image)
	case imageAmbiguous(image):
		return fmt.Errorf("%w: %q carries whitespace or control characters", ErrImageInvalid, image)
	}
	return nil
}

// imageAmbiguous reports whether p carries a character that cannot be
// represented honestly inside the single `--image <IMG>` argv value: any
// whitespace or control character.
func imageAmbiguous(p string) bool {
	for _, r := range p {
		if unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// validateMounts fails closed on the first invalid mount specification.
func validateMounts(mounts []Mount) error {
	for i, m := range mounts {
		if err := validateMount(m); err != nil {
			return fmt.Errorf("mount #%d: %w", i, err)
		}
	}
	return nil
}

// validateMount validates one mount specification fail closed: absolute
// src/dst, and no character that cannot be represented honestly inside the
// single `src:dst[:ro]` argv element.
func validateMount(m Mount) error {
	switch {
	case m.Src == "":
		return fmt.Errorf("%w: source is empty", ErrMountInvalid)
	case m.Dst == "":
		return fmt.Errorf("%w: destination is empty", ErrMountInvalid)
	case !filepath.IsAbs(m.Src):
		return fmt.Errorf("%w: source %q is not absolute", ErrMountInvalid, m.Src)
	case !filepath.IsAbs(m.Dst):
		return fmt.Errorf("%w: destination %q is not absolute", ErrMountInvalid, m.Dst)
	case mountPathAmbiguous(m.Src):
		return fmt.Errorf("%w: source %q carries whitespace, control characters or a colon", ErrMountInvalid, m.Src)
	case mountPathAmbiguous(m.Dst):
		return fmt.Errorf("%w: destination %q carries whitespace, control characters or a colon", ErrMountInvalid, m.Dst)
	}
	return nil
}

// mountPathAmbiguous reports whether p carries a character that cannot be
// represented honestly inside the single `--mount <src>:<dst>[:ro]` argv
// element: a colon (it would corrupt the src:dst[:ro] shape), any
// whitespace, or any control character.
func mountPathAmbiguous(p string) bool {
	for _, r := range p {
		if r == ':' || unicode.IsSpace(r) || r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// renderMount renders one mount as the `src:dst[:ro]` shape the CLI
// consumes.
func renderMount(m Mount) string {
	s := m.Src + ":" + m.Dst
	if m.ReadOnly {
		s += ":ro"
	}
	return s
}

// execArguments builds the CLI invocation: exec [--timeout-ms N]
// [--image IMG] [--mount <src>:<dst>[:ro]]* -- <command...>. The
// owner-declared image (when set) rides as its own `--image <IMG>`
// flag+value pair after the optional timeout and BEFORE the mounts; the
// mounts ride between the optional timeout/image and the `--` terminator,
// one flag+value pair each, in order. The guest argv is opaque after the
// `--` terminator and is carried as an argv array (never a shell string).
// No --allow and no policy surface is ever passed: the egress policy is
// derived server-side from the allow flags only, and an empty allow list
// means no egress at all (deny-by-default).
func execArguments(command []string, timeoutMs int, opts ExecOptions) []string {
	args := []string{"exec"}
	if timeoutMs > 0 {
		args = append(args, "--timeout-ms", strconv.Itoa(timeoutMs))
	}
	if opts.Image != "" {
		args = append(args, "--image", opts.Image)
	}
	for _, m := range opts.Mounts {
		args = append(args, "--mount", renderMount(m))
	}
	args = append(args, "--")
	return append(args, command...)
}

// Exec runs ONE isolated exec through the jai-sandbox CLI: it spawns
// `jai-sandbox exec [--timeout-ms N] -- <command...>` once, captures the
// single JSON result document from stdout, and maps the documented
// contract fail closed. timeoutMs is the optional guest timeout in
// milliseconds; zero or negative omits it (the CLI default applies). This
// is the plain exec: the rendered argv is byte-identical to
// ExecWithOptions with the zero ExecOptions (no mounts).
//
// The mapping is fail closed: only exit 0 with a complete, well-formed
// success document is a success outcome (a non-zero guest exit code is
// data); exit 1 with {"isError":true,"denied"} is a denied verdict;
// everything else (usage error exit 2, a non-zero CLI exit, malformed or
// empty stdout, a deny-shaped document at exit 0, timeout, spawn failure,
// missing binary) is an error outcome — never a success.
func (c *Client) Exec(ctx context.Context, command []string, timeoutMs int) (Outcome, error) {
	return c.ExecWithOptions(ctx, command, timeoutMs, ExecOptions{})
}

// ExecWithOptions runs ONE isolated exec with per-exec options: the
// owner-declared image (when set) rides as the `--image <IMG>` flag+value
// pair after the optional --timeout-ms and before the mounts; each mount
// in opts.Mounts rides as its own `--mount <src>:<dst>[:ro]` flag+value
// pair between the optional --timeout-ms/--image and the `--` terminator.
// Image and mount validation are local and fail closed BEFORE any spawn
// (ErrImageInvalid / ErrMountInvalid); a CLI mount denial (usage exit 2)
// surfaces the CLI denial text verbatim (it names the owner action, e.g.
// JAI_SANDBOX_MOUNT_ROOTS). The zero ExecOptions renders the plain exec
// argv — byte-identical to Exec.
//
// The fail-closed mapping is exactly the one Exec documents.
func (c *Client) ExecWithOptions(ctx context.Context, command []string, timeoutMs int, opts ExecOptions) (Outcome, error) {
	fail := func(err error) (Outcome, error) {
		return Outcome{Kind: KindError, Err: err}, err
	}
	if err := validateMounts(opts.Mounts); err != nil {
		return fail(err)
	}
	if err := ValidateImage(opts.Image); err != nil {
		return fail(err)
	}
	bin, err := c.binary()
	if err != nil {
		return fail(err)
	}
	if len(command) == 0 {
		return fail(errors.New("sandboxmcp: exec requires a non-empty command"))
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.Command(bin, execArguments(command, timeoutMs, opts)...)
	// The CLI runs in its OWN process group so a timed-out session can
	// kill the CLI's whole tree — the CLI's own children (the msb guest
	// invocation) with it: no orphan holds the result pipes open (which
	// would block Wait past the deadline) and no sandboxed process keeps
	// running after its session died.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr capBuffer
	stdout.limit, stdout.name = maxStdoutBytes, "stdout"
	stderr.limit, stderr.name = maxStderrBytes, "stderr"
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fail(&BinaryError{Path: bin, Err: err})
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }() // Wait captures, waits and reaps: no zombie, no leaked pipes.
	var runErr error
	select {
	case runErr = <-waitCh:
	case <-ctx.Done():
		// Deadline (or caller cancellation): kill the CLI's whole process
		// group, then collect the reaped exit.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		runErr = <-waitCh
	}

	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fail(fmt.Errorf("sandboxmcp: session timed out after %s: %w", timeout, ctx.Err()))
		}
		return fail(fmt.Errorf("sandboxmcp: session canceled: %w", ctx.Err()))
	}
	exitCode := 0
	var exitErr *exec.ExitError
	switch {
	case runErr == nil:
		// Exit 0: the boundary answered — stdout must carry the complete
		// success document.
		outcome, err := mapSuccessDoc(stdout.buf.Bytes(), stderr.buf.String())
		if err != nil {
			return fail(err)
		}
		return outcome, nil
	case errors.As(runErr, &exitErr):
		exitCode = exitErr.ExitCode()
	default:
		// A capture-bound breach is a transport anomaly; every other
		// failure is a binary condition (the CLI could not be run: a
		// missing or unrunnable binary) — an honest *BinaryError, never a
		// masqueraded verdict and never a success.
		var bound *boundError
		if errors.As(runErr, &bound) {
			return fail(fmt.Errorf("sandboxmcp: CLI invocation failed (%s): %v (stderr: %s)", bin, runErr, stderrTail(stderr.buf.String())))
		}
		return fail(&BinaryError{Path: bin, Err: runErr})
	}

	switch exitCode {
	case 0:
		// Unreachable (runErr == nil handled above), but fail closed if
		// ever reached.
		return fail(fmt.Errorf("sandboxmcp: CLI exited 0 without a result document: fail closed"))
	case 1:
		// Denied/error: the boundary's fail-closed verdict — a verdict,
		// not a transport error. The stdout document must be the well-
		// formed deny shape; anything else fails closed.
		outcome, err := mapDeniedDoc(stdout.buf.Bytes(), exitCode, stderr.buf.String())
		if err != nil {
			return fail(err)
		}
		return outcome, nil
	case 2:
		// Usage/invalid input: the client built a bad invocation — an
		// error outcome, never a success. The CLI denial text surfaces
		// verbatim (it names the owner action — e.g. JAI_SANDBOX_MOUNT_ROOTS
		// for a mount the configured roots do not allow), parsed from the
		// denied field when stdout carries the usage document.
		msg := firstLine(stdout.buf.String(), stderr.buf.String())
		if trimmed := bytes.TrimSpace(stdout.buf.Bytes()); len(trimmed) > 0 {
			var doc struct {
				Denied string `json:"denied"`
			}
			if json.Unmarshal(trimmed, &doc) == nil && strings.TrimSpace(doc.Denied) != "" {
				msg = doc.Denied
			}
		}
		return fail(fmt.Errorf("sandboxmcp: CLI usage error (exit 2): %s", strings.TrimSpace(msg)))
	default:
		// Any other non-zero exit is a failure even when stdout carried a
		// well-formed document — the consumer rule: a non-zero exit or
		// unparsable stdout is failure, deny, never success.
		return fail(fmt.Errorf("sandboxmcp: CLI exited abnormally (exit %d): %s", exitCode, stderrTail(stderr.buf.String())))
	}
}

// mapSuccessDoc maps the exit-0 stdout fail closed: it must be exactly one
// complete JSON object carrying every member {exitCode, signal, stdout,
// stderr} and no isError (a deny-shaped document at exit 0 is an unexpected
// shape — never a trusted verdict). A non-zero guest exit code inside the
// document is data: still a success outcome.
func mapSuccessDoc(raw []byte, stderr string) (Outcome, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return Outcome{}, fmt.Errorf("sandboxmcp: exec result is missing: the CLI exited 0 with empty stdout: fail closed (stderr: %s)", stderrTail(stderr))
	}
	keys, err := resultKeys(trimmed)
	if err != nil {
		return Outcome{}, err
	}
	if _, ok := keys["isError"]; ok {
		return Outcome{}, fmt.Errorf("sandboxmcp: exit-0 result carries isError: unexpected shape, fail closed (stderr: %s)", stderrTail(stderr))
	}
	// A success result must carry every member; a partial document is
	// malformed and fails closed.
	for _, key := range []string{"exitCode", "signal", "stdout", "stderr"} {
		if _, ok := keys[key]; !ok {
			return Outcome{}, fmt.Errorf("sandboxmcp: success result missing %q: fail closed (stderr: %s)", key, stderrTail(stderr))
		}
	}
	var res Result
	if err := json.Unmarshal(trimmed, &res); err != nil {
		return Outcome{}, fmt.Errorf("sandboxmcp: success result is malformed: %w (stderr: %s)", err, stderrTail(stderr))
	}
	return Outcome{Kind: KindSuccess, Result: &res}, nil
}

// mapDeniedDoc maps the exit-1 stdout fail closed: it must be exactly one
// JSON object with isError:true and a denied reason; anything else (a
// malformed document, a missing reason, isError=false) fails closed.
func mapDeniedDoc(raw []byte, exitCode int, stderr string) (Outcome, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return Outcome{}, fmt.Errorf("sandboxmcp: denied result (exit %d) is missing: the CLI exited 1 with empty stdout: fail closed (stderr: %s)", exitCode, stderrTail(stderr))
	}
	keys, err := resultKeys(trimmed)
	if err != nil {
		return Outcome{}, err
	}
	isErrorRaw, ok := keys["isError"]
	if !ok {
		return Outcome{}, fmt.Errorf("sandboxmcp: denied result (exit %d) carries no isError: fail closed (stderr: %s)", exitCode, stderrTail(stderr))
	}
	var isError bool
	if err := json.Unmarshal(isErrorRaw, &isError); err != nil || !isError {
		return Outcome{}, fmt.Errorf("sandboxmcp: denied result (exit %d) isError is not true: fail closed (stderr: %s)", exitCode, stderrTail(stderr))
	}
	deniedRaw, ok := keys["denied"]
	if !ok {
		return Outcome{}, fmt.Errorf("sandboxmcp: deny result carries no denied reason: fail closed (stderr: %s)", stderrTail(stderr))
	}
	var denied string
	if err := json.Unmarshal(deniedRaw, &denied); err != nil {
		return Outcome{}, fmt.Errorf("sandboxmcp: deny result denied is malformed: %w (stderr: %s)", err, stderrTail(stderr))
	}
	return Outcome{Kind: KindDenied, Denied: denied}, nil
}

// resultKeys parses one JSON object document and returns its top-level
// keys. Anything else — invalid JSON, trailing garbage, a non-object — is
// malformed and fails closed (the consumer rule: only a complete,
// well-formed JSON document may be trusted).
func resultKeys(trimmed []byte) (map[string]json.RawMessage, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &keys); err != nil {
		return nil, fmt.Errorf("sandboxmcp: malformed result document: %w (document: %q)", err, truncate(string(trimmed), 120))
	}
	return keys, nil
}

// stderrTail trims the captured stderr diagnostics for an error message
// (the CLI puts all diagnostics on stderr).
func stderrTail(stderr string) string {
	if tail := strings.TrimSpace(stderr); tail != "" {
		if len(tail) > 200 {
			tail = tail[len(tail)-200:]
		}
		return tail
	}
	return "-"
}

// firstLine returns the first non-empty line of stdout, falling back to the
// stderr diagnostics.
func firstLine(stdout, stderr string) string {
	for _, line := range strings.Split(stdout, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	if tail := strings.TrimSpace(stderr); tail != "" {
		return tail
	}
	return "(no diagnostics)"
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
