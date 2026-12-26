package main

// S3 memory-retrieval tests at the CLI level, end to end through the real
// wiring: `pip -prompt` resolves the declared adapter set, the loop
// retrieves the memory context bundle through the declared memory adapter
// before the first model call, the provider prompt carries it, and
// MEMORY_RETRIEVED reports the real outcome. The fakes (fake rhiz, fake
// omlx-client) keep the tests offline — no real binary, network or machine
// state is touched.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestMain pins a hermetic memory surface for every test in this package:
// S3 wires memory retrieval into the loop, so a run with the default
// declaration resolves `rhiz` from PATH — without a fake in front, the
// host's real Rhizoma binary (machine state and all) would answer. Instead,
// the fake `rhiz` (the shared test double, answering `context` with an
// empty-result document) leads PATH for the whole package: the default
// declaration resolves to the real Rhizoma transport over the fake —
// hermetic, deterministic, no real binary, no network, no machine state.
// This covers the in-process run() calls and the subprocess tests alike
// (they inherit the environment). Tests that declare another memory adapter
// or place their own fake rhiz (t.Setenv) override it for their duration;
// the hermetic subprocess tests scrub the environment entirely and are
// unaffected.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "pip-hermetic-rhiz")
	if err != nil {
		panic(err)
	}
	src, err := filepath.Abs(fakeRhizScriptRel)
	if err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rhiz"), data, 0o755); err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			os.RemoveAll(dir)
			panic(err)
		}
	}
	write("context.out", `{"results":[]}`)
	write("context.exit", "0")
	if err := os.Setenv("FAKE_RHIZ_DIR", dir); err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	if err := os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH")); err != nil {
		os.RemoveAll(dir)
		panic(err)
	}
	code := m.Run()
	// The test binary owns this scratch dir: removed in teardown.
	os.RemoveAll(dir)
	os.Exit(code)
}

// cliMemoryDoc is the retrieved context bundle the fake rhiz returns in
// the CLI retrieval tests.
const cliMemoryDoc = `{"results":[{"text":"the fixture repo greets"}]}`

// cliWantMaxTokens is the documented retrieval budget the loop requests
// from the memory adapter (agent.MemoryMaxTokens): pinned here as the
// literal so the CLI tests stay buildable against the documented constant.
const cliWantMaxTokens = 2048

// fakeRhizContextOnPath places the fake `rhiz` on PATH answering `context`
// with the given document, exit code and optional stderr (every invocation
// is recorded in $FAKE_RHIZ_DIR/calls.log) and returns the response dir.
func fakeRhizContextOnPath(t *testing.T, contextOut string, contextExit int, contextErr string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_RHIZ_DIR", dir)
	src, err := filepath.Abs(fakeRhizScriptRel)
	if err != nil {
		t.Fatalf("resolve fake rhiz script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake rhiz script: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rhiz"), data, 0o755); err != nil {
		t.Fatalf("write fake rhiz: %v", err)
	}
	set(t, dir, "context", contextOut, contextExit)
	if contextErr != "" {
		if err := os.WriteFile(filepath.Join(dir, "context.err"), []byte(contextErr), 0o644); err != nil {
			t.Fatalf("write context.err: %v", err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// loggedEvent is one parsed line of the PIP_EVENT_LOG stream.
type loggedEvent struct {
	Event string
	Data  map[string]any
}

// parseEventLog reads and parses the event log written under PIP_EVENT_LOG.
func parseEventLog(t *testing.T, logPath string) []loggedEvent {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read event log %s: %v", logPath, err)
	}
	var out []loggedEvent
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		var ev struct {
			Event string         `json:"event"`
			Data  map[string]any `json:"data"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("event line is not parseable JSON (%q): %v", line, err)
		}
		out = append(out, loggedEvent{Event: ev.Event, Data: ev.Data})
	}
	return out
}

// findLogged returns the first logged event with the given name, failing
// the test when the log lacks it.
func findLogged(t *testing.T, evs []loggedEvent, name string) loggedEvent {
	t.Helper()
	for _, ev := range evs {
		if ev.Event == name {
			return ev
		}
	}
	t.Fatalf("event log lacks %s", name)
	return loggedEvent{}
}

// TestCliRunRetrievesMemoryContextIntoTheProviderPrompt pins S3 end to end
// at the CLI level: with the Rhizoma memory adapter declared, one run
// retrieves the context bundle through the public `rhiz context` surface —
// the user's request as the query, the documented max-tokens budget —
// folds the retrieved context into the provider prompt between the memory
// markers, and MEMORY_RETRIEVED reports outcome ok with the retrieved size
// between CONTEXT_RESOLVED and PLAN_CREATED.
func TestCliRunRetrievesMemoryContextIntoTheProviderPrompt(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing","usage":{"completion_tokens":9}}`, 0, "")
	rhizDir := fakeRhizContextOnPath(t, cliMemoryDoc, 0, "")
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", "rhizoma")
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	// The retrieval ran through the documented public surface:
	// `rhiz context --query <user request> --max-tokens <budget>`.
	rhizLog, err := os.ReadFile(filepath.Join(rhizDir, "calls.log"))
	if err != nil {
		t.Fatalf("the run never invoked the memory backend (calls.log: %v) — S3 retrieval is missing", err)
	}
	wantCall := "context --query add a greeting --max-tokens " + strconv.Itoa(cliWantMaxTokens)
	if !strings.Contains(string(rhizLog), wantCall) {
		t.Errorf("rhiz calls.log lacks %q:\n%s", wantCall, rhizLog)
	}
	// The provider prompt carries the retrieved context between the markers.
	omlxLog, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read omlx calls.log: %v", err)
	}
	if !strings.Contains(string(omlxLog), "MEMORY_CONTEXT") || !strings.Contains(string(omlxLog), cliMemoryDoc) {
		t.Errorf("the provider prompt does not carry the retrieved memory context:\n%s", omlxLog)
	}
	// MEMORY_RETRIEVED: outcome ok with the retrieved size, between
	// CONTEXT_RESOLVED and PLAN_CREATED.
	evs := parseEventLog(t, logPath)
	memEv := findLogged(t, evs, "MEMORY_RETRIEVED")
	if memEv.Data["outcome"] != "ok" {
		t.Errorf("MEMORY_RETRIEVED outcome = %v, want %q", memEv.Data["outcome"], "ok")
	}
	if memEv.Data["retrieved"] != float64(len(cliMemoryDoc)) {
		t.Errorf("MEMORY_RETRIEVED retrieved = %v, want %d (the retrieved size)", memEv.Data["retrieved"], len(cliMemoryDoc))
	}
	ctxIdx, memIdx, planIdx := -1, -1, -1
	for i, ev := range evs {
		switch ev.Event {
		case "CONTEXT_RESOLVED":
			ctxIdx = i
		case "MEMORY_RETRIEVED":
			if memIdx < 0 {
				memIdx = i
			}
		case "PLAN_CREATED":
			planIdx = i
		}
	}
	if !(ctxIdx >= 0 && memIdx > ctxIdx && planIdx > memIdx) {
		t.Errorf("event order wrong: CONTEXT_RESOLVED@%d MEMORY_RETRIEVED@%d PLAN_CREATED@%d (want ctx < memory < plan)", ctxIdx, memIdx, planIdx)
	}
	if !strings.Contains(out.String(), "PIP report") || !strings.Contains(out.String(), "status: ok") {
		t.Errorf("stdout does not carry the report:\n%s", out.String())
	}
}

// TestCliRunMemoryAdapterErrorKeepsTheLoopRunning pins S3's best-effort
// contract end to end: a failed retrieval (a non-zero rhiz exit) is never
// reported as an empty ok — MEMORY_RETRIEVED carries outcome error with
// the failure detail — no memory context reaches the provider prompt, and
// the loop still completes with exit 0.
func TestCliRunMemoryAdapterErrorKeepsTheLoopRunning(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing","usage":{"completion_tokens":9}}`, 0, "")
	rhizDir := fakeRhizContextOnPath(t, "", 1, "rhiz store unreachable")
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", "rhizoma")
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("memory is best-effort: a failed retrieval must not fail the run, exit code = %d (stderr: %s)", code, errBuf.String())
	}
	rhizLog, err := os.ReadFile(filepath.Join(rhizDir, "calls.log"))
	if err != nil {
		t.Fatalf("the run never invoked the memory backend (calls.log: %v)", err)
	}
	if !strings.Contains(string(rhizLog), "context --query add a greeting") {
		t.Errorf("rhiz calls.log lacks the context retrieval:\n%s", rhizLog)
	}
	omlxLog, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read omlx calls.log: %v", err)
	}
	if strings.Contains(string(omlxLog), "MEMORY_CONTEXT") {
		t.Errorf("a failed retrieval must not fold memory context into the provider prompt:\n%s", omlxLog)
	}
	evs := parseEventLog(t, logPath)
	memEv := findLogged(t, evs, "MEMORY_RETRIEVED")
	if memEv.Data["outcome"] != "error" {
		t.Errorf("MEMORY_RETRIEVED outcome = %v, want %q (never an empty ok for an adapter error)", memEv.Data["outcome"], "error")
	}
	detail, _ := memEv.Data["error"].(string)
	if !strings.Contains(detail, "rhiz store unreachable") {
		t.Errorf("MEMORY_RETRIEVED error detail = %q, want it to carry the failure detail", detail)
	}
	if !strings.Contains(out.String(), "status: ok") {
		t.Errorf("the loop completed but the report does not say so:\n%s", out.String())
	}
}
