package trust

// IstariAdapter is the default trust/provenance adapter's transport: it
// consumes jai_istari only through its public CLI surface —
// `python3 -m istari.saruman sbom <dir> --out <manifest>` and
// `python3 -m istari.saruman verify <dir> --manifest <manifest>`, invoked
// with PYTHONPATH pointing at the istari repo root named by the declaration
// env PIP_ISTARI_ROOT — and never by importing jai_istari's Python modules
// and never over the network. PIP consumes only that documented public
// surface — never the repo's private internals, never invented flags — and
// returns the backend's public document verbatim: no reshaping, no invented
// answer.
//
// Fail-closed: a verify mismatch (exit 5) is a trust failure
// (*TrustMismatchError), never a pass; a usage/tooling error (exit 2), any
// other non-zero exit, a transport error, a missing PIP_ISTARI_ROOT, a
// missing python3 or a malformed JSON artifact all fail with named honest
// errors — never a silent fallback, never a fake success.
//
// The python binary is injectable (PythonBin, the internal/memory Rhizoma
// Bin pattern); empty resolves "python3" from PATH at call time — never at
// resolution time, so declaring the adapter never depends on the backend's
// presence — so tests run offline against a fake CLI stub with no real
// python3, no real istari repo and no network. The istari repo root is
// injectable (Root); empty reads the declaration env PIP_ISTARI_ROOT at
// call time.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	// RootEnvVar is the declaration env naming the istari repo root the
	// transport runs over: the invocation sets PYTHONPATH to it. A missing
	// or non-directory root is a named honest error — the transport never
	// falls back to a phantom root.
	RootEnvVar = "PIP_ISTARI_ROOT"

	// SbomSchema is the documented manifest schema the sbom artifact must
	// declare: a manifest declaring any other schema is a malformed
	// artifact and fails honestly.
	SbomSchema = "istari.saruman.sbom/v1"

	// maxManifestBytes bounds how much of one istari document PIP ingests:
	// the documented public surface is a single small JSON document, so
	// 1 MiB is a generous ceiling. A reply beyond the bound fails the call
	// with a named error instead of growing PIP without bound (the
	// jai_inference R3/R4 and memory ingestion-bound lineage).
	maxManifestBytes = 1 << 20

	// istariCallTimeout bounds one istari invocation when the caller's
	// context carries no deadline of its own: a single sbom build or verify
	// against the local repo; a call still running after this long is a
	// hung transport and fails honestly.
	istariCallTimeout = 2 * time.Minute
)

// IstariAdapter adapts the jai_istari public CLI to the trust Adapter
// interface.
type IstariAdapter struct {
	// Root is the istari repo root the transport runs over (PYTHONPATH).
	// Empty reads the declaration env PIP_ISTARI_ROOT at call time.
	Root string
	// PythonBin is the python binary path. Empty resolves "python3" from
	// PATH at call time.
	PythonBin string
	// callTimeout bounds one invocation when the caller's context carries
	// no deadline of its own; zero means the package default
	// (istariCallTimeout). Unexported: tests may shorten it, the CLI never
	// sets it.
	callTimeout time.Duration
}

// Name implements Adapter: the declared default trust adapter name.
func (a *IstariAdapter) Name() string { return DefaultAdapterName }

// Record implements Adapter: one
// `python3 -m istari.saruman sbom <dir> --out <manifestPath>` invocation.
// The manifest artifact the backend writes is read back, validated as a
// well-formed istari.saruman.sbom/v1 document, and returned verbatim — a
// malformed or missing artifact fails with a named honest error, never a
// fake success.
func (a *IstariAdapter) Record(ctx context.Context, dir, manifestPath string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", istariErr("record: empty directory — refusing to invoke the backend, no answer invented")
	}
	if strings.TrimSpace(manifestPath) == "" {
		return "", istariErr("record: empty manifest path — refusing to invoke the backend, no answer invented")
	}
	root, err := a.root()
	if err != nil {
		return "", err
	}
	doc, stderr, exitCode, err := a.invoke(ctx, root, "sbom", dir, "--out", manifestPath)
	if err != nil {
		return "", err
	}
	if exitCode != 0 {
		return "", a.exitFailure(fmt.Sprintf("istari sbom %s --out %s", dir, manifestPath), exitCode, doc, stderr)
	}
	// The backend writes the manifest artifact to --out; read it back and
	// validate it. An artifact the backend did not write, or one that is
	// not a well-formed istari.saruman.sbom/v1 document, fails honestly.
	// The read is bounded by the same maxManifestBytes ingestion ceiling
	// the stdout path enforces — an artifact beyond the bound fails with
	// the named error instead of growing PIP without bound.
	f, err := os.Open(manifestPath)
	if err != nil {
		return "", istariErr("record: the manifest artifact %q was not written by the backend: %v", manifestPath, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxManifestBytes+1))
	if err != nil {
		return "", istariErr("record: the manifest artifact %q could not be read: %v", manifestPath, err)
	}
	if int64(len(data)) > maxManifestBytes {
		return "", istariErr("record: the manifest artifact %q exceeds the %d-byte ingestion bound", manifestPath, maxManifestBytes)
	}
	var manifest struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", istariErr("record: the manifest artifact %q is not valid JSON: %v", manifestPath, err)
	}
	if manifest.Schema != SbomSchema {
		return "", istariErr("record: the manifest artifact %q declares schema %q, want %q", manifestPath, manifest.Schema, SbomSchema)
	}
	return strings.TrimSpace(string(data)), nil
}

// Verify implements Adapter: one
// `python3 -m istari.saruman verify <dir> --manifest <manifestPath>`
// invocation. Exit 0 is a pass and the backend's public document comes back
// verbatim; a mismatch (exit 5) fails with *TrustMismatchError — never a
// pass; any other failure fails with a named honest error.
func (a *IstariAdapter) Verify(ctx context.Context, dir, manifestPath string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", istariErr("verify: empty directory — refusing to invoke the backend, no answer invented")
	}
	if strings.TrimSpace(manifestPath) == "" {
		return "", istariErr("verify: empty manifest path — refusing to invoke the backend, no answer invented")
	}
	root, err := a.root()
	if err != nil {
		return "", err
	}
	doc, stderr, exitCode, err := a.invoke(ctx, root, "verify", dir, "--manifest", manifestPath)
	if err != nil {
		return "", err
	}
	if exitCode != 0 {
		return "", a.exitFailure(fmt.Sprintf("istari verify %s --manifest %s", dir, manifestPath), exitCode, doc, stderr)
	}
	return doc, nil
}

// invoke runs one istari CLI invocation —
// `<python> -m istari.saruman <command> <args...>` with PYTHONPATH set to
// the declared istari repo root — and reports the backend's stdout, its
// bounded stderr and its exit code. Both streams are bounded by the same
// maxManifestBytes ingestion ceiling, so the child's diagnostics are
// captured for the failure Detail without ever growing PIP without bound.
// A transport-level failure (a missing python3, a binary that cannot start,
// a cancelled or timed-out call, an over-bound stdout reply) returns a
// named error; any completed run — including a non-zero exit — returns its
// exit code for the caller to interpret fail-closed.
func (a *IstariAdapter) invoke(ctx context.Context, root, command string, args ...string) (stdout string, stderr string, exitCode int, err error) {
	python, err := a.python()
	if err != nil {
		return "", "", 0, err
	}
	// Bound the invocation: a caller deadline wins; otherwise apply the
	// package default so a hung istari cannot pin the run forever.
	if _, ok := ctx.Deadline(); !ok {
		timeout := a.callTimeout
		if timeout == 0 {
			timeout = istariCallTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, python, append([]string{"-m", "istari.saruman", command}, args...)...)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+root)
	var out limitedBuffer
	out.limit = maxManifestBytes
	// The child's stderr is captured with the same ingestion discipline:
	// bounded at maxManifestBytes, so the failure Detail carries the
	// backend's diagnostics without an unbounded read.
	var errOut limitedBuffer
	errOut.limit = maxManifestBytes
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	runErr := cmd.Run()
	if ctx.Err() != nil {
		// Honesty rule (the jai_inference R3 lineage): the failure names
		// the backend even when the cause is cancellation or the call
		// deadline — never a bare ctx.Err() that leaves the message
		// anonymous.
		return "", "", 0, istariErr("istari %s: %w", command, ctx.Err())
	}
	if out.over {
		return "", "", 0, istariErr("istari %s: reply exceeded the %d-byte ingestion bound", command, maxManifestBytes)
	}
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		// The binary could not be started: the CLI is unavailable.
		return "", "", 0, istariErr("backend unavailable: cannot run python3 binary %q: %w", python, runErr)
	}
	if exitErr != nil {
		return strings.TrimSpace(out.buf.String()), errOut.buf.String(), exitErr.ExitCode(), nil
	}
	return strings.TrimSpace(out.buf.String()), errOut.buf.String(), 0, nil
}

// exitFailure turns a non-zero istari exit into a named honest failure:
// exit 5 is a trust failure (*TrustMismatchError) — never a pass; exit 2 is
// a usage/tooling error; any other non-zero exit is a named backend
// failure. The invocation names the backend, the command and its arguments,
// and the Detail carries the backend's stdout and stderr diagnostics —
// never a silent drop of the child's output.
func (a *IstariAdapter) exitFailure(invocation string, exitCode int, stdout, stderr string) error {
	detail := strings.TrimSpace(stdout)
	if sb := strings.TrimSpace(stderr); sb != "" {
		if detail != "" {
			detail = detail + " | stderr: " + sb
		} else {
			detail = sb
		}
	}
	if detail == "" {
		detail = "no output"
	}
	switch exitCode {
	case 5:
		// Fail-closed: a mismatch is a trust failure, never a pass.
		return &TrustMismatchError{
			Adapter: DefaultAdapterName,
			Backend: BackendIstari,
			Detail:  fmt.Sprintf("%s reported a mismatch (exit 5): %s", invocation, detail),
		}
	case 2:
		return istariErr("%s: usage/tooling error (exit 2): %s", invocation, detail)
	default:
		return istariErr("%s failed (exit %d): %s", invocation, exitCode, detail)
	}
}

// root resolves the istari repo root: the injected Root wins, otherwise the
// declaration env PIP_ISTARI_ROOT is read at call time. A missing or empty
// root, or one that is not an existing directory, fails with a named honest
// error — the transport never falls back to a phantom root.
func (a *IstariAdapter) root() (string, error) {
	root := a.Root
	if strings.TrimSpace(root) == "" {
		root = os.Getenv(RootEnvVar)
	}
	if strings.TrimSpace(root) == "" {
		return "", istariErr("%s is not set — the istari repo root the transport runs over is not declared; refusing to fall back or invent a root", RootEnvVar)
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return "", istariErr("%s names %q, which is not an existing directory: %v", RootEnvVar, root, err)
	}
	return root, nil
}

// python resolves the python binary path, failing with an error naming the
// backend and the missing binary when python3 cannot be found.
func (a *IstariAdapter) python() (string, error) {
	if a.PythonBin != "" {
		return a.PythonBin, nil
	}
	path, err := exec.LookPath("python3")
	if err != nil {
		return "", istariErr("backend unavailable: python3 not found on PATH: %w", err)
	}
	return path, nil
}

// TrustMismatchError is the honest trust failure of a verify mismatch: the
// backend's verify reported the artifact does not match (exit 5). It is
// never a pass — fail-closed, the mismatch surfaces as a named error.
type TrustMismatchError struct {
	// Adapter is the declared adapter name (e.g. "jai_istari").
	Adapter string
	// Backend is the backend that reported the mismatch.
	Backend string
	// Detail explains the mismatch as the backend reported it.
	Detail string
}

func (e *TrustMismatchError) Error() string {
	return fmt.Sprintf("trust: %s: %s: %s", e.Adapter, e.Backend, e.Detail)
}

// istariErr formats an error that always names the declared adapter and
// the backend: every honest failure carries "trust: jai_istari:
// jai_istari ...".
func istariErr(format string, args ...any) error {
	return fmt.Errorf("trust: %s: %s "+format, append([]any{DefaultAdapterName, BackendIstari}, args...)...)
}

// limitedBuffer is a bytes.Buffer that ingests at most limit bytes: it
// bounds the child's stdout the way io.LimitReader bounds a read, so a
// transport that streams an unbounded reply cannot grow PIP's memory.
// Writes beyond the limit are dropped and flagged; the caller turns the
// flag into an honest, named error.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int64
	over  bool
}

// Write implements io.Writer, ingesting at most limit bytes.
func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.over {
		return len(p), nil
	}
	room := l.limit - int64(l.buf.Len())
	if int64(len(p)) <= room {
		return l.buf.Write(p)
	}
	l.buf.Write(p[:room])
	l.over = true
	return len(p), nil
}
