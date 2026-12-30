package serve

// Tests for the session-lifecycle honesty work (Slice E): the
// /api/prompt boundary validates the client-supplied session id before
// the run registers (E1-a), the success envelope returns the run's
// session id additively (E1-b), the session state directory resolves by
// precedence — flag > PIP_SESSION_DIR > the gitignored local default, so
// sessions persist by default (E1-c) — and continuing a session that has
// a durable record preserves the prior conversation as real context
// instead of silently overwriting it (E1-d). Hermetic: stub wiring and
// the fake jai_faust harness, fresh t.TempDir() state — no processes, no
// machine state.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// --- E1-a: the boundary validates the client-supplied session id ---

// TestPromptRejectsInvalidSessionIDBeforeRunning pins the boundary
// guard: a client-supplied session id that cannot name a record file (a
// traversal, a separator, "." or "..") is rejected with an honest 400 /
// exitCode 1 BEFORE the run registers — the loop never runs (the fake
// faust is never invoked), no state is written, and the run registry is
// not polluted (a valid id still runs afterwards). An invalid id never
// "succeeds" with a silent persistence no-op.
func TestPromptRejectsInvalidSessionIDBeforeRunning(t *testing.T) {
	f, _ := fausttest.New(t)
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"stub: {{prompt}}"}},
		Resolver: "faust",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)

	invalid := []string{"../escape", "..", ".", "a/b", "sub/dir", "/absolute"}
	for _, id := range invalid {
		t.Run(id, func(t *testing.T) {
			rec := postPrompt(t, h, fmt.Sprintf(`{"prompt":"p","session":%q}`, id))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
			pr := decodePrompt(t, rec)
			if pr.OK {
				t.Error("ok = true, want false (never a fake success)")
			}
			if pr.ExitCode != 1 {
				t.Errorf("exitCode = %d, want 1", pr.ExitCode)
			}
			if !strings.Contains(pr.Error, "invalid session id") || !strings.Contains(pr.Error, id) {
				t.Errorf("error does not name the invalid session id %q:\n%s", id, pr.Error)
			}
		})
	}
	// Rejected input never reaches the loop: the fake faust was never
	// invoked for any of the rejected ids.
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the loop ran despite rejected session ids; faust calls:\n%s", strings.Join(calls, "\n"))
	}
	// No state was written for the rejected ids.
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("rejected session ids wrote state: %v", entries)
	}
	// The registry is not polluted by the rejections: a valid id still
	// runs and its id comes back in the additive session field.
	rec := postPrompt(t, h, `{"prompt":"p","session":"valid-id"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid id after rejections: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if pr := decodePrompt(t, rec); pr.Session != "valid-id" {
		t.Errorf("session = %q, want the valid id echoed back", pr.Session)
	}
}

// --- E1-b: the success envelope returns the run's session id ---

// TestPromptSuccessReturnsSessionIDAdditively pins the additive session
// field: the success envelope carries "session" — the client-supplied id
// echoed back, or the fresh id the server minted when the client declared
// none — while the frozen {ok, response|error, exitCode} family stays
// exact: the failure shape carries no "session" key.
func TestPromptSuccessReturnsSessionIDAdditively(t *testing.T) {
	h := newTestHandler(t, t.TempDir()) // stub wiring, store disabled

	// The client-supplied id is echoed back.
	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-echo"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if len(body) != 5 {
		t.Errorf("response keys = %v, want exactly [ok response exitCode session messages] (additive session and messages)", body)
	}
	if body["session"] != "sess-echo" {
		t.Errorf("session = %v, want the client-supplied id echoed back", body["session"])
	}

	// With no client declaration the server mints a fresh id and returns
	// it: the client can cancel/continue/discard the run it did not mint.
	rec = postPrompt(t, h, `{"prompt":"p"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	minted, _ := body["session"].(string)
	if minted == "" {
		t.Fatal("session is empty, want the minted id")
	}
	if !strings.HasPrefix(minted, "pip-") || !session.IsValid(minted) {
		t.Errorf("minted session id %q is not a valid pip session id", minted)
	}
}

// TestPromptFailureShapeCarriesNoSession pins the failure envelope: a
// loop failure answers the exact frozen failure shape — {"ok": false,
// "error", "exitCode"} with no "session" key (the additive field is
// success-only).
func TestPromptFailureShapeCarriesNoSession(t *testing.T) {
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     filepath.Join(t.TempDir(), "does-not-exist"),
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-fail"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if len(body) != 3 {
		t.Errorf("failure response keys = %v, want exactly [ok error exitCode] (no session key)", body)
	}
	if _, has := body["session"]; has {
		t.Error("failure response carries a session key, want the frozen failure shape only")
	}
}

// --- E1-c: the session state directory precedence ---

// TestResolveSessionDirPrecedence pins the declaration precedence: the
// flag value wins over env PIP_SESSION_DIR, which wins over the
// gitignored local default — sessions persist by default (always-save,
// S10). The default is a gitignored local folder: the repo's .gitignore
// ignores tmp/, so the default lives under it.
func TestResolveSessionDirPrecedence(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", "/declared/by/env")
	if got := ResolveSessionDir("/declared/by/flag"); got != "/declared/by/flag" {
		t.Errorf("ResolveSessionDir(flag) = %q, want the flag value", got)
	}
	if got := ResolveSessionDir(""); got != "/declared/by/env" {
		t.Errorf("ResolveSessionDir(\"\") = %q, want the env declaration", got)
	}
	t.Setenv("PIP_SESSION_DIR", "")
	if got := ResolveSessionDir(""); got != DefaultSessionDir {
		t.Errorf("ResolveSessionDir(\"\") with no env = %q, want the default %q", got, DefaultSessionDir)
	}
	if got := ResolveSessionDir("/flag"); got != "/flag" {
		t.Errorf("ResolveSessionDir(flag) with no env = %q, want the flag value", got)
	}
	// The default is a local folder under the gitignored tmp/ directory
	// (S10: local state never enters the repo).
	if !strings.HasPrefix(DefaultSessionDir, "tmp"+string(filepath.Separator)) {
		t.Errorf("DefaultSessionDir = %q, want a path under the gitignored tmp/ directory", DefaultSessionDir)
	}
}

// TestServeSessionDirOptionPersistsByDefault pins the always-save wiring
// at the handler level: with PIP_SESSION_DIR unset, the SessionDir
// option (what the CLI resolves from flag > env > default) declares the
// state directory — the run persists its record under the returned
// session id and GET /api/sessions lists it. Sessions persist by
// default; the env declaration keeps its meaning (an explicit location).
func TestServeSessionDirOptionPersistsByDefault(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", "")
	stateDir := t.TempDir()
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"stub: {{prompt}}"}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-opt"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if pr := decodePrompt(t, rec); pr.Session != "sess-opt" {
		t.Errorf("session = %q, want sess-opt", pr.Session)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "sess-opt.json")); err != nil {
		t.Errorf("the option-declared store did not persist the record: %v", err)
	}
	list := decodeSessions(t, getSessions(t, h))
	if !list.OK || len(list.Sessions) != 1 || list.Sessions[0].ID != "sess-opt" {
		t.Errorf("sessions list = %+v, want the one persisted session", list.Sessions)
	}
}

// --- E1-d: continuing a session preserves the prior conversation ---

// newSessionDirHandler builds a stub-wiring handler with the SessionDir
// option declared (the CLI's resolved session state directory). The
// conversation stand-in proposes two commands and then answers the prompt
// echoed back, so the continued run's record carries its own executed
// proposals and the response carries the new prompt. The stand-in is
// returned too, so a test can pin the conversation the model received.
func newSessionDirHandler(t *testing.T, stateDir string) (http.Handler, *serveConversationProvider) {
	t.Helper()
	p := &serveConversationProvider{replies: []string{
		"PROPOSE CMD: step one",
		"PROPOSE CMD: step two",
		"stub: {{prompt}}",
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
	return h, p
}

// TestPromptContinuesCompletedSessionPreservingContext pins the continue
// semantics (E1-d, T2/S4): a prompt for a session id with a completed
// record whose conversation persisted continues that session — the prior
// conversation messages ride into the continued run as history before the
// new user turn, so the model continues the conversation instead of
// receiving a folded text report. Nothing is invented: the history is the
// persisted record's conversation, and the new prompt drives the new run.
func TestPromptContinuesCompletedSessionPreservingContext(t *testing.T) {
	stateDir := t.TempDir()
	st := session.NewStore(stateDir)
	prior := session.Record{
		SessionID: "sess-cont",
		Repo:      fixtureRepo,
		Prompt:    "original request",
		Provider:  "stub",
		Status:    session.StatusCompleted,
		Messages: []session.Message{
			{Role: "user", Text: "original request"},
			{Role: "assistant", Text: "Hola. Soy PIP."},
		},
	}
	if err := st.Save(prior); err != nil {
		t.Fatalf("Save prior record: %v", err)
	}
	h, p := newSessionDirHandler(t, stateDir)

	rec := postPrompt(t, h, `{"prompt":"now do more","session":"sess-cont"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.Session != "sess-cont" {
		t.Fatalf("ok = %v, session = %q, want true/sess-cont (error: %q)", pr.OK, pr.Session, pr.Error)
	}
	if !strings.Contains(pr.Response, "now do more") {
		t.Errorf("the response does not carry the new run's answer for the new prompt:\n%s", pr.Response)
	}

	// The continued run's first model invocation carried the prior
	// conversation as history before the new user message — the exchange,
	// not a folded text report.
	if len(p.conversations) == 0 {
		t.Fatal("the continued run never reached a model call")
	}
	conv := p.conversations[0]
	if len(conv) < 3 {
		t.Fatalf("continued conversation = %+v, want the prior history before the new user message", conv)
	}
	if conv[0] != (agent.Message{Role: "user", Text: "original request"}) ||
		conv[1] != (agent.Message{Role: "assistant", Text: "Hola. Soy PIP."}) ||
		conv[2] != (agent.Message{Role: "user", Text: "now do more"}) {
		t.Errorf("continued conversation head = %+v, want the prior exchange + the new user turn verbatim", conv[:3])
	}

	got, err := st.Load("sess-cont")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	// The continued run's prompt is the new prompt verbatim — no folded
	// context section — and the record carries the whole conversation
	// across both turns.
	if got.Prompt != "now do more" {
		t.Errorf("record prompt = %q, want the new prompt verbatim (no folded text report)", got.Prompt)
	}
	if len(got.Messages) < 3 ||
		got.Messages[0] != (session.Message{Role: "user", Text: "original request"}) ||
		got.Messages[1] != (session.Message{Role: "assistant", Text: "Hola. Soy PIP."}) ||
		got.Messages[2] != (session.Message{Role: "user", Text: "now do more"}) {
		t.Errorf("record Messages = %+v, want the prior conversation continued before the new run's turns", got.Messages)
	}
	// The record is the new run's own: completed, with the new run's own
	// executed proposals as its plan.
	if got.Status != session.StatusCompleted || got.LastCompleted != 1 || len(got.Results) != 2 {
		t.Errorf("record = %+v, want the new run completed with its own 2 executed proposals", got)
	}
	if len(got.Plan) != 2 || got.Plan[0] != "step one" || got.Plan[1] != "step two" {
		t.Errorf("record plan = %q, want the new run's own 2 proposals", got.Plan)
	}
	if len(got.Results) != got.LastCompleted+1 {
		t.Errorf("record invariant violated: len(Results) = %d, LastCompleted = %d", len(got.Results), got.LastCompleted)
	}
	if got.SessionID != "sess-cont" {
		t.Errorf("record session id = %q, want the continued session id", got.SessionID)
	}
}

// TestPromptContinuesIncompleteSessionWithPartialContext pins the
// continuation of an interrupted (failed/cancelled) conversational turn:
// the partial conversation the interrupted run persisted — the user turn,
// the assistant replies and the observations that ran — rides into the
// continued run as history, so the conversation continues where it
// stopped instead of starting over or folding a text report. Nothing is
// invented and the new prompt drives the new run.
func TestPromptContinuesIncompleteSessionWithPartialContext(t *testing.T) {
	stateDir := t.TempDir()
	st := session.NewStore(stateDir)
	prior := session.Record{
		SessionID: "sess-partial",
		Repo:      fixtureRepo,
		Prompt:    "the request",
		Provider:  "stub",
		Status:    session.StatusCancelled,
		Messages: []session.Message{
			{Role: "user", Text: "the request"},
			{Role: "assistant", Text: "PROPOSE CMD: step one"},
			{Role: "observation", Text: "command \"step one\" exited 0:\nok: step one"},
		},
	}
	if err := st.Save(prior); err != nil {
		t.Fatalf("Save prior record: %v", err)
	}
	h, p := newSessionDirHandler(t, stateDir)

	rec := postPrompt(t, h, `{"prompt":"carry on","session":"sess-partial"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	// The continued run received the partial conversation as history
	// before the new user turn.
	if len(p.conversations) == 0 {
		t.Fatal("the continued run never reached a model call")
	}
	conv := p.conversations[0]
	if len(conv) < 4 {
		t.Fatalf("continued conversation = %+v, want the partial conversation before the new user message", conv)
	}
	if conv[0] != (agent.Message{Role: "user", Text: "the request"}) ||
		conv[1] != (agent.Message{Role: "assistant", Text: "PROPOSE CMD: step one"}) ||
		conv[2] != (agent.Message{Role: "observation", Text: "command \"step one\" exited 0:\nok: step one"}) ||
		conv[3] != (agent.Message{Role: "user", Text: "carry on"}) {
		t.Errorf("continued conversation head = %+v, want the partial conversation + the new user turn verbatim", conv[:4])
	}
	got, err := st.Load("sess-partial")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Status != session.StatusCompleted {
		t.Errorf("record status = %q, want the new run completed", got.Status)
	}
	if got.Prompt != "carry on" {
		t.Errorf("record prompt = %q, want the new prompt verbatim (no folded text report)", got.Prompt)
	}
	if len(got.Messages) < 4 || got.Messages[0] != (session.Message{Role: "user", Text: "the request"}) {
		t.Errorf("record Messages = %+v, want the partial conversation continued before the new run's turns", got.Messages)
	}
	if len(got.Results) != got.LastCompleted+1 {
		t.Errorf("record invariant violated: len(Results) = %d, LastCompleted = %d", len(got.Results), got.LastCompleted)
	}
}

// TestPromptUnknownSessionRunsFreshWithoutContext pins the fresh-session
// path under an enabled store: a session id with no record is a fresh
// run — no context section is invented (never fabricated context).
func TestPromptUnknownSessionRunsFreshWithoutContext(t *testing.T) {
	stateDir := t.TempDir()
	h, _ := newSessionDirHandler(t, stateDir)

	rec := postPrompt(t, h, `{"prompt":"brand new","session":"sess-fresh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	got, err := session.NewStore(stateDir).Load("sess-fresh")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Prompt != "brand new" {
		t.Errorf("record prompt = %q, want the new prompt verbatim (no context section is invented)", got.Prompt)
	}
	// The fresh session's conversation starts at the prompt — no prior
	// conversation is invented.
	if len(got.Messages) == 0 || got.Messages[0] != (session.Message{Role: "user", Text: "brand new"}) {
		t.Errorf("record Messages = %+v, want the conversation to start at the new prompt (no invented history)", got.Messages)
	}
}

// TestPromptCorruptPriorRecordIsNeutral pins the S3 neutrality of the
// continuation on a record that cannot be read or parsed: a broken state
// sink never fails a run (the same contract the write side pins) — the
// run proceeds fresh under the same id and answers honestly, and the
// unreadable record is repaired by the new run instead of crashing or
// faking a continuation with invented context.
func TestPromptCorruptPriorRecordIsNeutral(t *testing.T) {
	stateDir := t.TempDir()
	corrupt := filepath.Join(stateDir, "sess-bad.json")
	if err := os.WriteFile(corrupt, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt record: %v", err)
	}
	h, _ := newSessionDirHandler(t, stateDir)

	rec := postPrompt(t, h, `{"prompt":"p","session":"sess-bad"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — a broken state sink never fails a run (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.Session != "sess-bad" {
		t.Fatalf("ok = %v, session = %q, want true/sess-bad (error: %q)", pr.OK, pr.Session, pr.Error)
	}
	// The new run repaired the record fresh: no invented history.
	got, err := session.NewStore(stateDir).Load("sess-bad")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Prompt != "p" {
		t.Errorf("record prompt = %q, want the new prompt verbatim", got.Prompt)
	}
	if got.Status != session.StatusCompleted {
		t.Errorf("record status = %q, want the new run completed", got.Status)
	}
	if len(got.Messages) == 0 || got.Messages[0] != (session.Message{Role: "user", Text: "p"}) {
		t.Errorf("record Messages = %+v, want the conversation to start at the new prompt (no history is fabricated from the unreadable record)", got.Messages)
	}
}
