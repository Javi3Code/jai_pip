package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/memory"
)

const fixtureRepo = "../../internal/agent/testdata/fixture-repo"
const fakeOmlxScriptRel = "../../internal/provider/testdata/fake_omlx_client.sh"
const fakeRhizScriptRel = "../../internal/memory/testdata/fake_rhiz.sh"

// TestRunSuccess pins the conversational contract at the CLI level (T1c,
// S1): `pip -prompt` runs the normal-agent turn and stdout is the model's
// answer — the deterministic report is gone from the response surface.
// The echo connector answers the prompt echoed back, so the exact stdout
// is the answer plus its trailing newline.
func TestRunSuccess(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if out.String() != "echo: add a greeting\n" {
		t.Errorf("stdout = %q, want the model's answer %q (not the deterministic report)", out.String(), "echo: add a greeting\n")
	}
}

func TestRunUsageErrorOnNoArgs(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run(nil, &out, &errBuf)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "Usage: pip") {
		t.Errorf("stderr does not document usage:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

func TestRunUsageErrorOnMissingPrompt(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-repo", fixtureRepo}, &out, &errBuf)
	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
}

func TestRunLoopFailureOnMissingRepo(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", "../testdata/does-not-exist", "-resolver", "stub", "-provider", "stub"}, &out, &errBuf)
	if code != 2 {
		t.Errorf("exit code = %d, want 2", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

// TestRunDeterministicStdout pins the CLI-level determinism contract: same
// input must produce byte-identical stdout (the model's answer).
func TestRunDeterministicStdout(t *testing.T) {
	var out1, err1 bytes.Buffer
	code1 := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &out1, &err1)
	if code1 != 0 {
		t.Fatalf("first run exit code = %d, want 0 (stderr: %s)", code1, err1.String())
	}
	var out2, err2 bytes.Buffer
	code2 := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &out2, &err2)
	if code2 != 0 {
		t.Fatalf("second run exit code = %d, want 0 (stderr: %s)", code2, err2.String())
	}
	if out1.String() != out2.String() {
		t.Errorf("stdout not byte-identical:\n--- first ---\n%s\n--- second ---\n%s", out1.String(), out2.String())
	}
}

// ---- faust wiring -----------------------------------------------------------

// fakeFaust prepares the shared fake jai_faust harness (fausttest) with
// the fixture contract's default responses and returns the fake binary
// path.
func fakeFaust(t *testing.T) string {
	t.Helper()
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","purpose":"fixture","commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)
	f.Set(t, "plan", fausttest.EnvDoc("plan", true, `{"context_routes":["fixture-task"]}`, 0), 0)
	f.Set(t, "show_task", fausttest.EnvDoc("show", true, `{}`, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("allow", 0), 0)
	return f.Bin()
}

func set(t *testing.T, dir, cmd, stdout string, exit int) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, cmd+".out"), []byte(stdout), 0o644); err != nil {
		t.Fatalf("write %s.out: %v", cmd, err)
	}
	if err := os.WriteFile(filepath.Join(dir, cmd+".exit"), []byte(fmt.Sprint(exit)), 0o644); err != nil {
		t.Fatalf("write %s.exit: %v", cmd, err)
	}
}

// TestRunFaustResolverEndToEnd pins the production wiring end to end at
// the CLI level: the default connector + faust resolver + guard gate —
// the conversational turn resolves the contract through `show`, the model
// proposes a command, every command line passes the guard gate
// (`guard --stage pre-tool` runs) and executes through the gated executor,
// the observation rides back to the model, and the answer is the response.
func TestRunFaustResolverEndToEnd(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0") // explicit opt-out: the proposed command runs through the local shell
	bin := fakeFaust(t)
	fakeOmlxSeqOnPath(t,
		"PROPOSE CMD: echo hello-from-fixture",
		"The command said hello-from-fixture; all good.",
	)
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	// No -resolver flag: the faust wiring is the production default.
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", bin}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "hello-from-fixture") {
		t.Errorf("stdout does not carry the model's answer naming the command output:\n%s", out.String())
	}
	// The guard gate really ran: the fake faust recorded the verdict call.
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_FAUST_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read faust calls.log: %v", err)
	}
	if !strings.Contains(string(data), "guard --stage pre-tool") {
		t.Errorf("the guard gate never ran; faust calls:\n%s", data)
	}
	// The transport served the conversational turn and the honest
	// observation rode back to the model (the second chat call carries it).
	omlxLog, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read omlx calls.log: %v", err)
	}
	if !strings.Contains(string(omlxLog), "exited 0") || !strings.Contains(string(omlxLog), "hello-from-fixture") {
		t.Errorf("the observation of the gated command never rode back to the model:\n%s", omlxLog)
	}
}

// TestRunInvalidSandboxExecConfigIsUsageError pins the CLI contract of the
// opt-out switch: an invalid PIP_EXEC_SANDBOX value (anything other than
// unset, "1", "0", "off") is a named configuration error surfaced as a
// usage error (exit 1) — never a silent fallback to the local shell, and
// the loop never runs (the fixture command's output never appears).
func TestRunInvalidSandboxExecConfigIsUsageError(t *testing.T) {
	bin := fakeFaust(t)
	t.Setenv(agent.SandboxExecEnvVar, "maybe")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", bin, "-provider", "commands"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage/config error; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), agent.SandboxExecEnvVar) {
		t.Errorf("stderr does not name %s:\n%s", agent.SandboxExecEnvVar, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "maybe") {
		t.Errorf("stderr does not name the rejected value:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on a configuration error: %q", out.String())
	}
}

// fakeOmlxClientOnPath installs the fake omlx-client binary (same pattern
// as fake_faust.sh) as `omlx-client` at the front of PATH and prepares its
// chat response. The real omlx-client may exist on the host PATH, so the
// fake directory is prepended (it wins) and the rest of PATH stays intact
// for the shell utilities the fake scripts need.
func fakeOmlxClientOnPath(t *testing.T, chatOut string, chatExit int, chatErr string) {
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
	if err := os.WriteFile(filepath.Join(dir, "omlx-client"), data, 0o755); err != nil {
		t.Fatalf("write fake omlx-client: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	set(t, dir, "chat", chatOut, chatExit)
	if chatErr != "" {
		if err := os.WriteFile(filepath.Join(dir, "chat.err"), []byte(chatErr), 0o644); err != nil {
			t.Fatalf("write chat.err: %v", err)
		}
	}
}

// fakeOmlxSeqOnPath installs the fake omlx-client answering the given
// chat envelopes in order — the conversational turn calls the transport
// once per step (proposal, observation, answer) — at the front of PATH;
// invocations beyond the scripted envelopes repeat the last one. The fake
// directory is prepended (it wins) and the rest of PATH stays intact.
func fakeOmlxSeqOnPath(t *testing.T, texts ...string) {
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
	if err := os.WriteFile(filepath.Join(dir, "omlx-client"), data, 0o755); err != nil {
		t.Fatalf("write fake omlx-client: %v", err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for i, text := range texts {
		env := fmt.Sprintf(`{"model":"fake-model","text":%q,"usage":{"completion_tokens":9}}`, text)
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("chat.seq.%d", i+1)), []byte(env), 0o644); err != nil {
			t.Fatalf("write chat.seq.%d: %v", i+1, err)
		}
	}
	set(t, dir, "chat", "", 0)
}

// TestRunDefaultConnectorMissingOmlxClient pins the honesty rule: with
// nothing declared, the default connector name jai_inference resolves to
// the jai-inference omlx-client transport; when omlx-client is missing the
// run fails with exit 2 naming the missing transport. Never a silent
// fallback to another provider, never a fake success.
func TestRunDefaultConnectorMissingOmlxClient(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PATH", t.TempDir()) // hermetic: no omlx-client anywhere
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "omlx-client") {
		t.Errorf("stderr does not name the missing transport:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

// TestRunDefaultConnectorOmlxClientUnavailableUnderFaust pins the same
// honesty rule on the production (faust) wiring for an unavailable
// endpoint: a failing omlx-client fails the run with exit 2 naming the
// transport and carrying the tool's stderr.
func TestRunDefaultConnectorOmlxClientUnavailableUnderFaust(t *testing.T) {
	bin := fakeFaust(t)
	fakeOmlxClientOnPath(t, "{}", 1, "connection refused")
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	// No -resolver flag: the faust wiring is the production default.
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", bin}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "omlx-client") {
		t.Errorf("stderr does not name the transport:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "connection refused") {
		t.Errorf("stderr does not carry the tool stderr:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

func TestRunFaustBinEnvVar(t *testing.T) {
	bin := fakeFaust(t)
	t.Setenv("PIP_FAUST_BIN", bin)
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"done","usage":{"completion_tokens":9}}`, 0, "")
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
}

// TestRunFaustBinFlagOverridesEnv pins the faust binary precedence: the
// -faust-bin flag beats env PIP_FAUST_BIN. With the env pointing at the
// fake harness but the flag pointing at a nonexistent path, the run must
// fail (exit 2) with the BinaryError naming the flag value — proving the
// flag won, not the env (the env path would have succeeded).
func TestRunFaustBinFlagOverridesEnv(t *testing.T) {
	bin := fakeFaust(t)
	t.Setenv("PIP_FAUST_BIN", bin)
	missing := filepath.Join(t.TempDir(), "no-such-jai_faust")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", missing, "-provider", "commands"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), missing) {
		t.Errorf("stderr does not name the -faust-bin value %q:\n%s", missing, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "cannot run jai_faust binary") {
		t.Errorf("stderr does not report the BinaryError:\n%s", errBuf.String())
	}
	if strings.Contains(errBuf.String(), bin) {
		t.Errorf("stderr names the env binary %q: the flag did not override PIP_FAUST_BIN:\n%s", bin, errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

// TestRunGuardDenyBlocksCommand pins the guard-deny contract under the
// conversational turn: the denied command never runs (the gate blocks it
// — the harness boundary is unchanged), and the denial rides back to the
// model as an honest observation instead of aborting the run (S3): the
// turn ends on the model's answer.
func TestRunGuardDenyBlocksCommand(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","commands":{"mark":{"cmd":"touch pip-deny-marker","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	fakeOmlxSeqOnPath(t,
		"PROPOSE CMD: touch pip-deny-marker",
		"Understood — the guard denied it, so I will not run it.",
	)
	t.Setenv("PIP_PROVIDER", "")

	repo := t.TempDir()
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin()}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 — a denial is an observation, never an abort (S3) (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "guard denied it") {
		t.Errorf("stdout does not carry the model's answer after the denial:\n%s", out.String())
	}
	if _, statErr := os.Stat(filepath.Join(repo, "pip-deny-marker")); !os.IsNotExist(statErr) {
		t.Fatalf("denied command ran anyway: marker exists (stat err: %v)", statErr)
	}
	// The guard gate really ran: the verdict call is recorded.
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_FAUST_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read faust calls.log: %v", err)
	}
	if !strings.Contains(string(data), "guard --stage pre-tool") {
		t.Errorf("the guard gate never ran; faust calls:\n%s", data)
	}
}

// TestRunGuardNotOkEnvelopeBlocksCommand pins the envelope ok check at the
// CLI level under the conversational turn: a guard response with exit 0
// but envelope ok=false blocks the command (the command never runs) — and
// the failure rides back to the model as an honest observation naming the
// guard (S3): the turn ends on the model's answer, and the event stream
// records the failed proposal.
func TestRunGuardNotOkEnvelopeBlocksCommand(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","commands":{"mark":{"cmd":"touch pip-notok-marker","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	doc := `{"schema":"faust/v1","command":"guard","ok":false,"data":{"stage":"pre-tool","decision":"allow","violations":[],"limits":[],"next":[],"provenance":"declared"},"warnings":[],"error":{"code":"guard_violations","message":"inconsistent envelope","retryable":false},"meta":{"exit_code":0},"next":[]}`
	f.Set(t, "guard", doc, 0)
	fakeOmlxSeqOnPath(t,
		"PROPOSE CMD: touch pip-notok-marker",
		"The guard envelope was not ok; noted.",
	)
	t.Setenv("PIP_PROVIDER", "")
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	repo := t.TempDir()
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin()}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 — the failure is an observation, never an abort (S3) (stderr: %s)", code, errBuf.String())
	}
	if _, statErr := os.Stat(filepath.Join(repo, "pip-notok-marker")); !os.IsNotExist(statErr) {
		t.Fatalf("command ran despite the not-ok guard envelope: marker exists (stat err: %v)", statErr)
	}
	if !strings.Contains(out.String(), "guard envelope was not ok") {
		t.Errorf("stdout does not carry the model's answer after the failed gate:\n%s", out.String())
	}
	// The event stream records the failed proposal, naming the guard.
	sawGuardError := false
	for _, ev := range parseEventLog(t, logPath) {
		if ev.Event != "TOOL_EXECUTED" {
			continue
		}
		if ev.Data["outcome"] == "error" {
			detail, _ := ev.Data["error"].(string)
			if strings.Contains(detail, "guard") {
				sawGuardError = true
			}
		}
	}
	if !sawGuardError {
		t.Error("the event stream lacks a TOOL_EXECUTED error naming the guard")
	}
}

func TestRunFaustResolverMissingBinary(t *testing.T) {
	t.Setenv("FAKE_FAUST_DIR", t.TempDir())
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", filepath.Join(t.TempDir(), "no-such-jai_faust"), "-provider", "commands"}, &out, &errBuf)
	if code != 2 {
		t.Errorf("exit code = %d, want 2 (loop failure)", code)
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on loop failure: %q", out.String())
	}
}

func TestRunInvalidResolverValue(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "bogus"}, &out, &errBuf)
	if code != 1 {
		t.Errorf("exit code = %d, want 1 (usage)", code)
	}
	if !strings.Contains(errBuf.String(), "resolver") {
		t.Errorf("stderr does not mention the resolver flag:\n%s", errBuf.String())
	}
}

// ---- config flow subcommand -------------------------------------------------

// TestRunConfigSubcommandSuccess pins the CLI happy path: `pip config -repo
// <path>` on a Go fixture repo without a manifest proposes a manifest, the
// fake faust validates it, and the grant proposal is recorded — exit 0.
func TestRunConfigSubcommandSuccess(t *testing.T) {
	f, _ := fausttest.New(t)
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	var out, errBuf bytes.Buffer
	code := run([]string{"config", "-repo", repo, "-faust-bin", f.Bin()}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(repo, "jai_faust.yml")); err != nil {
		t.Errorf("the proposed manifest was not written: %v", err)
	}
	if !strings.Contains(out.String(), "grant-proposals.yml") {
		t.Errorf("stdout does not report the grant proposal path:\n%s", out.String())
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_FAUST_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read faust calls.log: %v", err)
	}
	if strings.Contains(string(data), "--allow") {
		t.Errorf("PIP ran grant --allow — the propose-only boundary is broken; faust calls:\n%s", data)
	}
}

// TestRunConfigSubcommandLoopFailure pins exit 2: a manifest that does not
// validate (unknown violation) fails the config flow honestly.
func TestRunConfigSubcommandLoopFailure(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "validate", fausttest.ValidateViolationDoc(
		`[{"code":"unknown_section","message":"unknown section: frobnicator","field":""}]`,
	), 2)
	repo := t.TempDir()
	var out, errBuf bytes.Buffer
	code := run([]string{"config", "-repo", repo, "-faust-bin", f.Bin()}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "unknown_section") {
		t.Errorf("stderr does not name the violation:\n%s", errBuf.String())
	}
}

// TestRunConfigSubcommandUsageErrors pins exit 1: a missing -repo and an
// unknown flag are usage errors.
func TestRunConfigSubcommandUsageErrors(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"config"}, &out, &errBuf); code != 1 {
		t.Errorf("config without -repo: exit code = %d, want 1", code)
	}
	if code := run([]string{"config", "-bogus", "x"}, &out, &errBuf); code != 1 {
		t.Errorf("config with an unknown flag: exit code = %d, want 1", code)
	}
}

// ---- declared provider connector --------------------------------------------

// TestRunDeclaredConnectorSwapChangesProvider proves the connector-swap exit
// criterion at the CLI level: declaring connector A vs connector B changes the
// model's answer with NO code change in the loop — the same loop code runs
// both times; only the declared connector differs.
func TestRunDeclaredConnectorSwapChangesProvider(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"answer from inference","usage":{"completion_tokens":9}}`, 0, "")
	var outA, errA bytes.Buffer
	codeA := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo"}, &outA, &errA)
	if codeA != 0 {
		t.Fatalf("echo run exit code = %d, want 0 (stderr: %s)", codeA, errA.String())
	}
	if outA.String() != "echo: add a greeting\n" {
		t.Errorf("echo run answer = %q, want the echo connector's answer", outA.String())
	}

	var outB, errB bytes.Buffer
	codeB := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub"}, &outB, &errB)
	if codeB != 0 {
		t.Fatalf("inference run exit code = %d, want 0 (stderr: %s)", codeB, errB.String())
	}
	if !strings.Contains(outB.String(), "answer from inference") {
		t.Errorf("inference run does not carry the jai_inference transport's answer:\n%s", outB.String())
	}

	if outA.String() == outB.String() {
		t.Errorf("swapping the declared connector did not change the answer:\n%s", outA.String())
	}
}

// TestRunDefaultConnectorUsesJaiInferenceTransport pins the new honest
// behavior of the default declared run: with nothing declared, the default
// connector name jai_inference resolves to the jai-inference omlx-client
// transport, so the default run completes through the fake omlx-client and
// the answer on stdout is the transport's reply.
func TestRunDefaultConnectorUsesJaiInferenceTransport(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing\nverify it","usage":{"completion_tokens":9}}`, 0, "")
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "do the thing") {
		t.Errorf("stdout does not contain the answer from the transport:\n%s", out.String())
	}
	// The transport really served the turn: the fake recorded the chat call.
	omlxLog, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("the run never reached the jai_inference transport (calls.log: %v)", err)
	}
	if !strings.Contains(string(omlxLog), "chat") {
		t.Errorf("the transport never served a chat call:\n%s", omlxLog)
	}
}

// TestRunEmptyProviderFlagIsUsageError pins the empty-provider-flag rule:
// an explicitly set but empty -provider is a usage error (exit 1). The CLI
// treats "flag was set" as the declaration signal, so a declared-but-empty
// connector name never silently falls through to env PIP_PROVIDER or the
// default connector — it fails as a usage error naming the empty name.
func TestRunEmptyProviderFlagIsUsageError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PATH", t.TempDir()) // hermetic: no omlx-client anywhere
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub", "-provider", ""}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "Usage: pip") {
		t.Errorf("stderr does not document usage:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

// TestRunDefaultConnectorSuccessUnderFaustWiring pins the production-wiring
// success path: the combination production actually uses — default
// connector + faust resolver + guard gate — succeeds end to end at the CLI
// level. The fake omlx-client proposes a command; the proposal passes the
// guard gate (`guard --stage pre-tool` runs) and executes through the gated
// executor, the observation rides back to the model, and the model's final
// answer is the response.
func TestRunDefaultConnectorSuccessUnderFaustWiring(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0") // explicit opt-out: the proposed command runs through the local shell
	bin := fakeFaust(t)
	fakeOmlxSeqOnPath(t,
		"PROPOSE CMD: echo hello-from-omlx",
		"done — the command said hello-from-omlx.",
	)
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	// No -resolver flag: the faust wiring is the production default.
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-faust-bin", bin}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "done") {
		t.Errorf("stdout does not carry the model's final answer:\n%s", out.String())
	}
	// The guard gate really ran: the fake faust recorded the verdict call.
	data, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_FAUST_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read faust calls.log: %v", err)
	}
	if !strings.Contains(string(data), "guard --stage pre-tool") {
		t.Errorf("the guard gate never ran; faust calls:\n%s", data)
	}
	// The gated command's observation rode back to the model through the
	// transport (the second chat call carries the honest observation).
	omlxLog, err := os.ReadFile(filepath.Join(os.Getenv("FAKE_OMLX_DIR"), "calls.log"))
	if err != nil {
		t.Fatalf("read omlx calls.log: %v", err)
	}
	if !strings.Contains(string(omlxLog), "hello-from-omlx") {
		t.Errorf("the gated command never reached the transport's conversation:\n%s", omlxLog)
	}
}

// TestRunProviderEnvVar pins the env declaration: PIP_PROVIDER declares the
// connector when -provider is not set.
func TestRunProviderEnvVar(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "echo")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if out.String() != "echo: p\n" {
		t.Errorf("stdout = %q, want the env-declared echo connector's answer", out.String())
	}
}

// TestRunProviderFlagOverridesEnv pins the precedence: the -provider flag
// beats env PIP_PROVIDER. With the env declaring the echo connector and the
// flag declaring jai_inference (served by the fake transport), the run must
// answer through the flag's connector — proving the flag won, not the env.
func TestRunProviderFlagOverridesEnv(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "echo")
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"flag wins","usage":{"completion_tokens":9}}`, 0, "")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "jai_inference"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "flag wins") {
		t.Errorf("stdout does not carry the flag connector's answer — the flag did not override PIP_PROVIDER:\n%s", out.String())
	}
	if strings.Contains(out.String(), "echo: p") {
		t.Errorf("stdout carries the env connector's answer:\n%s", out.String())
	}
}

// TestRunUnknownDeclaredConnectorIsUsageError pins the contract for an
// explicitly declared unknown connector: usage error (exit 1), naming the
// connector and listing the registered ones.
func TestRunUnknownDeclaredConnectorIsUsageError(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "bogus"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bogus") {
		t.Errorf("stderr does not name the unknown connector:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

// TestRunEnvDeclaredUnknownConnectorIsUsageError pins the same contract for
// an env-declared unknown connector.
func TestRunEnvDeclaredUnknownConnectorIsUsageError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "bogus")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bogus") {
		t.Errorf("stderr does not name the unknown connector:\n%s", errBuf.String())
	}
}

// ---- declared adapter set ---------------------------------------------------
//
// The CLI declares the full adapter set at startup: the inference role
// keeps the -provider/PIP_PROVIDER declaration, and the memory and trust
// roles are declared by env PIP_MEMORY_ADAPTER / PIP_TRUST_ADAPTER over
// the jai_org defaults. An unknown declared adapter name is a usage error
// naming that name; valid declarations leave the loop run intact — the loop
// keeps speaking only its interfaces.

// TestRunUnknownDeclaredMemoryAdapterIsUsageError pins the unknown-adapter
// usage error at the CLI level: an env-declared unknown memory adapter is a
// usage error (exit 1) naming the unknown name — never a silent default
// substitution, never ignored.
func TestRunUnknownDeclaredMemoryAdapterIsUsageError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", "bogus-memory")
	t.Setenv("PATH", t.TempDir()) // hermetic: no omlx-client anywhere
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bogus-memory") {
		t.Errorf("stderr does not name the unknown memory adapter:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

// TestRunUnknownDeclaredTrustAdapterIsUsageError pins the same contract for
// the trust role.
func TestRunUnknownDeclaredTrustAdapterIsUsageError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_TRUST_ADAPTER", "bogus-trust")
	t.Setenv("PATH", t.TempDir()) // hermetic: no omlx-client anywhere
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bogus-trust") {
		t.Errorf("stderr does not name the unknown trust adapter:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

// TestRunDeclaredAdapterSetDoesNotChangeTheLoop pins the unchanged-loop rule
// at the CLI level: declaring the default memory/trust adapters leaves the
// loop run intact — the declared seams are not consumed by the loop, the run
// still completes through the declared inference adapter, and the report is
// unchanged.
func TestRunDeclaredAdapterSetDoesNotChangeTheLoop(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing\nverify it","usage":{"completion_tokens":9}}`, 0, "")
	// S3: the loop retrieves memory context through the declared Rhizoma
	// transport — the fake `rhiz` answers the context retrieval so the run
	// stays offline and hermetic.
	fakeRhizContextOnPath(t, cliMemoryDoc, 0, "")
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", "rhizoma")
	t.Setenv("PIP_TRUST_ADAPTER", "jai_istari")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "do the thing") {
		t.Errorf("stdout does not carry the answer from the transport:\n%s", out.String())
	}
}

// staticTestMemoryAdapter is a deterministic stand-in memory backend for
// the CLI-level plug-in test: it speaks only the memory.Adapter
// interface, never a backend-specific type.
type staticTestMemoryAdapter struct{ doc string }

func (a *staticTestMemoryAdapter) Name() string { return "cli-test-memory" }

func (a *staticTestMemoryAdapter) Search(_ context.Context, _ string) (string, error) {
	return a.doc, nil
}

func (a *staticTestMemoryAdapter) Context(_ context.Context, _ string, _ int) (string, error) {
	return a.doc, nil
}

// TestRunDeclaredMemoryBackendPlugsInByDeclarationAlone pins the
// plug-in-by-declaration rule at the CLI level, unlike the seam-only
// placeholder: a different memory backend plugs in by declaration alone —
// it registers under its own declared name and env PIP_MEMORY_ADAPTER
// declares it — and the loop run stays intact: the loop keeps speaking only
// its interfaces (no change to the agent loop), the run completes through
// the declared inference adapter, and the report is unchanged. Unlike the
// seam-only placeholder, the declared non-default backend actually resolves
// (no exit-1 unknown-adapter failure).
func TestRunDeclaredMemoryBackendPlugsInByDeclarationAlone(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing\nverify it","usage":{"completion_tokens":9}}`, 0, "")
	const declared = "cli-test-memory"
	reg := memory.Default()
	if _, exists := reg.Get(declared); !exists {
		if err := reg.Register(memory.Connector{
			Name: declared,
			New:  func() memory.Adapter { return &staticTestMemoryAdapter{doc: `{"results":[]}`} },
		}); err != nil {
			t.Fatalf("register the test memory backend: %v", err)
		}
	}
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", declared)
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 — the declared non-default memory backend must resolve (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "do the thing") {
		t.Errorf("stdout does not carry the answer from the transport:\n%s", out.String())
	}
}

// TestRunInvokesTheDeclaredMemoryBackend pins S3's replacement of the old
// "never invokes" honesty boundary: the memory role is declared and its
// transport — the Rhizoma adapter over the public `rhiz` CLI — resolves,
// and the loop DOES retrieve through it: a successful run invokes
// `rhiz context` exactly once (the user's request as the query, the
// documented max-tokens budget) and the report is unchanged. The fake
// `rhiz` is present on PATH (it records every invocation in calls.log), so
// the invocation surface is observable and the test stays offline.
func TestRunInvokesTheDeclaredMemoryBackend(t *testing.T) {
	// The declared inference transport still runs: the default connector
	// resolves to jai-inference's omlx-client transport, so the fake
	// omlx-client must be on PATH for the run to complete (exit 0).
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing\nverify it","usage":{"completion_tokens":9}}`, 0, "")
	dir := fakeRhizContextOnPath(t, cliMemoryDoc, 0, "")
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", "rhizoma")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "calls.log"))
	if err != nil {
		t.Fatalf("the run did not invoke the memory backend (calls.log: %v) — S3 retrieval is missing", err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	wantCall := "context --query p --max-tokens " + strconv.Itoa(cliWantMaxTokens)
	if len(lines) != 1 || lines[0] != wantCall {
		t.Errorf("the run invoked the memory backend with %d call(s), want exactly one documented retrieval %q:\n%s", len(lines), wantCall, data)
	}
	if !strings.Contains(out.String(), "do the thing") {
		t.Errorf("stdout does not carry the answer from the transport:\n%s", out.String())
	}
}

// TestRunServeUnknownDeclaredMemoryAdapterIsUsageError pins the declaration
// contract at the serve surface: an env-declared unknown memory adapter is
// a usage error (exit 1) naming the unknown name — the server never starts.
func TestRunServeUnknownDeclaredMemoryAdapterIsUsageError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_MEMORY_ADAPTER", "bogus-memory")
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bogus-memory") {
		t.Errorf("stderr does not name the unknown memory adapter:\n%s", errBuf.String())
	}
}

// ---- serve subcommand -------------------------------------------------------
//
// The serve handler's behavior is pinned at the HTTP level in
// internal/serve; these CLI tests pin the subcommand's wiring surface:
// usage errors, the help text, and the declaration precedence.

// TestRunServeMissingRepoIsUsageError pins exit 1: `pip serve` without -repo
// is a usage error (the loop needs a working repo).
func TestRunServeMissingRepoIsUsageError(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"serve"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "pip serve") {
		t.Errorf("stderr does not document the serve usage:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on usage error: %q", out.String())
	}
}

// TestRunServeHelpDescribesSubcommand pins the -h contract: the serve help
// describes the subcommand and its flags (-addr with the loopback default,
// -dist, -repo and the loop wiring flags).
func TestRunServeHelpDescribesSubcommand(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-h"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (flag.ErrHelp; stderr: %s)", code, errBuf.String())
	}
	for _, want := range []string{"pip serve", "-addr", "127.0.0.1:8798", "-dist", "web/dist", "-stt-url", "127.0.0.1:8082", "-stt-timeout", "-tts-timeout", "3m0s", "5m0s", "POST /api/stt", "-repo", "-provider", "-resolver", "-faust-bin"} {
		if !strings.Contains(errBuf.String(), want) {
			t.Errorf("serve help does not mention %q:\n%s", want, errBuf.String())
		}
	}
}

// TestRunServeInvalidResolverIsUsageError pins exit 1 for an unknown
// resolver value, mirroring the mini loop's contract.
func TestRunServeInvalidResolverIsUsageError(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-resolver", "bogus"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "resolver") {
		t.Errorf("stderr does not mention the resolver flag:\n%s", errBuf.String())
	}
}

// TestRunServeUnknownDeclaredConnectorIsUsageError pins the declaration
// contract at the serve surface: an explicitly declared unknown connector is
// a usage error (exit 1) naming the connector — never a silent fallback.
func TestRunServeUnknownDeclaredConnectorIsUsageError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-provider", "bogus"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "bogus") {
		t.Errorf("stderr does not name the unknown connector:\n%s", errBuf.String())
	}
}

// TestRunServeRejectsPositionalArgs pins exit 1: positional arguments are
// not accepted (same contract as `pip config`).
func TestRunServeRejectsPositionalArgs(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "extra"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
	}
}

// TestRunServeVoiceTimeoutFlagsWireIntoOptions pins the operator voice
// timeout wiring: -stt-timeout/-tts-timeout (time.Duration) parse and land
// in serve.Options — the startup line reports the resolved options, so it
// proves the flag values reached Options, not just the flag variables.
// The listener address carries an invalid port on purpose: the server
// fails to start (exit 2) right after the wiring is reported, so the test
// never binds a port and never blocks.
func TestRunServeVoiceTimeoutFlagsWireIntoOptions(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "echo",
		"-dist", t.TempDir(), "-addr", "127.0.0.1:99999",
		"-stt-timeout", "90s", "-tts-timeout", "2m"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (the invalid listener address fails the start; stderr: %s)", code, errBuf.String())
	}
	for _, want := range []string{"stt-timeout: 1m30s", "tts-timeout: 2m0s"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("startup line does not report the wired %q:\n%s", want, out.String())
		}
	}
}

// TestRunServeInvalidVoiceTimeoutIsUsageError pins the honesty contract of
// the voice timeout flags: a non-positive or unparseable -stt-timeout /
// -tts-timeout is a usage error (exit 1) naming the flag — never a silent
// fallback to the default and never a request-time surprise. (Negative
// values use the -flag=value form: Go's flag package cannot take a
// space-separated value starting with '-'.)
func TestRunServeInvalidVoiceTimeoutIsUsageError(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", filepath.Join(t.TempDir(), "absent-preset.json"))
	cases := []struct {
		name     string
		flagArgs []string
		flag     string
	}{
		{"zero stt timeout", []string{"-stt-timeout", "0s"}, "stt-timeout"},
		{"negative stt timeout", []string{"-stt-timeout=-30s"}, "stt-timeout"},
		{"zero tts timeout", []string{"-tts-timeout", "0s"}, "tts-timeout"},
		{"negative tts timeout", []string{"-tts-timeout=-1m"}, "tts-timeout"},
		{"unparseable stt timeout", []string{"-stt-timeout", "abc"}, "stt-timeout"},
		{"unparseable tts timeout", []string{"-tts-timeout", "soon"}, "tts-timeout"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"serve", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub",
				"-dist", t.TempDir(), "-addr", "127.0.0.1:99999"}, tc.flagArgs...)
			var out, errBuf bytes.Buffer
			code := run(args, &out, &errBuf)
			if code != 1 {
				t.Fatalf("exit code = %d, want 1 (usage; stderr: %s)", code, errBuf.String())
			}
			if !strings.Contains(errBuf.String(), tc.flag) {
				t.Errorf("stderr does not name %q:\n%s", tc.flag, errBuf.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout not empty on usage error: %q", out.String())
			}
		})
	}
}

// TestRunDeclaredCwdEscapingRepoFailsClosed pins the fail-closed cwd boundary
// at the CLI level under the conversational turn: a proposed command whose
// declared cwd escapes the repo root — relative ("../…") or absolute outside
// — never executes (no marker anywhere the command could have landed), the
// boundary failure rides back to the model as an honest observation naming
// the boundary (S3 — the run does not abort), and the turn ends on the
// model's answer.
func TestRunDeclaredCwdEscapingRepoFailsClosed(t *testing.T) {
	// The shell executor owns the declared-cwd boundary semantics this
	// test pins: explicit opt-out of the default sandbox.
	t.Setenv(agent.SandboxExecEnvVar, "0")
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatalf("MkdirAll repo: %v", err)
	}
	escape := filepath.Join(root, "escape")
	if err := os.MkdirAll(escape, 0o755); err != nil {
		t.Fatalf("MkdirAll escape: %v", err)
	}

	cases := []struct {
		name     string
		declared string
		marker   string
	}{
		{"relative escape", "../escape", "rel-marker"},
		{"absolute outside", escape, "abs-marker"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := fausttest.New(t)
			f.Set(t, "show", fausttest.EnvDoc("show", true, fmt.Sprintf(
				`{"name":"fixture-repo","commands":{"mark":{"cmd":"touch %s","cwd":%q,"timeout_s":30,"env":{}}}}`,
				tc.marker, tc.declared), 0), 0)
			fakeOmlxSeqOnPath(t,
				"PROPOSE CMD: touch "+tc.marker,
				"The declared cwd escapes the repo root; noted.",
			)
			t.Setenv("PIP_PROVIDER", "")
			logPath := filepath.Join(t.TempDir(), "events.jsonl")
			t.Setenv("PIP_EVENT_LOG", logPath)
			t.Setenv("PIP_EVENTS", "")

			var out, errBuf bytes.Buffer
			code := run([]string{"-prompt", "p", "-repo", repo, "-faust-bin", f.Bin()}, &out, &errBuf)
			if code != 0 {
				t.Fatalf("exit code = %d, want 0 — the boundary failure is an observation, never an abort (S3) (stderr: %s)", code, errBuf.String())
			}
			if !strings.Contains(out.String(), "escapes the repo root") {
				t.Errorf("stdout does not carry the model's answer after the boundary observation:\n%s", out.String())
			}
			// No execution: the marker must not appear wherever the command
			// could have landed (the escape dir, the repo, or their parent).
			for _, dir := range []string{escape, root, repo} {
				if _, statErr := os.Stat(filepath.Join(dir, tc.marker)); !os.IsNotExist(statErr) {
					t.Fatalf("escaping command ran anyway: marker %q exists (stat err: %v)", filepath.Join(dir, tc.marker), statErr)
				}
			}
			// The event stream records the failed proposal, naming the
			// boundary and the declared cwd.
			sawBoundaryError := false
			for _, ev := range parseEventLog(t, logPath) {
				if ev.Event != "TOOL_EXECUTED" || ev.Data["outcome"] != "error" {
					continue
				}
				detail, _ := ev.Data["error"].(string)
				if strings.Contains(detail, "escapes the repo root") && strings.Contains(detail, tc.declared) {
					sawBoundaryError = true
				}
			}
			if !sawBoundaryError {
				t.Error("the event stream lacks a TOOL_EXECUTED error naming the cwd boundary")
			}
		})
	}
}
