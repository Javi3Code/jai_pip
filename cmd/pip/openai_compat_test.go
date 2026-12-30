package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// openAICompatCLIServer is a local OpenAI-compatible endpoint for CLI tests:
// GET /v1/models lists neutrino-2 (plus a dropped embedding model) and POST
// /v1/chat/completions records the requested model and answers "Hola local.".
func openAICompatCLIServer(t *testing.T) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	models := []string{}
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
			models = append(models, req.Model)
			mu.Unlock()
			_, _ = io.WriteString(w, `{"model":"neutrino-2","choices":[{"message":{"role":"assistant","content":"Hola local."}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), models...)
	}
	return srv, snapshot
}

// TestRunOpenAICompatConnectorFlagAndEnv pins `pip -provider openai_compat`
// end to end: -openai-url reaches the local endpoint, -model rides as the
// chat body's model, and env PIP_OPENAI_URL is the declared fallback.
func TestRunOpenAICompatConnectorFlagAndEnv(t *testing.T) {
	t.Run("flag", func(t *testing.T) {
		srv, models := openAICompatCLIServer(t)
		t.Setenv("PIP_OPENAI_URL", "")
		t.Setenv("PIP_SESSION_DIR", t.TempDir())
		t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
		var out, errBuf bytes.Buffer
		code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub",
			"-provider", "openai_compat", "-openai-url", srv.URL, "-model", "neutrino-2"}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
		}
		if got := strings.TrimSpace(out.String()); got != "Hola local." {
			t.Errorf("stdout = %q, want Hola local.", got)
		}
		gotModels := models()
		if len(gotModels) == 0 || gotModels[0] != "neutrino-2" {
			t.Errorf("chat request models = %v, want neutrino-2", gotModels)
		}
	})
	t.Run("env", func(t *testing.T) {
		srv, models := openAICompatCLIServer(t)
		t.Setenv("PIP_OPENAI_URL", srv.URL)
		t.Setenv("PIP_SESSION_DIR", t.TempDir())
		t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
		var out, errBuf bytes.Buffer
		code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub",
			"-provider", "openai_compat"}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
		}
		if len(models()) == 0 {
			t.Fatal("the env-declared endpoint was never reached")
		}
	})
}

// TestOpenAICompatMissingURLAndBadTimeoutAreUsageErrors pins the fail-closed
// declaration on all three entry points: resolving openai_compat without a
// URL and a non-positive -openai-timeout are usage errors (exit 1).
func TestOpenAICompatMissingURLAndBadTimeoutAreUsageErrors(t *testing.T) {
	t.Setenv("PIP_OPENAI_URL", "")
	t.Setenv("PIP_SESSION_DIR", t.TempDir())
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	cases := []struct {
		name string
		args []string
		want []string
	}{
		{
			"pip missing url",
			[]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "openai_compat"},
			[]string{"openai_compat", "openai-url"},
		},
		{
			"pip zero timeout",
			[]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "openai_compat",
				"-openai-url", "http://127.0.0.1:1", "-openai-timeout", "0s"},
			[]string{"openai-timeout"},
		},
		{
			"serve missing url",
			[]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "openai_compat",
				"-dist", t.TempDir(), "-addr", "127.0.0.1:99999"},
			[]string{"openai_compat", "openai-url"},
		},
		{
			"serve negative timeout",
			[]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "openai_compat",
				"-dist", t.TempDir(), "-addr", "127.0.0.1:99999", "-openai-timeout=-1s"},
			[]string{"openai-timeout"},
		},
		{
			"resume missing url",
			[]string{"resume", "-provider", "openai_compat", "some-session"},
			[]string{"openai_compat", "openai-url"},
		},
		{
			"resume zero timeout",
			[]string{"resume", "-provider", "openai_compat", "-openai-url", "http://127.0.0.1:1",
				"-openai-timeout", "0s", "some-session"},
			[]string{"openai-timeout"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := run(tc.args, &out, &errBuf)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout not empty on usage error: %q", out.String())
			}
			for _, want := range tc.want {
				if !strings.Contains(errBuf.String(), want) {
					t.Errorf("stderr does not mention %q:\n%s", want, errBuf.String())
				}
			}
		})
	}
}

// TestOpenAICompatHelpText pins the help text update: the top-level, serve
// and resume usage document the new flags and the connector name.
func TestOpenAICompatHelpText(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"top-level", nil},
		{"serve", []string{"serve", "-h"}},
		{"resume", []string{"resume", "-h"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			run(tc.args, &out, &errBuf)
			for _, want := range []string{"-openai-url", "-openai-timeout", "openai_compat", "PIP_OPENAI_URL"} {
				if !strings.Contains(errBuf.String(), want) {
					t.Errorf("%s help does not mention %q:\n%s", tc.name, want, errBuf.String())
				}
			}
		})
	}
}
