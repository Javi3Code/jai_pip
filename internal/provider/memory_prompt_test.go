package provider

// S3 memory-prompt tests: the jai_inference provider folds the loop's
// retrieved memory context into the Plan and Act prompts as a clearly
// delimited section (the backend's document verbatim between the markers),
// and a provider without memory context builds byte-identical prompts to a
// run without memory retrieval.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// testMemoryDoc is a canned retrieved context bundle: the backend's public
// document the provider must carry verbatim between the markers.
const testMemoryDoc = `{"results":[{"text":"the fixture repo greets"}]}`

// TestPlanPromptWithMemoryContextIncludesDelimitedSection pins that the
// Plan prompt carries the retrieved memory context verbatim between the
// memory markers, labelled as best-effort reference material, with the
// system prompt and the task context intact.
func TestPlanPromptWithMemoryContextIncludesDelimitedSection(t *testing.T) {
	p := &JaiInferenceProvider{}
	ctx := agent.WithMemoryContext(context.Background(), testMemoryDoc)
	got := p.planPrompt(ctx, "add a greeting", agent.Contract{Name: "fixture-repo", Tasks: []string{"greet"}})
	if !strings.Contains(got, agent.SystemPrompt) {
		t.Error("planPrompt with memory context dropped the system prompt")
	}
	const open = "<<<MEMORY_CONTEXT\n"
	const close = "\nMEMORY_CONTEXT>>>"
	i := strings.Index(got, open)
	j := strings.Index(got, close)
	if i < 0 || j <= i {
		t.Fatalf("planPrompt does not carry the delimited memory section:\n%s", got)
	}
	if section := got[i+len(open) : j]; section != testMemoryDoc {
		t.Errorf("memory section content = %q, want the retrieved document verbatim", section)
	}
	if !strings.Contains(got, "Memory context") {
		t.Error("memory section is not labelled")
	}
	if !strings.Contains(got, "add a greeting") || !strings.Contains(got, "greet") {
		t.Error("memory section clobbered the task context")
	}
}

// TestActPromptWithMemoryContextIncludesDelimitedSection pins the same for
// the Act prompt.
func TestActPromptWithMemoryContextIncludesDelimitedSection(t *testing.T) {
	p := &JaiInferenceProvider{}
	ctx := agent.WithMemoryContext(context.Background(), testMemoryDoc)
	got := p.actPrompt(ctx, "add a greeting", "step one")
	if !strings.Contains(got, agent.SystemPrompt) {
		t.Error("actPrompt with memory context dropped the system prompt")
	}
	const open = "<<<MEMORY_CONTEXT\n"
	const close = "\nMEMORY_CONTEXT>>>"
	i := strings.Index(got, open)
	j := strings.Index(got, close)
	if i < 0 || j <= i {
		t.Fatalf("actPrompt does not carry the delimited memory section:\n%s", got)
	}
	if section := got[i+len(open) : j]; section != testMemoryDoc {
		t.Errorf("memory section content = %q, want the retrieved document verbatim", section)
	}
	if !strings.Contains(got, "step one") {
		t.Error("memory section clobbered the step")
	}
}

// TestPromptsWithoutMemoryContextAreByteIdentical pins S3 item 3: a
// provider that receives no memory context builds byte-identical prompts to
// today — the golden strings below are the exact prompt shape the provider
// builds without a memory section (system prompt, contract/task context,
// instruction). An explicitly empty memory context adds no section either.
func TestPromptsWithoutMemoryContextAreByteIdentical(t *testing.T) {
	planGolden := agent.SystemPrompt +
		"\n\nYou are PIP, a mini agent working over a repository contract.\n" +
		"Repo: fixture-repo\n" +
		"Tasks:\n- greet\n" +
		"Task: add a greeting\n" +
		"Reply with the ordered plan steps, one step per line, no numbering and no commentary."
	actGolden := agent.SystemPrompt +
		"\n\nYou are PIP, a mini agent working over a repository contract.\n" +
		"Task: add a greeting\n" +
		"Step: step one\n" +
		"Reply with the observation for this step."

	fresh := &JaiInferenceProvider{}
	if got := fresh.planPrompt(context.Background(), "add a greeting", agent.Contract{Name: "fixture-repo", Tasks: []string{"greet"}}); got != planGolden {
		t.Errorf("plan prompt without memory context is not byte-identical to today:\n--- got ---\n%s\n--- want ---\n%s", got, planGolden)
	}
	if got := fresh.actPrompt(context.Background(), "add a greeting", "step one"); got != actGolden {
		t.Errorf("act prompt without memory context is not byte-identical to today:\n--- got ---\n%s\n--- want ---\n%s", got, actGolden)
	}
	empty := &JaiInferenceProvider{}
	emptyCtx := agent.WithMemoryContext(context.Background(), "")
	if got := empty.planPrompt(emptyCtx, "add a greeting", agent.Contract{Name: "fixture-repo", Tasks: []string{"greet"}}); got != planGolden {
		t.Errorf("plan prompt with an empty memory context is not byte-identical to today:\n--- got ---\n%s\n--- want ---\n%s", got, planGolden)
	}
	if got := empty.actPrompt(emptyCtx, "add a greeting", "step one"); got != actGolden {
		t.Errorf("act prompt with an empty memory context is not byte-identical to today:\n--- got ---\n%s\n--- want ---\n%s", got, actGolden)
	}
}

// TestJaiInferenceProviderFoldsMemoryContextIntoTheEnvelope pins the rule
// through the real transport: with memory context set, the envelope sent to
// omlx-client carries the retrieved document between the memory markers —
// the prompt the provider receives contains the retrieved context.
func TestJaiInferenceProviderFoldsMemoryContextIntoTheEnvelope(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	if _, err := p.Plan(agent.WithMemoryContext(t.Context(), testMemoryDoc), "add a greeting", agent.Contract{Name: "fixture-repo"}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	line := string(data)
	if !strings.Contains(line, "MEMORY_CONTEXT") {
		t.Errorf("the envelope sent to omlx-client carries no memory section:\n%s", line)
	}
	if !strings.Contains(line, testMemoryDoc) {
		t.Errorf("the envelope sent to omlx-client does not carry the retrieved document verbatim:\n%s", line)
	}
}
