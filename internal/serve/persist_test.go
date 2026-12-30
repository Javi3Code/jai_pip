package serve

// Tests for the durable session state store in serve (S3): a serve run
// persists its session record under the run's session id — the client's
// cancel handle — when PIP_SESSION_DIR is declared, so `pip resume
// <session>` can continue a serve run. The integration is additive: the
// frozen /api/prompt response shapes stay exact, default off writes no
// state, and a broken sink is counted and ignored — persistence never fails
// a run. Hermetic: the stub wiring, fresh t.TempDir() state — no processes,
// no machine state.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/session"
)

// TestServePersistsSessionStateUnderCancelHandle pins the additive
// integration: with PIP_SESSION_DIR declared, a /api/prompt run writes its
// session record under the run's session id (the cancel handle), completed
// with every step preserved — and the success shape stays exact: the
// frozen {ok, response, exitCode} family plus the additive "session"
// field (the run's session id), and nothing else.
func TestServePersistsSessionStateUnderCancelHandle(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)
	// The stand-in proposes two commands before answering: the record
	// carries those executed proposals as its plan.
	h, err := New(Options{
		Dist: t.TempDir(),
		Repo: fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{
			"PROPOSE CMD: step one",
			"PROPOSE CMD: step two",
			"stub: {{prompt}}",
		}},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-persist"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	// The success shape stays exact: the frozen family plus the additive
	// session field, the additive turn messages and the additive turn cards
	// (wave 6: the stand-in's two proposals each produced an honest card), no
	// other keys.
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if len(body) != 6 {
		t.Errorf("response keys = %v, want exactly [ok response exitCode session messages cards] (frozen family + additive session, messages and cards)", body)
	}
	if body["session"] != "sess-persist" {
		t.Errorf("session = %v, want the run's session id", body["session"])
	}
	if body["ok"] != true || body["exitCode"] != float64(0) {
		t.Errorf("response = %v, want ok=true exitCode=0", body)
	}

	got, err := session.NewStore(stateDir).Load("sess-persist")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Status != session.StatusCompleted || got.LastCompleted != 1 || len(got.Results) != 2 {
		t.Errorf("record = %+v, want completed/1/2 results (the stand-in proposes 2 commands)", got)
	}
	if got.SessionID != "sess-persist" || got.Repo != fixtureRepo || got.Prompt != "p" {
		t.Errorf("record identity wrong: %+v", got)
	}
	if len(got.Plan) != 2 || got.Plan[0] != "step one" || got.Plan[1] != "step two" {
		t.Errorf("record plan = %q, want the 2 executed proposals", got.Plan)
	}
}

// TestServeDefaultOffWritesNoState pins the opt-in declaration at the serve
// level: with PIP_SESSION_DIR unset the run behaves exactly as before — 200,
// the frozen shape, no state written.
func TestServeDefaultOffWritesNoState(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", "")
	h := newTestHandler(t, t.TempDir())

	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-off"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("default-off run wrote state: %v", entries)
	}
}

// TestServeBrokenStateSinkIsNeutral pins the S3 neutrality rule at the
// serve level: a state location that cannot be written is counted and
// ignored — the run still answers 200 with the frozen shape; persistence
// never fails a run.
func TestServeBrokenStateSinkIsNeutral(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	t.Setenv("PIP_SESSION_DIR", filepath.Join(blocker, "state"))
	h := newTestHandler(t, t.TempDir())

	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-broken"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — a broken state sink never fails a run (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Errorf("response does not carry the frozen success shape:\n%s", rec.Body.String())
	}
}
