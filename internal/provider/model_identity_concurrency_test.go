package provider

// Durable concurrency regression pin for F11: the observed model identity
// must not leak across concurrent runs sharing one provider instance. The
// barriered provider below forces both runs' transport calls to complete
// before either run reads its observed model, so a shared lastModel field
// deterministically attributes one run's model to the other; the per-call
// context seam keeps each run's report on its own reply. Run under
// `go test -race`.

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

const modelConcurrencyFixtureRepo = "../../internal/agent/testdata/fixture-repo"

// writeModelKeyedFakeOmlx installs a fake omlx-client whose envelope model
// is derived from the prompt carried in --envelope: prompts containing
// prompt-alpha answer model-alpha, prompt-beta answer model-beta.
func writeModelKeyedFakeOmlx(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/sh
for last; do :; done
case "$last" in
  *prompt-alpha*) printf '%s\n' '{"model":"model-alpha","text":"alpha answer","usage":{}}' ;;
  *prompt-beta*) printf '%s\n' '{"model":"model-beta","text":"beta answer","usage":{}}' ;;
  *) printf '%s\n' '{"model":"model-other","text":"other answer","usage":{}}' ;;
esac
`
	bin := filepath.Join(dir, "omlx-client")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake omlx-client: %v", err)
	}
	return bin
}

// barrierConversationProvider shares one JaiInferenceProvider across the
// concurrent runs and holds each run's Converse after the transport call
// completed (and therefore after the model was observed) until both runs
// arrived. Both runs then read their observed model at the same time — the
// exact overlap that leaks through shared provider state.
type barrierConversationProvider struct {
	*JaiInferenceProvider
	arrived chan string
	release chan struct{}
	wg      sync.WaitGroup
}

func (p *barrierConversationProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	reply, err := p.JaiInferenceProvider.Converse(ctx, system, messages)
	if err != nil {
		return "", err
	}
	prompt := ""
	for _, m := range messages {
		if m.Role == "user" {
			prompt = m.Text
		}
	}
	p.arrived <- prompt
	<-p.release
	return reply, nil
}

// TestConcurrentRunsOnSharedJaiInferenceProviderKeepTheirOwnModel pins F11:
// two concurrent runs on one shared JaiInferenceProvider each carry only the
// model its own reply envelope observed on its report — run A never carries
// run B's model and vice versa.
func TestConcurrentRunsOnSharedJaiInferenceProviderKeepTheirOwnModel(t *testing.T) {
	base := &JaiInferenceProvider{Bin: writeModelKeyedFakeOmlx(t)}
	p := &barrierConversationProvider{
		JaiInferenceProvider: base,
		arrived:              make(chan string, 2),
		release:              make(chan struct{}),
	}
	type runResult struct {
		prompt string
		rep    agent.Report
		err    error
	}
	results := make(chan runResult, 2)
	prompts := []string{"prompt-alpha", "prompt-beta"}
	for _, prompt := range prompts {
		p.wg.Add(1)
		go func(prompt string) {
			defer p.wg.Done()
			rep, err := agent.RunConversationalEvents(context.Background(), prompt, modelConcurrencyFixtureRepo, p, agent.StubResolver{}, nil)
			results <- runResult{prompt: prompt, rep: rep, err: err}
		}(prompt)
	}
	for i := 0; i < 2; i++ {
		select {
		case <-p.arrived:
		case <-time.After(15 * time.Second):
			t.Fatalf("only %d of 2 concurrent runs reached the model call", i)
		}
	}
	close(p.release)
	p.wg.Wait()
	close(results)

	want := map[string]string{
		"prompt-alpha": "model-alpha",
		"prompt-beta":  "model-beta",
	}
	seen := 0
	for res := range results {
		seen++
		if res.err != nil {
			t.Fatalf("run %q: %v", res.prompt, res.err)
		}
		if res.rep.Model != want[res.prompt] {
			t.Errorf("run %q report Model = %q, want only its own reply's model %q (cross-run model leakage)",
				res.prompt, res.rep.Model, want[res.prompt])
		}
	}
	if seen != 2 {
		t.Fatalf("results = %d, want 2", seen)
	}
}
