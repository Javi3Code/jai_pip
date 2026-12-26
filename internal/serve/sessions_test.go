package serve

// Tests for the session management routes (S6/S7): GET /api/sessions lists
// the durable session records in PIP_SESSION_DIR — most recently active
// first, with the selector fields — and POST /api/sessions/discard deletes
// a session's record file (its residues). Both are additive: the frozen
// {ok, response|error, exitCode} envelope family stays exact, the store-
// disabled case is an honest empty list (never a crash), unknown and
// invalid ids answer with named errors, and a session with a run in flight
// is refused (cancel it first). Hermetic: fresh t.TempDir() state via
// PIP_SESSION_DIR — no machine state.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/session"
)

// sessionsResult decodes the GET /api/sessions envelope: success
// {"ok": true, "sessions": [...], "exitCode": 0}, failure
// {"ok": false, "error": ..., "exitCode": n}.
type sessionsResult struct {
	OK       bool `json:"ok"`
	Sessions []struct {
		ID            string `json:"id"`
		Status        string `json:"status"`
		Prompt        string `json:"prompt"`
		LastCompleted int    `json:"lastCompleted"`
		Repo          string `json:"repo"`
		Provider      string `json:"provider"`
	} `json:"sessions"`
	Error    string `json:"error"`
	ExitCode int    `json:"exitCode"`
}

func getSessions(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	return get(t, h, http.MethodGet, "/api/sessions")
}

func postDiscard(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/sessions/discard", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeSessions(t *testing.T, rec *httptest.ResponseRecorder) sessionsResult {
	t.Helper()
	var sr sessionsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &sr); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	return sr
}

// decodeDiscard decodes the discard envelope — the same honest envelope
// family as POST /api/cancel (cancelResult carries the identical shape).
func decodeDiscard(t *testing.T, rec *httptest.ResponseRecorder) cancelResult {
	t.Helper()
	return decodeCancel(t, rec)
}

// TestServeSessionsListEmpty pins the listing contract on a fresh
// declaration: an empty state directory answers 200 with the exact
// {"ok":true,"sessions":[],"exitCode":0} envelope — an honest empty list,
// never a crash and never invented records.
func TestServeSessionsListEmpty(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", t.TempDir())
	h := newTestHandler(t, t.TempDir())
	rec := getSessions(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := strings.TrimRight(rec.Body.String(), "\n"); got != `{"ok":true,"sessions":[],"exitCode":0}` {
		t.Errorf("list body = %s, want the exact {\"ok\":true,\"sessions\":[],\"exitCode\":0} envelope", got)
	}
}

// TestServeSessionsListStoreDisabled pins the honest empty signal: with
// PIP_SESSION_DIR unset (the store disabled) the listing answers ok:true
// with an empty session list — the selector sees "no sessions", never a
// crash and never a fake.
func TestServeSessionsListStoreDisabled(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", "")
	h := newTestHandler(t, t.TempDir())
	rec := getSessions(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := strings.TrimRight(rec.Body.String(), "\n"); got != `{"ok":true,"sessions":[],"exitCode":0}` {
		t.Errorf("list body with the store disabled = %s, want the exact empty-list envelope", got)
	}
}

// TestServeSessionsListPopulated pins the listing (S6): records come back
// most recently active first (the record's last write time, descending)
// carrying the selector fields — id, status, prompt, lastCompleted, repo,
// provider.
func TestServeSessionsListPopulated(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)
	st := session.NewStore(stateDir)
	base := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		id     string
		age    time.Duration
		status string
	}{
		{"sess-old", 2 * time.Hour, session.StatusCompleted},
		{"sess-new", 0, session.StatusRunning},
	} {
		rec := session.Record{
			SessionID:     tc.id,
			Repo:          fixtureRepo,
			Prompt:        "prompt of " + tc.id,
			Provider:      "stub",
			Plan:          []string{"step one"},
			LastCompleted: 0,
			Status:        tc.status,
		}
		if err := st.Save(rec); err != nil {
			t.Fatalf("Save(%s): %v", tc.id, err)
		}
		mtime := base.Add(-tc.age)
		if err := os.Chtimes(filepath.Join(stateDir, tc.id+".json"), mtime, mtime); err != nil {
			t.Fatalf("chtimes %s: %v", tc.id, err)
		}
	}
	h := newTestHandler(t, t.TempDir())
	resp := getSessions(t, h)
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", resp.Code, resp.Body.String())
	}
	sr := decodeSessions(t, resp)
	if !sr.OK || sr.ExitCode != 0 {
		t.Errorf("ok = %v, exitCode = %d, want true/0 (error: %q)", sr.OK, sr.ExitCode, sr.Error)
	}
	if len(sr.Sessions) != 2 {
		t.Fatalf("sessions = %d entries, want 2 (body: %s)", len(sr.Sessions), resp.Body.String())
	}
	if sr.Sessions[0].ID != "sess-new" || sr.Sessions[1].ID != "sess-old" {
		t.Errorf("sessions ordered %s, %s — want most recently active first (sess-new, sess-old)",
			sr.Sessions[0].ID, sr.Sessions[1].ID)
	}
	newest := sr.Sessions[0]
	if newest.Status != session.StatusRunning || newest.Prompt != "prompt of sess-new" ||
		newest.LastCompleted != 0 || newest.Repo != fixtureRepo || newest.Provider != "stub" {
		t.Errorf("entry fields wrong: %+v", newest)
	}
}

// TestServeSessionDiscard pins the discard route (S7) end to end: a valid
// id deletes the session's record file and answers the exact
// {"ok":true,"exitCode":0} envelope; an unknown id answers 404 with the
// named error; a traversal id answers 400 and deletes nothing; a
// malformed or empty request answers 400; and with the store disabled the
// route answers honestly (404 naming the disabled store) — never a fake
// success.
func TestServeSessionDiscard(t *testing.T) {
	t.Run("valid id deletes the record", func(t *testing.T) {
		stateDir := t.TempDir()
		t.Setenv("PIP_SESSION_DIR", stateDir)
		st := session.NewStore(stateDir)
		rec := session.Record{SessionID: "sess-doomed", Prompt: "p", Status: session.StatusCompleted}
		if err := st.Save(rec); err != nil {
			t.Fatalf("Save: %v", err)
		}
		h := newTestHandler(t, t.TempDir())
		resp := postDiscard(t, h, `{"session":"sess-doomed"}`)
		if resp.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", resp.Code, resp.Body.String())
		}
		if got := strings.TrimRight(resp.Body.String(), "\n"); got != `{"ok":true,"exitCode":0}` {
			t.Errorf("discard success body = %s, want the exact {\"ok\":true,\"exitCode\":0} envelope", got)
		}
		if _, err := os.Stat(filepath.Join(stateDir, "sess-doomed.json")); !os.IsNotExist(err) {
			t.Errorf("record file still present after discard: %v", err)
		}
		// The listing now reflects the discard: the session is gone.
		list := decodeSessions(t, getSessions(t, h))
		if len(list.Sessions) != 0 {
			t.Errorf("sessions after discard = %v, want none", list.Sessions)
		}
	})

	t.Run("unknown session is an honest 404", func(t *testing.T) {
		t.Setenv("PIP_SESSION_DIR", t.TempDir())
		h := newTestHandler(t, t.TempDir())
		resp := postDiscard(t, h, `{"session":"never-was"}`)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body: %s)", resp.Code, resp.Body.String())
		}
		dr := decodeDiscard(t, resp)
		if dr.OK {
			t.Error("ok = true, want false (never a fake success)")
		}
		if dr.ExitCode != 1 {
			t.Errorf("exitCode = %d, want 1", dr.ExitCode)
		}
		if !strings.Contains(dr.Error, "unknown session") || !strings.Contains(dr.Error, "never-was") {
			t.Errorf("error does not name the unknown session:\n%s", dr.Error)
		}
	})

	t.Run("traversal id is rejected and deletes nothing", func(t *testing.T) {
		root := t.TempDir()
		stateDir := filepath.Join(root, "state")
		t.Setenv("PIP_SESSION_DIR", stateDir)
		// A file one level above the state directory that the traversal id
		// "../escape" would resolve to: it must survive the rejected discard.
		outside := filepath.Join(root, "escape.json")
		if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
			t.Fatalf("write outside file: %v", err)
		}
		h := newTestHandler(t, t.TempDir())
		resp := postDiscard(t, h, `{"session":"../escape"}`)
		if resp.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400 (body: %s)", resp.Code, resp.Body.String())
		}
		dr := decodeDiscard(t, resp)
		if dr.OK || dr.ExitCode != 1 {
			t.Errorf("ok = %v, exitCode = %d, want false/1", dr.OK, dr.ExitCode)
		}
		if !strings.Contains(dr.Error, "invalid session id") {
			t.Errorf("error does not name the invalid session id:\n%s", dr.Error)
		}
		if _, err := os.Stat(outside); err != nil {
			t.Errorf("the traversal discard deleted the file outside the state directory: %v", err)
		}
	})

	t.Run("malformed and empty requests are honest 400s", func(t *testing.T) {
		t.Setenv("PIP_SESSION_DIR", t.TempDir())
		h := newTestHandler(t, t.TempDir())
		for _, body := range []string{`{"session":`, `{}`, `{"session":""}`, `"sess-x"`} {
			resp := postDiscard(t, h, body)
			if resp.Code != http.StatusBadRequest {
				t.Errorf("body %q: status = %d, want 400 (body: %s)", body, resp.Code, resp.Body.String())
				continue
			}
			dr := decodeDiscard(t, resp)
			if dr.OK || dr.ExitCode != 1 || dr.Error == "" {
				t.Errorf("body %q: ok = %v, exitCode = %d, error = %q, want false/1/named error", body, dr.OK, dr.ExitCode, dr.Error)
			}
		}
	})

	t.Run("store disabled answers honestly", func(t *testing.T) {
		t.Setenv("PIP_SESSION_DIR", "")
		h := newTestHandler(t, t.TempDir())
		resp := postDiscard(t, h, `{"session":"sess-x"}`)
		if resp.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404 (body: %s)", resp.Code, resp.Body.String())
		}
		dr := decodeDiscard(t, resp)
		if dr.OK {
			t.Error("ok = true, want false (never a fake success)")
		}
		if dr.ExitCode != 1 {
			t.Errorf("exitCode = %d, want 1", dr.ExitCode)
		}
		if !strings.Contains(dr.Error, "session state store disabled") {
			t.Errorf("error does not name the disabled store:\n%s", dr.Error)
		}
	})
}

// TestServeSessionDiscardRunningIsRefused pins the running-session
// semantics: a session with a run in flight is refused (409, named error)
// and its record survives — the live run's record is never deleted under
// it. Once the run has answered, the same discard succeeds (200) and the
// record file is gone. A record whose status is "running" with no run in
// the registry (a crashed run) is stale residue: the route does not
// consult the record status, only the registry.
func TestServeSessionDiscardRunningIsRefused(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)
	p := &blockingProvider{entered: make(chan string, 4), release: make(chan struct{})}
	h := newBlockingHandler(t, p)

	// Start a run under a declared session id; it blocks on its first step
	// with its running record already written (the step-boundary save).
	type promptResult struct{ rec *httptest.ResponseRecorder }
	promptDone := make(chan promptResult, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/prompt",
			strings.NewReader(`{"prompt":"p","session":"sess-live"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		promptDone <- promptResult{rec}
	}()
	select {
	case <-p.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the run never started its first step")
	}
	recordPath := filepath.Join(stateDir, "sess-live.json")
	if _, err := os.Stat(recordPath); err != nil {
		t.Fatalf("the running session's record is not on disk: %v", err)
	}

	// Discarding the live session is refused honestly: 409, the named
	// running error, and the record survives.
	resp := postDiscard(t, h, `{"session":"sess-live"}`)
	if resp.Code != http.StatusConflict {
		t.Fatalf("discard of a running session: status = %d, want 409 (body: %s)", resp.Code, resp.Body.String())
	}
	dr := decodeDiscard(t, resp)
	if dr.OK {
		t.Error("ok = true, want false (never a fake success)")
	}
	if dr.ExitCode != 1 {
		t.Errorf("exitCode = %d, want 1", dr.ExitCode)
	}
	if !strings.Contains(dr.Error, "still running") || !strings.Contains(dr.Error, "sess-live") {
		t.Errorf("error does not name the running session:\n%s", dr.Error)
	}
	if _, err := os.Stat(recordPath); err != nil {
		t.Errorf("the refused discard deleted the live session's record: %v", err)
	}

	// Let the run answer, then discard the finished session: 200 and the
	// record file is gone.
	close(p.release)
	select {
	case res := <-promptDone:
		if res.rec.Code != http.StatusOK {
			t.Fatalf("run status = %d, want 200 (body: %s)", res.rec.Code, res.rec.Body.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run never completed after release")
	}
	resp = postDiscard(t, h, `{"session":"sess-live"}`)
	if resp.Code != http.StatusOK {
		t.Fatalf("discard after the run finished: status = %d, want 200 (body: %s)", resp.Code, resp.Body.String())
	}
	if got := strings.TrimRight(resp.Body.String(), "\n"); got != `{"ok":true,"exitCode":0}` {
		t.Errorf("discard success body = %s, want the exact {\"ok\":true,\"exitCode\":0} envelope", got)
	}
	if _, err := os.Stat(recordPath); !os.IsNotExist(err) {
		t.Errorf("record file still present after discard: %v", err)
	}
}

// TestServeSessionRoutesMethodGuard pins the route surface: GET
// /api/sessions/discard and POST /api/sessions are 404 — each route answers
// only its declared method, like every other exposed route.
func TestServeSessionRoutesMethodGuard(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", t.TempDir())
	h := newTestHandler(t, t.TempDir())
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/sessions"},
		{http.MethodGet, "/api/sessions/discard"},
		{http.MethodDelete, "/api/sessions/discard"},
		{http.MethodPut, "/api/sessions"},
	}
	for _, tc := range cases {
		rec := get(t, h, tc.method, tc.path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404 (body: %s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}
