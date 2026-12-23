package provider

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// fakeOmlxScriptRel is the fake omlx-client binary (same pattern as
// internal/faust/testdata/fake_faust.sh): it emits the documented chat
// envelope shape from $FAKE_OMLX_DIR and never touches the real binary,
// the network or any machine state.
const fakeOmlxScriptRel = "testdata/fake_omlx_client.sh"

// chatEnvelope is the documented `chat --envelope` shape: one
// {model, text, usage} object (providers/omlx/README.md §chat).
const chatEnvelope = `{"model":"fake-model","text":"step one\nstep two","usage":{"completion_tokens":9}}`

// fakeOmlxClient prepares the fake omlx-client binary with the given chat
// response and returns its path.
func fakeOmlxClient(t *testing.T, chatOut string, chatExit int, chatErr string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_OMLX_DIR", dir)
	abs, err := filepath.Abs(fakeOmlxScriptRel)
	if err != nil {
		t.Fatalf("resolve fake omlx-client script: %v", err)
	}
	if err := os.Chmod(abs, 0o755); err != nil {
		t.Fatalf("chmod fake omlx-client script: %v", err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("chat.out", chatOut)
	write("chat.exit", itoa(chatExit))
	if chatErr != "" {
		write("chat.err", chatErr)
	}
	return abs
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// TestJaiInferenceProviderPlanAct covers the happy path: Plan and Act each
// make one documented `omlx-client chat --envelope` call and map the
// envelope's text onto the plan steps and the observation.
func TestJaiInferenceProviderPlanAct(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	if name := p.Name(); name != "jai_inference" {
		t.Errorf("Name() = %q, want %q", name, "jai_inference")
	}
	steps, err := p.Plan(t.Context(), "add a greeting", agent.Contract{Name: "fixture-repo", Tasks: []string{"greet"}})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(steps) != 2 || steps[0] != "step one" || steps[1] != "step two" {
		t.Errorf("Plan steps = %q, want [step one, step two]", steps)
	}
	obs, err := p.Act(t.Context(), "add a greeting", "step one")
	if err != nil {
		t.Fatalf("Act: %v", err)
	}
	if obs != "step one\nstep two" {
		t.Errorf("Act observation = %q, want the envelope text", obs)
	}
	// Pin the documented invocation: every call is `chat --envelope <prompt>`.
	// (The prompt is multi-line, so count invocations by their prefix, not lines.)
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	calls := 0
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "chat --envelope ") {
			calls++
		}
	}
	if calls != 2 {
		t.Errorf("calls.log has %d `chat --envelope` invocations, want 2 (one per provider operation): %q", calls, string(data))
	}
}

// TestJaiInferenceProviderMissingBinary pins the S3 honesty rule: a missing
// omlx-client binary fails naming the transport — never a fake success.
func TestJaiInferenceProviderMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-omlx-client")
	p := &JaiInferenceProvider{Bin: missing}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with a missing binary: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error does not name the missing binary path:\n%s", err)
	}
}

// TestJaiInferenceProviderOmlxClientNotOnPath pins the same honesty rule
// for the PATH resolution: with no omlx-client on PATH, the run fails
// naming the transport.
func TestJaiInferenceProviderOmlxClientNotOnPath(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // hermetic: no omlx-client anywhere
	p := &JaiInferenceProvider{}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with no omlx-client on PATH: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
}

// TestJaiInferenceProviderChatFailure pins the honesty rule for an
// unavailable endpoint: a non-zero omlx-client exit fails naming the
// transport and carrying the tool's stderr.
func TestJaiInferenceProviderChatFailure(t *testing.T) {
	bin := fakeOmlxClient(t, "{}", 1, "connection refused")
	p := &JaiInferenceProvider{Bin: bin}
	_, err := p.Act(t.Context(), "p", "step")
	if err == nil {
		t.Fatal("Act with a failing omlx-client: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error does not carry the tool stderr:\n%s", err)
	}
}

// TestJaiInferenceProviderMalformedEnvelope pins the honesty rule for a
// malformed reply: it fails, it never fabricates a plan or observation.
func TestJaiInferenceProviderMalformedEnvelope(t *testing.T) {
	bin := fakeOmlxClient(t, "not json", 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with a malformed envelope: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
}

// TestJaiInferenceProviderEmptyPlanText pins the honesty rule for an empty
// reply: an empty plan is a failure, never an empty-but-ok plan.
func TestJaiInferenceProviderEmptyPlanText(t *testing.T) {
	bin := fakeOmlxClient(t, `{"model":"fake-model","text":"","usage":{}}`, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with an empty reply: expected error, got nil")
	}
}
