// Durable regression pins for the jai_inference model identity rules
// (S3, delivered in c7fe38a): the model the provider exposes is always
// the model of the most recent observed reply envelope — never a stale
// value from an earlier reply — and the capture is race-free under the
// concurrent request pattern `pip serve` relies on (one shared provider,
// many requests). These tests pin behavior at the public seam only
// (Plan/Act/Model), through the same fake omlx-client fixture convention
// as jai_inference_test.go: no network, no real binary, no machine state.
package provider

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// rewriteChatOut replaces the fake omlx-client's canned reply between
// provider calls: the fixture script reads $FAKE_OMLX_DIR/chat.out at
// every invocation, so rewriting it is how a test varies the envelope
// one reused provider answers with.
func rewriteChatOut(t *testing.T, envelope string) {
	t.Helper()
	dir := os.Getenv("FAKE_OMLX_DIR")
	if dir == "" {
		t.Fatal("FAKE_OMLX_DIR not set by fakeOmlxClient")
	}
	if err := os.WriteFile(filepath.Join(dir, "chat.out"), []byte(envelope), 0o644); err != nil {
		t.Fatalf("rewrite chat.out: %v", err)
	}
}

// TestJaiInferenceProviderModelNeverStaleAcrossReusedProvider pins the
// no-stale rule (S3): a reused provider exposes the model of the most
// recent observed envelope, and an envelope without a model resets the
// identity to the honest empty state — a stale value from an earlier
// reply is never carried forward. A whitespace-only model trims to the
// honest empty state, and a later observed model is captured again.
// Under a stale-retention implementation the empty-state assertions
// below fail — the pins are not vacuous.
func TestJaiInferenceProviderModelNeverStaleAcrossReusedProvider(t *testing.T) {
	bin := fakeOmlxClient(t, `{"model":"model-a","text":"first","usage":{}}`, 0, "")
	p := &JaiInferenceProvider{Bin: bin}

	// The first observed envelope carries its model.
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if got := p.Model(); got != "model-a" {
		t.Errorf("Model() = %q, want %q (the first observed envelope's model)", got, "model-a")
	}

	// The next envelope WITHOUT a model: the honest empty state — never
	// the stale "model-a" from the earlier reply.
	rewriteChatOut(t, `{"text":"second","usage":{}}`)
	if _, err := p.Act(t.Context(), "p", "step"); err != nil {
		t.Fatalf("Act: %v", err)
	}
	if got := p.Model(); got != "" {
		t.Errorf("Model() = %q after an envelope without a model, want the honest empty state (never stale)", got)
	}

	// A whitespace-only model trims to the honest empty state.
	rewriteChatOut(t, `{"model":"   ","text":"third","usage":{}}`)
	if _, err := p.Act(t.Context(), "p", "step"); err != nil {
		t.Fatalf("Act: %v", err)
	}
	if got := p.Model(); got != "" {
		t.Errorf("Model() = %q after a whitespace-only model, want the trimmed honest empty state", got)
	}

	// A later observed model is captured again — the identity tracks the
	// replies, in both directions.
	rewriteChatOut(t, `{"model":"model-b","text":"fourth","usage":{}}`)
	if _, err := p.Act(t.Context(), "p", "step"); err != nil {
		t.Fatalf("Act: %v", err)
	}
	if got := p.Model(); got != "model-b" {
		t.Errorf("Model() = %q, want %q (the most recent observed envelope's model)", got, "model-b")
	}
}

// TestJaiInferenceProviderModelConcurrentRequestsRaceFree pins the
// concurrency rule (S3 / `pip serve`): many writers exercising Act — and
// thus the chat capture — concurrently while readers call Model() must be
// race-free (the observed identity is mutex-guarded), and after all
// writers complete the identity is the model of the completed replies.
// Synchronization is deterministic (WaitGroup + a done channel): no
// sleeps. Run under `go test -race` for the race verdict.
func TestJaiInferenceProviderModelConcurrentRequestsRaceFree(t *testing.T) {
	const (
		writers   = 8
		readers   = 4
		modelName = "concurrent-model"
	)
	bin := fakeOmlxClient(t, `{"model":"`+modelName+`","text":"done","usage":{}}`, 0, "")
	p := &JaiInferenceProvider{Bin: bin}

	var writeWG sync.WaitGroup
	var readWG sync.WaitGroup
	done := make(chan struct{})
	errCh := make(chan error, writers)

	// Readers exercise Model() until every writer completed: the reads
	// overlap the writes by construction, never by luck.
	for i := 0; i < readers; i++ {
		readWG.Add(1)
		go func() {
			defer readWG.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = p.Model()
				}
			}
		}()
	}

	// Writers exercise the Act → chat capture concurrently.
	for i := 0; i < writers; i++ {
		writeWG.Add(1)
		go func() {
			defer writeWG.Done()
			if _, err := p.Act(t.Context(), "p", "step"); err != nil {
				errCh <- err
			}
		}()
	}
	writeWG.Wait()
	close(done)
	readWG.Wait()
	close(errCh)

	// Every writer must have completed cleanly …
	for err := range errCh {
		t.Errorf("concurrent Act: %v", err)
	}
	// … and the run ends on the model of the completed replies: every
	// writer observed the same envelope, so the last completed capture is
	// deterministic regardless of interleaving.
	if got := p.Model(); got != modelName {
		t.Errorf("Model() = %q after all writers completed, want %q", got, modelName)
	}
}
