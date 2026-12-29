package provider

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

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
// response and returns its path. The fixture is copied into the temp dir
// (the CLI-level helper pattern, cmd/pip/main_test.go): tests never chmod
// or otherwise mutate the checked-in testdata file, so they run against a
// read-only checkout too.
func fakeOmlxClient(t *testing.T, chatOut string, chatExit int, chatErr string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_OMLX_DIR", dir)
	src, err := filepath.Abs(fakeOmlxScriptRel)
	if err != nil {
		t.Fatalf("resolve fake omlx-client script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake omlx-client script: %v", err)
	}
	bin := filepath.Join(dir, "omlx-client")
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatalf("write fake omlx-client: %v", err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("chat.out", chatOut)
	write("chat.exit", strconv.Itoa(chatExit))
	if chatErr != "" {
		write("chat.err", chatErr)
	}
	return bin
}

// fakeOmlxClientSleeping prepares the fake omlx-client binary to sleep for
// the given duration before answering (cancellation/deadline tests).
func fakeOmlxClientSleeping(t *testing.T, sleep string) string {
	t.Helper()
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	if err := os.WriteFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "chat.sleep"), []byte(sleep), 0o644); err != nil {
		t.Fatalf("write chat.sleep: %v", err)
	}
	return bin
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
	// The fixture logs one line per call (newlines inside the multi-line
	// prompt are replaced with spaces), so count by the command prefix.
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

// TestPlanPromptIncludesSystemPrompt pins that the Plan inference prompt
// carries PIP's system prompt (agent.SystemPrompt) ahead of the contract
// context and the task.
func TestPlanPromptIncludesSystemPrompt(t *testing.T) {
	got := (&JaiInferenceProvider{}).planPrompt(context.Background(), "add a greeting", agent.Contract{Name: "fixture-repo", Tasks: []string{"greet"}})
	if !strings.Contains(got, agent.SystemPrompt) {
		t.Error("planPrompt does not include agent.SystemPrompt")
	}
	if !strings.Contains(got, "add a greeting") {
		t.Error("planPrompt does not carry the task")
	}
}

// TestActPromptIncludesSystemPrompt pins that the Act inference prompt
// carries PIP's system prompt (agent.SystemPrompt) ahead of the step.
func TestActPromptIncludesSystemPrompt(t *testing.T) {
	got := (&JaiInferenceProvider{}).actPrompt(context.Background(), "add a greeting", "step one")
	if !strings.Contains(got, agent.SystemPrompt) {
		t.Error("actPrompt does not include agent.SystemPrompt")
	}
	if !strings.Contains(got, "step one") {
		t.Error("actPrompt does not carry the step")
	}
}

// TestJaiInferenceProviderMissingBinary pins the honesty rule: a missing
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

// TestJaiInferenceProviderCancelledContextNamesTransport pins the honesty
// rule for the cancellation path: a
// cancelled or timed-out inference fails with an error naming the transport
// — never a bare context error that leaves the loop's exit-2 message
// anonymous.
func TestJaiInferenceProviderCancelledContextNamesTransport(t *testing.T) {
	bin := fakeOmlxClientSleeping(t, "2")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	p := &JaiInferenceProvider{Bin: bin}
	_, err := p.Plan(ctx, "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with a timed-out context: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error does not wrap the context cause:\n%s", err)
	}
}

// TestJaiInferenceProviderDefaultDeadlineNamesTransport pins the default
// invocation deadline: when the caller's context
// carries no deadline of its own, the invocation is bounded anyway, and a
// hung transport fails with an error naming the transport.
func TestJaiInferenceProviderDefaultDeadlineNamesTransport(t *testing.T) {
	bin := fakeOmlxClientSleeping(t, "2")
	p := &JaiInferenceProvider{Bin: bin, callTimeout: 200 * time.Millisecond}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with a hung omlx-client and no caller deadline: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("error does not wrap the deadline cause:\n%s", err)
	}
}

// TestJaiInferenceProviderReplyExceedsIngestionBound pins the ingestion
// bound: a
// transport that streams more than the named bound fails with a named
// error instead of growing PIP's memory without bound.
func TestJaiInferenceProviderReplyExceedsIngestionBound(t *testing.T) {
	// One byte past the ingestion bound (maxReplyBytes).
	bin := fakeOmlxClient(t, strings.Repeat("x", maxReplyBytes+1), 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with an over-bound reply: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
	if !strings.Contains(err.Error(), "bound") {
		t.Errorf("error does not name the ingestion bound:\n%s", err)
	}
}

// TestJaiInferenceProviderModelCapture pins S3 (model identity): the
// provider exposes the model it actually observed in the reply envelope —
// never a guessed or configured value — and the honest none state when no
// reply carries a model identity (or none was observed yet, or the call
// failed before any reply).
func TestJaiInferenceProviderModelCapture(t *testing.T) {
	t.Run("model of the observed reply envelope", func(t *testing.T) {
		bin := fakeOmlxClient(t, chatEnvelope, 0, "")
		p := &JaiInferenceProvider{Bin: bin}
		if got := p.Model(); got != "" {
			t.Errorf("Model() before any call = %q, want the honest empty state", got)
		}
		if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
			t.Fatalf("Plan: %v", err)
		}
		if got := p.Model(); got != "fake-model" {
			t.Errorf("Model() = %q, want %q (the envelope's model field, observed)", got, "fake-model")
		}
		if _, err := p.Act(t.Context(), "p", "step"); err != nil {
			t.Fatalf("Act: %v", err)
		}
		if got := p.Model(); got != "fake-model" {
			t.Errorf("Model() after Act = %q, want %q", got, "fake-model")
		}
	})
	t.Run("envelope without a model records the honest empty state", func(t *testing.T) {
		bin := fakeOmlxClient(t, `{"text":"step one","usage":{}}`, 0, "")
		p := &JaiInferenceProvider{Bin: bin}
		if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
			t.Fatalf("Plan: %v", err)
		}
		if got := p.Model(); got != "" {
			t.Errorf("Model() = %q, want the honest empty state (never a fake value)", got)
		}
	})
	t.Run("a failed call records no model", func(t *testing.T) {
		bin := fakeOmlxClient(t, chatEnvelope, 1, "connection refused")
		p := &JaiInferenceProvider{Bin: bin}
		if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err == nil {
			t.Fatal("Plan with a failing transport: expected error, got nil")
		}
		if got := p.Model(); got != "" {
			t.Errorf("Model() after a failed call = %q, want the honest empty state", got)
		}
	})
}

// TestProvidersWithoutModelConceptExposeNone pins the honesty boundary of
// the model identity capability (S3): the stub, echo and commands
// connectors have no model concept — they do not expose a model accessor,
// so their reports carry no model identity. Only a provider that observed
// a model in its transport replies exposes one.
func TestProvidersWithoutModelConceptExposeNone(t *testing.T) {
	for _, p := range []agent.Provider{
		agent.StubProvider{},
		EchoProvider{},
		agent.CommandProvider{},
	} {
		if _, ok := interface{}(p).(agent.ModelReporter); ok {
			t.Errorf("%T must not expose a model concept (no Model accessor)", p)
		}
	}
}

// TestJaiInferenceProviderChat pins the T1a conversation call: Chat makes
// one documented `omlx-client chat --system <system> --envelope <prompt>`
// invocation carrying the conversation, and returns the envelope's text as
// the model's answer.
func TestJaiInferenceProviderChat(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	msgs := []Message{
		{Role: "user", Text: "hola"},
		{Role: "assistant", Text: "Hola. Soy PIP."},
		{Role: "user", Text: "como andas"},
	}
	got, err := p.Chat(t.Context(), "You are PIP.", msgs)
	if err != nil {
		t.Fatalf("Chat: %v", err)
	}
	if got != "step one\nstep two" {
		t.Errorf("Chat reply = %q, want the envelope text %q", got, "step one\nstep two")
	}
	// Pin the documented invocation: chat --system <system> --envelope
	// <prompt>, with the conversation serialized into the prompt.
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	log := string(data)
	if !strings.HasPrefix(log, "chat --system You are PIP. --envelope ") {
		t.Errorf("calls.log does not pin `chat --system <system> --envelope <prompt>`:\n%q", log)
	}
	for _, want := range []string{"user: hola", "assistant: Hola. Soy PIP.", "user: como andas"} {
		if !strings.Contains(log, want) {
			t.Errorf("the prompt does not carry the conversation turn %q:\n%q", want, log)
		}
	}
	// The observed model identity is captured like every other call.
	if got := p.Model(); got != "fake-model" {
		t.Errorf("Model() = %q, want %q", got, "fake-model")
	}
}

// TestJaiInferenceProviderChatWithoutSystem pins that an empty system
// prompt omits the --system flag entirely: the invocation stays the
// documented `chat --envelope <prompt>` shape.
func TestJaiInferenceProviderChatWithoutSystem(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	if _, err := p.Chat(t.Context(), "", []Message{{Role: "user", Text: "hola"}}); err != nil {
		t.Fatalf("Chat: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.Contains(string(data), "--system") {
		t.Errorf("Chat with an empty system passed a --system flag:\n%q", string(data))
	}
}

// TestJaiInferenceProviderChatRejectsBadConversation pins the honesty
// rule for the conversation contract: an empty conversation and a message
// with an empty role or text fail with a named error — Chat never invents
// a conversation.
func TestJaiInferenceProviderChatRejectsBadConversation(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	cases := []struct {
		name string
		msgs []Message
	}{
		{"no messages", nil},
		{"empty role", []Message{{Role: "", Text: "hola"}}},
		{"empty text", []Message{{Role: "user", Text: ""}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := p.Chat(t.Context(), "sys", tc.msgs); err == nil {
				t.Fatal("Chat: expected error, got nil")
			} else if !strings.Contains(err.Error(), "jai_inference") {
				t.Errorf("error does not name the provider:\n%s", err)
			}
		})
	}
}

// TestJaiInferenceProviderChatMissingBinary pins the honesty rule for the
// conversation call: a missing omlx-client fails naming the transport.
func TestJaiInferenceProviderChatMissingBinary(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-omlx-client")
	p := &JaiInferenceProvider{Bin: missing}
	_, err := p.Chat(t.Context(), "sys", []Message{{Role: "user", Text: "hola"}})
	if err == nil {
		t.Fatal("Chat with a missing binary: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "omlx-client") {
		t.Errorf("error does not name the transport:\n%s", err)
	}
}

// TestJaiInferenceProviderPlanActStillNoSystemFlag is the PRESERVE check
// for the shared chat transport: Plan and Act keep invoking the
// documented `chat --envelope <prompt>` shape with no --system flag —
// the conversation call is additive, the existing operations are
// untouched.
func TestJaiInferenceProviderPlanActStillNoSystemFlag(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if _, err := p.Act(t.Context(), "p", "step"); err != nil {
		t.Fatalf("Act: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "chat --envelope ") {
			t.Errorf("Plan/Act invocation changed shape: %q", line)
		}
		if strings.Contains(line, "--system") {
			t.Errorf("Plan/Act invocation carries a --system flag: %q", line)
		}
	}
}

// TestJaiInferenceProviderMalformedEnvelopePreviewIsRuneSafe pins the
// diagnostic truncation: the malformed-envelope
// error echoes a bounded preview of the reply, cut on a rune boundary so
// the honest error is itself valid UTF-8.
func TestJaiInferenceProviderMalformedEnvelopePreviewIsRuneSafe(t *testing.T) {
	// "日" is three bytes. "a" + 41 of them is 124 bytes, so a 120-byte
	// byte cut lands inside a multi-byte sequence (byte 120 is the third
	// byte of the rune starting at 118).
	bin := fakeOmlxClient(t, "a"+strings.Repeat("日", 41), 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	_, err := p.Plan(t.Context(), "p", agent.Contract{})
	if err == nil {
		t.Fatal("Plan with a malformed envelope: expected error, got nil")
	}
	if !strings.Contains(err.Error(), "malformed envelope") {
		t.Errorf("error does not report the malformed envelope:\n%s", err)
	}
	// The reply contains only printable runes ("a" and "日"), so any \xNN
	// escape in the message is an invalid byte that %q had to escape —
	// proof the preview cut a multi-byte rune mid-sequence. A rune-aware
	// cut keeps the preview readable.
	if strings.Contains(err.Error(), `\x`) {
		t.Errorf("error preview cuts a multi-byte rune mid-sequence (escaped bytes present): %q", err.Error())
	}
	if !utf8.ValidString(err.Error()) {
		t.Errorf("error message contains invalid UTF-8: %q", err.Error())
	}
}
