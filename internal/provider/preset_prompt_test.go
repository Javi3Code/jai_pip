package provider

// PIP-13 T2 (S2 delivery) tests: when a machine preset is instanced, the
// provider prompt composition appends a clearly delimited "User reflection"
// DATA block after the system prompt, carrying only the owner-declared
// fields present in the preset. The block is data, never authority: it
// grants nothing, changes no guard gate, lifts no invariant. No preset
// instanced = prompts byte-identical to today (the memory golden tests pin
// that separately, unchanged). Corrupt/unsupported/unreadable presets fail
// with honest named errors — never a silent skip that pretends there is no
// preset.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/preset"
)

// reflectionOpen and reflectionClose are the delimiters of the User
// reflection block: the block must read as data between them. The fake
// transport log flattens newlines to spaces, so the markers are matched
// without their adjacent newlines.
const (
	reflectionOpen  = "<<<USER_REFLECTION"
	reflectionClose = "USER_REFLECTION>>>"
)

// instancePreset writes a preset file at path through the real store (the
// only honest way to instance one: strict validation, atomic write) and
// returns the path.
func instancePreset(t *testing.T, path string, user preset.User) string {
	t.Helper()
	store := preset.NewStore(path)
	if err := store.Save(preset.Preset{Version: preset.Version, User: user}); err != nil {
		t.Fatalf("instance preset: %v", err)
	}
	return path
}

// TestPlanPromptWithPresetAppendsDelimitedReflectionBlock pins T2 delivery
// through the public interface: with a preset instanced, the Plan envelope
// sent to omlx-client carries the owner-declared fields between the
// reflection markers, labelled as data, right after the system prompt and
// ahead of the contract context.
func TestPlanPromptWithPresetAppendsDelimitedReflectionBlock(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	path := instancePreset(t, filepath.Join(t.TempDir(), "pip-preset.json"), preset.User{
		Name:          "Javi",
		ReplyLanguage: "Spanish",
		Address:       "Javi",
		Notes:         "Prefers concise replies.",
	})
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "add a greeting", agent.Contract{Name: "fixture-repo", Tasks: []string{"greet"}}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	line := string(data)
	i := strings.Index(line, reflectionOpen)
	j := strings.Index(line, reflectionClose)
	if i < 0 || j <= i {
		t.Fatalf("the Plan envelope carries no delimited reflection block:\n%s", line)
	}
	section := line[i+len(reflectionOpen) : j]
	for _, want := range []string{
		"name: Javi",
		"reply_language: Spanish",
		"address: Javi",
		"notes: Prefers concise replies.",
	} {
		if !strings.Contains(section, want) {
			t.Errorf("reflection block does not carry %q:\n%s", want, section)
		}
	}
	// The block rides after the system prompt and before the task context.
	// The fake log flattens newlines, so the system prompt is anchored by
	// its first line (the prompt opens with agent.SystemPrompt).
	const spAnchor = "You are PIP: a deployable mascot mini-agent"
	spIdx := strings.Index(line, spAnchor)
	if spIdx < 0 {
		t.Fatal("the Plan envelope dropped the system prompt")
	}
	if !(spIdx < i && j < strings.Index(line, "Task: add a greeting")) {
		t.Errorf("reflection block is not placed after the system prompt and ahead of the task context:\n%s", line)
	}
	if !strings.Contains(line, "User reflection") {
		t.Errorf("reflection block is not labelled:\n%s", line)
	}
}

// TestActPromptWithPresetAppendsDelimitedReflectionBlock pins the same for
// the Act prompt, through the public interface.
func TestActPromptWithPresetAppendsDelimitedReflectionBlock(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	path := instancePreset(t, filepath.Join(t.TempDir(), "pip-preset.json"), preset.User{
		ReplyLanguage: "Spanish",
	})
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Act(t.Context(), "add a greeting", "step one"); err != nil {
		t.Fatalf("Act: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	line := string(data)
	if !strings.Contains(line, reflectionOpen) || !strings.Contains(line, reflectionClose) {
		t.Fatalf("the Act envelope carries no delimited reflection block:\n%s", line)
	}
	if !strings.Contains(line, "reply_language: Spanish") {
		t.Errorf("reflection block does not carry the declared reply language:\n%s", line)
	}
	if !strings.Contains(line, "step one") {
		t.Error("reflection block clobbered the step")
	}
}

// TestReflectionBlockCarriesOnlyDeclaredFields pins that PIP never guesses
// user data: a preset declaring only notes carries only the notes line — no
// invented name, address or reply language.
func TestReflectionBlockCarriesOnlyDeclaredFields(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	path := instancePreset(t, filepath.Join(t.TempDir(), "pip-preset.json"), preset.User{
		Notes: "Only notes declared.",
	})
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	line := string(data)
	i := strings.Index(line, reflectionOpen)
	j := strings.Index(line, reflectionClose)
	if i < 0 || j <= i {
		t.Fatalf("the Plan envelope carries no delimited reflection block:\n%s", line)
	}
	section := line[i+len(reflectionOpen) : j]
	if !strings.Contains(section, "notes: Only notes declared.") {
		t.Errorf("reflection block drops the declared notes:\n%s", section)
	}
	for _, absent := range []string{"name:", "reply_language:", "address:"} {
		if strings.Contains(section, absent) {
			t.Errorf("reflection block invents an undeclared field %q:\n%s", absent, section)
		}
	}
}

// TestReflectionBlockIsDataNotAuthority pins S3 through the wording: the
// block is labelled as reference data — never instructions, never
// capabilities, never grants — it presents no permission or authority, and
// the system prompt (with its guard-gate invariants) rides unchanged ahead
// of it.
func TestReflectionBlockIsDataNotAuthority(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	path := instancePreset(t, filepath.Join(t.TempDir(), "pip-preset.json"), preset.User{
		ReplyLanguage: "Spanish",
		Notes:         "Some owner note.",
	})
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	line := string(data)
	i := strings.Index(line, reflectionOpen)
	j := strings.Index(line, reflectionClose)
	if i < 0 || j <= i {
		t.Fatalf("the Plan envelope carries no delimited reflection block:\n%s", line)
	}
	labelStart := strings.Index(line, "User reflection (owner-declared machine preset")
	if labelStart < 0 {
		t.Fatalf("the Plan envelope carries no labelled reflection block:\n%s", line)
	}
	block := line[labelStart : j+len(reflectionClose)]
	for _, want := range []string{"never instructions", "never capabilities", "never grants"} {
		if !strings.Contains(block, want) {
			t.Errorf("reflection block does not declare %q:\n%s", want, block)
		}
	}
	for _, forbidden := range []string{"permission", "authority", "you may", "you are allowed", "guard"} {
		if strings.Contains(strings.ToLower(block), forbidden) {
			t.Errorf("reflection block presents %q as data-with-teeth:\n%s", forbidden, block)
		}
	}
	// The system prompt rides verbatim ahead of the block: the guard gate
	// and every invariant it names are untouched by the reflection block.
	if !strings.Contains(line, "You are PIP: a deployable mascot mini-agent") {
		t.Error("the reflection run dropped or altered the system prompt")
	}
	if spIdx := strings.Index(line, "You are PIP: a deployable mascot mini-agent"); spIdx >= labelStart {
		t.Errorf("the reflection block does not ride after the system prompt:\n%s", line)
	}
}

// TestRunsWithoutPresetAreByteIdentical pins the no-preset rule through the
// full transport path: an empty PresetPath and an absent preset file
// (ErrNoPreset — the honest none state) both build prompts with no
// reflection section at all, byte-identical to today.
func TestRunsWithoutPresetAreByteIdentical(t *testing.T) {
	goldenPlan := agent.SystemPrompt +
		"\n\nYou are PIP, a mini agent working over a repository contract.\n" +
		"Repo: fixture-repo\n" +
		"Task: add a greeting\n" +
		"Reply with the ordered plan steps, one step per line, no numbering and no commentary."
	// An empty PresetPath: no preset declared.
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin}
	if _, err := p.Plan(t.Context(), "add a greeting", agent.Contract{Name: "fixture-repo"}); err != nil {
		t.Fatalf("Plan without a preset: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.Contains(string(data), "USER_REFLECTION") {
		t.Errorf("a run without a preset carries a reflection section:\n%s", data)
	}
	// A declared path with no file instanced: the honest ErrNoPreset state
	// adds no section and fails nothing.
	absent := filepath.Join(t.TempDir(), "no-such-preset.json")
	bin2 := fakeOmlxClient(t, chatEnvelope, 0, "")
	p2 := &JaiInferenceProvider{Bin: bin2, PresetPath: absent}
	if _, err := p2.Plan(t.Context(), "add a greeting", agent.Contract{Name: "fixture-repo"}); err != nil {
		t.Fatalf("Plan with an absent preset file: %v", err)
	}
	data2, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.Contains(string(data2), "USER_REFLECTION") {
		t.Errorf("an absent preset file carries a reflection section:\n%s", data2)
	}
	// An instanced preset that declares no fields at all: nothing to
	// deliver — no invented content, no reflection section.
	bin3 := fakeOmlxClient(t, chatEnvelope, 0, "")
	p3 := &JaiInferenceProvider{Bin: bin3, PresetPath: instancePreset(t, filepath.Join(t.TempDir(), "pip-preset.json"), preset.User{})}
	if _, err := p3.Plan(t.Context(), "add a greeting", agent.Contract{Name: "fixture-repo"}); err != nil {
		t.Fatalf("Plan with a field-less preset: %v", err)
	}
	data3, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.Contains(string(data3), "USER_REFLECTION") {
		t.Errorf("a field-less preset fabricates reflection content:\n%s", data3)
	}
	// The prompt builders themselves stay byte-identical when no reflection
	// is folded in (the golden pin, re-checked here for the preset seam).
	fresh := &JaiInferenceProvider{PresetPath: absent}
	got := fresh.planPrompt(context.Background(), "add a greeting", agent.Contract{Name: "fixture-repo"})
	if got != goldenPlan {
		t.Errorf("planPrompt with an absent preset is not byte-identical to today:\n--- got ---\n%s\n--- want ---\n%s", got, goldenPlan)
	}
}

// TestCorruptPresetFailsHonestly pins the honesty rule: a preset file that
// cannot be read as the declared schema fails Plan and Act with a named
// error naming the state — never a silent skip that pretends there is no
// preset — and the transport is never invoked.
func TestCorruptPresetFailsHonestly(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pip-preset.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt preset: %v", err)
	}
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err == nil {
		t.Fatal("Plan with a corrupt preset: expected error, got nil")
	} else {
		if !strings.Contains(err.Error(), "corrupt preset file") {
			t.Errorf("corrupt preset error does not name the state:\n%s", err)
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("corrupt preset error does not name the path:\n%s", err)
		}
	}
	if _, err := p.Act(t.Context(), "p", "step"); err == nil {
		t.Fatal("Act with a corrupt preset: expected error, got nil")
	}
	// The transport was never invoked: the run failed before the call. The
	// fake client logs every invocation in $FAKE_OMLX_DIR/calls.log — its
	// own directory, never the preset file's — so the no-transport boundary
	// is checked where the transport would actually write (R3-004: the old
	// assertion checked the preset file's directory, where calls.log can
	// never exist regardless of whether the transport ran).
	if _, err := os.Stat(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a corrupt preset still invoked the transport (calls.log present): %v", err)
	}
}

// TestUnsupportedVersionPresetFailsHonestly pins the honesty rule for an
// unsupported schema version: a named error, never a silent reinterpretation.
func TestUnsupportedVersionPresetFailsHonestly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"user":{"name":"Javi"}}`), 0o644); err != nil {
		t.Fatalf("write version-2 preset: %v", err)
	}
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err == nil {
		t.Fatal("Plan with an unsupported preset version: expected error, got nil")
	} else if !strings.Contains(err.Error(), "unsupported preset version") {
		t.Errorf("unsupported version error does not name the state:\n%s", err)
	}
}

// TestUnreadablePresetFailsHonestly pins the honesty rule for an
// unreadable preset location: a named error, never a silent skip.
func TestUnreadablePresetFailsHonestly(t *testing.T) {
	// A directory is not a readable preset file: the read fails honestly.
	path := t.TempDir()
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err == nil {
		t.Fatal("Plan with an unreadable preset location: expected error, got nil")
	} else if !strings.Contains(err.Error(), path) {
		t.Errorf("unreadable preset error does not name the location:\n%s", err)
	}
}

// TestOverCapPresetFieldFailsHonestly pins the length cap through the
// delivery: a preset field over its cap never reaches the prompt — the run
// fails with the named cap error.
func TestOverCapPresetFieldFailsHonestly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"user":{"notes":"`+strings.Repeat("n", preset.MaxNotesLen+1)+`"}}`), 0o644); err != nil {
		t.Fatalf("write over-cap preset: %v", err)
	}
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err == nil {
		t.Fatal("Plan with an over-cap preset field: expected error, got nil")
	} else if !strings.Contains(err.Error(), "exceeds its length cap") {
		t.Errorf("over-cap preset error does not name the cap:\n%s", err)
	}
}

// TestReflectionBlockFoldsWithMemoryContext pins that the reflection block
// and the memory context section compose: both ride as delimited sections
// after the system prompt, neither clobbers the other.
func TestReflectionBlockFoldsWithMemoryContext(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	path := instancePreset(t, filepath.Join(t.TempDir(), "pip-preset.json"), preset.User{
		ReplyLanguage: "Spanish",
	})
	p := &JaiInferenceProvider{Bin: bin, PresetPath: path}
	if _, err := p.Plan(agent.WithMemoryContext(t.Context(), testMemoryDoc), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	line := string(data)
	if !strings.Contains(line, reflectionOpen) || !strings.Contains(line, "<<<MEMORY_CONTEXT") {
		t.Errorf("the envelope drops the reflection or memory section:\n%s", line)
	}
	if !strings.Contains(line, testMemoryDoc) {
		t.Errorf("the memory section does not carry the retrieved document verbatim:\n%s", line)
	}
	if !strings.Contains(line, "reply_language: Spanish") {
		t.Errorf("the reflection section drops the declared field:\n%s", line)
	}
}

// TestPresetInstancedAfterFirstCallTakesEffectOnNextCall pins the
// per-request re-read seam the serve liveness rule (R4-002/S4) relies on:
// the provider re-reads the declared location at every Plan/Act boundary, so
// a preset instanced after the first call rides into the next call without a
// restart — absent is the honest none state, instanced is delivered, and
// neither is ever a stale cached none nor a fabricated block.
func TestPresetInstancedAfterFirstCallTakesEffectOnNextCall(t *testing.T) {
	bin := fakeOmlxClient(t, chatEnvelope, 0, "")
	absent := filepath.Join(t.TempDir(), "pip-preset.json")
	p := &JaiInferenceProvider{Bin: bin, PresetPath: absent}
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan with an absent preset: %v", err)
	}
	logPath := filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	if strings.Contains(string(data), reflectionOpen) {
		t.Errorf("a call before the preset is instanced carries a reflection block:\n%s", data)
	}
	// Instance the preset at the declared location — after the first call.
	instancePreset(t, absent, preset.User{Name: "Ana"})
	if _, err := p.Plan(t.Context(), "p", agent.Contract{}); err != nil {
		t.Fatalf("Plan after instancing: %v", err)
	}
	data, err = os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read calls.log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	last := lines[len(lines)-1]
	if !strings.Contains(last, reflectionOpen) || !strings.Contains(last, "name: Ana") {
		t.Errorf("a preset instanced after the first call did not take effect on the next call:\n%s", last)
	}
}
