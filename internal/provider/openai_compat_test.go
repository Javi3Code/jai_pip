package provider

// Tests for the openai_compat connector: local OpenAI-compatible HTTP
// endpoints (catalogue GET <base>/models, chat POST <base>/v1/chat/completions),
// URL normalization, the shared chat-capable filter, the honest empty-content
// failure (agent.ErrEmptyModelReply), non-2xx/timeout error mapping naming the
// connector, model selection pass-through, and the per-call model observation
// seam under concurrent runs.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

const openAICompatModelsFixture = `{
  "object": "list",
  "data": [
    {"id": "neutrino-2"},
    {"id": "chat", "model_type": "llm", "max_model_len": 4096, "owned_by": "local"},
    {"id": "embed", "model_type": "embedding"},
    {"id": "rerank", "model_type": "reranker"},
    {"id": "tts", "model_type": "Audio_TTS "},
    {"id": "stt", "model_type": "audio_stt"}
  ]
}`

func TestOpenAICompatCatalogueNormalizesURLAndFiltersChatCapable(t *testing.T) {
	var mu sync.Mutex
	var paths, methods []string
	var authHeaders []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		methods = append(methods, r.Method)
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		mu.Unlock()
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, openAICompatModelsFixture)
	}))
	defer srv.Close()

	cases := []struct {
		name string
		base string
	}{
		{"base without v1", srv.URL},
		{"base with v1", srv.URL + "/v1"},
		{"base with trailing slash", srv.URL + "/"},
		{"base with v1 and trailing slash", srv.URL + "/v1/"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &OpenAICompatProvider{URL: tc.base, Timeout: 5 * time.Second}
			models, err := p.ListModels(t.Context())
			if err != nil {
				t.Fatalf("ListModels(%s): %v", tc.base, err)
			}
			if len(models) != 2 {
				t.Fatalf("ListModels(%s) = %+v, want 2 chat-capable models", tc.base, models)
			}
			if models[0].ID != "neutrino-2" || models[0].Type != "" {
				t.Errorf("models[0] = %+v, want neutrino-2 with empty type", models[0])
			}
			if models[1].ID != "chat" || models[1].Type != "llm" || models[1].MaxModelLen != 4096 || models[1].OwnedBy != "local" {
				t.Errorf("models[1] = %+v, want chat/llm/4096/local", models[1])
			}
		})
	}

	mu.Lock()
	defer mu.Unlock()
	if len(paths) != len(cases) {
		t.Fatalf("catalogue calls = %d, want %d", len(paths), len(cases))
	}
	for i := range paths {
		if paths[i] != "/v1/models" {
			t.Errorf("call %d path = %q, want /v1/models", i, paths[i])
		}
		if methods[i] != http.MethodGet {
			t.Errorf("call %d method = %q, want GET", i, methods[i])
		}
		if authHeaders[i] != "" {
			t.Errorf("call %d carried Authorization header %q, want none (no credentials)", i, authHeaders[i])
		}
	}
}

func TestOpenAICompatCatalogueFailClosed(t *testing.T) {
	cases := []struct {
		name string
		body string
		code int
	}{
		{"malformed JSON", `{"data":`, 200},
		{"missing data", `{"object":"list"}`, 200},
		{"data not array", `{"data":{}}`, 200},
		{"entry without id", `{"data":[{"model_type":"llm"}]}`, 200},
		{"non-2xx", `{"error":"boom"}`, 503},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.code)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			p := &OpenAICompatProvider{URL: srv.URL}
			models, err := p.ListModels(t.Context())
			if err == nil {
				t.Fatalf("ListModels(%s) = %+v, want an error (fail closed)", tc.name, models)
			}
			if !strings.Contains(err.Error(), "openai_compat") {
				t.Errorf("error does not name the connector:\n%s", err)
			}
		})
	}
}

func TestOpenAICompatChatHappyPathAndModelPassThrough(t *testing.T) {
	var mu sync.Mutex
	var gotPath, gotMethod, gotAuth string
	var gotBody struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		data, _ := io.ReadAll(r.Body)
		mu.Lock()
		gotPath, gotMethod, gotAuth = r.URL.Path, r.Method, r.Header.Get("Authorization")
		_ = json.Unmarshal(data, &gotBody)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"model":"neutrino-2","choices":[{"message":{"role":"assistant","content":" Hola local. ","reasoning_content":"thinking"}}]}`)
	}))
	defer srv.Close()

	p := &OpenAICompatProvider{URL: srv.URL + "/v1"}
	p.SetModel("neutrino-2")
	if got := p.ConfiguredModel(); got != "neutrino-2" {
		t.Fatalf("ConfiguredModel() = %q, want neutrino-2", got)
	}
	reply, err := p.Chat(t.Context(), "system stance", []Message{{Role: "user", Text: "hola"}})
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if reply != "Hola local." {
		t.Errorf("Chat reply = %q, want trimmed content", reply)
	}

	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/v1/chat/completions" {
		t.Errorf("chat path = %q, want /v1/chat/completions", gotPath)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("chat method = %q, want POST", gotMethod)
	}
	if gotAuth != "" {
		t.Errorf("chat carried Authorization header %q, want none (no credentials)", gotAuth)
	}
	if gotBody.Model != "neutrino-2" {
		t.Errorf("chat body model = %q, want the selected neutrino-2", gotBody.Model)
	}
	if len(gotBody.Messages) != 2 || gotBody.Messages[0].Role != "system" || gotBody.Messages[0].Content != "system stance" ||
		gotBody.Messages[1].Role != "user" || gotBody.Messages[1].Content != "hola" {
		t.Errorf("chat messages = %+v, want system stance + user hola", gotBody.Messages)
	}
	if p.Model() != "neutrino-2" {
		t.Errorf("Model() = %q, want the observed reply model neutrino-2", p.Model())
	}
}

func TestOpenAICompatChatEmptyContentIsHonestFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"model":"neutrino-2","choices":[{"message":{"role":"assistant","content":"   ","reasoning_content":"only reasoning"}}]}`)
	}))
	defer srv.Close()
	p := &OpenAICompatProvider{URL: srv.URL}
	got, err := p.Chat(t.Context(), "sys", []Message{{Role: "user", Text: "hola"}})
	if err == nil {
		t.Fatalf("Chat with empty content must fail honestly, got %q and nil error", got)
	}
	if !errors.Is(err, agent.ErrEmptyModelReply) {
		t.Errorf("empty-content error does not wrap agent.ErrEmptyModelReply: %v", err)
	}
	for _, want := range []string{"openai_compat", "no content"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("empty-content error does not mention %q:\n%s", want, err)
		}
	}
}

func TestOpenAICompatNon2xxMapsToNamedError(t *testing.T) {
	t.Run("chat", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":"upstream down"}`)
		}))
		defer srv.Close()
		p := &OpenAICompatProvider{URL: srv.URL}
		_, err := p.Chat(t.Context(), "", []Message{{Role: "user", Text: "hola"}})
		if err == nil {
			t.Fatal("Chat on HTTP 500: expected error, got nil")
		}
		for _, want := range []string{"openai_compat", "500"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error does not mention %q:\n%s", want, err)
			}
		}
	})
	t.Run("catalogue", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer srv.Close()
		p := &OpenAICompatProvider{URL: srv.URL}
		_, err := p.ListModels(t.Context())
		if err == nil {
			t.Fatal("ListModels on HTTP 502: expected error, got nil")
		}
		for _, want := range []string{"openai_compat", "502"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error does not mention %q:\n%s", want, err)
			}
		}
	})
}

func TestOpenAICompatTimeoutNamesConnector(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	p := &OpenAICompatProvider{URL: srv.URL, Timeout: 50 * time.Millisecond}
	start := time.Now()
	_, err := p.Chat(t.Context(), "", []Message{{Role: "user", Text: "hola"}})
	if err == nil {
		t.Fatal("Chat against a hung endpoint: expected timeout error, got nil")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "deadline exceeded") {
		t.Errorf("timeout error does not carry the deadline cause:\n%s", err)
	}
	if !strings.Contains(err.Error(), "openai_compat") {
		t.Errorf("timeout error does not name the connector:\n%s", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("Chat took %s, want the configured 50ms timeout to bound it", elapsed)
	}
}

func TestOpenAICompatConfigureRequiresURL(t *testing.T) {
	p := &OpenAICompatProvider{}
	if err := p.Configure("   ", 5*time.Minute); err == nil {
		t.Fatal("Configure with an empty URL: expected an error, got nil")
	} else {
		for _, want := range []string{"openai_compat", "openai-url", "PIP_OPENAI_URL"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("missing-URL error does not mention %q:\n%s", want, err)
			}
		}
	}
	if _, err := p.Chat(t.Context(), "", []Message{{Role: "user", Text: "hola"}}); err == nil {
		t.Fatal("Chat without a URL: expected error, got nil")
	} else if !strings.Contains(err.Error(), "openai_compat") {
		t.Errorf("unconfigured Chat error does not name the connector:\n%s", err)
	}
}

// openAICompatBarrierProvider shares one OpenAICompatProvider across two
// concurrent runs and holds each run after Converse (and therefore after the
// model observation) until both arrive.
type openAICompatBarrierProvider struct {
	*OpenAICompatProvider
	arrived chan string
	release chan struct{}
	wg      sync.WaitGroup
}

func (p *openAICompatBarrierProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	reply, err := p.OpenAICompatProvider.Converse(ctx, system, messages)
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

func TestConcurrentOpenAICompatRunsKeepTheirOwnObservedModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(data, &req)
		prompt := ""
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "prompt-alpha") {
				prompt = "alpha"
			} else if strings.Contains(m.Content, "prompt-beta") {
				prompt = "beta"
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if prompt == "alpha" {
			_, _ = io.WriteString(w, `{"model":"model-alpha","choices":[{"message":{"content":"alpha answer"}}]}`)
		} else {
			_, _ = io.WriteString(w, `{"model":"model-beta","choices":[{"message":{"content":"beta answer"}}]}`)
		}
	}))
	defer srv.Close()

	base := &OpenAICompatProvider{URL: srv.URL, Timeout: 5 * time.Second}
	p := &openAICompatBarrierProvider{
		OpenAICompatProvider: base,
		arrived:              make(chan string, 2),
		release:              make(chan struct{}),
	}
	type runResult struct {
		prompt string
		rep    agent.Report
		err    error
	}
	results := make(chan runResult, 2)
	for _, prompt := range []string{"prompt-alpha", "prompt-beta"} {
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
