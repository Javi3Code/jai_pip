package agent

// S3 memory-retrieval tests at the loop level: the loop retrieves the
// memory context bundle through the declared memory adapter before the
// first model call, hands it to a provider that consumes it, and MEMORY_
// RETRIEVED reports the real outcome — ok with the retrieved size, error
// with the failure detail (the loop continues: memory is best-effort),
// skipped only when memory is not resolved.

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// fakeMemoryAdapter is a deterministic stand-in memory backend for the
// loop's retrieval tests: it speaks only the memory.Adapter interface and
// records every Context call (query, token budget, invocation count).
type fakeMemoryAdapter struct {
	doc    string
	err    error
	calls  int
	query  string
	maxTok int
}

func (a *fakeMemoryAdapter) Name() string { return "fake-memory" }

func (a *fakeMemoryAdapter) Search(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (a *fakeMemoryAdapter) Context(_ context.Context, query string, maxTokens int) (string, error) {
	a.calls++
	a.query = query
	a.maxTok = maxTokens
	if a.err != nil {
		return "", a.err
	}
	return a.doc, nil
}

// memoryCapturingProvider is a deterministic Provider that observes the
// loop's memory context through the per-call context
// (agent.MemoryContext): it records the memory context observed at every
// Plan/Act call and every prompt string the loop passes to Plan/Act, so
// the tests can pin what the provider received byte for byte. No shared
// provider state is involved: concurrent runs on one instance each carry
// their own context through their own per-call context.
type memoryCapturingProvider struct {
	plans    int
	acts     int
	observed []string // the memory context observed at each Plan/Act call
	prompts  []string
	// rendered carries the prompts this provider sends, memory section
	// included, so a test can pin a stale-context trace.
	rendered []string
}

func (p *memoryCapturingProvider) Name() string { return "capturing" }

func (p *memoryCapturingProvider) Plan(ctx context.Context, prompt string, _ Contract) ([]string, error) {
	p.plans++
	seen := MemoryContext(ctx)
	p.prompts = append(p.prompts, prompt)
	p.observed = append(p.observed, seen)
	p.rendered = append(p.rendered, promptWithMemory(prompt, seen))
	return []string{"step one", "step two"}, nil
}

func (p *memoryCapturingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.acts++
	seen := MemoryContext(ctx)
	p.observed = append(p.observed, seen)
	p.rendered = append(p.rendered, promptWithMemory(prompt, seen)+"\nstep: "+step)
	return "done: " + step, nil
}

// observedAll reports whether every memory context the provider observed
// equals want (the retrieved document verbatim, or the honest empty none
// state). An empty observation list is vacuously true.
func observedAll(p *memoryCapturingProvider, want string) bool {
	for _, got := range p.observed {
		if got != want {
			return false
		}
	}
	return true
}

// leakProbeProvider pins the cross-request memory-context leak rule at
// the loop seam: it records the memory context observed at every Plan/Act
// call (keyed by the run's prompt, through the run's own per-call context).
// Its barriers force the maximal cross-run overlap `pip serve` produces
// when concurrent requests share one provider instance: every run
// completes its retrieval and its context is in flight BEFORE any
// provider call reads one. The test drives the runs through the public
// loop entry points (no internal storage is inspected).
type leakProbeProvider struct {
	mu       sync.Mutex
	observed []leakObservation
	inPlan   chan string   // barrier: a run entered Plan (carries its prompt)
	release  chan struct{} // closed by the test once every run reached Plan
}

type leakObservation struct {
	prompt string
	seen   string // the memory context observed at this call
}

func (p *leakProbeProvider) Name() string { return "leak-probe" }

func (p *leakProbeProvider) Plan(ctx context.Context, prompt string, _ Contract) ([]string, error) {
	p.inPlan <- prompt
	<-p.release
	p.record(prompt, MemoryContext(ctx))
	return []string{"step one"}, nil
}

func (p *leakProbeProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.record(prompt, MemoryContext(ctx))
	return "done: " + step, nil
}

func (p *leakProbeProvider) record(prompt, seen string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.observed = append(p.observed, leakObservation{prompt: prompt, seen: seen})
}

// TestConcurrentRunsOnSharedProviderNeverLeakMemoryContext pins the
// concurrency advisory (pip-preset-followups L4): concurrent runs on one
// shared provider instance — the `pip serve` wiring keeps one provider
// across concurrent request handlers — must never fold one run's memory
// context into another run's Plan/Act prompts. The deterministic
// interleaving: run A's retrieval completes and its context reaches the
// provider, then run B's retrieval completes and overwrites it, and only
// then does either provider call read a context — the maximal overlap.
// Every observation of run A must carry only context A and every
// observation of run B only context B.
func TestConcurrentRunsOnSharedProviderNeverLeakMemoryContext(t *testing.T) {
	docA := `{"results":[{"text":"memory context A"}]}`
	docB := `{"results":[{"text":"memory context B"}]}`
	p := &leakProbeProvider{inPlan: make(chan string, 2), release: make(chan struct{})}

	errs := make(chan error, 2)
	run := func(prompt, doc string) {
		go func() {
			_, err := RunEventsPersisted(context.Background(), prompt, fixtureRepo, p, StubResolver{}, nil, nil, "", &fakeMemoryAdapter{doc: doc}, TrustVerify{})
			errs <- err
		}()
	}
	run("prompt A", docA)
	// Wait until run A reached Plan: retrieval A completed and its context
	// was handed to the shared provider.
	select {
	case got := <-p.inPlan:
		if got != "prompt A" {
			t.Fatalf("first Plan arrival = %q, want %q", got, "prompt A")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("run A never reached Plan")
	}
	run("prompt B", docB)
	select {
	case got := <-p.inPlan:
		if got != "prompt B" {
			t.Fatalf("second Plan arrival = %q, want %q", got, "prompt B")
		}
	case <-time.After(30 * time.Second):
		t.Fatal("run B never reached Plan")
	}
	// Both retrievals completed and both contexts reached the shared
	// provider before either provider call reads one — release the barrier.
	close(p.release)
	for i := 0; i < 2; i++ {
		select {
		case err := <-errs:
			if err != nil {
				t.Fatalf("run: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("run never completed after the barrier release")
		}
	}
	// Every observation of run A carries only context A and every
	// observation of run B only context B — no cross-run leakage.
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.observed) != 4 {
		t.Fatalf("observations = %d, want 4 (Plan+Act per run): %+v", len(p.observed), p.observed)
	}
	for _, obs := range p.observed {
		want := docA
		if obs.prompt == "prompt B" {
			want = docB
		}
		if obs.seen != want {
			t.Errorf("run %q observed memory context %q, want only its own %q (cross-run leakage)", obs.prompt, obs.seen, want)
		}
	}
}

// promptWithMemory folds the memory context into a prompt the way a real
// provider does; an empty context adds no section.
func promptWithMemory(prompt, memoryContext string) string {
	if memoryContext == "" {
		return prompt
	}
	return "<<<MEMORY_CONTEXT\n" + memoryContext + "\nMEMORY_CONTEXT>>>\n" + prompt
}

// eventIndex returns the index of the first event with the given name, or
// -1 when the stream lacks it.
func eventIndex(evs []events.Event, name string) int {
	for i, ev := range evs {
		if ev.Event == name {
			return i
		}
	}
	return -1
}

// findEvent returns the first event with the given name, failing the test
// when the stream lacks it.
func findEvent(t *testing.T, evs []events.Event, name string) events.Event {
	t.Helper()
	for _, ev := range evs {
		if ev.Event == name {
			return ev
		}
	}
	t.Fatalf("event stream lacks %s", name)
	return events.Event{}
}

// TestMemoryMaxTokensIsDocumented pins the documented retrieval budget:
// the token budget the loop requests from the memory adapter is a named
// constant, never an invented number per call.
func TestMemoryMaxTokensIsDocumented(t *testing.T) {
	if MemoryMaxTokens != 2048 {
		t.Errorf("MemoryMaxTokens = %d, want the documented constant 2048", MemoryMaxTokens)
	}
}

// TestRunRetrievesMemoryContextBeforeFirstModelCall pins S3 item 1 at the
// loop level: with the memory adapter resolved, the loop retrieves the
// context bundle through Context(ctx, query, maxTokens) — the user's
// request as the query, the documented budget — before the first model
// call (Plan), injects the retrieved context verbatim into the per-call
// context of the model calls (agent.MemoryContext), and MEMORY_RETRIEVED
// reports outcome ok with the retrieved size, between CONTEXT_RESOLVED
// and PLAN_CREATED.
func TestRunRetrievesMemoryContextBeforeFirstModelCall(t *testing.T) {
	doc := `{"results":[{"text":"the fixture repo greets"}]}`
	mem := &fakeMemoryAdapter{doc: doc}
	p := &memoryCapturingProvider{}
	var buf bytes.Buffer
	em := events.New("mem-ok", &buf)
	rep, err := RunEventsPersisted(context.Background(), "add a greeting", fixtureRepo, p, StubResolver{}, em, nil, "", mem, TrustVerify{})
	if err != nil {
		t.Fatalf("RunEventsPersisted: %v", err)
	}
	if mem.calls != 1 {
		t.Fatalf("memory Context called %d times, want 1 (one retrieval per run)", mem.calls)
	}
	if mem.query != "add a greeting" {
		t.Errorf("retrieval query = %q, want the user's request", mem.query)
	}
	if mem.maxTok != MemoryMaxTokens {
		t.Errorf("retrieval max-tokens = %d, want the documented constant MemoryMaxTokens (%d)", mem.maxTok, MemoryMaxTokens)
	}
	if !observedAll(p, doc) || len(p.observed) == 0 {
		t.Errorf("provider memory context observations = %q, want the retrieved document verbatim at every call", p.observed)
	}
	if p.plans != 1 || p.acts != 2 {
		t.Errorf("plan/act counts = %d/%d, want 1/2", p.plans, p.acts)
	}
	if len(rep.Results) != 2 {
		t.Errorf("len(Results) = %d, want 2 (the loop completed every step)", len(rep.Results))
	}
	evs := parseEvents(t, buf.String())
	memEv := findEvent(t, evs, events.MemoryRetrieved)
	if memEv.Data["outcome"] != "ok" {
		t.Errorf("MEMORY_RETRIEVED outcome = %v, want %q", memEv.Data["outcome"], "ok")
	}
	if memEv.Data["retrieved"] != float64(len(doc)) {
		t.Errorf("MEMORY_RETRIEVED retrieved = %v, want %d (the retrieved size)", memEv.Data["retrieved"], len(doc))
	}
	ctxIdx, memIdx, planIdx := eventIndex(evs, events.ContextResolved), eventIndex(evs, events.MemoryRetrieved), eventIndex(evs, events.PlanCreated)
	if !(ctxIdx >= 0 && memIdx > ctxIdx && planIdx > memIdx) {
		t.Errorf("event order wrong: CONTEXT_RESOLVED@%d MEMORY_RETRIEVED@%d PLAN_CREATED@%d (want ctx < memory < plan)", ctxIdx, memIdx, planIdx)
	}
}

// TestRunGatedRetrievesMemoryContext pins the same rule on the production
// gated wiring (RunGatedEventsPersisted — the path `pip -prompt` uses): the
// retrieval runs before the first model call and the retrieved context
// reaches a provider that consumes it; the gated steps execute unchanged.
func TestRunGatedRetrievesMemoryContext(t *testing.T) {
	doc := `{"results":[{"text":"gated memory"}]}`
	mem := &fakeMemoryAdapter{doc: doc}
	p := &memoryCapturingProvider{}
	var buf bytes.Buffer
	em := events.New("mem-gated", &buf)
	guard := &allowGuard{decision: "allow"}
	inner := &eventRecordingExecutor{}
	ex := GatedExecutor{Guard: guard, Inner: inner, Events: em}
	rep, err := RunGatedEventsPersisted(context.Background(), "add a greeting", fixtureRepo, p, StubResolver{}, ex, em, nil, "", mem, TrustVerify{})
	if err != nil {
		t.Fatalf("RunGatedEventsPersisted: %v", err)
	}
	if mem.calls != 1 || mem.query != "add a greeting" || !observedAll(p, doc) || len(p.observed) == 0 {
		t.Errorf("gated retrieval wrong: calls=%d query=%q observations=%q, want 1/%q/%q", mem.calls, mem.query, p.observed, "add a greeting", doc)
	}
	if inner.calls != 2 || len(rep.Results) != 2 {
		t.Errorf("gated execution wrong: inner=%d results=%d, want 2/2", inner.calls, len(rep.Results))
	}
	evs := parseEvents(t, buf.String())
	memEv := findEvent(t, evs, events.MemoryRetrieved)
	if memEv.Data["outcome"] != "ok" || memEv.Data["retrieved"] != float64(len(doc)) {
		t.Errorf("MEMORY_RETRIEVED = %v, want outcome ok with retrieved %d", memEv.Data, len(doc))
	}
}

// TestRunMemoryAdapterErrorIsReportedAndLoopContinues pins S3 item 2 at the
// loop level: an adapter error is never reported as an empty ok —
// MEMORY_RETRIEVED carries outcome error with the failure detail — and the
// loop continues (memory is best-effort): every step runs and the report
// completes. A failed retrieval hands no memory context to the provider.
func TestRunMemoryAdapterErrorIsReportedAndLoopContinues(t *testing.T) {
	mem := &fakeMemoryAdapter{err: errors.New("rhiz context: store unreachable")}
	p := &memoryCapturingProvider{}
	var buf bytes.Buffer
	em := events.New("mem-err", &buf)
	rep, err := RunEventsPersisted(context.Background(), "add a greeting", fixtureRepo, p, StubResolver{}, em, nil, "", mem, TrustVerify{})
	if err != nil {
		t.Fatalf("memory is best-effort: a retrieval failure must not fail the run: %v", err)
	}
	if mem.calls != 1 {
		t.Errorf("memory Context called %d times, want 1 (the retrieval was attempted)", mem.calls)
	}
	if !observedAll(p, "") {
		t.Errorf("a failed retrieval must not hand memory context to the provider, got %q", p.observed)
	}
	if len(rep.Results) != 2 || !strings.Contains(rep.Render(), "status: ok") {
		t.Errorf("the loop did not complete after the memory error: results=%d\n%s", len(rep.Results), rep.Render())
	}
	evs := parseEvents(t, buf.String())
	memEv := findEvent(t, evs, events.MemoryRetrieved)
	if memEv.Data["outcome"] != "error" {
		t.Errorf("MEMORY_RETRIEVED outcome = %v, want %q (never an empty ok for an adapter error)", memEv.Data["outcome"], "error")
	}
	detail, _ := memEv.Data["error"].(string)
	if !strings.Contains(detail, "store unreachable") {
		t.Errorf("MEMORY_RETRIEVED error detail = %q, want it to carry the failure detail", detail)
	}
	if memEv.Data["retrieved"] != float64(0) {
		t.Errorf("MEMORY_RETRIEVED retrieved = %v, want 0 (nothing was retrieved)", memEv.Data["retrieved"])
	}
}

// TestRunMemoryNotResolvedSkipsRetrieval pins S3 item 2's skipped case at
// the loop level: with the memory role not resolved (nil adapter),
// MEMORY_RETRIEVED reports outcome skipped with retrieved 0, no retrieval
// runs, and the provider receives no memory context — the prompt it gets
// is byte-identical to the user's request (no memory section).
func TestRunMemoryNotResolvedSkipsRetrieval(t *testing.T) {
	p := &memoryCapturingProvider{}
	var buf bytes.Buffer
	em := events.New("mem-skip", &buf)
	rep, err := RunEventsPersisted(context.Background(), "add a greeting", fixtureRepo, p, StubResolver{}, em, nil, "", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("RunEventsPersisted: %v", err)
	}
	if !observedAll(p, "") {
		t.Errorf("an unresolved memory role must hand no memory context, got %q", p.observed)
	}
	if len(p.prompts) != 1 || p.prompts[0] != "add a greeting" {
		t.Errorf("the provider prompt changed without memory retrieval: %q", p.prompts)
	}
	if len(rep.Results) != 2 || !strings.Contains(rep.Render(), "status: ok") {
		t.Errorf("the loop did not complete: results=%d\n%s", len(rep.Results), rep.Render())
	}
	evs := parseEvents(t, buf.String())
	memEv := findEvent(t, evs, events.MemoryRetrieved)
	if memEv.Data["outcome"] != "skipped" {
		t.Errorf("MEMORY_RETRIEVED outcome = %v, want %q", memEv.Data["outcome"], "skipped")
	}
	if memEv.Data["retrieved"] != float64(0) {
		t.Errorf("MEMORY_RETRIEVED retrieved = %v, want 0", memEv.Data["retrieved"])
	}
}

// TestRunSharedProviderNeverCarriesAPreviousRunMemoryContext pins the
// stale-context rule: one provider instance serves every run (`pip serve`
// keeps one s.opts.Provider), so every run carries its own retrieval
// result through its own per-call context — the empty string included.
// A run whose retrieval failed or whose memory role is unresolved never
// folds the earlier run's document into its Plan/Act prompts; resume
// mirrors it.
func TestRunSharedProviderNeverCarriesAPreviousRunMemoryContext(t *testing.T) {
	doc := `{"results":[{"text":"the fixture repo greets"}]}`
	p := &memoryCapturingProvider{}
	// Run 1 on the shared instance: retrieval succeeds.
	var buf1 bytes.Buffer
	if _, err := RunEventsPersisted(context.Background(), "add a greeting", fixtureRepo, p, StubResolver{}, events.New("stale-run-1", &buf1), nil, "", &fakeMemoryAdapter{doc: doc}, TrustVerify{}); err != nil {
		t.Fatalf("run 1: %v", err)
	}
	if !observedAll(p, doc) || len(p.observed) == 0 || !strings.Contains(p.rendered[0], doc) {
		t.Fatalf("run 1: observations = %q, rendered prompts = %q, want the retrieved document folded in", p.observed, p.rendered)
	}

	// Run 2 on the same instance: retrieval fails, then memory is unresolved.
	for _, tc := range []struct {
		name string
		mem  memory.Adapter
		want string
	}{
		{"failing adapter", &fakeMemoryAdapter{err: errors.New("rhiz context: store unreachable")}, "error"},
		{"unresolved memory role", nil, "skipped"},
	} {
		before := len(p.rendered)
		obsBefore := len(p.observed)
		var buf bytes.Buffer
		if _, err := RunEventsPersisted(context.Background(), "add a greeting", fixtureRepo, p, StubResolver{}, events.New("stale-run-2", &buf), nil, "", tc.mem, TrustVerify{}); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for _, got := range p.observed[obsBefore:] {
			if got != "" {
				t.Errorf("%s: the run still carries the previous run's context %q, want it cleared", tc.name, got)
			}
		}
		for _, got := range p.rendered[before:] {
			if strings.Contains(got, doc) {
				t.Errorf("%s: run 2's Plan/Act prompt still folds the previous run's document:\n%s", tc.name, got)
			}
		}
		if memEv := findEvent(t, parseEvents(t, buf.String()), events.MemoryRetrieved); memEv.Data["outcome"] != tc.want {
			t.Errorf("%s: MEMORY_RETRIEVED outcome = %v, want %q", tc.name, memEv.Data["outcome"], tc.want)
		}
	}

	// The resumed loop on the same instance: its retrieval produced nothing.
	rec := session.Record{SessionID: "pip-stale-resume", Repo: fixtureRepo, Prompt: "add a greeting", Provider: "capturing", Plan: []string{"step one"}, LastCompleted: -1, Status: session.StatusCancelled}
	obsBefore := len(p.observed)
	var buf3 bytes.Buffer
	if _, err := Resume(context.Background(), rec, p, StubResolver{}, events.New("stale-resume", &buf3), nil, nil, TrustVerify{}); err != nil {
		t.Fatalf("resume: %v", err)
	}
	for _, got := range p.observed[obsBefore:] {
		if got != "" {
			t.Errorf("resume: the run still carries the previous run's context %q, want it cleared", got)
		}
	}
}

// TestResumeRetrievesMemoryContext pins the resumed loop's mirror: a
// resumed run retrieves the memory context for the record's prompt before
// the first model call (the re-run steps' Act), hands it to a provider that
// consumes it, and never re-plans. With the memory role unresolved, the
// resumed run reports skipped exactly like the fresh run.
func TestResumeRetrievesMemoryContext(t *testing.T) {
	doc := `{"results":[{"text":"resumed memory"}]}`
	rec := session.Record{
		SessionID:     "pip-resume-mem",
		Repo:          fixtureRepo,
		Prompt:        "add a greeting",
		Provider:      "capturing",
		Plan:          []string{"step one", "step two"},
		Results:       []string{"step one => done: step one"},
		LastCompleted: 0,
		Status:        session.StatusCancelled,
	}
	mem := &fakeMemoryAdapter{doc: doc}
	p := &memoryCapturingProvider{}
	var buf bytes.Buffer
	em := events.New("resume-mem", &buf)
	rep, err := Resume(context.Background(), rec, p, StubResolver{}, em, nil, mem, TrustVerify{})
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if mem.calls != 1 || mem.query != "add a greeting" {
		t.Errorf("resume retrieval wrong: calls=%d query=%q, want 1/%q", mem.calls, mem.query, "add a greeting")
	}
	if p.plans != 0 {
		t.Errorf("Plan called %d times on resume, want 0 (the plan is rehydrated, never re-planned)", p.plans)
	}
	if !observedAll(p, doc) || len(p.observed) == 0 {
		t.Errorf("resumed observations = %q, want the retrieved document verbatim", p.observed)
	}
	if len(rep.Results) != 2 {
		t.Errorf("len(Results) = %d, want 2 (the resumed run completed)", len(rep.Results))
	}
	evs := parseEvents(t, buf.String())
	memEv := findEvent(t, evs, events.MemoryRetrieved)
	if memEv.Data["outcome"] != "ok" || memEv.Data["retrieved"] != float64(len(doc)) {
		t.Errorf("MEMORY_RETRIEVED = %v, want outcome ok with retrieved %d", memEv.Data, len(doc))
	}

	// Unresolved memory on resume: skipped, no context, same completion.
	p2 := &memoryCapturingProvider{}
	var buf2 bytes.Buffer
	em2 := events.New("resume-mem-skip", &buf2)
	if _, err := Resume(context.Background(), rec, p2, StubResolver{}, em2, nil, nil, TrustVerify{}); err != nil {
		t.Fatalf("Resume with unresolved memory: %v", err)
	}
	if !observedAll(p2, "") || len(p2.observed) == 0 {
		t.Errorf("an unresolved memory role on resume must hand no memory context, got %q", p2.observed)
	}
	evs2 := parseEvents(t, buf2.String())
	memEv2 := findEvent(t, evs2, events.MemoryRetrieved)
	if memEv2.Data["outcome"] != "skipped" || memEv2.Data["retrieved"] != float64(0) {
		t.Errorf("resume MEMORY_RETRIEVED = %v, want outcome skipped with retrieved 0", memEv2.Data)
	}
}
