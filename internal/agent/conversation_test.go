package agent

// Tests for the conversational turn (T1b, S1/S2/S3): the normal-agent turn
// behind the harness. The loop builds the conversation (system prompt =
// SystemPrompt + the contract + the memory block; user message = the
// prompt), calls the model through the ConversationProvider seam per step,
// and parses the reply ONLY with ParseProposal: a plain reply is the answer
// and the turn ends (S1/S2 — conversational text is never executed); an
// explicitly proposed command runs through the existing Executor seam
// (gated: guard verdict + sandbox) and comes back to the model as an honest
// observation (S3 — a denied or failing command never aborts the run); the
// loop is bounded by MaxProposalSteps and hitting the bound is an honest
// failure naming it (S3). Hermetic: the fake guard/executor/memory stand-ins
// of the sibling tests — no processes, no network, no machine state.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// scriptedProvider is a deterministic ConversationProvider stand-in: it
// answers the scripted replies in order and records every conversation it
// received (system prompt and turns), so the tests pin exactly what the
// loop carried. It is not a plan provider: Plan/Act refuse honestly and
// the conversational turn never reaches them.
type scriptedProvider struct {
	replies       []string
	errOn         int // 1-based Converse call index that fails; 0 never fails
	err           error
	model         string
	systems       []string
	conversations [][]Message
}

func (p *scriptedProvider) Name() string { return "scripted" }

// Model implements the loop's model identity capability (S3).
func (p *scriptedProvider) Model() string { return p.model }

func (p *scriptedProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return nil, fmt.Errorf("scripted provider is not a plan provider")
}

func (p *scriptedProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "", fmt.Errorf("scripted provider does not act")
}

func (p *scriptedProvider) Converse(ctx context.Context, system string, messages []Message) (string, error) {
	p.systems = append(p.systems, system)
	p.conversations = append(p.conversations, append([]Message(nil), messages...))
	n := len(p.conversations)
	if p.errOn > 0 && n == p.errOn {
		if p.err != nil {
			return "", p.err
		}
		return "", fmt.Errorf("omlx-client: chat: scripted failure")
	}
	if n > len(p.replies) {
		return "", fmt.Errorf("scripted provider: no reply scripted for conversation %d", n)
	}
	return p.replies[n-1], nil
}

// scriptedExecutor is a deterministic Executor stand-in for the
// conversational tests: it records every command line it was asked to
// execute and answers with the scripted output or error.
type scriptedExecutor struct {
	out  string
	err  error
	cmds []string
}

func (e *scriptedExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	e.cmds = append(e.cmds, cmdline)
	if e.err != nil {
		return "", e.err
	}
	return e.out, nil
}

// TestConversationalPlainAnswerIsNeverExecuted pins S1/S2 — the exact
// defect the spec names: the provider answers «Hola. Soy PIP.» to the
// prompt «hola» and the Executor is NEVER called. Conversational text is
// the answer; only an explicitly proposed command (the documented
// ProposalMarker form) reaches the executor.
func TestConversationalPlainAnswerIsNeverExecuted(t *testing.T) {
	p := &scriptedProvider{replies: []string{"Hola. Soy PIP."}}
	inner := &scriptedExecutor{}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "hola", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(inner.cmds) != 0 {
		t.Errorf("executor ran %d command(s) for a plain answer, want 0 (S2): %q", len(inner.cmds), inner.cmds)
	}
	if rep.Answer != "Hola. Soy PIP." {
		t.Errorf("Answer = %q, want %q (the plain reply is the answer)", rep.Answer, "Hola. Soy PIP.")
	}
	if len(p.conversations) != 1 {
		t.Fatalf("Converse called %d times, want 1 (the turn ends on the first answer)", len(p.conversations))
	}
	conv := p.conversations[0]
	if len(conv) != 1 || conv[0].Role != "user" || conv[0].Text != "hola" {
		t.Errorf("conversation = %+v, want exactly one user turn carrying the prompt", conv)
	}
	if !strings.Contains(p.systems[0], SystemPrompt) {
		t.Error("the system prompt does not carry agent.SystemPrompt")
	}
	if !strings.Contains(p.systems[0], "fixture-repo") {
		t.Errorf("the system prompt does not carry the contract:\n%s", p.systems[0])
	}
	if !strings.Contains(rep.Render(), "Hola. Soy PIP.") {
		t.Errorf("Render does not carry the answer:\n%s", rep.Render())
	}
}

// TestConversationalProposalExecutesAndFeedsObservationBack pins S1: an
// explicitly proposed command runs through the existing Executor seam
// (unchanged: guard verdict first), and the honest observation — the
// command's output — rides back to the model as a conversation turn; the
// model then answers and the turn ends.
func TestConversationalProposalExecutesAndFeedsObservationBack(t *testing.T) {
	p := &scriptedProvider{
		model: "fake-model",
		replies: []string{
			"Sure — let me check that.\nPROPOSE CMD: echo hello-from-omlx",
			"The command said hello-from-omlx; all good.",
		},
	}
	inner := &scriptedExecutor{out: "hello-from-omlx\n"}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(inner.cmds) != 1 || inner.cmds[0] != "echo hello-from-omlx" {
		t.Fatalf("executor commands = %q, want exactly [echo hello-from-omlx]", inner.cmds)
	}
	if rep.Answer != "The command said hello-from-omlx; all good." {
		t.Errorf("Answer = %q, want the model's final answer", rep.Answer)
	}
	if len(p.conversations) != 2 {
		t.Fatalf("Converse called %d times, want 2 (proposal then answer)", len(p.conversations))
	}
	second := p.conversations[1]
	if len(second) != 3 {
		t.Fatalf("second conversation = %+v, want user + assistant(reply) + observation", second)
	}
	if second[0].Role != "user" || second[0].Text != "p" {
		t.Errorf("conversation turn 0 = %+v, want the user prompt", second[0])
	}
	if second[1].Role != "assistant" || !strings.Contains(second[1].Text, ProposalMarker) {
		t.Errorf("conversation turn 1 = %+v, want the assistant reply carrying the proposal", second[1])
	}
	obs := second[2]
	if obs.Role != "observation" {
		t.Errorf("observation turn role = %q, want %q", obs.Role, "observation")
	}
	if !strings.Contains(obs.Text, "hello-from-omlx") || !strings.Contains(obs.Text, "exited 0") {
		t.Errorf("observation does not carry the command output honestly:\n%s", obs.Text)
	}
	if len(rep.Plan) != 1 || rep.Plan[0] != "echo hello-from-omlx" {
		t.Errorf("Report.Plan = %q, want the executed proposal", rep.Plan)
	}
	if len(rep.Results) != 1 || !strings.Contains(rep.Results[0], "hello-from-omlx") {
		t.Errorf("Report.Results = %q, want the observation", rep.Results)
	}
	if rep.Model != "fake-model" {
		t.Errorf("Report.Model = %q, want the observed model identity", rep.Model)
	}
}

// TestConversationalDeniedCommandIsObservationNotAbort pins S3: a command
// denied by the guard gate comes back to the model as an honest observation
// naming the rule — never an aborted run. The inner executor never runs on
// a deny (the gate is unchanged).
func TestConversationalDeniedCommandIsObservationNotAbort(t *testing.T) {
	p := &scriptedProvider{replies: []string{
		"PROPOSE CMD: rm -rf /",
		"Understood — the guard denied it, so I will not run it.",
	}}
	guard := &allowGuard{decision: "deny"}
	inner := &scriptedExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("a denied command must come back as an observation, not abort the run (S3): %v", err)
	}
	if guard.calls != 1 {
		t.Errorf("guard Verdict called %d times, want 1 (the harness boundary is unchanged)", guard.calls)
	}
	if len(inner.cmds) != 0 {
		t.Errorf("inner executor ran %d command(s) after a deny, want 0", len(inner.cmds))
	}
	if rep.Answer != "Understood — the guard denied it, so I will not run it." {
		t.Errorf("Answer = %q, want the model's final answer after the denial", rep.Answer)
	}
	if len(p.conversations) != 2 || len(p.conversations[1]) != 3 {
		t.Fatalf("conversations = %+v, want the observation fed back", p.conversations)
	}
	obs := p.conversations[1][2]
	if obs.Role != "observation" || !strings.Contains(obs.Text, "denied by test guard") {
		t.Errorf("observation does not name the guard rule:\n%+v", obs)
	}
	if len(rep.Plan) != 1 || rep.Plan[0] != "rm -rf /" {
		t.Errorf("Report.Plan = %q, want the denied proposal recorded", rep.Plan)
	}
	if len(rep.Results) != 1 || !strings.Contains(rep.Results[0], "failed") {
		t.Errorf("Report.Results = %q, want the failure recorded", rep.Results)
	}
}

// TestConversationalFailingCommandIsObservationNotAbort pins S3: a failing
// command (a non-zero exit) comes back to the model as an honest observation
// naming the exit — the run continues and the model answers.
func TestConversationalFailingCommandIsObservationNotAbort(t *testing.T) {
	p := &scriptedProvider{replies: []string{
		"PROPOSE CMD: echo x",
		"The command failed with exit status 127; noted.",
	}}
	inner := &scriptedExecutor{err: fmt.Errorf("\"echo x\": exit status 127")}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("a failing command must come back as an observation, not abort the run (S3): %v", err)
	}
	if len(inner.cmds) != 1 {
		t.Fatalf("executor ran %d command(s), want 1", len(inner.cmds))
	}
	if rep.Answer != "The command failed with exit status 127; noted." {
		t.Errorf("Answer = %q, want the model's final answer after the failure", rep.Answer)
	}
	if len(p.conversations) != 2 {
		t.Fatalf("Converse called %d times, want 2", len(p.conversations))
	}
	obs := p.conversations[1][2]
	if obs.Role != "observation" || !strings.Contains(obs.Text, "exit status 127") {
		t.Errorf("observation does not name the exit code:\n%+v", obs)
	}
}

// TestConversationalBoundIsHonestFailureNamingMaxProposalSteps pins S3: the
// loop is bounded by the named constant — a model that keeps proposing
// commands cannot spin forever. Hitting the bound is an honest failure
// naming MaxProposalSteps, and exactly MaxProposalSteps commands executed.
func TestConversationalBoundIsHonestFailureNamingMaxProposalSteps(t *testing.T) {
	replies := make([]string, MaxProposalSteps+1)
	for i := range replies {
		replies[i] = "PROPOSE CMD: echo spin"
	}
	p := &scriptedProvider{replies: replies}
	inner := &scriptedExecutor{out: "spin\n"}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}
	dir := t.TempDir()
	st := session.NewStore(dir)
	rep, err := RunGatedConversationalEventsPersisted(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex, nil, st, "conv-bound", nil, TrustVerify{})
	if err == nil {
		t.Fatal("a model that keeps proposing must hit the bound: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "MaxProposalSteps") {
		t.Errorf("the bound failure does not name the constant:\n%v", err)
	}
	if len(inner.cmds) != MaxProposalSteps {
		t.Errorf("executor ran %d commands, want exactly MaxProposalSteps (%d)", len(inner.cmds), MaxProposalSteps)
	}
	if len(rep.Plan) != MaxProposalSteps {
		t.Errorf("Report.Plan = %d executed proposals, want MaxProposalSteps (%d)", len(rep.Plan), MaxProposalSteps)
	}
	if rep.Answer != "" {
		t.Errorf("a bounded run must not carry an answer, got %q", rep.Answer)
	}
	rec, err := st.Load("conv-bound")
	if err != nil {
		t.Fatalf("Load record: %v", err)
	}
	if rec.Status != session.StatusFailed {
		t.Errorf("record status = %q, want %q", rec.Status, session.StatusFailed)
	}
}

// TestConversationalSystemCarriesContractAndMemory pins S1's conversation
// construction: the system prompt carries agent.SystemPrompt, the working
// repo's contract, and the retrieved memory block as a labelled
// best-effort reference section; the user message is the prompt.
func TestConversationalSystemCarriesContractAndMemory(t *testing.T) {
	p := &scriptedProvider{replies: []string{"done"}}
	mem := &fakeMemoryAdapter{doc: `{"results":["remembered this"]}`}
	if _, err := RunConversationalEventsPersisted(context.Background(), "p", fixtureRepo, p, StubResolver{}, nil, nil, "", mem, TrustVerify{}); err != nil {
		t.Fatalf("RunConversationalEventsPersisted: %v", err)
	}
	if mem.calls != 1 {
		t.Errorf("memory Context called %d times, want 1 (retrieval before the first model call)", mem.calls)
	}
	system := p.systems[0]
	for _, want := range []string{
		SystemPrompt,
		"fixture-repo",
		"add a greeting to the fixture",
		"remembered this",
		"MEMORY_CONTEXT",
		"best-effort reference material",
	} {
		if !strings.Contains(system, want) {
			t.Errorf("the system prompt does not carry %q:\n%s", want, system)
		}
	}
	conv := p.conversations[0]
	if len(conv) != 1 || conv[0].Role != "user" || conv[0].Text != "p" {
		t.Errorf("conversation = %+v, want exactly one user turn carrying the prompt", conv)
	}
}

// TestConversationalWithoutSeamFailsHonestly pins the honesty boundary of
// the seam: a provider that does not implement ConversationProvider fails
// the conversational turn with a named error — never a silent fallback to
// the plan/act path, never a fake success.
func TestConversationalWithoutSeamFailsHonestly(t *testing.T) {
	_, err := RunConversational(context.Background(), "p", fixtureRepo, StubProvider{}, StubResolver{})
	if err == nil {
		t.Fatal("a provider without the seam: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "ConversationProvider") || !strings.Contains(err.Error(), "stub") {
		t.Errorf("error does not name the seam and the provider:\n%v", err)
	}
}

// TestConversationalCancellationIsNamed pins the cancellation contract on
// the conversational turn: a cancelled context stops the turn at the next
// boundary with the named ErrCancelled — never a silent success, and no
// model call is made on an already-cancelled context.
func TestConversationalCancellationIsNamed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := &scriptedProvider{replies: []string{"Hola. Soy PIP."}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{}}
	rep, err := RunGatedConversational(ctx, "p", fixtureRepo, p, StubResolver{}, ex)
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("error = %v, want the named ErrCancelled", err)
	}
	if len(p.conversations) != 0 {
		t.Errorf("Converse called %d times on a cancelled context, want 0", len(p.conversations))
	}
	if rep.Answer != "" {
		t.Errorf("a cancelled run must not carry an answer, got %q", rep.Answer)
	}
}

// blockingExecutor blocks inside Execute until ctx is cancelled, then
// returns the context error — the cancellation lands while the proposed
// command runs (the CLI signal test's shape), deterministically.
type blockingExecutor struct{ entered chan struct{} }

func (e *blockingExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	close(e.entered)
	<-ctx.Done()
	return "", ctx.Err()
}

// TestConversationalCancellationDuringCommandEmitsTerminalEvent pins the
// cancellation contract of the conversational turn: a cancellation landing
// while the proposed command runs kills the current command through ctx and
// the run exits through the named cancellation — the terminal
// SESSION_COMPLETED (error outcome, the named error) closes the event
// stream, exactly like the plan/act turn's step boundary. The CLI signal
// test asserts the same contract end to end; this pins it deterministically
// (the signal's landing time is not deterministic).
func TestConversationalCancellationDuringCommandEmitsTerminalEvent(t *testing.T) {
	var buf bytes.Buffer
	em := events.New("conv-cancel-session", &buf)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: sleep 30", "done"}}
	inner := &blockingExecutor{entered: make(chan struct{})}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner, Events: em}
	done := make(chan error, 1)
	go func() {
		_, err := RunGatedConversationalEvents(ctx, "p", fixtureRepo, p, StubResolver{}, ex, em)
		done <- err
	}()
	<-inner.entered // the cancellation lands while the command runs
	cancel()
	err := <-done
	if !errors.Is(err, ErrCancelled) {
		t.Fatalf("error = %v, want the named ErrCancelled", err)
	}
	// The terminal event closes the stream: SESSION_COMPLETED with the
	// error outcome carrying the named cancellation error.
	sawTerminal := false
	for _, ev := range parseEvents(t, buf.String()) {
		if ev.Event != events.SessionCompleted {
			continue
		}
		sawTerminal = true
		if ev.Data["outcome"] != "error" {
			t.Errorf("SESSION_COMPLETED outcome = %v, want %q", ev.Data["outcome"], "error")
		}
		if !strings.Contains(fmt.Sprint(ev.Data["error"]), "run cancelled") {
			t.Errorf("SESSION_COMPLETED does not carry the named cancellation error: %v", ev.Data["error"])
		}
	}
	if !sawTerminal {
		t.Errorf("the cancelled turn lacks the terminal SESSION_COMPLETED (error outcome, named error):\n%s", buf.String())
	}
}

// TestConversationalChatFailureCarriesProvenance pins the failure-path
// provenance rule on the conversational turn: a model-call failure surfaces
// through the named chat failure and the report carries the provider
// identity and the observed model — the provenance is never discarded.
func TestConversationalChatFailureCarriesProvenance(t *testing.T) {
	p := &scriptedProvider{model: "fake-model", errOn: 1, err: fmt.Errorf("omlx-client: chat: connection refused")}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{}}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err == nil {
		t.Fatal("a failing model call: expected error, got nil")
	}
	if !strings.HasPrefix(err.Error(), "chat: ") {
		t.Errorf("error text changed: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error does not carry the transport failure:\n%v", err)
	}
	if rep.Provider != "scripted" {
		t.Errorf("failed run Report.Provider = %q, want %q", rep.Provider, "scripted")
	}
	if rep.Model != "fake-model" {
		t.Errorf("failed run Report.Model = %q, want the observed model identity", rep.Model)
	}
}

// TestConversationalEmitsEventSequenceAndBrokenSinkIsNeutral pins the
// event contract of the conversational turn: the required vocabulary in
// order — start → context → memory → proposed → guard verdict → executed →
// verified → completed — with monotonic seq per session, and emission is
// behavior-neutral: a broken sink is counted and ignored and the report is
// byte-identical to a run without events.
func TestConversationalEmitsEventSequenceAndBrokenSinkIsNeutral(t *testing.T) {
	var buf bytes.Buffer
	em := events.New("conv-session", &buf)
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo hi", "done"}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{out: "hi\n"}, Events: em}
	rep, err := RunGatedConversationalEvents(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex, em)
	if err != nil {
		t.Fatalf("RunGatedConversationalEvents: %v", err)
	}
	evs := parseEvents(t, buf.String())
	if len(evs) == 0 {
		t.Fatal("no events emitted")
	}
	var lastSeq int64
	for i, ev := range evs {
		if ev.Session != "conv-session" {
			t.Errorf("event %d: session = %q, want %q", i, ev.Session, "conv-session")
		}
		if ev.Seq != lastSeq+1 {
			t.Errorf("event %d (%s): seq = %d, want %d (monotonic per session)", i, ev.Event, ev.Seq, lastSeq+1)
		}
		lastSeq = ev.Seq
	}
	wantOrder := []string{
		events.SessionStarted,
		events.ContextResolved,
		events.MemoryRetrieved,
		events.ToolProposed,
		events.GuardAllowed,
		events.ToolExecuted,
		events.ResultVerified,
		events.SessionCompleted,
	}
	pos := 0
	for _, ev := range evs {
		if pos < len(wantOrder) && ev.Event == wantOrder[pos] {
			pos++
		}
	}
	if pos != len(wantOrder) {
		t.Errorf("required event sequence incomplete: reached %d/%d (want %v); got:\n%s",
			pos, len(wantOrder), wantOrder, buf.String())
	}
	counts := map[string]int{}
	for _, ev := range evs {
		counts[ev.Event]++
	}
	for _, name := range []string{events.ToolProposed, events.GuardAllowed, events.ToolExecuted} {
		if counts[name] != 1 {
			t.Errorf("%s emitted %d times, want 1 (one proposal)", name, counts[name])
		}
	}
	// Behavior-neutral: a broken sink is counted and ignored; the report is
	// byte-identical to a run without events.
	broken := &failingSink{}
	emBroken := events.New("conv-neutral", broken)
	rep2, err := RunGatedConversationalEvents(context.Background(), "p", fixtureRepo,
		&scriptedProvider{replies: []string{"PROPOSE CMD: echo hi", "done"}}, StubResolver{},
		GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{out: "hi\n"}}, emBroken)
	if err != nil {
		t.Fatalf("RunGatedConversationalEvents with a broken sink: %v", err)
	}
	if rep.Render() != rep2.Render() {
		t.Errorf("report changed with a broken sink:\n--- with events ---\n%s\n--- without ---\n%s", rep.Render(), rep2.Render())
	}
	if broken.failures == 0 {
		t.Error("broken sink was not counted")
	}
}

// TestConversationalPersistenceRecordShape pins the durable session record
// of a conversational turn: the record carries the executed proposals as
// the plan and their observations as the results, finalized completed at
// the turn's end — the record shape the resume and serve wiring keep.
func TestConversationalPersistenceRecordShape(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo hi", "done"}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{out: "hi\n"}}
	if _, err := RunGatedConversationalEventsPersisted(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex, nil, st, "conv-sid", nil, TrustVerify{}); err != nil {
		t.Fatalf("RunGatedConversationalEventsPersisted: %v", err)
	}
	rec, err := st.Load("conv-sid")
	if err != nil {
		t.Fatalf("Load record: %v", err)
	}
	if rec.SessionID != "conv-sid" || rec.Prompt != "p" || rec.Provider != "scripted" {
		t.Errorf("record identity = %+v, want the run's session id, prompt and provider", rec)
	}
	if rec.Status != session.StatusCompleted {
		t.Errorf("record status = %q, want %q", rec.Status, session.StatusCompleted)
	}
	if rec.LastCompleted != 0 {
		t.Errorf("LastCompleted = %d, want 0 (exactly one executed proposal)", rec.LastCompleted)
	}
	if len(rec.Plan) != 1 || rec.Plan[0] != "echo hi" {
		t.Errorf("record Plan = %q, want the executed proposal", rec.Plan)
	}
	if len(rec.Results) != 1 || !strings.Contains(rec.Results[0], "echo hi => hi") {
		t.Errorf("record Results = %q, want the observation of the executed proposal", rec.Results)
	}
}
