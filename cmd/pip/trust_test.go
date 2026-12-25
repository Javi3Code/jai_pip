package main

// S4 trust tests at the CLI level: `pip -prompt` wires the resolved trust
// adapter into the loop (env PIP_TRUST_MANIFEST names the manifest file),
// and `pip trust record` / `pip trust verify` expose the resolved
// adapter's Record/Verify, surfacing its errors unchanged — never a
// fabricated manifest, never a fake success. The fakes (the fake istari
// CLI stub behind a fake python3) keep the tests offline — no real python3,
// no real istari repo, no network, no machine state.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeIstariScriptRel is the fake istari CLI stub (the shared test double
// of internal/trust/testdata): it emits the documented sbom/verify
// artifacts and exit codes (0 ok / 2 usage-error / 5 mismatch) from
// $FAKE_ISTARI_DIR.
const fakeIstariScriptRel = "../../internal/trust/testdata/fake_istari.sh"

// cliIstariSbomDoc is the documented sbom manifest artifact the stub emits.
const cliIstariSbomDoc = `{"schema":"istari.saruman.sbom/v1","tool":"saruman","file_count":1,"files":[{"path":"a.txt","size":2,"sha256":"2bd806c97f0e00af1a1fc5371d28688862b6c6f1bfda515336fb9cd8d0d84b08"}]}`

// cliIstariVerifyDoc is the backend's public result document the stub
// returns on a passing verify.
const cliIstariVerifyDoc = `{"status":"ok"}`

// fakeIstariOnPath installs a fake `python3` that delegates to the fake
// istari stub — the declared adapter resolves "python3" from PATH at call
// time — and prepares its sbom/verify responses; it also declares the
// istari repo root (PIP_ISTARI_ROOT) the transport runs over. It returns
// the response directory (calls.log lives there).
func fakeIstariOnPath(t *testing.T, sbomOut string, sbomExit int, verifyOut string, verifyExit int) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_ISTARI_DIR", dir)
	t.Setenv("PIP_ISTARI_ROOT", dir)
	src, err := filepath.Abs(fakeIstariScriptRel)
	if err != nil {
		t.Fatalf("resolve fake istari script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake istari script: %v", err)
	}
	stub := filepath.Join(dir, "istari-stub")
	if err := os.WriteFile(stub, data, 0o755); err != nil {
		t.Fatalf("write fake istari stub: %v", err)
	}
	py := "#!/bin/sh\nexec " + stub + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "python3"), []byte(py), 0o755); err != nil {
		t.Fatalf("write fake python3: %v", err)
	}
	set(t, dir, "sbom", sbomOut, sbomExit)
	set(t, dir, "verify", verifyOut, verifyExit)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return dir
}

// writeTrustManifest writes a minimal manifest artifact at a fresh path.
func writeTrustManifest(t *testing.T) string {
	t.Helper()
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(manifest, []byte(cliIstariSbomDoc), 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return manifest
}

// TestCliRunVerifiesTrustBeforeAnyCommand pins S4 end to end at the CLI
// level: with the trust adapter resolved and PIP_TRUST_MANIFEST naming a
// manifest, one run verifies the working repo through the documented public
// CLI surface (`python3 -m istari.saruman verify <repo> --manifest
// <manifest>`) before planning, and TRUST_VERIFIED reports outcome ok
// between CONTEXT_RESOLVED and PLAN_CREATED.
func TestCliRunVerifiesTrustBeforeAnyCommand(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing","usage":{"completion_tokens":9}}`, 0, "")
	istariDir := fakeIstariOnPath(t, "", 0, cliIstariVerifyDoc, 0)
	manifest := writeTrustManifest(t)
	t.Setenv("PIP_TRUST_MANIFEST", manifest)
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	calls, err := os.ReadFile(filepath.Join(istariDir, "calls.log"))
	if err != nil {
		t.Fatalf("the run never invoked the trust backend (calls.log: %v) — S4 verify is missing", err)
	}
	want := "verify " + fixtureRepo + " --manifest " + manifest
	if !strings.Contains(string(calls), want) {
		t.Errorf("istari calls.log lacks %q:\n%s", want, calls)
	}
	evs := parseEventLog(t, logPath)
	trustEv := findLogged(t, evs, "TRUST_VERIFIED")
	if trustEv.Data["outcome"] != "ok" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "ok")
	}
	ctxIdx, trustIdx, planIdx := -1, -1, -1
	for i, ev := range evs {
		switch ev.Event {
		case "CONTEXT_RESOLVED":
			ctxIdx = i
		case "TRUST_VERIFIED":
			if trustIdx < 0 {
				trustIdx = i
			}
		case "PLAN_CREATED":
			planIdx = i
		}
	}
	if !(ctxIdx >= 0 && trustIdx > ctxIdx && planIdx > trustIdx) {
		t.Errorf("event order wrong: CONTEXT_RESOLVED@%d TRUST_VERIFIED@%d PLAN_CREATED@%d (want ctx < trust < plan)", ctxIdx, trustIdx, planIdx)
	}
	if !strings.Contains(out.String(), "PIP report") || !strings.Contains(out.String(), "status: ok") {
		t.Errorf("stdout does not carry the report:\n%s", out.String())
	}
}

// TestCliRunTrustMismatchStopsTheRun pins the fail-closed rule end to end:
// a verify mismatch (exit 5) stops the run with exit 2, surfaces the named
// trust error, prints no report, and the run never reaches planning or any
// step (no PLAN_CREATED/TOOL_PROPOSED/TOOL_EXECUTED in the event log).
func TestCliRunTrustMismatchStopsTheRun(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing","usage":{"completion_tokens":9}}`, 0, "")
	fakeIstariOnPath(t, "", 0, "hashes differ", 5)
	manifest := writeTrustManifest(t)
	t.Setenv("PIP_TRUST_MANIFEST", manifest)
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub"}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (loop failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "mismatch") {
		t.Errorf("stderr does not surface the named mismatch:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "trust: jai_istari") {
		t.Errorf("stderr does not name the trust adapter/backend:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on a trust failure: %q", out.String())
	}
	evs := parseEventLog(t, logPath)
	trustEv := findLogged(t, evs, "TRUST_VERIFIED")
	if trustEv.Data["outcome"] != "error" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "error")
	}
	for _, ev := range evs {
		switch ev.Event {
		case "PLAN_CREATED", "TOOL_PROPOSED", "TOOL_EXECUTED":
			t.Errorf("the run reached %s despite the trust mismatch", ev.Event)
		}
	}
}

// TestCliRunWithoutTrustManifestSkipsHonestly pins S4 item 2 end to end:
// without PIP_TRUST_MANIFEST the trust backend is never invoked and
// TRUST_VERIFIED reports outcome skipped — an honest skip, never a silent
// verification claim — and the run completes.
func TestCliRunWithoutTrustManifestSkipsHonestly(t *testing.T) {
	fakeOmlxClientOnPath(t, `{"model":"fake-model","text":"do the thing","usage":{"completion_tokens":9}}`, 0, "")
	istariDir := fakeIstariOnPath(t, "", 0, cliIstariVerifyDoc, 0)
	t.Setenv("PIP_TRUST_MANIFEST", "")
	logPath := filepath.Join(t.TempDir(), "events.jsonl")
	t.Setenv("PIP_EVENT_LOG", logPath)
	t.Setenv("PIP_EVENTS", "")

	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "add a greeting", "-repo", fixtureRepo, "-resolver", "stub", "-provider", "stub"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(istariDir, "calls.log")); err == nil {
		t.Errorf("the trust backend was invoked without a declared manifest — verification must be honestly skipped")
	}
	evs := parseEventLog(t, logPath)
	trustEv := findLogged(t, evs, "TRUST_VERIFIED")
	if trustEv.Data["outcome"] != "skipped" {
		t.Errorf("TRUST_VERIFIED outcome = %v, want %q", trustEv.Data["outcome"], "skipped")
	}
	if !strings.Contains(out.String(), "status: ok") {
		t.Errorf("the loop completed but the report does not say so:\n%s", out.String())
	}
}

// TestCliTrustRecordAndVerify pins the CLI trust surface: `pip trust
// record --out <manifest>` and `pip trust verify --manifest <manifest>`
// expose the resolved adapter's Record/Verify through the documented public
// CLI surface, print the backend's document, and never fabricate a
// manifest — the artifact is written by the backend.
func TestCliTrustRecordAndVerify(t *testing.T) {
	istariDir := fakeIstariOnPath(t, cliIstariSbomDoc, 0, cliIstariVerifyDoc, 0)
	manifest := writeTrustManifest(t)

	// record: the backend's sbom document comes back on stdout and the
	// invocation is the documented sbom surface with the manifest path.
	var out, errBuf bytes.Buffer
	code := run([]string{"trust", "record", "--out", manifest, "-repo", fixtureRepo}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("trust record exit = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), cliIstariSbomDoc) {
		t.Errorf("trust record stdout does not carry the backend's manifest document:\n%s", out.String())
	}
	calls, err := os.ReadFile(filepath.Join(istariDir, "calls.log"))
	if err != nil {
		t.Fatalf("trust record never invoked the trust backend (calls.log: %v)", err)
	}
	if want := "sbom " + fixtureRepo + " --out " + manifest; !strings.Contains(string(calls), want) {
		t.Errorf("istari calls.log lacks %q:\n%s", want, calls)
	}

	// verify: the backend's result document comes back on stdout.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"trust", "verify", "--manifest", manifest, "-repo", fixtureRepo}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("trust verify exit = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), cliIstariVerifyDoc) {
		t.Errorf("trust verify stdout does not carry the backend's result document:\n%s", out.String())
	}
}

// TestCliTrustVerifySurfacesMismatchUnchanged pins the fail-closed CLI
// contract: a verify mismatch (exit 5) exits 2 with the adapter's named
// error surfaced unchanged — never a pass, never a fabricated manifest.
func TestCliTrustVerifySurfacesMismatchUnchanged(t *testing.T) {
	fakeIstariOnPath(t, "", 0, "hashes differ", 5)
	manifest := writeTrustManifest(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"trust", "verify", "--manifest", manifest, "-repo", fixtureRepo}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (trust failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "trust: jai_istari") {
		t.Errorf("stderr does not name the trust adapter/backend:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "mismatch") {
		t.Errorf("stderr does not surface the named mismatch:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on a trust failure: %q", out.String())
	}
}

// TestCliTrustUsageErrors pins the usage contract: a missing subcommand, an
// unknown subcommand and a missing required flag are usage errors (exit 1),
// and the trust commands appear in the CLI help.
func TestCliTrustUsageErrors(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"trust"}, &out, &errBuf); code != 1 {
		t.Errorf("`pip trust` without a subcommand exit = %d, want 1 (usage error)", code)
	}
	errBuf.Reset()
	if code := run([]string{"trust", "bogus"}, &out, &errBuf); code != 1 {
		t.Errorf("`pip trust bogus` exit = %d, want 1 (usage error)", code)
	}
	errBuf.Reset()
	if code := run([]string{"trust", "record", "-repo", fixtureRepo}, &out, &errBuf); code != 1 {
		t.Errorf("`pip trust record` without --out exit = %d, want 1 (usage error)", code)
	}
	errBuf.Reset()
	if code := run([]string{"trust", "verify"}, &out, &errBuf); code != 1 {
		t.Errorf("`pip trust verify` without --manifest exit = %d, want 1 (usage error)", code)
	}
	// The trust commands appear in the CLI help: a bare invocation prints
	// the usage (missing -prompt/-repo) with the trust commands named.
	errBuf.Reset()
	_ = run([]string{}, &out, &errBuf)
	if !strings.Contains(errBuf.String(), "pip trust record") || !strings.Contains(errBuf.String(), "pip trust verify") {
		t.Errorf("the CLI help does not mention the trust commands:\n%s", errBuf.String())
	}
}
