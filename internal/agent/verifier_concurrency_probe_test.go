package agent

// Durable concurrency regression probes for the shared-provider memory
// context seam (the advisory recorded in odd/tasks/pip-preset-followups.md
// L4, fixed by the per-call context injection: the loop carries each run's
// retrieved memory context through the per-call context —
// WithMemoryContext/MemoryContext — and never mutates shared provider
// state per run).
//
// These are regression pins on already-delivered behavior, not new rules:
// they fail if a future change reintroduces per-run mutation of a shared
// provider field (the -race detector catches the unsynchronized access and
// the per-run attribution catches the logical leakage). Both probes run
// clean under `go test -race`.

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/session"
)

// keyedProbeMemoryAdapter is a stateless deterministic stand-in memory
// backend: it returns a distinct document per query (the run's prompt), so
// every run's retrieved context is uniquely attributable. It carries no
// mutable state, so concurrent runs share it safely.
type keyedProbeMemoryAdapter struct{}

func (a *keyedProbeMemoryAdapter) Name() string { return "probe-memory" }

func (a *keyedProbeMemoryAdapter) Search(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (a *keyedProbeMemoryAdapter) Context(_ context.Context, query string, _ int) (string, error) {
	return "doc-for:" + query, nil
}

// concurrencyProbeProvider records the memory context observed at every
// Plan/Act call — through the run's own per-call context
// (MemoryContext(ctx)) — keyed by the run's prompt. No shared provider
// state is involved: concurrent runs on one instance each carry their own
// context through their own per-call context.
//
// When arrivals is set, the provider acts as a deterministic barrier:
// every Plan signals its prompt and waits for release, so the test forces
// the maximal overlap — every run completes its retrieval and its context
// is in flight before any provider call reads one. That is the overlap
// `pip serve` produces when concurrent requests share one provider.
type concurrencyProbeProvider struct {
	mu       sync.Mutex
	observed map[string][]string // prompt -> memory contexts observed (Plan and Act)
	arrivals chan string         // optional barrier: a run entered Plan (carries its prompt)
	release  chan struct{}       // closed by the test once every expected run reached Plan
}

func (p *concurrencyProbeProvider) Name() string { return "concurrency-probe" }

func (p *concurrencyProbeProvider) Plan(ctx context.Context, prompt string, _ Contract) ([]string, error) {
	if p.arrivals != nil {
		p.arrivals <- prompt
		<-p.release
	}
	p.record(prompt, MemoryContext(ctx))
	return []string{"step one", "step two"}, nil
}

func (p *concurrencyProbeProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.record(prompt, MemoryContext(ctx))
	return "done: " + step, nil
}

func (p *concurrencyProbeProvider) record(prompt, seen string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.observed[prompt] = append(p.observed[prompt], seen)
}

// probeRuns is the concurrent fresh-run count: enough overlapping runs to
// force maximal cross-run overlap on the shared provider.
const probeRuns = 8

// TestConcurrentFreshRunsOnSharedProviderObserveOnlyTheirOwnMemoryContext
// pins the fresh-run concurrency rule: 8 concurrent RunEventsPersisted runs
// on one shared provider instance — the `pip serve` wiring keeps one
// s.opts.Provider across concurrent request handlers — each retrieving its
// own keyed memory document, and every run observes only its own document
// at every Plan/Act call. The deterministic barrier (every run's retrieval
// completes before any provider call reads a context) makes a reintroduced
// shared-state leak deterministic, not scheduling-dependent; under
// `go test -race` the probe also catches unsynchronized concurrent
// mutation of shared provider state.
func TestConcurrentFreshRunsOnSharedProviderObserveOnlyTheirOwnMemoryContext(t *testing.T) {
	p := &concurrencyProbeProvider{
		observed: make(map[string][]string),
		arrivals: make(chan string, probeRuns),
		release:  make(chan struct{}),
	}
	mem := &keyedProbeMemoryAdapter{}
	prompts := make([]string, probeRuns)
	errs := make(chan error, probeRuns)
	var wg sync.WaitGroup
	for i := 0; i < probeRuns; i++ {
		prompts[i] = fmt.Sprintf("probe run %d", i)
		wg.Add(1)
		go func(prompt string) {
			defer wg.Done()
			_, err := RunEventsPersisted(context.Background(), prompt, fixtureRepo, p, StubResolver{}, nil, nil, "", mem, TrustVerify{})
			errs <- err
		}(prompts[i])
	}
	// Deterministic overlap: wait until every run reached Plan — every
	// retrieval completed and every context is in flight — then release.
	for i := 0; i < probeRuns; i++ {
		select {
		case <-p.arrivals:
		case <-time.After(30 * time.Second):
			t.Fatalf("only %d of %d concurrent runs reached Plan", i, probeRuns)
		}
	}
	close(p.release)
	wg.Wait()
	for i := 0; i < probeRuns; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent run: %v", err)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// Non-vacuity guard: the per-run documents are pairwise distinct (a
	// leak assertion is only meaningful when no two runs share a document),
	// and every run was actually observed.
	docs := make(map[string]bool, probeRuns)
	for _, prompt := range prompts {
		docs["doc-for:"+prompt] = true
	}
	if len(docs) != probeRuns {
		t.Fatalf("probe documents are not pairwise distinct (%d)", len(docs))
	}
	for _, prompt := range prompts {
		want := "doc-for:" + prompt
		got := p.observed[prompt]
		if len(got) != 3 {
			t.Fatalf("run %q: %d observation(s), want 3 (Plan + 2 Act): %v", prompt, len(got), got)
		}
		for _, seen := range got {
			if seen != want {
				t.Errorf("run %q observed memory context %q, want only its own %q (cross-run leakage)", prompt, seen, want)
			}
		}
	}
}

// TestConcurrentResumeAndFreshRunOnSharedProviderNeverObserveForeignContext
// pins the resumed-run concurrency rule: a concurrent Resume and a fresh
// run on one shared provider instance — each retrieving its own keyed
// memory document — the resumed run carries only its own document (its
// re-run steps' Act calls), the fresh run carries only its own, and
// neither run observes the foreign prompt's context. Race-free under
// `go test -race`.
func TestConcurrentResumeAndFreshRunOnSharedProviderNeverObserveForeignContext(t *testing.T) {
	p := &concurrencyProbeProvider{observed: make(map[string][]string)}
	mem := &keyedProbeMemoryAdapter{}
	rec := session.Record{
		SessionID:     "pip-concurrency-resume",
		Repo:          fixtureRepo,
		Prompt:        "resume probe prompt",
		Provider:      "concurrency-probe",
		Plan:          []string{"step one", "step two"},
		Results:       []string{"step one => done: step one"},
		LastCompleted: 0,
		Status:        session.StatusCancelled,
	}
	const freshPrompt = "fresh probe prompt"
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := Resume(context.Background(), rec, p, StubResolver{}, nil, nil, mem, TrustVerify{})
		errs <- err
	}()
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := RunEventsPersisted(context.Background(), freshPrompt, fixtureRepo, p, StubResolver{}, nil, nil, "", mem, TrustVerify{})
		errs <- err
	}()
	wg.Wait()
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatalf("concurrent run: %v", err)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	// The resumed run re-runs only the step above the record's completed
	// index: exactly one Act under the record's prompt, carrying only its
	// own retrieved document.
	resumeWant := "doc-for:" + rec.Prompt
	resumeGot := p.observed[rec.Prompt]
	if len(resumeGot) != 1 {
		t.Fatalf("resumed run: %d observation(s), want 1 (the re-run step's Act): %v", len(resumeGot), resumeGot)
	}
	if resumeGot[0] != resumeWant {
		t.Errorf("resumed run observed memory context %q, want only its own %q", resumeGot[0], resumeWant)
	}
	// The fresh run: Plan + 2 Act, every observation carrying only its own
	// retrieved document — never the resumed run's context.
	freshWant := "doc-for:" + freshPrompt
	freshGot := p.observed[freshPrompt]
	if len(freshGot) != 3 {
		t.Fatalf("fresh run: %d observation(s), want 3 (Plan + 2 Act): %v", len(freshGot), freshGot)
	}
	for _, seen := range freshGot {
		if seen != freshWant {
			t.Errorf("fresh run observed memory context %q, want only its own %q (cross-run leakage)", seen, freshWant)
		}
		if seen == resumeWant {
			t.Errorf("fresh run observed the resumed run's memory context %q — foreign prompt's context leaked", seen)
		}
	}
	// Non-vacuity guard: neither run's observations are empty, and the two
	// documents are distinct (the leakage assertions are only meaningful
	// when the runs' documents differ).
	if resumeWant == freshWant {
		t.Fatal("probe documents are not distinct")
	}
}
