package serve

// Tests for T2 visibility, bounds and concurrency (F10, F12, F13):
//   - broken event and session sinks are surfaced on stderr at serve
//     shutdown (Close), only when > 0, one honest line per sink;
//   - the run registry evicts old finished entries instead of growing
//     without bound, while keeping the finished-session 409 answer for a
//     bounded recent window;
//   - the JSON bodies of /api/prompt, /api/cancel, /api/sessions/discard and
//     /api/model are capped with http.MaxBytesReader: an oversized body
//     answers 400 with an honest error and exitCode 1, changing nothing.

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/session"
)

func blockerFileT2(t *testing.T) string {
	t.Helper()
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	return blocker
}

// TestServeCloseReportsBrokenSinks pins F10 at serve shutdown: a broken
// event sink and a broken session state sink are each surfaced on stderr
// by Close (through Options.Stderr), with the failure count and the sink
// named, only when > 0.
func TestServeCloseReportsBrokenSinks(t *testing.T) {
	t.Run("broken event sink", func(t *testing.T) {
		blocker := blockerFileT2(t)
		t.Setenv("PIP_EVENT_LOG", filepath.Join(blocker, "events.jsonl"))
		t.Setenv("PIP_EVENTS", "")
		t.Setenv("PIP_SESSION_DIR", "")
		var stderr bytes.Buffer
		h, err := New(Options{
			Dist:     t.TempDir(),
			Repo:     fixtureRepo,
			Provider: &serveConversationProvider{replies: []string{"ok"}},
			Resolver: "stub",
			Stderr:   &stderr,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
		closer, ok := h.(io.Closer)
		if !ok {
			t.Fatal("serve handler does not expose Close")
		}
		if err := closer.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if err := closer.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
		msg := stderr.String()
		if !strings.Contains(msg, "event sink") || !strings.Contains(msg, "failure") {
			t.Errorf("Close did not report the broken event sink on stderr:\n%s", msg)
		}
		if strings.Count(msg, "event sink") != 1 {
			t.Errorf("Close reported the broken event sink more than once:\n%s", msg)
		}
	})

	t.Run("broken session state sink", func(t *testing.T) {
		blocker := blockerFileT2(t)
		t.Setenv("PIP_EVENT_LOG", "")
		t.Setenv("PIP_EVENTS", "")
		t.Setenv("PIP_SESSION_DIR", "")
		var stderr bytes.Buffer
		h, err := New(Options{
			Dist:       t.TempDir(),
			Repo:       fixtureRepo,
			Provider:   &serveConversationProvider{replies: []string{"ok"}},
			Resolver:   "stub",
			SessionDir: filepath.Join(blocker, "state"),
			Stderr:     &stderr,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
		closer, ok := h.(io.Closer)
		if !ok {
			t.Fatal("serve handler does not expose Close")
		}
		if err := closer.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		msg := stderr.String()
		if !strings.Contains(msg, "session state sink") || !strings.Contains(msg, "failure") {
			t.Errorf("Close did not report the broken session state sink on stderr:\n%s", msg)
		}
	})

	t.Run("healthy sinks stay silent", func(t *testing.T) {
		t.Setenv("PIP_EVENT_LOG", "")
		t.Setenv("PIP_EVENTS", "")
		t.Setenv("PIP_SESSION_DIR", "")
		var stderr bytes.Buffer
		h, err := New(Options{
			Dist:     t.TempDir(),
			Repo:     fixtureRepo,
			Provider: &serveConversationProvider{replies: []string{"ok"}},
			Resolver: "stub",
			Stderr:   &stderr,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
		if closer, ok := h.(io.Closer); ok {
			_ = closer.Close()
		}
		if strings.Contains(stderr.String(), "sink") {
			t.Errorf("healthy sinks emitted a failure line:\n%s", stderr.String())
		}
	})
}

// TestRunRegistryEvictsOldFinishedSessions pins F12: finishing many runs
// keeps the 409 finished-session answer for a bounded recent window and
// evicts older finished entries (they become unknown, 404), so the registry
// never grows without bound.
func TestRunRegistryEvictsOldFinishedSessions(t *testing.T) {
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_SESSION_DIR", "")
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const total = 300
	for i := 0; i < total; i++ {
		id := fmt.Sprintf("sess-evict-%03d", i)
		rec := postPrompt(t, h, fmt.Sprintf(`{"prompt":"p","session":%q}`, id))
		if rec.Code != http.StatusOK {
			t.Fatalf("session %s: status = %d, want 200 (body: %s)", id, rec.Code, rec.Body.String())
		}
	}
	old := postCancel(t, h, `{"session":"sess-evict-000"}`)
	if old.Code != http.StatusNotFound {
		t.Errorf("cancel of the oldest finished session: status = %d, want 404 (evicted); body: %s", old.Code, old.Body.String())
	}
	recent := postCancel(t, h, fmt.Sprintf(`{"session":"sess-evict-%03d"}`, total-1))
	if recent.Code != http.StatusConflict {
		t.Errorf("cancel of a recent finished session: status = %d, want 409 (kept in the recent window); body: %s", recent.Code, recent.Body.String())
	}
}

func oversizedJSONBody(field, value string) string {
	big := strings.Repeat("a", 2<<20)
	if value != "" {
		big = value + big
	}
	return fmt.Sprintf(`{%q:%q}`, field, big)
}

// TestServeJSONBodyCapsRejectOversizedRequests pins F13: the JSON request
// bodies of /api/prompt, /api/cancel, /api/sessions/discard and /api/model
// are size-capped; an oversized body answers 400 with an honest error naming
// the cap and exitCode 1, and leaves stored state untouched.
func TestServeJSONBodyCapsRejectOversizedRequests(t *testing.T) {
	t.Run("prompt", func(t *testing.T) {
		stateDir := t.TempDir()
		t.Setenv("PIP_SESSION_DIR", stateDir)
		h := newTestHandler(t, t.TempDir())
		body := oversizedJSONBody("prompt", "")
		rec := postPrompt(t, h, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodePrompt(t, rec)
		if pr.OK || pr.ExitCode != 1 {
			t.Errorf("ok = %v, exitCode = %d, want false/1", pr.OK, pr.ExitCode)
		}
		if !strings.Contains(strings.ToLower(pr.Error), "limit") || !strings.Contains(pr.Error, "1048576") {
			t.Errorf("error does not name the body cap honestly:\n%s", pr.Error)
		}
		entries, err := os.ReadDir(stateDir)
		if err != nil {
			t.Fatalf("read state dir: %v", err)
		}
		if len(entries) != 0 {
			t.Errorf("oversized prompt wrote state: %v", entries)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		h := newTestHandler(t, t.TempDir())
		rec := postCancel(t, h, oversizedJSONBody("session", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
		}
		cr := decodeCancel(t, rec)
		if cr.OK || cr.ExitCode != 1 {
			t.Errorf("ok = %v, exitCode = %d, want false/1", cr.OK, cr.ExitCode)
		}
		if !strings.Contains(strings.ToLower(cr.Error), "limit") || !strings.Contains(cr.Error, "1048576") {
			t.Errorf("error does not name the body cap honestly:\n%s", cr.Error)
		}
	})

	t.Run("discard", func(t *testing.T) {
		stateDir := t.TempDir()
		t.Setenv("PIP_SESSION_DIR", stateDir)
		st := session.NewStore(stateDir)
		if err := st.Save(session.Record{SessionID: "sess-keep", Prompt: "p", Status: session.StatusCompleted}); err != nil {
			t.Fatalf("Save: %v", err)
		}
		h := newTestHandler(t, t.TempDir())
		rec := postDiscard(t, h, oversizedJSONBody("session", ""))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
		}
		dr := decodeDiscard(t, rec)
		if dr.OK || dr.ExitCode != 1 {
			t.Errorf("ok = %v, exitCode = %d, want false/1", dr.OK, dr.ExitCode)
		}
		if !strings.Contains(strings.ToLower(dr.Error), "limit") || !strings.Contains(dr.Error, "1048576") {
			t.Errorf("error does not name the body cap honestly:\n%s", dr.Error)
		}
		if _, err := os.Stat(filepath.Join(stateDir, "sess-keep.json")); err != nil {
			t.Errorf("oversized discard deleted a record: %v", err)
		}
	})

	t.Run("model", func(t *testing.T) {
		installFakeOmlx(t, liveModelsFixture, 0, "", `{"model":"qwen4","text":"Hola."}`)
		stateDir := t.TempDir()
		selectionPath := filepath.Join(stateDir, "model-selection.json")
		if err := os.WriteFile(selectionPath, []byte(`{"model":"small"}`), 0o644); err != nil {
			t.Fatalf("seed selection: %v", err)
		}
		h, err := New(Options{
			Dist:       t.TempDir(),
			Repo:       fixtureRepo,
			Provider:   &serveConversationProvider{replies: []string{"Hola."}},
			Resolver:   "stub",
			SessionDir: stateDir,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/model", strings.NewReader(oversizedJSONBody("model", "")))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
		}
		body := decodeJSONMap(t, rec.Body.Bytes())
		if body["ok"] != false || body["exitCode"] != float64(1) {
			t.Errorf("body = %v, want ok=false exitCode=1", body)
		}
		msg, _ := body["error"].(string)
		if !strings.Contains(strings.ToLower(msg), "limit") || !strings.Contains(msg, "1048576") {
			t.Errorf("error does not name the body cap honestly:\n%s", msg)
		}
		got, err := os.ReadFile(selectionPath)
		if err != nil {
			t.Fatalf("read selection: %v", err)
		}
		if strings.TrimSpace(string(got)) != `{"model":"small"}` {
			t.Errorf("oversized model request changed selection file: %q", string(got))
		}
	})
}
