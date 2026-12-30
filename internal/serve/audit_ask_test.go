package serve

// Tests for the additive uncertain/question card fields on the wire (wave
// 7, S3): an uncertain proposal carries uncertain:true and a question naming
// what the owner can do, a plain denial carries neither key, and envelopes
// without the new fields stay byte-identical. Hermetic: fake faust harness,
// fresh temp dirs, no network.

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/session"
)

func TestPromptUncertainCardCarriesQuestion(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	// An unjudgeable rule denial: exit 5 with a named unjudgeable_* rule.
	doc := fausttest.EnvDoc("guard", false, `{"stage":"pre-tool","decision":"deny","violations":[{"code":"unjudgeable_quote","rule":"unjudgeable_quoted_construct","reason":"the lexical gate cannot judge this construct"}],"limits":[],"next":[],"provenance":"declared"}`, 5)
	f.Set(t, "guard", doc, 5)
	capture := declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "")
	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: echo 'unjudgeable'",
		"I'll ask the owner.",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it","session":"sess-uncertain"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(capture); err == nil {
		t.Error("the sandbox boundary was reached despite the unjudgeable deny")
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want one card", cards)
	}
	card := cards[0]
	if card["phase"] != "denied" || card["verified"] != false {
		t.Errorf("card = %+v, want denied/verified:false", card)
	}
	if card["uncertain"] != true {
		t.Errorf("uncertain = %v, want true", card["uncertain"])
	}
	q, _ := card["question"].(string)
	if q == "" {
		t.Fatal("question is empty, want what the owner can do")
	}
	for _, want := range []string{"reformulate", "yourself"} {
		if !strings.Contains(strings.ToLower(q), want) {
			t.Errorf("question = %q, want it to name %q", q, want)
		}
	}
	if _, has := card["exitCode"]; has {
		t.Errorf("uncertain card carries exitCode: %+v", card)
	}
	if out, _ := card["output"].(string); out != "" {
		t.Errorf("uncertain card output = %q, want empty", out)
	}
}

func TestPromptNamedDenyCarriesNoUncertainFields(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	t.Setenv(agent.SandboxExecEnvVar, "")
	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: rm -rf /",
		"Understood.",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want one card", cards)
	}
	card := cards[0]
	if card["phase"] != "denied" || card["verified"] != false {
		t.Errorf("card = %+v, want denied/verified:false", card)
	}
	if _, has := card["uncertain"]; has {
		t.Errorf("plain deny card carries uncertain: %+v", card)
	}
	if _, has := card["question"]; has {
		t.Errorf("plain deny card carries question: %+v", card)
	}
	if strings.Contains(rec.Body.String(), `"uncertain"`) || strings.Contains(rec.Body.String(), `"question"`) {
		t.Errorf("plain deny body carries uncertain/question keys: %s", rec.Body.String())
	}
}

func TestTranscriptUncertainCardAndPlainCardWireShape(t *testing.T) {
	stateDir := t.TempDir()
	st := session.NewStore(stateDir)
	if err := st.Save(session.Record{
		SessionID: "sess-ask-tr",
		Repo:      fixtureRepo,
		Prompt:    "p",
		Status:    session.StatusCompleted,
		Cards: []session.Card{
			{Command: "echo ok", Phase: "executed", Verified: true, Output: "ok\n"},
			{Command: "echo 'x'", Phase: "denied", Verified: false, Reason: "unjudgeable_quoted_construct: cannot judge", Uncertain: true, Question: "Could you reformulate the command or run it yourself?"},
		},
	}); err != nil {
		t.Fatalf("Save: %v", err)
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
	tr := get(t, h, http.MethodGet, "/api/transcript?session=sess-ask-tr")
	if tr.Code != http.StatusOK {
		t.Fatalf("transcript status = %d, want 200 (body: %s)", tr.Code, tr.Body.String())
	}
	cards := cardsOf(t, tr.Body.Bytes())
	if len(cards) != 2 {
		t.Fatalf("transcript cards = %+v, want two", cards)
	}
	if _, has := cards[0]["uncertain"]; has {
		t.Errorf("plain card carries uncertain: %+v", cards[0])
	}
	if _, has := cards[0]["question"]; has {
		t.Errorf("plain card carries question: %+v", cards[0])
	}
	if cards[1]["uncertain"] != true {
		t.Errorf("uncertain card uncertain = %v, want true", cards[1]["uncertain"])
	}
	if q, _ := cards[1]["question"].(string); q == "" {
		t.Error("uncertain persisted card carries no question")
	}
}

func TestWireTurnCardJSONByteIdenticalWithoutNewFields(t *testing.T) {
	plain := agent.TurnCard{
		Command:  "echo hi",
		Phase:    agent.CardPhaseExecuted,
		Verified: true,
		ExitCode: intPtrServe(0),
		Output:   "hi\n",
	}
	cards := turnCardsFromAgent([]agent.TurnCard{plain})
	if cards == nil || len(*cards) != 1 {
		t.Fatalf("turnCardsFromAgent = %+v, want one card", cards)
	}
	raw, err := json.Marshal((*cards)[0])
	if err != nil {
		t.Fatalf("Marshal card: %v", err)
	}
	want := `{"command":"echo hi","phase":"executed","verified":true,"exitCode":0,"output":"hi\n","reason":""}`
	if string(raw) != want {
		t.Errorf("plain card JSON =\n%s\nwant the frozen wave-6 shape byte-identical:\n%s", raw, want)
	}
}

// TestPromptCardCommandRedactedOnTheWire pins the wire side of the durable
// redaction (wave 7, S2 follow-up): a secret-bearing proposal served in the
// prompt response card and the transcript card carries the redacted command
// with the visible marker, never the raw credential. Planted fake secret
// only.
func TestPromptCardCommandRedactedOnTheWire(t *testing.T) {
	stateDir := t.TempDir()
	secret := "fake-proposal-key-123456"
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"PROPOSE CMD: echo API_KEY=" + secret, "Listo."}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"hazlo","session":"sess-wire-cmd-redact"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want one card", cards)
	}
	cmd, _ := cards[0]["command"].(string)
	if !strings.Contains(cmd, "API_KEY=[REDACTED]") || !strings.HasSuffix(cmd, "… [1 secret(s) redacted]") {
		t.Errorf("wire card command = %q, want redacted with the visible marker", cmd)
	}

	tr := get(t, h, http.MethodGet, "/api/transcript?session=sess-wire-cmd-redact")
	if tr.Code != http.StatusOK {
		t.Fatalf("transcript status = %d, want 200 (body: %s)", tr.Code, tr.Body.String())
	}
	if strings.Contains(tr.Body.String(), secret) {
		t.Errorf("transcript body still carries the fake secret: %s", tr.Body.String())
	}
	trCards := cardsOf(t, tr.Body.Bytes())
	if len(trCards) != 1 {
		t.Fatalf("transcript cards = %+v, want one card", trCards)
	}
	trCmd, _ := trCards[0]["command"].(string)
	if !strings.Contains(trCmd, "API_KEY=[REDACTED]") || !strings.HasSuffix(trCmd, "… [1 secret(s) redacted]") {
		t.Errorf("transcript card command = %q, want redacted with the visible marker", trCmd)
	}
}
