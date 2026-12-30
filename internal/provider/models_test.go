package provider

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

const modelsFixture = `[
  {"id":"qwen4","object":"model","owned_by":"omlx","model_type":"vlm","max_model_len":262144},
  {"id":"small","object":"model","owned_by":"omlx","model_type":"llm","max_model_len":8192},
  {"id":"parakeet","object":"model","owned_by":"omlx","model_type":"audio_stt","max_model_len":4096},
  {"id":"tts","object":"model","owned_by":"omlx","model_type":"Audio_TTS ","max_model_len":131072},
  {"id":"embed","object":"model","owned_by":"omlx","model_type":"embedding","max_model_len":8192},
  {"id":"rerank","object":"model","owned_by":"omlx","model_type":"reranker","max_model_len":8192}
]`

func fakeOmlxModels(t *testing.T, out string, exit int, errOut string) string {
	t.Helper()
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	dir := os.Getenv("FAKE_OMLX_DIR")
	if err := os.WriteFile(filepath.Join(dir, "models.out"), []byte(out), 0o644); err != nil {
		t.Fatalf("write models.out: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "models.exit"), []byte(strconv.Itoa(exit)), 0o644); err != nil {
		t.Fatalf("write models.exit: %v", err)
	}
	if errOut != "" {
		if err := os.WriteFile(filepath.Join(dir, "models.err"), []byte(errOut), 0o644); err != nil {
			t.Fatalf("write models.err: %v", err)
		}
	}
	return bin
}

func TestListModelsParsesCatalogueAndFiltersChatCapable(t *testing.T) {
	bin := fakeOmlxModels(t, modelsFixture, 0, "")
	models, err := ListModels(context.Background(), bin)
	if err != nil {
		t.Fatalf("ListModels: %v", err)
	}
	if len(models) != 6 {
		t.Fatalf("ListModels returned %d models, want 6: %+v", len(models), models)
	}
	if models[0].ID != "qwen4" || models[0].Type != "vlm" || models[0].MaxModelLen != 262144 || models[0].OwnedBy != "omlx" {
		t.Errorf("models[0] = %+v, want qwen4/vlm/262144/omlx", models[0])
	}
	chat := ChatCapable(models)
	if len(chat) != 2 || chat[0].ID != "qwen4" || chat[1].ID != "small" {
		t.Errorf("ChatCapable = %+v, want [qwen4 small] (non-chat types dropped)", chat)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if !strings.Contains(string(data), "models --json") {
		t.Errorf("catalogue listing did not invoke `models --json`: %q", string(data))
	}
}

func TestListModelsFailClosed(t *testing.T) {
	cases := []struct {
		name string
		out  string
		exit int
		err  string
	}{
		{"malformed JSON", `[{"id":`, 0, ""},
		{"empty stdout", "", 0, ""},
		{"object instead of array", `{"models":[]}`, 0, ""},
		{"null catalogue", `null`, 0, ""},
		{"failing command", "", 1, "connection refused"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := fakeOmlxModels(t, tc.out, tc.exit, tc.err)
			models, err := ListModels(context.Background(), bin)
			if err == nil {
				t.Fatalf("ListModels(%s) = %+v, want an error (fail closed)", tc.name, models)
			}
			if !strings.Contains(err.Error(), "omlx-client models") {
				t.Errorf("error does not name the transport/catalogue call:\n%s", err)
			}
		})
	}
}

func TestJaiInferenceProviderModelPassThrough(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{Name: "fixture"}); err != nil {
		t.Fatalf("Plan without model: %v", err)
	}
	p.SetModel("qwen4")
	if _, err := p.Plan(t.Context(), "p", agent.Contract{Name: "fixture"}); err != nil {
		t.Fatalf("Plan with model: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("calls.log has %d lines, want 2: %q", len(lines), string(data))
	}
	if !strings.HasPrefix(lines[0], "chat --envelope ") || strings.Contains(lines[0], "--model") {
		t.Errorf("no-model argv changed: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "chat --model qwen4 --envelope ") {
		t.Errorf("modelled argv = %q, want `chat --model qwen4 --envelope ...`", lines[1])
	}
}
