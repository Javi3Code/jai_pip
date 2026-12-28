package main

// Tests for the `pip serve` CLI wiring that needs a live listener: the
// machine-preset liveness rule (R4-002 / S4) — serve resolves the machine
// preset at each request boundary, so a preset instanced after the server
// started takes effect without a restart, and an explicit preset declaration
// is never silently inert. The serve handler's HTTP behavior is pinned in
// internal/serve; these tests pin the CLI wiring through a real loopback
// listener, hermetic like the other cmd/pip tests: a fake omlx-client on
// PATH, a temp session dir, no machine state. The server goroutine runs
// until the test binary exits (ListenAndServe blocks); the test never
// depends on its termination.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/preset"
)

// serveChatEnvelope is the canned omlx-client chat envelope (the documented
// {model, text, usage} shape): two plan steps, so one prompt run reaches the
// transport once for Plan and once per Act step.
const serveChatEnvelope = `{"model":"fake-model","text":"step one\nstep two","usage":{"completion_tokens":9}}`

// reflectionOpen is the reserved open marker of the "User reflection" data
// block: the served prompts are checked for it without the adjacent newline
// (the fake transport log flattens newlines to spaces).
const reflectionOpen = "<<<USER_REFLECTION"

// safeBuffer is a mutex-guarded bytes.Buffer: the serve goroutine writes to
// it (the startup lines) while the test reads it for diagnostics.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write implements io.Writer under the mutex.
func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns the buffered content under the mutex.
func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// freeLoopbackAddr returns a loopback address nothing listens on yet (the
// serve listener binds it moments later).
func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve a loopback port: %v", err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// startServe starts `pip serve` in the background (stub resolver, the
// fixture repo, the given address plus extra flags) and waits until the
// listener accepts a connection. It returns the guarded stdout/stderr
// buffers for diagnostics.
func startServe(t *testing.T, addr string, extra ...string) (*safeBuffer, *safeBuffer) {
	t.Helper()
	stdout, stderr := &safeBuffer{}, &safeBuffer{}
	args := append([]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-addr", addr}, extra...)
	go func() {
		run(args, stdout, stderr)
	}()
	deadline := time.Now().Add(15 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return stdout, stderr
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve did not start listening on %s within 15s (stderr: %s)", addr, stderr.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// postPromptOnce POSTs one {"prompt":"p"} to the live server and decodes the
// frozen response shape; a non-200 or a not-ok body fails the test with the
// honest server error named.
func postPromptOnce(t *testing.T, addr string) {
	t.Helper()
	resp, err := http.Post("http://"+addr+"/api/prompt", "application/json", strings.NewReader(`{"prompt":"p"}`))
	if err != nil {
		t.Fatalf("POST /api/prompt: %v", err)
	}
	defer resp.Body.Close()
	var body struct {
		OK       bool   `json:"ok"`
		Response string `json:"response"`
		Error    string `json:"error"`
		ExitCode int    `json:"exitCode"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode the prompt response: %v", err)
	}
	if resp.StatusCode != http.StatusOK || !body.OK {
		t.Fatalf("the prompt run failed: HTTP %d, body %+v", resp.StatusCode, body)
	}
}

// serveCallsLog returns the fake omlx-client's call log, one entry per
// invocation (the script flattens newlines, so each line carries the full
// prompt argv). An absent log means the transport was never invoked.
func serveCallsLog(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read the omlx-client call log: %v", err)
	}
	s := strings.TrimSpace(string(data))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// TestServePathPresetInstancedAfterStartTakesEffectWithoutRestart pins
// R4-002 (S4) through the full serve boundary: serve started with the
// declared preset location ABSENT serves the honest none state (no
// reflection block — the prompts stay byte-identical to a run without a
// preset), and once the preset is instanced at that declared location, the
// next request carries it without a restart — the explicit declaration is
// never silently inert. A preset instanced after start that never takes
// effect (the pre-fix behavior: the declaration resolved to the empty path
// at startup and the seam stayed empty until restart) fails this test.
func TestServePathPresetInstancedAfterStartTakesEffectWithoutRestart(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_PRESET_FILE", "")
	t.Setenv("PIP_SESSION_DIR", t.TempDir()) // hermetic session state
	fakeOmlxClientOnPath(t, serveChatEnvelope, 0, "")

	// The declared preset location, absent at startup — R4-002's scenario.
	presetPath := filepath.Join(t.TempDir(), "pip-preset.json")
	addr := freeLoopbackAddr(t)
	startServe(t, addr, "-preset", presetPath)

	// Before the preset is instanced: the honest none state — every served
	// prompt carries no reflection block, and the run succeeds.
	postPromptOnce(t, addr)
	first := serveCallsLog(t)
	if len(first) == 0 {
		t.Fatal("the first prompt run never reached the transport")
	}
	for _, line := range first {
		if strings.Contains(line, reflectionOpen) {
			t.Errorf("a request before the preset is instanced carries a reflection block:\n%s", line)
		}
	}
	callsBefore := len(first)

	// Instance the preset at the declared location — after serve started.
	writeValidPreset(t, presetPath, "Ana")

	// The next request must carry it without a restart: the declaration is
	// live, never silently inert until a restart.
	postPromptOnce(t, addr)
	all := serveCallsLog(t)
	if len(all) <= callsBefore {
		t.Fatalf("the request after instancing never reached the transport (log lines %d -> %d)", callsBefore, len(all))
	}
	found := false
	for _, line := range all[callsBefore:] {
		if strings.Contains(line, reflectionOpen) && strings.Contains(line, "name: Ana") {
			found = true
		}
	}
	if !found {
		t.Errorf("a preset instanced after serve started did not take effect on the next request (the declaration is silently inert):\n%s",
			strings.Join(all[callsBefore:], "\n"))
	}
}

// TestServePathPresetDeclaredAndInstancedDeliversFromFirstRequest pins the
// preserved serve happy path: a preset declared and instanced before the
// startup rides into the first request's prompts exactly as before the
// liveness fix — the fix never defers or weakens delivery for a preset
// that was already there at startup.
func TestServePathPresetDeclaredAndInstancedDeliversFromFirstRequest(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_PRESET_FILE", "")
	t.Setenv("PIP_SESSION_DIR", t.TempDir()) // hermetic session state
	fakeOmlxClientOnPath(t, serveChatEnvelope, 0, "")

	presetPath := presetTestPath(t)
	writeValidPreset(t, presetPath, "Bea")
	addr := freeLoopbackAddr(t)
	startServe(t, addr, "-preset", presetPath)

	postPromptOnce(t, addr)
	calls := serveCallsLog(t)
	if len(calls) == 0 {
		t.Fatal("the prompt run never reached the transport")
	}
	for _, line := range calls {
		if !strings.Contains(line, reflectionOpen) || !strings.Contains(line, "name: Bea") {
			t.Errorf("a first-request prompt does not carry the preset instanced at startup:\n%s", line)
		}
	}
}

// TestResolveServePresetPathHonestStates pins the serve-path resolution
// (R4-002/S4): a declared location with no preset instanced there yet stays
// live — the declared path rides into the provider even when the file does
// not exist yet (never the empty path, never a fabricated preset) — while a
// corrupt, unsupported-version or unreadable instanced preset fails with the
// store's named error, exactly like the run path.
func TestResolveServePresetPathHonestStates(t *testing.T) {
	// Declared but not yet instanced: the declared location stays live.
	absent := presetTestPath(t)
	got, err := resolveServePresetPath(absent)
	if err != nil {
		t.Fatalf("resolveServePresetPath(absent): %v", err)
	}
	if got != absent {
		t.Errorf("resolveServePresetPath(absent) = %q, want the declared path %q (the seam stays live)", got, absent)
	}

	// Precedence: the flag wins over env PIP_PRESET_FILE, which wins over
	// the gitignored local default.
	envPath := presetTestPath(t)
	writeValidPreset(t, envPath, "Bea")
	t.Setenv("PIP_PRESET_FILE", envPath)
	got, err = resolveServePresetPath("")
	if err != nil || got != envPath {
		t.Errorf("resolveServePresetPath(env) = (%q, %v), want (%q, nil)", got, err, envPath)
	}
	flagPath := presetTestPath(t)
	got, err = resolveServePresetPath(flagPath)
	if err != nil || got != flagPath {
		t.Errorf("resolveServePresetPath(flag) = (%q, %v), want (%q, nil)", got, err, flagPath)
	}

	// The default resolves relative to the working directory and stays live
	// even when nothing is instanced there.
	t.Setenv("PIP_PRESET_FILE", "")
	empty := t.TempDir()
	t.Chdir(empty)
	got, err = resolveServePresetPath("")
	if err != nil {
		t.Fatalf("resolveServePresetPath(default, absent): %v", err)
	}
	if got != preset.DefaultPath {
		t.Errorf("resolveServePresetPath(default) = %q, want the gitignored default %q", got, preset.DefaultPath)
	}

	// Instanced honesty, like the run path: corrupt and unsupported-version
	// fail with the store's named error and the empty path.
	corrupt := presetTestPath(t)
	if err := os.WriteFile(corrupt, []byte(`not json`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	if got, err := resolveServePresetPath(corrupt); err == nil || !errors.Is(err, preset.ErrCorruptPreset) || got != "" {
		t.Errorf("resolveServePresetPath(corrupt) = (%q, %v), want the empty path + the named corrupt error", got, err)
	}
	unsupported := presetTestPath(t)
	if err := os.WriteFile(unsupported, []byte(`{"version":2,"user":{}}`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	if got, err := resolveServePresetPath(unsupported); err == nil || !errors.Is(err, preset.ErrUnsupportedVersion) || got != "" {
		t.Errorf("resolveServePresetPath(unsupported) = (%q, %v), want the empty path + the named version error", got, err)
	}
}
