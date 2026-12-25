package memory

// RhizomaAdapter is the default memory adapter's transport: it
// consumes Rhizoma only through its public CLI surface — the `rhiz` binary
// (`rhiz search --query <q>`, `rhiz context --query <q> --max-tokens <n>`,
// each emitting the one stable JSON document on stdout, exit codes 0/1/2) —
// and never by importing Rhizoma's Python modules. PIP consumes only that
// documented public surface — never the store's private internals, never
// invented flags — and returns the backend's public document verbatim: no
// reshaping, no invented answer.
//
// Honesty: when the CLI is unavailable the adapter fails honestly
// naming the backend and the missing binary — never a silent fallback,
// never a fake success. A failed backend call (a non-zero rhiz exit, an
// empty document, a cancelled or timed-out invocation, an over-bound reply)
// surfaces as an error naming the backend with no partial or invented
// answer. Inside the loop the retrieval is best-effort (S3): the error is
// reported honestly in the session event stream (MEMORY_RETRIEVED outcome
// error) and never fails the run.
//
// The binary path is injectable (Bin, the internal/faust Client pattern);
// empty resolves "rhiz" from PATH at call time — never at resolution time,
// so declaring the adapter never depends on the backend's presence — so
// tests run offline against a fake binary with no network and no real
// store.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const (
	// maxMemoryReplyBytes bounds how much of one rhiz document PIP ingests
	// into memory: the documented public surface is a single small JSON
	// document, so 1 MiB is a generous ceiling. A reply beyond the bound
	// fails the call with a named error instead of growing PIP without
	// bound (the jai_inference R3/R4 ingestion-bound lineage).
	maxMemoryReplyBytes = 1 << 20

	// rhizCallTimeout bounds one rhiz invocation when the caller's context
	// carries no deadline of its own: a single search or context bundle
	// against the local store; a call still running after this long is a
	// hung transport and fails honestly.
	rhizCallTimeout = 2 * time.Minute
)

// RhizomaAdapter adapts the rhiz public CLI to the memory Adapter
// interface.
type RhizomaAdapter struct {
	// Bin is the rhiz binary path. Empty resolves "rhiz" from PATH at call
	// time.
	Bin string
	// callTimeout bounds one invocation when the caller's context carries
	// no deadline of its own; zero means the package default
	// (rhizCallTimeout). Unexported: tests may shorten it, the CLI never
	// sets it.
	callTimeout time.Duration
}

// Name implements Adapter: the declared default memory adapter name.
func (a *RhizomaAdapter) Name() string { return DefaultAdapterName }

// Search implements Adapter: one `rhiz search --query <query>` invocation;
// the backend's public document comes back verbatim.
func (a *RhizomaAdapter) Search(ctx context.Context, query string) (string, error) {
	if strings.TrimSpace(query) == "" {
		return "", rhizomaErr("search: empty query — refusing to invoke the backend, no answer invented")
	}
	return a.run(ctx, "search", "--query", query)
}

// Context implements Adapter: one `rhiz context --query <query> --max-tokens
// <maxTokens>` invocation under the caller's strict token budget; the
// backend's bundle document comes back verbatim.
func (a *RhizomaAdapter) Context(ctx context.Context, query string, maxTokens int) (string, error) {
	if strings.TrimSpace(query) == "" {
		return "", rhizomaErr("context: empty query — refusing to invoke the backend, no answer invented")
	}
	if maxTokens <= 0 {
		return "", rhizomaErr("context: max-tokens must be a positive token budget, got %d", maxTokens)
	}
	return a.run(ctx, "context", "--query", query, "--max-tokens", strconv.Itoa(maxTokens))
}

// run runs one rhiz CLI invocation and returns the backend's public
// document verbatim. Every failure names the backend and the binary — a
// missing binary, a non-zero exit, a cancelled or timed-out call, an
// over-bound reply, an empty document.
func (a *RhizomaAdapter) run(ctx context.Context, command string, args ...string) (string, error) {
	bin, err := a.binary()
	if err != nil {
		return "", err
	}
	// Bound the invocation: a caller deadline wins; otherwise apply the
	// package default so a hung rhiz cannot pin the run forever.
	if _, ok := ctx.Deadline(); !ok {
		timeout := a.callTimeout
		if timeout == 0 {
			timeout = rhizCallTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{command}, args...)...)
	var stdout limitedBuffer
	stdout.limit = maxMemoryReplyBytes
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		// Honesty rule (the jai_inference R3 lineage): the failure names
		// the backend even when the cause is cancellation or the call
		// deadline — never a bare ctx.Err() that leaves the exit-2 message
		// anonymous.
		return "", rhizomaErr("rhiz %s: %w", command, ctx.Err())
	}
	if stdout.over {
		return "", rhizomaErr("rhiz %s: reply exceeded the %d-byte ingestion bound", command, maxMemoryReplyBytes)
	}
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		// The binary could not be started: the CLI is unavailable.
		return "", rhizomaErr("backend unavailable: cannot run rhiz binary %q: %w", bin, runErr)
	}
	if exitErr != nil {
		reason := strings.TrimSpace(stderr.String())
		if reason == "" {
			reason = "no stderr"
		}
		return "", rhizomaErr("rhiz %s failed (exit %d): %s", command, exitErr.ExitCode(), reason)
	}
	doc := strings.TrimSpace(stdout.buf.String())
	if doc == "" {
		// The public surface always emits one document; an empty reply is
		// a failure, never an empty-but-ok answer.
		return "", rhizomaErr("rhiz %s returned an empty document — no answer invented", command)
	}
	return doc, nil
}

// binary resolves the rhiz binary path, failing with an error naming the
// backend and the missing binary when the CLI cannot be found.
func (a *RhizomaAdapter) binary() (string, error) {
	if a.Bin != "" {
		return a.Bin, nil
	}
	path, err := exec.LookPath("rhiz")
	if err != nil {
		return "", rhizomaErr("backend unavailable: rhiz CLI not found on PATH: %w", err)
	}
	return path, nil
}

// rhizomaErr formats an error that always names the declared adapter and
// the backend: every honest failure carries "memory: rhizoma:
// Rhizoma ...".
func rhizomaErr(format string, args ...any) error {
	return fmt.Errorf("memory: %s: %s "+format, append([]any{DefaultAdapterName, BackendRhizoma}, args...)...)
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
