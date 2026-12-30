package serve

// Tests for the conversational turn wiring at the serve seam (T1c,
// S1/S2/S4): POST /api/prompt runs the normal-agent turn — the response
// string is the model's answer (Report.Answer), never the deterministic
// report — and conversational text is never executed as a command (S2):
// a provider answering «Hola. Soy PIP.» to «hola» returns that answer
// with no command executed. The frozen envelope {ok, response, exitCode}
// and its status codes stay exactly as they are; events, cancellation,
// trust verification, memory retrieval and session persistence keep their
// shape. Hermetic: the deterministic conversation stand-in below, the
// fake jai_faust harness and the sandbox opt-out — no processes beyond the
// test's own, no network, no machine state.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// serveConversationProvider is the deterministic ConversationProvider
// stand-in of the serve tests: it answers the scripted replies in order
// (the last reply repeats once they are exhausted), records every
// conversation it received, and is not a plan provider — the
// conversational turn never reaches Plan/Act. A reply may carry the
// {{prompt}} placeholder, substituted with the conversation's most
// recent user turn (the run's prompt — the only user turn of a fresh
// run, the follow-up prompt of a continued session), so an answer can
// carry the prompt like the owner reads it. The optional entered/release
// channels pin the blocking and concurrency probes (every Converse
// signals its first user turn and blocks until release closes or ctx is
// done); observed records the memory context each Converse saw, keyed by
// the run's prompt.
type serveConversationProvider struct {
	mu            sync.Mutex
	replies       []string
	calls         int
	conversations [][]agent.Message
	systems       []string
	entered       chan string
	release       chan struct{}
	observed      map[string]string
}

func (p *serveConversationProvider) Name() string { return "conversation-stub" }

// Plan implements agent.Provider: the stand-in is not a plan provider —
// the conversational turn never reaches it (honest refusal, never a fake
// plan).
func (p *serveConversationProvider) Plan(ctx context.Context, prompt string, c agent.Contract) ([]string, error) {
	return nil, fmt.Errorf("conversation-stub: not a plan provider")
}

// Act implements agent.Provider: the stub wiring's execution seam for an
// executed proposal — the deterministic observation of the step.
func (p *serveConversationProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "ok: " + step, nil
}

// Converse implements agent.ConversationProvider: the scripted reply for
// this call ({{prompt}} substituted with the first user turn), with the
// conversation recorded for the assertions.
func (p *serveConversationProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	// The run's prompt is the conversation's most recent user turn: in a
	// fresh run that is the only user turn, and in a continued session it
	// is the follow-up prompt that follows the persisted history.
	prompt := ""
	for _, m := range messages {
		if m.Role == "user" {
			prompt = m.Text
		}
	}
	if p.entered != nil {
		select {
		case p.entered <- prompt:
		default:
		}
	}
	if p.release != nil {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-p.release:
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.observed != nil {
		p.observed[prompt] = agent.MemoryContext(ctx)
	}
	p.calls++
	p.systems = append(p.systems, system)
	p.conversations = append(p.conversations, append([]agent.Message(nil), messages...))
	reply := p.replies[len(p.replies)-1]
	if p.calls <= len(p.replies) {
		reply = p.replies[p.calls-1]
	}
	return strings.ReplaceAll(reply, "{{prompt}}", prompt), nil
}

// TestServePromptReturnsTheModelAnswerNotTheReport pins S1 at the HTTP
// level: the response string is the model's answer — the reply without a
// proposal — never the deterministic report. The frozen envelope shape
// {ok, response, exitCode} (plus the additive session) stays exact.
func TestServePromptReturnsTheModelAnswerNotTheReport(t *testing.T) {
	p := &serveConversationProvider{replies: []string{"Hola. Soy PIP."}}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"hola"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if pr.Response != "Hola. Soy PIP." {
		t.Errorf("response = %q, want the model's answer %q (not the deterministic report)", pr.Response, "Hola. Soy PIP.")
	}
	if strings.Contains(pr.Response, "PIP report") {
		t.Errorf("response carries the deterministic report, want the answer:\n%s", pr.Response)
	}
}

// TestServePromptConversationalAnswerIsNeverExecuted pins S2 at the HTTP
// level — the exact defect the spec names: the prompt «hola» answered by
// the provider as «Hola. Soy PIP.» returns that answer with NO command
// executed. Conversational text never reaches the executor: the guard
// gate is never invoked for a plain answer (the faust wiring resolves the
// contract, but no command line crosses the harness boundary).
func TestServePromptConversationalAnswerIsNeverExecuted(t *testing.T) {
	f, _ := fausttest.New(t)
	p := &serveConversationProvider{replies: []string{"Hola. Soy PIP."}}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "faust",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"hola"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if pr.Response != "Hola. Soy PIP." {
		t.Errorf("response = %q, want the model's answer %q", pr.Response, "Hola. Soy PIP.")
	}
	// No command was ever proposed, so the guard gate never ran and no
	// command line crossed the harness boundary (S2).
	for _, c := range f.Calls(t) {
		if strings.Contains(c, "guard") {
			t.Errorf("a plain conversational answer reached the guard gate (S2 violation); faust calls:\n%s", strings.Join(f.Calls(t), "\n"))
		}
	}
}

// TestServePromptProposalExecutesThroughTheHarnessAndAnswers pins S1/S3
// at the HTTP level: an explicitly proposed command runs through the
// existing harness seam (the faust guard gate — unchanged) and the
// honest observation rides back to the model, which then answers; the
// response is the answer.
func TestServePromptProposalExecutesThroughTheHarnessAndAnswers(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0") // explicit opt-out: the proposed command runs through the local shell
	f, _ := fausttest.New(t)
	p := &serveConversationProvider{replies: []string{
		"PROPOSE CMD: echo hello-from-fixture",
		"The command said hello-from-fixture; all good.",
	}}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "faust",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if pr.Response != "The command said hello-from-fixture; all good." {
		t.Errorf("response = %q, want the model's final answer after the proposal", pr.Response)
	}
	// The guard gate really ran for the proposal: the fake faust recorded
	// the verdict call (the harness boundary is unchanged — S3).
	found := false
	for _, c := range f.Calls(t) {
		if strings.Contains(c, "guard --stage pre-tool") {
			found = true
		}
	}
	if !found {
		t.Errorf("the guard gate never ran for the proposal; faust calls:\n%s", strings.Join(f.Calls(t), "\n"))
	}
}

// TestServePromptSecondTurnContinuesTheConversation pins S4 at the HTTP
// level: the conversation persists in the session store across the turns
// of one session, and a follow-up prompt continues the conversation —
// the second run's model invocation carries the first turn's exchange
// (the user prompt and the assistant reply) as history before the new
// user message, instead of a folded text report. The record carries the
// whole conversation across both turns, and the frozen envelope
// {ok, response, exitCode} keeps its shape on both turns.
func TestServePromptSecondTurnContinuesTheConversation(t *testing.T) {
	stateDir := t.TempDir()
	st := session.NewStore(stateDir)
	p := &serveConversationProvider{replies: []string{"Hola. Soy PIP.", "Seguimos conversando."}}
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
	// Turn 1: «hola» — the model answers «Hola. Soy PIP.»; nothing executes.
	rec1 := postPrompt(t, h, `{"prompt":"hola","session":"sess-two-turns"}`)
	if rec1.Code != http.StatusOK {
		t.Fatalf("turn 1: status = %d, want 200 (body: %s)", rec1.Code, rec1.Body.String())
	}
	if pr := decodePrompt(t, rec1); !pr.OK || pr.Response != "Hola. Soy PIP." {
		t.Fatalf("turn 1: ok = %v, response = %q, want true/«Hola. Soy PIP.» (error: %q)", pr.OK, pr.Response, pr.Error)
	}
	// The record carries the first turn's conversation.
	got1, err := st.Load("sess-two-turns")
	if err != nil {
		t.Fatalf("turn 1: Load: %v", err)
	}
	if len(got1.Messages) != 2 ||
		got1.Messages[0] != (session.Message{Role: "user", Text: "hola"}) ||
		got1.Messages[1] != (session.Message{Role: "assistant", Text: "Hola. Soy PIP."}) {
		t.Errorf("turn 1 record Messages = %+v, want [user hola, assistant Hola. Soy PIP.]", got1.Messages)
	}
	// Turn 2: a follow-up prompt in the same session.
	rec2 := postPrompt(t, h, `{"prompt":"y ahora?","session":"sess-two-turns"}`)
	if rec2.Code != http.StatusOK {
		t.Fatalf("turn 2: status = %d, want 200 (body: %s)", rec2.Code, rec2.Body.String())
	}
	if pr := decodePrompt(t, rec2); !pr.OK || pr.Response != "Seguimos conversando." {
		t.Fatalf("turn 2: ok = %v, response = %q, want true/«Seguimos conversando.» (error: %q)", pr.OK, pr.Response, pr.Error)
	}
	// The second run's model invocation carried the first turn's exchange
	// as history before the new user message — a real continuation.
	if len(p.conversations) != 2 {
		t.Fatalf("Converse called across both turns %d times, want 2 (one answer per turn)", len(p.conversations))
	}
	second := p.conversations[1]
	if len(second) != 3 {
		t.Fatalf("turn 2 conversation = %+v, want the prior exchange + the new user message", second)
	}
	if second[0] != (agent.Message{Role: "user", Text: "hola"}) ||
		second[1] != (agent.Message{Role: "assistant", Text: "Hola. Soy PIP."}) {
		t.Errorf("turn 2 history = %+v, want the first turn's exchange before the new user message", second[:2])
	}
	// The new user turn is the prompt verbatim: no text report folded into it.
	if second[2] != (agent.Message{Role: "user", Text: "y ahora?"}) {
		t.Errorf("turn 2 user message = %+v, want the follow-up prompt verbatim (no folded text report)", second[2])
	}
	// The record carries the whole conversation across both turns, and the
	// record invariant holds.
	got2, err := st.Load("sess-two-turns")
	if err != nil {
		t.Fatalf("turn 2: Load: %v", err)
	}
	if len(got2.Messages) != 4 ||
		got2.Messages[0] != (session.Message{Role: "user", Text: "hola"}) ||
		got2.Messages[1] != (session.Message{Role: "assistant", Text: "Hola. Soy PIP."}) ||
		got2.Messages[2] != (session.Message{Role: "user", Text: "y ahora?"}) ||
		got2.Messages[3] != (session.Message{Role: "assistant", Text: "Seguimos conversando."}) {
		t.Errorf("record Messages = %+v, want the whole conversation across both turns", got2.Messages)
	}
	if got2.Prompt != "y ahora?" {
		t.Errorf("record Prompt = %q, want the continued run's own prompt", got2.Prompt)
	}
	if len(got2.Results) != got2.LastCompleted+1 {
		t.Errorf("record invariant violated: len(Results) = %d, LastCompleted = %d", len(got2.Results), got2.LastCompleted)
	}
}
