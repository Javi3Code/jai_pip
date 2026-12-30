package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFakeCalls(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	return string(data)
}

// TestRunModelFlagPassesToTransport pins the -model flag on `pip`: the flag
// reaches the omlx-client transport as --model <ID>.
func TestRunModelFlagPassesToTransport(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", t.TempDir())
	fakeOmlxClientOnPath(t, `{"model":"qwen4","text":"Hola.","usage":{}}`, 0, "")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub", "-model", "qwen4"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if got := strings.TrimSpace(out.String()); got != "Hola." {
		t.Errorf("stdout = %q, want Hola.", got)
	}
	if calls := readFakeCalls(t); !strings.Contains(calls, "chat --model qwen4 ") {
		t.Errorf("transport argv did not carry --model qwen4:\n%s", calls)
	}
}

// TestRunPersistedModelSelectionPrecedence pins the precedence on `pip`:
// -model flag > persisted <session-dir>/model-selection.json > "".
func TestRunPersistedModelSelectionPrecedence(t *testing.T) {
	t.Run("persisted file", func(t *testing.T) {
		stateDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(stateDir, "model-selection.json"), []byte(`{"model":"small"}`), 0o644); err != nil {
			t.Fatalf("write selection: %v", err)
		}
		t.Setenv("PIP_SESSION_DIR", stateDir)
		fakeOmlxClientOnPath(t, `{"model":"small","text":"ok","usage":{}}`, 0, "")
		var out, errBuf bytes.Buffer
		code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
		}
		if calls := readFakeCalls(t); !strings.Contains(calls, "chat --model small ") {
			t.Errorf("persisted selection did not reach transport:\n%s", calls)
		}
	})
	t.Run("flag beats persisted", func(t *testing.T) {
		stateDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(stateDir, "model-selection.json"), []byte(`{"model":"small"}`), 0o644); err != nil {
			t.Fatalf("write selection: %v", err)
		}
		t.Setenv("PIP_SESSION_DIR", stateDir)
		fakeOmlxClientOnPath(t, `{"model":"qwen4","text":"ok","usage":{}}`, 0, "")
		var out, errBuf bytes.Buffer
		code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub", "-model", "qwen4"}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
		}
		if calls := readFakeCalls(t); !strings.Contains(calls, "chat --model qwen4 ") {
			t.Errorf("-model flag did not beat persisted selection:\n%s", calls)
		}
	})
}

// TestRunServeModelFlagPassesToTransport pins the -model flag wiring on
// `pip serve` through a live loopback listener and the fake omlx-client.
func TestRunServeModelFlagPassesToTransport(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)
	fakeOmlxClientOnPath(t, `{"model":"qwen4","text":"Hola.","usage":{}}`, 0, "")
	addr := freeLoopbackAddr(t)
	_, stderr := startServe(t, addr, "-session-dir", stateDir, "-model", "qwen4")
	postPromptOnce(t, addr)
	if calls := readFakeCalls(t); !strings.Contains(calls, "chat --model qwen4 ") {
		t.Errorf("serve -model flag did not reach the transport (stderr: %s):\n%s", stderr.String(), calls)
	}
}

// TestModelSurfaceHelp pins the help text update: both the top-level and
// serve usage document -model and the model/transcript routes.
func TestModelSurfaceHelp(t *testing.T) {
	wants := []string{"-model", "GET /api/models", "POST /api/model", "GET /api/transcript"}
	var out, errBuf bytes.Buffer
	run(nil, &out, &errBuf)
	for _, want := range wants {
		if !strings.Contains(errBuf.String(), want) {
			t.Errorf("top-level usage does not mention %q:\n%s", want, errBuf.String())
		}
	}
	var out2, errBuf2 bytes.Buffer
	run([]string{"serve", "-h"}, &out2, &errBuf2)
	for _, want := range append(wants, "model-selection.json") {
		if !strings.Contains(errBuf2.String(), want) {
			t.Errorf("serve help does not mention %q:\n%s", want, errBuf2.String())
		}
	}
}
