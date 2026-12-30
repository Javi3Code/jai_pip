package serve

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/provider"
)

// TestServeOpenAICompatCatalogueAndSelectionPassThrough pins the serve
// model selector against the openai_compat connector: GET /api/models lists
// the endpoint's chat-capable models, POST /api/model validates the switch
// against that live catalogue, and the selected model rides as "model" in
// the next chat request body.
func TestServeOpenAICompatCatalogueAndSelectionPassThrough(t *testing.T) {
	var mu sync.Mutex
	var chatModels []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"neutrino-2"},{"id":"embed","model_type":"embedding"}]}`)
		case "/v1/chat/completions":
			data, _ := io.ReadAll(r.Body)
			var req struct {
				Model string `json:"model"`
			}
			_ = json.Unmarshal(data, &req)
			mu.Lock()
			chatModels = append(chatModels, req.Model)
			mu.Unlock()
			_, _ = io.WriteString(w, `{"model":"neutrino-2","choices":[{"message":{"role":"assistant","content":"Hola local."}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &provider.OpenAICompatProvider{URL: srv.URL, Timeout: 5 * time.Second},
		Resolver:   "stub",
		SessionDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	rec := get(t, h, http.MethodGet, "/api/models")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/models status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := decodeJSONMap(t, rec.Body.Bytes())
	models, ok := body["models"].([]any)
	if !ok || len(models) != 1 {
		t.Fatalf("GET /api/models models = %v, want only the chat-capable neutrino-2", body["models"])
	}
	if first, _ := models[0].(map[string]any); first["id"] != "neutrino-2" {
		t.Errorf("models[0] = %v, want neutrino-2", models[0])
	}

	modelRec := httptest.NewRecorder()
	modelReq := httptest.NewRequest(http.MethodPost, "/api/model", strings.NewReader(`{"model":"neutrino-2"}`))
	modelReq.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(modelRec, modelReq)
	if modelRec.Code != http.StatusOK {
		t.Fatalf("POST /api/model status = %d, want 200 (body: %s)", modelRec.Code, modelRec.Body.String())
	}

	promptRec := postPrompt(t, h, `{"prompt":"hola"}`)
	if promptRec.Code != http.StatusOK {
		t.Fatalf("POST /api/prompt status = %d, want 200 (body: %s)", promptRec.Code, promptRec.Body.String())
	}
	pr := decodePrompt(t, promptRec)
	if !pr.OK || pr.ExitCode != 0 || pr.Response != "Hola local." {
		t.Fatalf("POST /api/prompt = %+v, want ok answer Hola local.", pr)
	}
	mu.Lock()
	gotModels := append([]string(nil), chatModels...)
	mu.Unlock()
	if len(gotModels) == 0 {
		t.Fatal("the chat endpoint was never reached")
	}
	for i, got := range gotModels {
		if got != "neutrino-2" {
			t.Errorf("chat request %d model = %q, want the selected neutrino-2", i, got)
		}
	}
}
