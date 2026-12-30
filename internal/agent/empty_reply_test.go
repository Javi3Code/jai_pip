package agent

// Tests for F1 (H1): an empty model reply is an honest, named failure — never
// an appended empty assistant turn that poisons every later prompt in the
// session. Both the direct conversational path and a persisted record that
// already carries an empty assistant message are covered.

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// TestConversationalEmptyReplyIsNamedFailureAndSessionStaysUsable pins F1 on
// the direct path: an empty reply fails with a named error before any
// assistant turn is appended or persisted, the record status is failed, the
// event stream closes with the honest error, and the very next prompt in the
// same session works (the session is not poisoned).
func TestConversationalEmptyReplyIsNamedFailureAndSessionStaysUsable(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	var buf bytes.Buffer
	em := events.New("sess-empty-reply", &buf)
	p := &scriptedProvider{replies: []string{""}}
	inner := &scriptedExecutor{}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}

	rep, err := RunGatedConversationalEventsPersisted(context.Background(), "hola", fixtureRepo, p, StubResolver{}, ex, em, st, "sess-empty-reply", nil, TrustVerify{})
	if err == nil {
		t.Fatal("an empty model reply must be an honest failure, got nil error")
	}
	if !strings.Contains(err.Error(), "empty reply") {
		t.Errorf("the failure does not name the empty reply:\n%v", err)
	}
	if !strings.HasPrefix(err.Error(), "chat: ") {
		t.Errorf("the failure is not wrapped as a chat failure: %q", err.Error())
	}
	if rep.Answer != "" {
		t.Errorf("an empty-reply failure must not carry an answer, got %q", rep.Answer)
	}
	if len(inner.cmds) != 0 {
		t.Errorf("executor ran %d command(s) for an empty reply, want 0", len(inner.cmds))
	}
	// The event stream closes honestly with the named error.
	sawTerminal := false
	for _, ev := range parseEvents(t, buf.String()) {
		if ev.Event != events.SessionCompleted {
			continue
		}
		sawTerminal = true
		if ev.Data["outcome"] != "error" {
			t.Errorf("SESSION_COMPLETED outcome = %v, want %q", ev.Data["outcome"], "error")
		}
		if detail := ev.Data["error"]; detail == nil || !strings.Contains(detail.(string), "empty reply") {
			t.Errorf("SESSION_COMPLETED does not carry the named empty-reply error: %v", detail)
		}
	}
	if !sawTerminal {
		t.Errorf("the empty-reply turn lacks the terminal SESSION_COMPLETED error event:\n%s", buf.String())
	}
	// The persisted record is failed and carries no empty assistant message.
	rec, err := st.Load("sess-empty-reply")
	if err != nil {
		t.Fatalf("Load record: %v", err)
	}
	if rec.Status != session.StatusFailed {
		t.Errorf("record status = %q, want %q", rec.Status, session.StatusFailed)
	}
	for i, m := range rec.Messages {
		if m.Role == "assistant" && m.Text == "" {
			t.Errorf("record persisted an empty assistant message at index %d: %+v", i, rec.Messages)
		}
		if m.Text == "" {
			t.Errorf("record persisted an empty-text message at index %d: %+v", i, rec.Messages)
		}
	}

	// The next prompt in the same session must work — the session is usable.
	p2 := &scriptedProvider{replies: []string{"Hola. Soy PIP."}}
	rep2, err := RunGatedConversationalEventsPersisted(context.Background(), "otra vez", fixtureRepo, p2, StubResolver{}, ex, nil, st, "sess-empty-reply", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("the session was poisoned by the earlier empty reply: %v", err)
	}
	if rep2.Answer != "Hola. Soy PIP." {
		t.Errorf("follow-up Answer = %q, want %q", rep2.Answer, "Hola. Soy PIP.")
	}
	if len(p2.conversations) != 1 {
		t.Fatalf("follow-up Converse called %d times, want 1", len(p2.conversations))
	}
	for _, m := range p2.conversations[0] {
		if m.Text == "" {
			t.Errorf("the follow-up conversation carried an empty turn: %+v", p2.conversations[0])
		}
	}
	final, err := st.Load("sess-empty-reply")
	if err != nil {
		t.Fatalf("Load record after follow-up: %v", err)
	}
	if final.Status != session.StatusCompleted {
		t.Errorf("record status after follow-up = %q, want %q", final.Status, session.StatusCompleted)
	}
	for i, m := range final.Messages {
		if m.Text == "" {
			t.Errorf("record after follow-up persisted an empty-text message at index %d: %+v", i, final.Messages)
		}
	}
}

// TestConversationalRecordWithEmptyAssistantDegradesHonestly pins F1 for a
// session record loaded from disk that already contains an empty assistant
// message (written by a pre-fix run): the unusable history turn is skipped
// when building the conversation history, so the session stays usable — the
// run succeeds and the repaired record no longer carries the poison.
func TestConversationalRecordWithEmptyAssistantDegradesHonestly(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	poisoned := session.Record{
		SessionID:     "sess-poisoned-record",
		Repo:          fixtureRepo,
		Prompt:        "hola",
		Provider:      "scripted",
		Messages:      []session.Message{{Role: "user", Text: "hola"}, {Role: "assistant", Text: ""}},
		LastCompleted: -1,
		Status:        session.StatusFailed,
	}
	if err := st.Save(poisoned); err != nil {
		t.Fatalf("Save poisoned record: %v", err)
	}
	p := &scriptedProvider{replies: []string{"Recovered."}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{}}
	rep, err := RunGatedConversationalEventsPersisted(context.Background(), "sigamos", fixtureRepo, p, StubResolver{}, ex, nil, st, "sess-poisoned-record", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("a record with an empty assistant message must degrade honestly, not poison the session: %v", err)
	}
	if rep.Answer != "Recovered." {
		t.Errorf("Answer = %q, want %q", rep.Answer, "Recovered.")
	}
	if len(p.conversations) != 1 {
		t.Fatalf("Converse called %d times, want 1", len(p.conversations))
	}
	conv := p.conversations[0]
	for _, m := range conv {
		if m.Text == "" {
			t.Errorf("the conversation carried the unusable empty-text turn: %+v", conv)
		}
	}
	if len(conv) != 2 || conv[0] != (Message{Role: "user", Text: "hola"}) || conv[1] != (Message{Role: "user", Text: "sigamos"}) {
		t.Errorf("conversation = %+v, want the usable prior user turn + the new user prompt", conv)
	}
	repaired, err := st.Load("sess-poisoned-record")
	if err != nil {
		t.Fatalf("Load repaired record: %v", err)
	}
	if repaired.Status != session.StatusCompleted {
		t.Errorf("repaired record status = %q, want %q", repaired.Status, session.StatusCompleted)
	}
	for i, m := range repaired.Messages {
		if m.Text == "" {
			t.Errorf("repaired record still carries an empty-text message at index %d: %+v", i, repaired.Messages)
		}
	}
}
