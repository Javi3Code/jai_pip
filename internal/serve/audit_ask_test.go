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
	"regexp"
	"strconv"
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

// TestPromptResponseMessagesAndAnswerRedactedOnWire pins the last wire
// surface of the audit redaction (wave 7, S2 follow-up): the POST
// /api/prompt response's additive messages field and its response (answer)
// field are redacted with the honest visible marker just like the persisted
// record and transcript. Planted fake secrets only.
func TestPromptResponseMessagesAndAnswerRedactedOnWire(t *testing.T) {
	stateDir := t.TempDir()
	promptSecret := "fake-wire-prompt-token-111111"
	cmdSecret := "fake-wire-command-key-222222"
	answerSecret := "fake-wire-answer-password-333333"
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"PROPOSE CMD: echo API_KEY=" + cmdSecret, "Final answer with PASSWORD=" + answerSecret}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"go with TOKEN=`+promptSecret+`","session":"sess-wire-msg-redact"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	for _, secret := range []string{promptSecret, cmdSecret, answerSecret} {
		if strings.Contains(rec.Body.String(), secret) {
			t.Errorf("prompt response still carries the fake secret %q: %s", secret, rec.Body.String())
		}
	}
	var body struct {
		Response string `json:"response"`
		Messages []struct {
			Role string `json:"role"`
			Text string `json:"text"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode prompt response: %v", err)
	}
	if !strings.Contains(body.Response, "PASSWORD=[REDACTED]") {
		t.Errorf("response = %q, want the assignment key kept and value redacted", body.Response)
	}
	if !strings.HasSuffix(body.Response, "… [1 secret(s) redacted]") {
		t.Errorf("response = %q, want the visible marker suffix", body.Response)
	}
	if len(body.Messages) == 0 {
		t.Fatal("response carries no messages")
	}
	for i, m := range body.Messages {
		for _, secret := range []string{promptSecret, cmdSecret, answerSecret} {
			if strings.Contains(m.Text, secret) {
				t.Errorf("messages[%d] (%s) still carries the fake secret %q: %q", i, m.Role, secret, m.Text)
			}
		}
		if m.Role == "user" || m.Role == "assistant" || m.Role == "observation" {
			if !strings.HasSuffix(m.Text, "secret(s) redacted]") {
				t.Errorf("messages[%d] (%s) = %q, want the visible marker suffix", i, m.Role, m.Text)
			}
		}
	}
	// The user prompt copy carries the redacted assignment with the marker.
	if !strings.Contains(body.Messages[0].Text, "TOKEN=[REDACTED]") || !strings.HasSuffix(body.Messages[0].Text, "… [1 secret(s) redacted]") {
		t.Errorf("messages[0] = %q, want the redacted prompt with the visible marker", body.Messages[0].Text)
	}
}

// TestContinuationReplaysStoredRedactedHistory pins the accepted resume
// behaviour (wave 7, S2 follow-up): the live conversation of a turn keeps
// its text for the model, the stored record is redacted (all roles), and a
// continuation run carries that stored REDACTED, marked copy as history in
// its conversation-provider call. Planted fake secrets only.
func TestContinuationReplaysStoredRedactedHistory(t *testing.T) {
	stateDir := t.TempDir()
	promptSecret := "fake-history-prompt-token-111111"
	cmdSecret := "fake-history-command-key-222222"
	h1, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"PROPOSE CMD: echo API_KEY=" + cmdSecret, "Done."}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New turn 1: %v", err)
	}
	rec1 := postPrompt(t, h1, `{"prompt":"use TOKEN=`+promptSecret+`","session":"sess-cont-redact"}`)
	if rec1.Code != http.StatusOK {
		t.Fatalf("turn 1 status = %d, want 200 (body: %s)", rec1.Code, rec1.Body.String())
	}

	p2 := &serveConversationProvider{replies: []string{"Continuing."}}
	h2, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   p2,
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New turn 2: %v", err)
	}
	rec2 := postPrompt(t, h2, `{"prompt":"continue","session":"sess-cont-redact"}`)
	if rec2.Code != http.StatusOK {
		t.Fatalf("turn 2 status = %d, want 200 (body: %s)", rec2.Code, rec2.Body.String())
	}
	if len(p2.conversations) == 0 {
		t.Fatal("continuation never reached a model call")
	}
	history := p2.conversations[0]
	if len(history) < 4 {
		t.Fatalf("continuation history = %+v, want the stored prior turn before the new prompt", history)
	}
	for i, m := range history {
		for _, secret := range []string{promptSecret, cmdSecret} {
			if strings.Contains(m.Text, secret) {
				t.Errorf("history[%d] (%s) still carries the fake secret %q: %q", i, m.Role, secret, m.Text)
			}
		}
	}
	if history[0].Role != "user" || !strings.Contains(history[0].Text, "TOKEN=[REDACTED]") || !strings.HasSuffix(history[0].Text, "… [1 secret(s) redacted]") {
		t.Errorf("history[0] = %+v, want the stored redacted user copy with the visible marker", history[0])
	}
	if history[1].Role != "assistant" || !strings.Contains(history[1].Text, "API_KEY=[REDACTED]") || !strings.HasSuffix(history[1].Text, "… [1 secret(s) redacted]") {
		t.Errorf("history[1] = %+v, want the stored redacted assistant copy with the visible marker", history[1])
	}
}

// namedBody is one named surface body the marker-count invariant walks.
type namedBody struct {
	name string
	body []byte
}

// assertRedactedStringsMarkerCount walks every string leaf of the given
// surfaces and pins the durable honest-marker invariant: for every string
// that carries [REDACTED] placeholders, the N in a trailing
// "… [N secret(s) redacted]" equals the number of [REDACTED] placeholders
// in that same string, and a string with placeholders must carry the
// marker; a string with a marker but no placeholder is an error. It returns
// the number of redacted strings checked.
func assertRedactedStringsMarkerCount(t *testing.T, surfaces []namedBody) int {
	t.Helper()
	const placeholder = "[REDACTED]"
	markerRe := regexp.MustCompile(`… \[(\d+) secret\(s\) redacted\]$`)
	checked := 0
	for _, surface := range surfaces {
		var decoded any
		if err := json.Unmarshal(surface.body, &decoded); err != nil {
			t.Fatalf("%s is not valid JSON: %v", surface.name, err)
		}
		walkJSONStrings(decoded, func(s string) {
			placeholders := strings.Count(s, placeholder)
			if placeholders == 0 {
				if strings.Contains(s, "secret(s) redacted]") {
					t.Errorf("%s: string carries a redaction marker with no placeholder: %q", surface.name, s)
				}
				return
			}
			checked++
			m := markerRe.FindStringSubmatch(s)
			if m == nil {
				t.Errorf("%s: string carries %d %s placeholder(s) without the trailing marker: %q", surface.name, placeholders, placeholder, s)
				return
			}
			n, err := strconv.Atoi(m[1])
			if err != nil {
				t.Errorf("%s: marker count %q is not an integer: %q", surface.name, m[1], s)
				return
			}
			if n != placeholders {
				t.Errorf("%s: marker names %d secret(s) but the string carries %d %s placeholder(s): %q", surface.name, n, placeholders, placeholder, s)
			}
		})
	}
	return checked
}

// TestRedactedStringsMarkerCountMatchesRedactions pins the durable
// honest-marker invariant (wave 7, S2 follow-up): for every string that
// carries [REDACTED] placeholders, the N in a trailing
// "… [N secret(s) redacted]" equals the number of [REDACTED] placeholders
// in that same string, and a string with placeholders must carry the
// marker. It walks the prompt response messages/cards, the transcript body
// and the persisted record JSON (prompt, plan, results, messages, cards).
// The fixture reuses the secret-bearing turn of
// TestPromptResponseMessagesAndAnswerRedactedOnWire; planted fake secrets
// only.
func TestRedactedStringsMarkerCountMatchesRedactions(t *testing.T) {
	stateDir := t.TempDir()
	promptSecret := "fake-wire-prompt-token-111111"
	cmdSecret := "fake-wire-command-key-222222"
	answerSecret := "fake-wire-answer-password-333333"
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"PROPOSE CMD: echo API_KEY=" + cmdSecret, "Final answer with PASSWORD=" + answerSecret}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const sessionID = "sess-wire-msg-redact"
	rec := postPrompt(t, h, `{"prompt":"go with TOKEN=`+promptSecret+`","session":"`+sessionID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	tr := get(t, h, http.MethodGet, "/api/transcript?session="+sessionID)
	if tr.Code != http.StatusOK {
		t.Fatalf("transcript status = %d, want 200 (body: %s)", tr.Code, tr.Body.String())
	}
	loaded, err := session.NewStore(stateDir).Load(sessionID)
	if err != nil {
		t.Fatalf("Load record: %v", err)
	}
	recordJSON, err := json.Marshal(loaded)
	if err != nil {
		t.Fatalf("Marshal record: %v", err)
	}
	surfaces := []namedBody{
		{"prompt response", rec.Body.Bytes()},
		{"transcript", tr.Body.Bytes()},
		{"record", recordJSON},
	}
	checked := assertRedactedStringsMarkerCount(t, surfaces)
	if checked == 0 {
		t.Fatal("no redacted string found on any surface: the fixture did not exercise the redaction")
	}

	// Uncertain-verdict fixture (wave 7 advisory): the question of an
	// uncertain card is built from the redacted command, which already
	// carries its own marker, so the composed question carries the marker
	// mid-string. The invariant must still hold on every surface: exactly
	// one canonical trailing marker whose count matches the placeholders
	// actually present, the secret absent from the wire and the persisted
	// public reads, and the uncertain command never executed. Planted fake
	// secret only.
	uncertainSecret := "fake-uncertain-command-key-444444"
	uncertainStateDir := t.TempDir()
	f2, _ := fausttest.New(t)
	f2.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	guardDoc := fausttest.EnvDoc("guard", false, `{"stage":"pre-tool","decision":"deny","violations":[{"code":"unjudgeable_quote","rule":"unjudgeable_quoted_construct","reason":"the lexical gate cannot judge this construct"}],"limits":[],"next":[],"provenance":"declared"}`, 5)
	f2.Set(t, "guard", guardDoc, 5)
	capture := declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "")
	h2, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"PROPOSE CMD: echo API_KEY=" + uncertainSecret, "I'll ask the owner."}},
		Resolver:   "faust",
		FaustBin:   f2.Bin(),
		SessionDir: uncertainStateDir,
	})
	if err != nil {
		t.Fatalf("New uncertain handler: %v", err)
	}
	const uncertainSession = "sess-wire-msg-redact-uncertain"
	rec2 := postPrompt(t, h2, `{"prompt":"do it","session":"`+uncertainSession+`"}`)
	if rec2.Code != http.StatusOK {
		t.Fatalf("uncertain status = %d, want 200 (body: %s)", rec2.Code, rec2.Body.String())
	}
	if _, err := os.Stat(capture); err == nil {
		t.Error("the sandbox boundary was reached despite the unjudgeable deny: the uncertain command executed")
	}
	if strings.Contains(rec2.Body.String(), uncertainSecret) {
		t.Errorf("uncertain prompt response still carries the fake secret: %s", rec2.Body.String())
	}
	cards2 := cardsOf(t, rec2.Body.Bytes())
	if len(cards2) != 1 {
		t.Fatalf("uncertain cards = %+v, want one card", cards2)
	}
	card2 := cards2[0]
	if card2["phase"] != "denied" || card2["verified"] != false {
		t.Errorf("uncertain card = %+v, want denied/verified:false", card2)
	}
	if card2["uncertain"] != true {
		t.Errorf("uncertain = %v, want true: the uncertain/question path did not occur", card2["uncertain"])
	}
	q2, _ := card2["question"].(string)
	if q2 == "" {
		t.Fatal("uncertain card carries no question")
	}
	if !strings.Contains(strings.ToLower(q2), "reformulate") {
		t.Errorf("question = %q, want it to name what the owner can do", q2)
	}

	tr2 := get(t, h2, http.MethodGet, "/api/transcript?session="+uncertainSession)
	if tr2.Code != http.StatusOK {
		t.Fatalf("uncertain transcript status = %d, want 200 (body: %s)", tr2.Code, tr2.Body.String())
	}
	if strings.Contains(tr2.Body.String(), uncertainSecret) {
		t.Errorf("uncertain transcript still carries the fake secret: %s", tr2.Body.String())
	}
	loaded2, err := session.NewStore(uncertainStateDir).Load(uncertainSession)
	if err != nil {
		t.Fatalf("Load uncertain record: %v", err)
	}
	recordJSON2, err := json.Marshal(loaded2)
	if err != nil {
		t.Fatalf("Marshal uncertain record: %v", err)
	}
	if strings.Contains(string(recordJSON2), uncertainSecret) {
		t.Errorf("uncertain persisted record still carries the fake secret: %s", recordJSON2)
	}
	checked2 := assertRedactedStringsMarkerCount(t, []namedBody{
		{"uncertain prompt response", rec2.Body.Bytes()},
		{"uncertain transcript", tr2.Body.Bytes()},
		{"uncertain record", recordJSON2},
	})
	if checked2 == 0 {
		t.Fatal("the uncertain fixture did not exercise the redaction")
	}
}

// walkJSONStrings visits every string leaf of a decoded JSON value.
func walkJSONStrings(v any, visit func(string)) {
	switch x := v.(type) {
	case string:
		visit(x)
	case []any:
		for _, item := range x {
			walkJSONStrings(item, visit)
		}
	case map[string]any:
		for _, item := range x {
			walkJSONStrings(item, visit)
		}
	}
}
