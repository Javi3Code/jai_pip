package serve

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/provider"
)

const liveModelsFixture = `[
  {"id":"qwen4","object":"model","owned_by":"omlx","model_type":"vlm","max_model_len":262144},
  {"id":"small","object":"model","owned_by":"omlx","model_type":"llm","max_model_len":8192},
  {"id":"parakeet","object":"model","owned_by":"omlx","model_type":"audio_stt","max_model_len":4096},
  {"id":"tts","object":"model","owned_by":"omlx","model_type":"audio_tts","max_model_len":131072},
  {"id":"embed","object":"model","owned_by":"omlx","model_type":"embedding","max_model_len":8192},
  {"id":"rerank","object":"model","owned_by":"omlx","model_type":"reranker","max_model_len":8192}
]`

const fakeOmlxScript = "../../internal/provider/testdata/fake_omlx_client.sh"

// installFakeOmlx puts the shared fake omlx-client at the front of PATH and
// writes the canned responses into its $FAKE_OMLX_DIR. It returns that dir.
func installFakeOmlx(t *testing.T, modelsOut string, modelsExit int, modelsErr, chatOut string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_OMLX_DIR", dir)
	src, err := filepath.Abs(fakeOmlxScript)
	if err != nil {
		t.Fatalf("resolve fake omlx-client script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake omlx-client script: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "omlx-client"), data, 0o755); err != nil {
		t.Fatalf("write fake omlx-client: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("models.out", modelsOut)
	write("models.exit", strconv.Itoa(modelsExit))
	if modelsErr != "" {
		write("models.err", modelsErr)
	}
	write("chat.out", chatOut)
	write("chat.exit", "0")
	return dir
}

func decodeJSONMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("body is not valid JSON: %v (body: %q)", err, string(body))
	}
	return m
}

// TestGetModelsListsLiveChatCatalogue pins GET /api/models: 200 with the
// chat-capable models from the live `omlx-client models --json` catalogue,
// projected to the pinned JSON shape, and the effective active model.
func TestGetModelsListsLiveChatCatalogue(t *testing.T) {
	installFakeOmlx(t, liveModelsFixture, 0, "", `{"model":"qwen4","text":"Hola."}`)
	stateDir := t.TempDir()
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
	rec := get(t, h, http.MethodGet, "/api/models")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := decodeJSONMap(t, rec.Body.Bytes())
	if body["ok"] != true {
		t.Errorf("ok = %v, want true", body["ok"])
	}
	if body["active"] != "" {
		t.Errorf("active = %v, want empty (server default decides)", body["active"])
	}
	if _, has := body["exitCode"]; has {
		t.Errorf("success body carries exitCode, want the pinned {ok,active,models} shape: %v", body)
	}
	if len(body) != 3 {
		t.Errorf("success keys = %v, want exactly [ok active models]", body)
	}
	models, ok := body["models"].([]any)
	if !ok {
		t.Fatalf("models = %T, want array: %v", body["models"], body["models"])
	}
	if len(models) != 2 {
		t.Fatalf("models = %v, want the 2 chat-capable models", models)
	}
	first, _ := models[0].(map[string]any)
	if first["id"] != "qwen4" || first["type"] != "vlm" || first["maxModelLen"] != float64(262144) || first["ownedBy"] != "omlx" {
		t.Errorf("models[0] = %v, want the pinned projection for qwen4", first)
	}
	second, _ := models[1].(map[string]any)
	if second["id"] != "small" || second["type"] != "llm" {
		t.Errorf("models[1] = %v, want small/llm (non-chat types dropped)", second)
	}
}

// TestGetModelsActivePrecedence pins the precedence: -model flag > persisted
// model-selection.json > "" (server default).
func TestGetModelsActivePrecedence(t *testing.T) {
	installFakeOmlx(t, liveModelsFixture, 0, "", `{"model":"qwen4","text":"Hola."}`)
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, "model-selection.json"), []byte(`{"model":"small"}`), 0o644); err != nil {
		t.Fatalf("write selection: %v", err)
	}
	hPersisted, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New persisted: %v", err)
	}
	rec := get(t, hPersisted, http.MethodGet, "/api/models")
	if rec.Code != http.StatusOK {
		t.Fatalf("persisted: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := decodeJSONMap(t, rec.Body.Bytes())["active"]; got != "small" {
		t.Errorf("persisted active = %v, want small", got)
	}

	hFlag, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: stateDir,
		Model:      "qwen4",
	})
	if err != nil {
		t.Fatalf("New flag: %v", err)
	}
	rec = get(t, hFlag, http.MethodGet, "/api/models")
	if rec.Code != http.StatusOK {
		t.Fatalf("flag: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := decodeJSONMap(t, rec.Body.Bytes())["active"]; got != "qwen4" {
		t.Errorf("flag active = %v, want qwen4 (flag beats persisted file)", got)
	}
}

// TestPostModelValidatesAgainstLiveCatalogueAndPersists pins POST
// /api/model: valid chat-capable ids persist to model-selection.json and
// become active; empty/unknown/non-chat ids fail 400 exitCode 1 without
// writing; a failing/unparseable catalogue fails 502 exitCode 2 without
// writing.
func TestPostModelValidatesAgainstLiveCatalogueAndPersists(t *testing.T) {
	dir := installFakeOmlx(t, liveModelsFixture, 0, "", `{"model":"qwen4","text":"Hola."}`)
	stateDir := t.TempDir()
	selectionPath := filepath.Join(stateDir, "model-selection.json")
	if err := os.WriteFile(selectionPath, []byte(`{"model":"small"}`), 0o644); err != nil {
		t.Fatalf("seed selection: %v", err)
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
	postModel := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/model", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"malformed", `{`},
		{"empty id", `{"model":""}`},
		{"unknown id", `{"model":"nope"}`},
		{"not chat-capable", `{"model":"parakeet"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := postModel(tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
			body := decodeJSONMap(t, rec.Body.Bytes())
			if body["ok"] != false || body["exitCode"] != float64(1) {
				t.Errorf("body = %v, want ok=false exitCode=1", body)
			}
			if msg, _ := body["error"].(string); msg == "" {
				t.Errorf("error is empty in %v", body)
			}
			got, err := os.ReadFile(selectionPath)
			if err != nil {
				t.Fatalf("read selection: %v", err)
			}
			if strings.TrimSpace(string(got)) != `{"model":"small"}` {
				t.Errorf("rejected request changed selection file: %q", string(got))
			}
		})
	}

	// Valid switch persists the selection and reports the active id.
	rec := postModel(`{"model":"qwen4"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := decodeJSONMap(t, rec.Body.Bytes())
	if body["ok"] != true || body["active"] != "qwen4" {
		t.Errorf("valid body = %v, want ok=true active=qwen4", body)
	}
	if len(body) != 2 {
		t.Errorf("success keys = %v, want exactly [ok active]", body)
	}
	got, err := os.ReadFile(selectionPath)
	if err != nil {
		t.Fatalf("read selection after switch: %v", err)
	}
	var persisted struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(got, &persisted); err != nil || persisted.Model != "qwen4" {
		t.Errorf("selection file = %q (err %v), want {\"model\":\"qwen4\"}", string(got), err)
	}

	// Failing catalogue: 502 / exitCode 2, selection untouched.
	if err := os.WriteFile(filepath.Join(dir, "models.exit"), []byte("1"), 0o644); err != nil {
		t.Fatalf("write models.exit: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.err"), []byte("connection refused"), 0o644); err != nil {
		t.Fatalf("write models.err: %v", err)
	}
	rec = postModel(`{"model":"small"}`)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failing catalogue: status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	body = decodeJSONMap(t, rec.Body.Bytes())
	if body["ok"] != false || body["exitCode"] != float64(2) {
		t.Errorf("failing catalogue body = %v, want ok=false exitCode=2", body)
	}
	got, err = os.ReadFile(selectionPath)
	if err != nil {
		t.Fatalf("read selection: %v", err)
	}
	if !strings.Contains(string(got), `"qwen4"`) {
		t.Errorf("failing catalogue changed selection file: %q", string(got))
	}
}

// findModelSelectionFile returns the first <session-dir>/model-selection.json
// found under root ("" when none exists): the no-persistence assertions walk
// the directories a handler could have written into.
func findModelSelectionFile(t *testing.T, root string) string {
	t.Helper()
	found := ""
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && d.Name() == "model-selection.json" && found == "" {
			found = path
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
	return found
}

// TestPostModelWithoutSessionDirAnswers200AndPersistsNothing pins the
// no-persistence case: with no session dir declared (neither
// Options.SessionDir nor PIP_SESSION_DIR), POST /api/model validates the id
// against the live catalogue, answers 200, switches the active model, and
// writes no model-selection.json anywhere — a fresh handler still resolves
// the server default ("").
func TestPostModelWithoutSessionDirAnswers200AndPersistsNothing(t *testing.T) {
	fakeDir := installFakeOmlx(t, liveModelsFixture, 0, "", `{"model":"qwen4","text":"Hola."}`)
	// Undeclared session dir: the env names no state location either.
	t.Setenv("PIP_SESSION_DIR", "")
	repo, err := filepath.Abs(fixtureRepo)
	if err != nil {
		t.Fatalf("resolve fixture repo: %v", err)
	}
	// The process working directory is a scratch dir so a stray write to "."
	// is observable instead of landing in the repository.
	cwd := t.TempDir()
	t.Chdir(cwd)
	newHandler := func() http.Handler {
		t.Helper()
		h, err := New(Options{
			Dist:     t.TempDir(),
			Repo:     repo,
			Provider: &serveConversationProvider{replies: []string{"Hola."}},
			Resolver: "stub",
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return h
	}
	h := newHandler()
	req := httptest.NewRequest(http.MethodPost, "/api/model", strings.NewReader(`{"model":"qwen4"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := decodeJSONMap(t, rec.Body.Bytes())
	if body["ok"] != true || body["active"] != "qwen4" {
		t.Errorf("body = %v, want ok=true active=qwen4", body)
	}
	if len(body) != 2 {
		t.Errorf("success keys = %v, want exactly [ok active]", body)
	}

	// The switch is live on the serving handler.
	rec = get(t, h, http.MethodGet, "/api/models")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/models: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := decodeJSONMap(t, rec.Body.Bytes())["active"]; got != "qwen4" {
		t.Errorf("active after switch = %v, want qwen4", got)
	}

	// Nothing persisted: no model-selection.json in any directory the handler
	// could have reached, and a fresh handler resolves the server default.
	for _, root := range []string{cwd, fakeDir} {
		if path := findModelSelectionFile(t, root); path != "" {
			t.Errorf("POST /api/model without a session dir persisted %s", path)
		}
	}
	h2 := newHandler()
	rec = get(t, h2, http.MethodGet, "/api/models")
	if rec.Code != http.StatusOK {
		t.Fatalf("fresh GET /api/models: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := decodeJSONMap(t, rec.Body.Bytes())["active"]; got != "" {
		t.Errorf("fresh handler active = %v, want empty (nothing was persisted)", got)
	}
}

// TestGetModelsCatalogueFailureIs502 pins fail-closed: unreadable or
// unparseable catalogue yields 502 with exitCode 2, never a silent default
// list.
func TestGetModelsCatalogueFailureIs502(t *testing.T) {
	for _, tc := range []struct {
		name string
		out  string
		exit int
		err  string
	}{
		{"failing command", "", 1, "connection refused"},
		{"malformed JSON", "[{", 0, ""},
		{"empty stdout", "", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			installFakeOmlx(t, tc.out, tc.exit, tc.err, `{"model":"qwen4","text":"Hola."}`)
			h, err := New(Options{
				Dist:       t.TempDir(),
				Repo:       fixtureRepo,
				Provider:   &serveConversationProvider{replies: []string{"Hola."}},
				Resolver:   "stub",
				SessionDir: t.TempDir(),
			})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			rec := get(t, h, http.MethodGet, "/api/models")
			if rec.Code != http.StatusBadGateway {
				t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
			}
			body := decodeJSONMap(t, rec.Body.Bytes())
			if body["ok"] != false || body["exitCode"] != float64(2) {
				t.Errorf("body = %v, want ok=false exitCode=2", body)
			}
			if _, has := body["models"]; has {
				t.Errorf("failure body carries models key: %v", body)
			}
		})
	}
}

// TestModelSelectionPassesToTransportAndSurvivesRestart pins the transport
// pass-through: POST /api/model switches the model, the next prompt invokes
// omlx-client with --model <ID>, and a fresh handler with the same session
// dir resumes the persisted selection; the -model flag still wins.
func TestModelSelectionPassesToTransportAndSurvivesRestart(t *testing.T) {
	dir := installFakeOmlx(t, liveModelsFixture, 0, "", `{"model":"qwen4","text":"Hola."}`)
	stateDir := t.TempDir()
	newHandler := func(modelFlag string) http.Handler {
		t.Helper()
		h, err := New(Options{
			Dist:       t.TempDir(),
			Repo:       fixtureRepo,
			Provider:   &provider.JaiInferenceProvider{},
			Resolver:   "stub",
			SessionDir: stateDir,
			Model:      modelFlag,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		return h
	}
	h := newHandler("")
	req := httptest.NewRequest(http.MethodPost, "/api/model", strings.NewReader(`{"model":"qwen4"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/model: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	rec = postPrompt(t, h, `{"prompt":"hola"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("prompt after switch: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if pr.Response != "Hola." {
		t.Errorf("response = %q, want Hola.", pr.Response)
	}
	data, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if !strings.Contains(string(data), "chat --model qwen4 ") {
		t.Errorf("transport argv did not carry --model qwen4:\n%s", string(data))
	}

	// Restart: a fresh handler resumes the persisted selection from disk.
	h2 := newHandler("")
	rec = postPrompt(t, h2, `{"prompt":"hola"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("restart prompt: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	// Flag precedence: -model beats the persisted file, including after restart.
	h3 := newHandler("small")
	_ = os.Remove(filepath.Join(dir, "calls.log"))
	rec = postPrompt(t, h3, `{"prompt":"hola"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("flag prompt: status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	data, err = os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log after flag restart: %v", err)
	}
	if !strings.Contains(string(data), "chat --model small ") {
		t.Errorf("-model flag did not beat persisted selection:\n%s", string(data))
	}
}
