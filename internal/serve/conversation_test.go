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
)

// serveConversationProvider is the deterministic ConversationProvider
// stand-in of the serve tests: it answers the scripted replies in order
// (the last reply repeats once they are exhausted), records every
// conversation it received, and is not a plan provider — the
// conversational turn never reaches Plan/Act. A reply may carry the
// {{prompt}} placeholder, substituted with the conversation's first user
// turn (the run's prompt), so an answer can carry the prompt like the
// owner reads it. The optional entered/release channels pin the blocking
// and concurrency probes (every Converse signals its first user turn and
// blocks until release closes or ctx is done); observed records the
// memory context each Converse saw, keyed by the run's prompt.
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
	prompt := ""
	for _, m := range messages {
		if m.Role == "user" {
			prompt = m.Text
			break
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
