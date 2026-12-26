package memory

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeRhizScriptRel is the fake rhiz binary (same pattern as
// internal/faust/testdata/fake_faust.sh and the provider package's fake
// omlx-client): it emits the documented public-CLI document shape from
// $FAKE_RHIZ_DIR and never touches the real binary, the network or any
// machine state.
const fakeRhizScriptRel = "testdata/fake_rhiz.sh"

// The documented public surfaces PIP consumes (jai_rizhoma's `rhiz` CLI):
// `search --query <q>` ranks the wiki's notes and `context --query <q>
// --max-tokens <n>` emits a token-budgeted bundle — each emitting the one
// stable JSON document on stdout, exit codes 0/1/2 (ok/runtime/usage).
// The fixtures below mirror the envelope shape observed against the
// installed v2.1.0 Rust CLI (tag v2.1.0 = 58287d1; the observation record
// is docs/versions-policy.md): PIP returns the document verbatim and
// checks only exit code + non-empty stdout, so the fixtures carry the
// observed top-level members. The shape itself is executable-pinned by
// rhizoma_surface_test.go (fixture shape assertions plus a live probe that
// runs only when explicitly opted in with PIP_RHIZ_LIVE=1), so a fixture
// that drifts from the real CLI fails a test.
const searchDoc = `{"abstain_reason":null,"abstained":false,"degraded_reason":null,"degraded_reasons":[],"explanations":[],"features":{},"plan_trace":{},"results":[{"id":"m1","title":"Deployment","content":"The product ships as a zero-dependency wheel.","tier":"note","fusion_score":0.91}]}`
const contextDoc = `{"command":"context","query":"deployment","text":"The product ships as a zero-dependency wheel.","items":[{"id":"m1"}],"dropped":[],"tokens_used":12,"max_tokens":2000,"truncated":false,"store":"store.sqlite3","plan_id":"plan-v1-R8","semantic_provider":true}`

// fakeRhiz prepares the fake rhiz binary with the given search/context
// responses and returns its path. The fixture is copied into the temp dir
// (the CLI-level helper pattern, cmd/pip/main_test.go): tests never chmod
// or otherwise mutate the checked-in testdata file, so they run against a
// read-only checkout too.
func fakeRhiz(t *testing.T, searchOut string, searchExit int, searchErr string, contextOut string, contextExit int, contextErr string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_RHIZ_DIR", dir)
	src, err := filepath.Abs(fakeRhizScriptRel)
	if err != nil {
		t.Fatalf("resolve fake rhiz script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake rhiz script: %v", err)
	}
	bin := filepath.Join(dir, "rhiz")
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatalf("write fake rhiz: %v", err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("search.out", searchOut)
	write("search.exit", strconv.Itoa(searchExit))
	if searchErr != "" {
		write("search.err", searchErr)
	}
	write("context.out", contextOut)
	write("context.exit", strconv.Itoa(contextExit))
	if contextErr != "" {
		write("context.err", contextErr)
	}
	return bin
}

// TestRhizomaAdapterName pins the declared adapter name: the default
// memory adapter stays "rhizoma".
func TestRhizomaAdapterName(t *testing.T) {
	a := &RhizomaAdapter{}
	if name := a.Name(); name != "rhizoma" {
		t.Errorf("Name() = %q, want %q (the declared default memory adapter name)", name, "rhizoma")
	}
}

// TestRhizomaSearchCallsRhizSearch pins the public-CLI call surface: Search
// is
// exactly one `rhiz search --query <q>` invocation over the public CLI, and
// the backend's public document comes back verbatim — PIP never imports
// Rhizoma's modules and never reshapes the document.
func TestRhizomaSearchCallsRhizSearch(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 0, "", contextDoc, 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(t.Context(), "deployment")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if got != searchDoc {
		t.Errorf("Search document = %q, want the backend's public document verbatim", got)
	}
	// Pin the documented invocation: the one line `search --query deployment`.
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_RHIZ_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.TrimSpace(string(data)) != "search --query deployment" {
		t.Errorf("calls.log = %q, want exactly the `search --query deployment` invocation", strings.TrimSpace(string(data)))
	}
}

// TestRhizomaContextCallsRhizContext pins the same honesty for Context: one
// `rhiz context --query <q> --max-tokens <n>` invocation, the backend's
// bundle document back verbatim.
func TestRhizomaContextCallsRhizContext(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 0, "", contextDoc, 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Context(t.Context(), "deployment", 2000)
	if err != nil {
		t.Fatalf("Context: %v", err)
	}
	if got != contextDoc {
		t.Errorf("Context document = %q, want the backend's public bundle document verbatim", got)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_RHIZ_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.TrimSpace(string(data)) != "context --query deployment --max-tokens 2000" {
		t.Errorf("calls.log = %q, want exactly the `context --query deployment --max-tokens 2000` invocation", strings.TrimSpace(string(data)))
	}
}

// TestRhizomaMissingBinary pins the honesty rule: when the `rhiz` CLI is
// unavailable the adapter fails honestly naming the backend and the missing
// binary — never a silent fallback, never a fake success — and returns no
// answer (no partial or invented answer).
func TestRhizomaMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-rhiz")
	a := &RhizomaAdapter{Bin: missing}
	got, err := a.Search(t.Context(), "deployment")
	if err == nil {
		t.Fatal("Search with a missing binary: expected error, got nil (a fake success)")
	}
	if got != "" {
		t.Errorf("Search returned an answer despite the missing backend: %q (an invented answer)", got)
	}
	for _, want := range []string{"rhizoma", "Rhizoma", "rhiz", missing} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q:\n%s", want, err)
		}
	}
	gotCtx, errCtx := a.Context(t.Context(), "deployment", 2000)
	if errCtx == nil {
		t.Fatal("Context with a missing binary: expected error, got nil (a fake success)")
	}
	if gotCtx != "" {
		t.Errorf("Context returned an answer despite the missing backend: %q", gotCtx)
	}
	if !strings.Contains(errCtx.Error(), "Rhizoma") || !strings.Contains(errCtx.Error(), "rhiz") {
		t.Errorf("Context error does not name the backend and the missing binary:\n%s", errCtx)
	}
}

// TestRhizomaNotOnPath pins the same honesty rule for the PATH resolution:
// with no rhiz anywhere on PATH, the adapter fails naming the backend and
// the missing binary.
func TestRhizomaNotOnPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // hermetic: no rhiz anywhere
	a := &RhizomaAdapter{}
	got, err := a.Search(t.Context(), "deployment")
	if err == nil {
		t.Fatal("Search with no rhiz on PATH: expected error, got nil (a fake success)")
	}
	if got != "" {
		t.Errorf("Search returned an answer despite the unavailable backend: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
	if !strings.Contains(err.Error(), "rhiz") {
		t.Errorf("error does not name the missing binary:\n%s", err)
	}
}

// TestRhizomaBackendFailure pins the backend-failure rule: a failed backend
// call (a non-zero
// rhiz exit) surfaces as an error naming the backend and carrying the tool's
// stderr — no partial or invented answer.
func TestRhizomaBackendFailure(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 1, "store locked", "", 1, "store locked")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(t.Context(), "deployment")
	if err == nil {
		t.Fatal("Search with a failing rhiz: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Search returned a partial answer on a failed call: %q", got)
	}
	for _, want := range []string{"rhizoma", "Rhizoma", "rhiz", "store locked"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not carry %q:\n%s", want, err)
		}
	}
	gotCtx, errCtx := a.Context(t.Context(), "deployment", 2000)
	if errCtx == nil {
		t.Fatal("Context with a failing rhiz: expected error, got nil")
	}
	if gotCtx != "" {
		t.Errorf("Context returned a partial answer on a failed call: %q", gotCtx)
	}
	if !strings.Contains(errCtx.Error(), "Rhizoma") || !strings.Contains(errCtx.Error(), "store locked") {
		t.Errorf("Context error does not name the backend and carry the stderr:\n%s", errCtx)
	}
}

// TestRhizomaEmptyDocument pins the no-invented-answer rule for an empty
// reply: a backend that emits no document fails honestly instead of PIP
// fabricating one.
func TestRhizomaEmptyDocument(t *testing.T) {
	bin := fakeRhiz(t, "", 0, "", "", 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(t.Context(), "deployment")
	if err == nil {
		t.Fatal("Search with an empty backend document: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Search fabricated an answer: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
}

// TestRhizomaEmptyQueryIsRefused pins the input honesty: an empty query is
// refused naming the backend, and the backend is never invoked with it
// (rhiz itself rejects an empty --query as a usage error).
func TestRhizomaEmptyQueryIsRefused(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 0, "", contextDoc, 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(t.Context(), "   ")
	if err == nil {
		t.Fatal("Search with an empty query: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Search returned an answer for an empty query: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("FAKE_RHIZ_DIR"), "calls.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the backend was invoked with an empty query (calls.log: %v)", err)
	}
}

// TestRhizomaNonPositiveTokenBudgetIsRefused pins the budget honesty:
// `rhiz context` requires a strict positive token budget; a non-positive one
// is refused naming the backend without invoking it.
func TestRhizomaNonPositiveTokenBudgetIsRefused(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 0, "", contextDoc, 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Context(t.Context(), "deployment", 0)
	if err == nil {
		t.Fatal("Context with a zero token budget: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Context returned an answer for a zero budget: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("FAKE_RHIZ_DIR"), "calls.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the backend was invoked with a non-positive budget (calls.log: %v)", err)
	}
}

// TestRhizomaCancelledContextNamesBackend pins the honesty rule for the
// cancellation path (the jai_inference R3 lineage): a cancelled or timed-out
// memory call fails with an error naming the backend — never a bare context
// error that leaves the exit-2 message anonymous.
func TestRhizomaCancelledContextNamesBackend(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 0, "", contextDoc, 0, "")
	if err := os.WriteFile(filepath.Join(os.Getenv("FAKE_RHIZ_DIR"), "search.sleep"), []byte("2"), 0o644); err != nil {
		t.Fatalf("write search.sleep: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(ctx, "deployment")
	if err == nil {
		t.Fatal("Search with a timed-out context: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Search returned an answer on a cancelled call: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") || !strings.Contains(err.Error(), "rhiz") {
		t.Errorf("error does not name the backend and the binary:\n%s", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error does not wrap the context cause:\n%s", err)
	}
}

// TestRhizomaDefaultDeadlineNamesBackend pins the default invocation
// deadline: when the caller's context carries no deadline of its own, the
// invocation is bounded anyway, and a hung rhiz fails with an error naming
// the backend.
func TestRhizomaDefaultDeadlineNamesBackend(t *testing.T) {
	bin := fakeRhiz(t, searchDoc, 0, "", contextDoc, 0, "")
	if err := os.WriteFile(filepath.Join(os.Getenv("FAKE_RHIZ_DIR"), "search.sleep"), []byte("2"), 0o644); err != nil {
		t.Fatalf("write search.sleep: %v", err)
	}
	a := &RhizomaAdapter{Bin: bin, callTimeout: 200 * time.Millisecond}
	got, err := a.Search(t.Context(), "deployment")
	if err == nil {
		t.Fatal("Search with a hung rhiz and no caller deadline: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Search returned an answer on a timed-out call: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error does not wrap the deadline cause:\n%s", err)
	}
}

// TestRhizomaReplyExceedsIngestionBound pins the ingestion bound: a backend
// that streams more than the named bound fails with a named error instead of
// growing PIP without bound (the jai_inference R3/R4 lineage).
func TestRhizomaReplyExceedsIngestionBound(t *testing.T) {
	bin := fakeRhiz(t, strings.Repeat("x", maxMemoryReplyBytes+1), 0, "", "", 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(t.Context(), "deployment")
	if err == nil {
		t.Fatal("Search with an over-bound reply: expected error, got nil")
	}
	if got != "" {
		t.Errorf("Search returned an over-bound answer: %q", got)
	}
	if !strings.Contains(err.Error(), "Rhizoma") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
	if !strings.Contains(err.Error(), "bound") {
		t.Errorf("error does not name the ingestion bound:\n%s", err)
	}
}

// TestRhizomaReplyAtIngestionBoundSucceeds pins the other side of the
// ingestion bound (the verifier's durable regression pin): a reply of
// EXACTLY maxMemoryReplyBytes succeeds — the bound itself is within bound.
// The over-bound side is pinned by TestRhizomaReplyExceedsIngestionBound.
func TestRhizomaReplyAtIngestionBoundSucceeds(t *testing.T) {
	bin := fakeRhiz(t, strings.Repeat("x", maxMemoryReplyBytes), 0, "", "", 0, "")
	a := &RhizomaAdapter{Bin: bin}
	got, err := a.Search(t.Context(), "deployment")
	if err != nil {
		t.Fatalf("Search with a reply of exactly the bound: %v", err)
	}
	if len(got) != maxMemoryReplyBytes {
		t.Errorf("document length = %d, want %d (the bound itself is within bound)", len(got), maxMemoryReplyBytes)
	}
}
