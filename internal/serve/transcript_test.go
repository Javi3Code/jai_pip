package serve

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/session"
)

func TestGetTranscriptFromSessionRecord(t *testing.T) {
	stateDir := t.TempDir()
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

	// Session with no record yet: 200 with messages: [].
	rec := get(t, h, http.MethodGet, "/api/transcript?session=fresh-session")
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"messages":[]`) {
		t.Errorf("fresh body does not carry an empty messages array: %s", rec.Body.String())
	}
	body := decodeJSONMap(t, rec.Body.Bytes())
	if body["ok"] != true || body["session"] != "fresh-session" {
		t.Errorf("fresh body = %v, want ok=true session=fresh-session", body)
	}
	if _, has := body["exitCode"]; has {
		t.Errorf("success body carries exitCode: %v", body)
	}
	if len(body) != 3 {
		t.Errorf("success keys = %v, want exactly [ok session messages]", body)
	}

	// Existing record: messages come from the session record store.
	st := session.NewStore(stateDir)
	wantMessages := []session.Message{
		{Role: "user", Text: "hola"},
		{Role: "assistant", Text: "PROPOSE CMD: echo hi"},
		{Role: "observation", Text: `command "echo hi" exited 0:\nhi`},
		{Role: "assistant", Text: "Listo."},
	}
	if err := st.Save(session.Record{
		SessionID:     "recorded-session",
		Repo:          fixtureRepo,
		Prompt:        "hola",
		Provider:      "conversation-stub",
		LastCompleted: -1,
		Messages:      wantMessages,
		Status:        session.StatusCompleted,
	}); err != nil {
		t.Fatalf("Save record: %v", err)
	}
	rec = get(t, h, http.MethodGet, "/api/transcript?session=recorded-session")
	if rec.Code != http.StatusOK {
		t.Fatalf("recorded: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var tr struct {
		OK       bool   `json:"ok"`
		Session  string `json:"session"`
		Messages []struct {
			Role string `json:"role"`
			Text string `json:"text"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil {
		t.Fatalf("decode transcript: %v", err)
	}
	if !tr.OK || tr.Session != "recorded-session" {
		t.Errorf("transcript envelope = %+v, want ok/session", tr)
	}
	if len(tr.Messages) != len(wantMessages) {
		t.Fatalf("messages = %+v, want %+v", tr.Messages, wantMessages)
	}
	for i, m := range tr.Messages {
		if m.Role != wantMessages[i].Role || m.Text != wantMessages[i].Text {
			t.Errorf("messages[%d] = %+v, want %+v", i, m, wantMessages[i])
		}
	}
}

func TestGetTranscriptMalformedSessionIs400(t *testing.T) {
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	for _, id := range []string{"", "../escape", "..", ".", "a/b", "/absolute", "model-selection"} {
		t.Run(id, func(t *testing.T) {
			rec := get(t, h, http.MethodGet, "/api/transcript?session="+id)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("id %q: status = %d, want 400 (body: %s)", id, rec.Code, rec.Body.String())
			}
			body := decodeJSONMap(t, rec.Body.Bytes())
			if body["ok"] != false || body["exitCode"] != float64(1) {
				t.Errorf("body = %v, want ok=false exitCode=1", body)
			}
			if _, has := body["messages"]; has {
				t.Errorf("failure body carries messages: %v", body)
			}
		})
	}
}

// TestGetTranscriptReservedModelSelectionIDIs400 pins the reserved-id guard:
// the session record store reserves the id "model-selection" because that id
// would name the persisted model selection file
// (<session-dir>/model-selection.json), not a session record. GET
// /api/transcript?session=model-selection must therefore answer 400 with
// exitCode 1 even when the selection file exists, never reading or reporting
// that file as a session record, and the rejected request leaves the stored
// selection untouched.
func TestGetTranscriptReservedModelSelectionIDIs400(t *testing.T) {
	stateDir := t.TempDir()
	selectionPath := filepath.Join(stateDir, "model-selection.json")
	if err := os.WriteFile(selectionPath, []byte(`{"model":"qwen4"}`), 0o644); err != nil {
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
	rec := get(t, h, http.MethodGet, "/api/transcript?session=model-selection")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
	}
	body := decodeJSONMap(t, rec.Body.Bytes())
	if body["ok"] != false || body["exitCode"] != float64(1) {
		t.Errorf("body = %v, want ok=false exitCode=1", body)
	}
	if msg, _ := body["error"].(string); !strings.Contains(msg, "invalid session id") {
		t.Errorf("error = %q, want the invalid session id rejection", msg)
	}
	if _, has := body["messages"]; has {
		t.Errorf("failure body carries messages: %v", body)
	}
	if _, has := body["session"]; has {
		t.Errorf("failure body carries session: %v", body)
	}
	got, err := os.ReadFile(selectionPath)
	if err != nil {
		t.Fatalf("read selection: %v", err)
	}
	if string(got) != `{"model":"qwen4"}` {
		t.Errorf("rejected request changed the selection file: %q", string(got))
	}
}

func TestPromptResponseCarriesAdditiveTurnMessages(t *testing.T) {
	stateDir := t.TempDir()
	p := &serveConversationProvider{replies: []string{
		"PROPOSE CMD: step one",
		"done after proposal",
	}}
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   p,
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"hola","session":"sess-msgs"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var pr struct {
		OK       bool   `json:"ok"`
		Response string `json:"response"`
		Session  string `json:"session"`
		Messages []struct {
			Role string `json:"role"`
			Text string `json:"text"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("decode prompt response: %v", err)
	}
	if !pr.OK || pr.Response != "done after proposal" || pr.Session != "sess-msgs" {
		t.Fatalf("prompt response = %+v", pr)
	}
	roles := make([]string, len(pr.Messages))
	for i, m := range pr.Messages {
		roles[i] = m.Role
	}
	wantRoles := []string{"user", "assistant", "observation", "assistant"}
	if strings.Join(roles, ",") != strings.Join(wantRoles, ",") {
		t.Fatalf("messages roles = %v, want %v (messages: %+v)", roles, wantRoles, pr.Messages)
	}
	if pr.Messages[0].Text != "hola" {
		t.Errorf("first message text = %q, want hola", pr.Messages[0].Text)
	}
	if !strings.Contains(pr.Messages[2].Text, "step one") {
		t.Errorf("observation text = %q, want the command observation", pr.Messages[2].Text)
	}

	// Turn 2 in the same session: the additive messages carry only what this
	// turn added, never the prior history.
	p.replies = []string{"Seguimos."}
	p.calls = 0
	rec = postPrompt(t, h, `{"prompt":"y ahora?","session":"sess-msgs"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("turn 2: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("decode turn 2 response: %v", err)
	}
	if len(pr.Messages) != 2 {
		t.Fatalf("turn 2 messages = %+v, want only [user, assistant]", pr.Messages)
	}
	if pr.Messages[0].Role != "user" || pr.Messages[0].Text != "y ahora?" {
		t.Errorf("turn 2 messages[0] = %+v, want user/y ahora?", pr.Messages[0])
	}
	if pr.Messages[1].Role != "assistant" || pr.Messages[1].Text != "Seguimos." {
		t.Errorf("turn 2 messages[1] = %+v, want assistant/Seguimos.", pr.Messages[1])
	}
}

func TestTranscriptRouteWrongMethodIs404(t *testing.T) {
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/transcript?session=x", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/transcript status = %d, want 404", rec.Code)
	}
}
