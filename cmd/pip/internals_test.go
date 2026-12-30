package main

// Tests for T1 CLI wiring defects (F2, F4, F5, F6, F7): the CLI mints one
// session id for the record and the event stream, `pip resume` honours the
// model selection with the run path's precedence, a corrupt model-selection
// file warns by name and falls back to the default, and serve rejects a
// non-conversational provider and an invalid sandbox configuration at
// startup as a usage error.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/session"
)

func parseRawEventLog(t *testing.T, path string) []struct {
	Event   string `json:"event"`
	Session string `json:"session"`
	Seq     int64  `json:"seq"`
} {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read event log %s: %v", path, err)
	}
	var out []struct {
		Event   string `json:"event"`
		Session string `json:"session"`
		Seq     int64  `json:"seq"`
	}
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if line == "" {
			continue
		}
		var ev struct {
			Event   string `json:"event"`
			Session string `json:"session"`
			Seq     int64  `json:"seq"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("event line is not parseable JSON (%q): %v", line, err)
		}
		out = append(out, ev)
	}
	return out
}

// TestRunEventSessionMatchesRecordSession pins F2 at the CLI run path: the
// event stream carries the same session id as the durable session record the
// CLI wrote, never an unrelated id minted by the emitter.
func TestRunEventSessionMatchesRecordSession(t *testing.T) {
	stateDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_SESSION_DIR", stateDir)
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_PROVIDER", "")
	fakeOmlxSeqOnPath(t, "Hola. Soy PIP.")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	sid := onlySessionID(t, stateDir)
	evs := parseRawEventLog(t, logPath)
	if len(evs) == 0 {
		t.Fatal("event log is empty")
	}
	for i, ev := range evs {
		if ev.Session != sid {
			t.Errorf("event line %d (%s): session = %q, want the record's session id %q", i, ev.Event, ev.Session, sid)
		}
	}
}

func writeResumeRecord(t *testing.T, stateDir, sid, providerName string) {
	t.Helper()
	rec := session.Record{
		SessionID:     sid,
		Repo:          fixtureRepo,
		Prompt:        "p",
		Provider:      providerName,
		Plan:          []string{"step one"},
		LastCompleted: -1,
		Status:        session.StatusFailed,
	}
	if err := session.NewStore(stateDir).Save(rec); err != nil {
		t.Fatalf("Save resume record: %v", err)
	}
}

// TestResumeEventSessionMatchesRecordSession pins F2 at the resume path: the
// resumed run's events carry the resumed record's session id.
func TestResumeEventSessionMatchesRecordSession(t *testing.T) {
	stateDir := t.TempDir()
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_SESSION_DIR", stateDir)
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_PROVIDER", "")
	writeResumeRecord(t, stateDir, "sess-resume-events", "jai_inference")
	fakeOmlxSeqOnPath(t, "ok")

	var out, errBuf bytes.Buffer
	code := run([]string{"resume", "-resolver", "stub", "sess-resume-events"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("resume exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	evs := parseRawEventLog(t, logPath)
	if len(evs) == 0 {
		t.Fatal("event log is empty")
	}
	for i, ev := range evs {
		if ev.Session != "sess-resume-events" {
			t.Errorf("event line %d (%s): session = %q, want the resumed session id %q", i, ev.Event, ev.Session, "sess-resume-events")
		}
	}
}

// TestResumeModelSelectionPrecedence pins F4: `pip resume` accepts -model and
// applies the run path's precedence — flag > persisted model-selection.json >
// server default — reaching the transport as `--model <ID>`.
func TestResumeModelSelectionPrecedence(t *testing.T) {
	cases := []struct {
		name      string
		persisted string
		flag      string
		wantModel string
	}{
		{"flag", "", "qwen4", "qwen4"},
		{"persisted", "small", "", "small"},
		{"flag beats persisted", "small", "qwen4", "qwen4"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stateDir := t.TempDir()
			t.Setenv("PIP_SESSION_DIR", stateDir)
			t.Setenv("PIP_EVENT_LOG", "")
			t.Setenv("PIP_EVENTS", "")
			t.Setenv("PIP_PROVIDER", "")
			if tc.persisted != "" {
				if err := os.WriteFile(filepath.Join(stateDir, session.ModelSelectionFileName), []byte(`{"model":"`+tc.persisted+`"}`), 0o644); err != nil {
					t.Fatalf("write selection: %v", err)
				}
			}
			writeResumeRecord(t, stateDir, "sess-model-"+strings.ReplaceAll(tc.name, " ", "-"), "jai_inference")
			fakeOmlxSeqOnPath(t, "ok")
			args := []string{"resume", "-resolver", "stub"}
			if tc.flag != "" {
				args = append(args, "-model", tc.flag)
			}
			args = append(args, "sess-model-"+strings.ReplaceAll(tc.name, " ", "-"))
			var out, errBuf bytes.Buffer
			code := run(args, &out, &errBuf)
			if code != 0 {
				t.Fatalf("resume exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
			}
			calls := readFakeCalls(t)
			if !strings.Contains(calls, "chat --model "+tc.wantModel+" ") {
				t.Errorf("resume did not pass --model %q to the transport:\n%s", tc.wantModel, calls)
			}
		})
	}
	var helpOut, helpErr bytes.Buffer
	run([]string{"resume", "-h"}, &helpOut, &helpErr)
	for _, want := range []string{"-model", "model-selection.json"} {
		if !strings.Contains(helpErr.String(), want) {
			t.Errorf("resume help does not mention %q:\n%s", want, helpErr.String())
		}
	}
}

// TestRunCorruptModelSelectionWarnsAndFallsBack pins F5 on the run path: a
// model-selection file that exists but cannot be parsed emits a named stderr
// warning and falls back to the default (no --model flag).
func TestRunCorruptModelSelectionWarnsAndFallsBack(t *testing.T) {
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, session.ModelSelectionFileName), []byte(`{not json`), 0o644); err != nil {
		t.Fatalf("write corrupt selection: %v", err)
	}
	t.Setenv("PIP_SESSION_DIR", stateDir)
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_PROVIDER", "")
	fakeOmlxClientOnPath(t, `{"model":"default","text":"Hola.","usage":{}}`, 0, "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	msg := errBuf.String()
	if !strings.Contains(strings.ToLower(msg), "warning") {
		t.Errorf("stderr carries no warning for the corrupt model-selection file:\n%s", msg)
	}
	if !strings.Contains(msg, session.ModelSelectionFileName) {
		t.Errorf("warning does not name %s:\n%s", session.ModelSelectionFileName, msg)
	}
	if !strings.Contains(strings.ToLower(msg), "falling back") {
		t.Errorf("warning does not name the fallback to the default:\n%s", msg)
	}
	if calls := readFakeCalls(t); strings.Contains(calls, "--model") {
		t.Errorf("a corrupt selection must fall back to the default (no --model), got:\n%s", calls)
	}
}

// TestRunAbsentModelSelectionIsSilent pins the F5 exception: an absent
// model-selection file stays silent (no warning on stderr).
func TestRunAbsentModelSelectionIsSilent(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_PROVIDER", "")
	fakeOmlxClientOnPath(t, `{"model":"default","text":"Hola.","usage":{}}`, 0, "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if strings.Contains(strings.ToLower(errBuf.String()), "warning") {
		t.Errorf("an absent model-selection file must stay silent:\n%s", errBuf.String())
	}
}

// TestRunNonDirectorySessionDirModelSelectionStaysSilent pins A1 at the CLI:
// a PIP_SESSION_DIR whose ancestor is a file makes the selection file
// nonexistent — the run stays silent about model-selection.json instead of
// warning "not a directory" on every run.
func TestRunNonDirectorySessionDirModelSelectionStaysSilent(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	t.Setenv("PIP_SESSION_DIR", filepath.Join(blocker, "sub"))
	t.Setenv("PIP_EVENT_LOG", "")
	t.Setenv("PIP_EVENTS", "")
	t.Setenv("PIP_PROVIDER", "")
	fakeOmlxClientOnPath(t, `{"model":"default","text":"Hola.","usage":{}}`, 0, "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "hola", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if strings.Contains(errBuf.String(), "model-selection") {
		t.Errorf("a nonexistent selection file warned on stderr:\n%s", errBuf.String())
	}
}

// TestRunServeCorruptModelSelectionWarnsAndFallsBack pins F5 at the serve
// path (serve.New): a corrupt model-selection file emits a named warning to
// stderr and serve proceeds with the default model. The listener address is
// intentionally invalid so the test exercises New's warning and then exits.
func TestRunServeCorruptModelSelectionWarnsAndFallsBack(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	stateDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(stateDir, session.ModelSelectionFileName), []byte(`{not json`), 0o644); err != nil {
		t.Fatalf("write corrupt selection: %v", err)
	}
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo",
		"-session-dir", stateDir, "-dist", t.TempDir(), "-addr", "127.0.0.1:99999"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (the invalid listener address fails after New; stderr: %s)", code, errBuf.String())
	}
	msg := errBuf.String()
	if !strings.Contains(strings.ToLower(msg), "warning") {
		t.Errorf("serve stderr carries no warning for the corrupt model-selection file:\n%s", msg)
	}
	if !strings.Contains(msg, session.ModelSelectionFileName) {
		t.Errorf("serve warning does not name %s:\n%s", session.ModelSelectionFileName, msg)
	}
}

// TestRunServeRejectsNonConversationalProviderAtStartup pins F6 at the CLI:
// `pip serve -provider stub` is rejected at startup as a usage error (exit 1)
// instead of booting and failing every prompt with 502.
func TestRunServeRejectsNonConversationalProviderAtStartup(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub",
		"-dist", t.TempDir(), "-addr", "127.0.0.1:99999"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage error at construction; stderr: %s)", code, errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on a construction usage error: %q", out.String())
	}
	if !strings.Contains(errBuf.String(), "ConversationProvider") {
		t.Errorf("stderr does not name the ConversationProvider seam:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "stub") {
		t.Errorf("stderr does not name the rejected provider:\n%s", errBuf.String())
	}
}

// TestRunServeRejectsInvalidSandboxConfigAtStartup pins F7 at the CLI: an
// invalid PIP_EXEC_SANDBOX fails serve at construction as a usage error
// (exit 1) naming the variable, never per-request 502.
func TestRunServeRejectsInvalidSandboxConfigAtStartup(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	t.Setenv(agent.SandboxExecEnvVar, "maybe")
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-resolver", "faust", "-provider", "echo",
		"-dist", t.TempDir(), "-addr", "127.0.0.1:99999"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage error at construction; stderr: %s)", code, errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on a construction usage error: %q", out.String())
	}
	if !strings.Contains(errBuf.String(), agent.SandboxExecEnvVar) {
		t.Errorf("stderr does not name %s:\n%s", agent.SandboxExecEnvVar, errBuf.String())
	}
}
