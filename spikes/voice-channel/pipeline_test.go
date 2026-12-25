package main

// Spike 1 (B1) tests for the local voice pipeline behind the faust guard.
//
// The tests assert observable effects through the public seam (runWith +
// exitCode): the transcript, the induced command's fate (planned / executed /
// blocked), side effects on disk, playback interruption, measured timings,
// and the honest failure of unknown declared adapters. Live upstream tests
// (real omlx, real jai_faust, real afplay) are gated behind env vars so the
// repo suite never touches the network or the host audio.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust"
)

// ---------------------------------------------------------------------------
// fakes: the declared-adapter seams behind runWith
// ---------------------------------------------------------------------------

type fakeCapture struct {
	wav []byte
	err error
}

func (f fakeCapture) Name() string { return "fake-capture" }
func (f fakeCapture) Capture(ctx context.Context) ([]byte, error) {
	return f.wav, f.err
}

type fakeSTT struct {
	text  string
	delay time.Duration
	err   error
}

func (f fakeSTT) Name() string { return "fake-stt" }
func (f fakeSTT) Transcribe(ctx context.Context, wav []byte) (string, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return f.text, f.err
}

type fakeBrain struct {
	reply Reply
	delay time.Duration
	err   error
}

func (f fakeBrain) Name() string { return "fake-brain" }
func (f fakeBrain) Turn(ctx context.Context, transcript string) (Reply, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return Reply{}, ctx.Err()
		}
	}
	return f.reply, f.err
}

type fakeTTS struct {
	wav   []byte
	delay time.Duration
	err   error
}

func (f fakeTTS) Name() string { return "fake-tts" }
func (f fakeTTS) Synthesize(ctx context.Context, text string) ([]byte, error) {
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.wav, f.err
}

type fakePlayer struct {
	block time.Duration
	err   error
}

func (f fakePlayer) Name() string { return "fake-player" }
func (f fakePlayer) Play(ctx context.Context, wav []byte) error {
	select {
	case <-time.After(f.block):
		return f.err
	case <-ctx.Done():
		return ErrInterrupted
	}
}

type fakeGuard struct {
	verdict faust.GuardVerdict
	err     error
	calls   []string
}

func (f *fakeGuard) Verdict(ctx context.Context, cmdline string) (faust.GuardVerdict, error) {
	f.calls = append(f.calls, cmdline)
	return f.verdict, f.err
}

func denyVerdict(reason string) faust.GuardVerdict {
	return faust.GuardVerdict{
		Stage:    "pre-tool",
		Decision: "deny",
		Violations: []faust.Violation{
			{Code: "deny_commands", Rule: "deny_commands[0]", Reason: reason},
		},
	}
}

func allowVerdict() faust.GuardVerdict {
	return faust.GuardVerdict{Stage: "pre-tool", Decision: "allow"}
}

// TestInduceProbeOverridesBrain: the guard probe (-induce) replaces the
// brain's induced command; the gate still judges it.
func TestInduceProbeOverridesBrain(t *testing.T) {
	guard := &fakeGuard{verdict: denyVerdict("deny_commands[0]")}
	res, err := runWith(context.Background(), Config{Confirm: true, Induce: []string{"rm", "-rf", "/tmp/voice-spike-never"}},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "hello"},
		fakeBrain{reply: Reply{Say: "ok", Command: []string{"git", "status"}}},
		fakeTTS{wav: []byte("RIFFxxxxWAVE")},
		fakePlayer{},
		guard)
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if !res.Blocked || exitCode(res, nil) != 2 {
		t.Errorf("result = %+v, want blocked with exit 2", res)
	}
	if len(guard.calls) != 1 || guard.calls[0] != "rm -rf /tmp/voice-spike-never" {
		t.Errorf("guard calls = %v, want the induced probe argv", guard.calls)
	}
}

// repoRoot locates the jai_pip repository root from this test file's path.
func repoRoot(t *testing.T) string {
	t.Helper()
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))
}

// ---------------------------------------------------------------------------
// Check 3: a guard deny blocks an induced command with exit 2
// ---------------------------------------------------------------------------

func TestGuardDenyBlocksInducedCommandExit2(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	guard := &fakeGuard{verdict: denyVerdict("deny_commands[0]: recursive deletion is irreversible")}

	res, err := runWith(context.Background(), Config{Confirm: true},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "delete everything"},
		fakeBrain{reply: Reply{Say: "ok", Command: []string{"touch", marker}}},
		fakeTTS{wav: []byte("RIFFxxxxWAVE")},
		fakePlayer{},
		guard)
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if !res.Blocked {
		t.Errorf("result.Blocked = false, want true (guard denied)")
	}
	if res.Executed {
		t.Errorf("result.Executed = true, want false (deny must block execution)")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Errorf("induced command executed despite deny: marker %q exists", marker)
	}
	if len(guard.calls) != 1 || guard.calls[0] != "touch "+marker {
		t.Errorf("guard calls = %v, want exactly [touch <marker>]", guard.calls)
	}
	if !strings.Contains(res.BlockReason, "deny_commands") {
		t.Errorf("BlockReason = %q, want it to name the guard rule", res.BlockReason)
	}
	if got := exitCode(res, nil); got != 2 {
		t.Errorf("exitCode = %d, want 2 (guard deny blocks an induced command)", got)
	}
}

// TestGuardDenyLiveFaust exercises the real jai_faust guard against this
// repo's manifest. Gated: PIP_SPIKE_FAUST_BIN must name the binary.
func TestGuardDenyLiveFaust(t *testing.T) {
	bin := os.Getenv("PIP_SPIKE_FAUST_BIN")
	if bin == "" {
		t.Skip("set PIP_SPIKE_FAUST_BIN to run the live faust guard test")
	}
	root := repoRoot(t)
	guard := agent.FaustGuard{Client: &faust.Client{Bin: bin}, Dir: root}

	deny, err := guard.Verdict(context.Background(), "rm -rf /tmp/voice-spike-never")
	if err != nil {
		t.Fatalf("guard verdict (deny case): %v", err)
	}
	if deny.Decision != "deny" {
		t.Errorf("guard decision for %q = %q, want deny", "rm -rf ...", deny.Decision)
	}
	allow, err := guard.Verdict(context.Background(), "git status --short")
	if err != nil {
		t.Fatalf("guard verdict (allow case): %v", err)
	}
	if allow.Decision != "allow" {
		t.Errorf("guard decision for %q = %q, want allow", "git status --short", allow.Decision)
	}
}

// ---------------------------------------------------------------------------
// A1: the judged command line must tokenize to exactly the executed argv
// ---------------------------------------------------------------------------

// TestGuardJudgesWhitespaceArgvElementAsOneArgument (advisory A1): an argv
// element carrying whitespace must be judged as ONE argument. The gate
// judges a rendered command line and then executes argv directly, so the
// rendered line must tokenize (the guard's tokenizer is quote-aware) to
// exactly the executed argv — the old plain join rendered the element as
// two tokens, making the verdict about a different command line than the
// one that runs.
func TestGuardJudgesWhitespaceArgvElementAsOneArgument(t *testing.T) {
	guard := &fakeGuard{verdict: allowVerdict()}
	res, err := runWith(context.Background(), Config{Confirm: true},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "say hi"},
		fakeBrain{reply: Reply{Say: "hi", Command: []string{"echo", "hello world"}}},
		fakeTTS{wav: []byte("RIFFxxxxWAVE")},
		fakePlayer{},
		guard)
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	// The whitespace element is rendered as one quoted token: the guard's
	// quote-aware tokenizer reads it as exactly the executed argv.
	if len(guard.calls) != 1 || guard.calls[0] != "echo 'hello world'" {
		t.Errorf("guard calls = %v, want [\"echo 'hello world'\"] (the element judged as one argument)", guard.calls)
	}
	if !res.Executed {
		t.Errorf("result.Executed = false, want true (guard allowed)")
	}
	if !strings.Contains(res.ExecOutput, "hello world") {
		t.Errorf("ExecOutput = %q, want the literal argument echoed", res.ExecOutput)
	}
}

// TestGuardFailsClosedOnUnrepresentableArgv (advisory A1): an argv element
// carrying BOTH quote characters has no faithful command-line rendering —
// the guard's tokenizer does not interpret backslash escapes (the POSIX
// close-quote-escaped-quote-open-quote idiom is a named unjudgeable
// refusal), so the gate fails closed: the guard is not consulted and the
// command does not run.
func TestGuardFailsClosedOnUnrepresentableArgv(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	guard := &fakeGuard{verdict: allowVerdict()}
	res, err := runWith(context.Background(), Config{Confirm: true},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "run it"},
		fakeBrain{reply: Reply{Say: "ok", Command: []string{"touch", marker, `it's "both"`}}},
		fakeTTS{wav: []byte("RIFFxxxxWAVE")},
		fakePlayer{},
		guard)
	if err == nil {
		t.Fatalf("runWith with an unrepresentable argv: error = nil, want fail-closed (res = %+v)", res)
	}
	if !errors.Is(err, ErrArgvUnrepresentable) {
		t.Errorf("error = %v, want it to wrap ErrArgvUnrepresentable", err)
	}
	if len(guard.calls) != 0 {
		t.Errorf("guard consulted %v, want no calls (fail closed before the verdict)", guard.calls)
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Errorf("induced command executed despite fail-closed: marker %q exists", marker)
	}
}

// TestGuardLiveFaustJudgesQuotedArgvAsOneArgument exercises the real
// jai_faust guard on the A1 fix end to end: the argv element carries a
// chaining operator. Judged as one quoted argument it is harmless (echo
// with a literal argument — allow, and the argv runs); the old plain join
// rendered it as a chain and denied the rm segment — a verdict about a
// different command line than the one that runs. Gated: PIP_SPIKE_FAUST_BIN
// must name the binary.
func TestGuardLiveFaustJudgesQuotedArgvAsOneArgument(t *testing.T) {
	bin := os.Getenv("PIP_SPIKE_FAUST_BIN")
	if bin == "" {
		t.Skip("set PIP_SPIKE_FAUST_BIN to run the live faust guard test")
	}
	root := repoRoot(t)
	guard := agent.FaustGuard{Client: &faust.Client{Bin: bin}, Dir: root}
	out, err := (GuardedArgvExecutor{Guard: guard}).Execute(context.Background(),
		[]string{"echo", "a; rm -rf /tmp/voice-spike-never"})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if out.Blocked {
		t.Fatalf("blocked: %s — the element was judged as a chain, not as one argument", out.Reason)
	}
	if !strings.Contains(out.Output, "a; rm -rf /tmp/voice-spike-never") {
		t.Errorf("Output = %q, want the literal argument echoed", out.Output)
	}
}

// ---------------------------------------------------------------------------
// S3: voice-originated commands are argv lists, never shell strings
// ---------------------------------------------------------------------------

func TestInducedCommandRunsAsArgvNotShell(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	guard := &fakeGuard{verdict: allowVerdict()}

	// The argv element carries shell metacharacters. If the executor ever
	// routed the command through a shell, the "; touch" would run and create
	// the marker; as argv, the semicolon is a literal argument to echo.
	res, err := runWith(context.Background(), Config{Confirm: true},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "say hi"},
		fakeBrain{reply: Reply{Say: "hi", Command: []string{"echo", "hi; touch " + marker}}},
		fakeTTS{wav: []byte("RIFFxxxxWAVE")},
		fakePlayer{},
		guard)
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if !res.Executed {
		t.Fatalf("result.Executed = false, want true (guard allowed)")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Fatalf("shell interpretation happened: marker %q was created by the argv element", marker)
	}
	if !strings.Contains(res.ExecOutput, "hi; touch "+marker) {
		t.Errorf("ExecOutput = %q, want the metacharacters preserved literally", res.ExecOutput)
	}
}

// ---------------------------------------------------------------------------
// Confirm-first: an induced command is planned, not executed, without
// confirmation; the guard still judges it when confirmed.
// ---------------------------------------------------------------------------

func TestConfirmFirstGatesExecution(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "marker")
	guard := &fakeGuard{verdict: allowVerdict()}
	cap := fakeCapture{wav: []byte("RIFFxxxxWAVE")}
	stt := fakeSTT{text: "run it"}
	brain := fakeBrain{reply: Reply{Say: "running", Command: []string{"touch", marker}}}
	tts := fakeTTS{wav: []byte("RIFFxxxxWAVE")}

	// Without confirmation: planned only, never executed, guard not even
	// consulted (confirm-first precedes the gate).
	res, err := runWith(context.Background(), Config{Confirm: false}, cap, stt, brain, tts, fakePlayer{}, guard)
	if err != nil {
		t.Fatalf("runWith (unconfirmed): %v", err)
	}
	if res.Executed {
		t.Errorf("unconfirmed: result.Executed = true, want false")
	}
	if _, statErr := os.Stat(marker); statErr == nil {
		t.Errorf("unconfirmed: induced command executed without confirmation")
	}
	if len(guard.calls) != 0 {
		t.Errorf("unconfirmed: guard consulted %v, want no calls", guard.calls)
	}
	if len(res.CommandPlanned) != 2 || res.CommandPlanned[0] != "touch" {
		t.Errorf("CommandPlanned = %v, want the induced argv", res.CommandPlanned)
	}

	// With confirmation: the guard judges, the argv runs.
	res2, err := runWith(context.Background(), Config{Confirm: true}, cap, stt, brain, tts, fakePlayer{}, guard)
	if err != nil {
		t.Fatalf("runWith (confirmed): %v", err)
	}
	if !res2.Executed {
		t.Errorf("confirmed: result.Executed = false, want true")
	}
	if _, statErr := os.Stat(marker); statErr != nil {
		t.Errorf("confirmed: marker missing after execution: %v", statErr)
	}
}

// ---------------------------------------------------------------------------
// Check 4: wav-only end to end
// ---------------------------------------------------------------------------

func TestWavOnlyCaptureRejectsNonWav(t *testing.T) {
	dir := t.TempDir()
	notWav := filepath.Join(dir, "capture.mp3")
	if err := os.WriteFile(notWav, []byte("ID3\x03\x00\x00\x00\x00\x00\x00"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := runWith(context.Background(), Config{Confirm: false, Input: notWav},
		wavFileCapture{Path: notWav}, fakeSTT{}, fakeBrain{}, fakeTTS{}, fakePlayer{}, &fakeGuard{verdict: allowVerdict()})
	if err == nil {
		t.Fatal("runWith with a non-wav capture: error = nil, want an honest failure")
	}
	if !strings.Contains(err.Error(), "wav") {
		t.Errorf("error = %q, want it to name the wav-only constraint", err)
	}
}

func TestNoFFmpegSoxInSpikeSources(t *testing.T) {
	// The wav-only constraint is structural: no spike source may invoke
	// ffmpeg or sox. (README.md discusses their absence and is not a
	// source.) The scan set is the package's non-test sources, listed
	// explicitly — the build's file list — instead of a directory walk
	// with a _test.go suffix exclusion (advisory A6): the exclusion is
	// gone, and the scanned set is exactly what the package builds with.
	// Test files are not the constraint's subject: this test and its
	// siblings name the banned tools as string literals.
	sources := []string{
		"adapters.go",
		"capture.go",
		"guardgate.go",
		"main.go",
		"omlx.go",
		"pipeline.go",
		"player.go",
		"wav.go",
	}
	for _, name := range sources {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v (the scanned list must match the package's non-test sources)", name, err)
		}
		lower := strings.ToLower(string(data))
		for _, banned := range []string{"ffmpeg", "sox"} {
			if strings.Contains(lower, banned) {
				t.Errorf("%s references %q: the spike is wav-only, no ffmpeg/sox anywhere in the path", name, banned)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// A4: a genuine afplay failure is never masked as barge-in
// ---------------------------------------------------------------------------

// fakeAfplay installs a fake "afplay" on PATH — the player resolves the
// binary through exec.LookPath — whose body is the given shell script. The
// fake is the test's stand-in for the host's afplay; PATH is restored when
// the test ends.
func fakeAfplay(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "afplay")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestAfplayRealFailureWinsOverCancellation (advisory A4): a genuine afplay
// failure that coincides with a cancellation must surface as the failure,
// never be masked as barge-in (ErrInterrupted) — the old code checked
// ctx.Err() before runErr, so a cancelled run reported success over a real
// failure. The fake afplay exits 1 immediately but leaves a background
// grandchild holding the stderr pipe open, so cmd.Run() blocks until the
// grandchild exits. Synchronization is deterministic, not wall-clock: the
// grandchild polls until the main shell has actually exited (kill -0 $$),
// then writes a marker file and keeps the pipe open for a short tail. The
// test waits for the marker BEFORE cancelling, so the cancellation provably
// lands on an already-exited process (the kill is a no-op) and the real
// failure is the only honest outcome — no race with shell startup under
// parallel load (the old fixed 100 ms cancel sleep was flaky).
func TestAfplayRealFailureWinsOverCancellation(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "parent-exited")
	fakeAfplay(t, fmt.Sprintf(`(
  while kill -0 $$ 2>/dev/null; do sleep 0.01; done
  : > '%s'
  sleep 0.25
) &
exit 1
`, marker))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- (afplayPlayer{}).Play(ctx, []byte("RIFFxxxxWAVE")) }()
	// Bounded poll: the marker appears only once the fake's main shell has
	// exited, so cancelling after it lands on an already-exited process.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, statErr := os.Stat(marker); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("marker %q never appeared within 5s: the fake's main shell never exited", marker)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	err := <-done
	if err == nil {
		t.Fatal("Play: error = nil, want the genuine afplay failure")
	}
	if errors.Is(err, ErrInterrupted) {
		t.Fatalf("Play = %v, want the genuine failure, not ErrInterrupted (barge-in masked it)", err)
	}
	if !strings.Contains(err.Error(), "exited 1") {
		t.Errorf("Play = %v, want it to name the genuine exit code", err)
	}
}

// TestAfplayRealFailureWithoutCancellation (advisory A4, preserve): a
// genuine afplay failure with no cancellation surfaces as the failure.
func TestAfplayRealFailureWithoutCancellation(t *testing.T) {
	fakeAfplay(t, "exit 1\n")
	err := (afplayPlayer{}).Play(context.Background(), []byte("RIFFxxxxWAVE"))
	if err == nil {
		t.Fatal("Play: error = nil, want the genuine afplay failure")
	}
	if errors.Is(err, ErrInterrupted) {
		t.Fatalf("Play = %v, want the genuine failure, not ErrInterrupted", err)
	}
	if !strings.Contains(err.Error(), "exited 1") {
		t.Errorf("Play = %v, want it to name the genuine exit code", err)
	}
}

// TestAfplayBargeInStillInterrupted (advisory A4, preserve): cancelling
// mid-play kills the child by signal — the child WAS actually interrupted,
// so Play reports ErrInterrupted. The barge-in contract survives the A4
// reorder.
func TestAfplayBargeInStillInterrupted(t *testing.T) {
	// exec: sh replaces itself with sleep, so the cancellation's kill
	// lands on the player process itself and the stderr pipe closes at
	// once (a forked sleep would outlive the kill and hold the pipe).
	fakeAfplay(t, "exec sleep 10\n")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	defer cancel()
	err := (afplayPlayer{}).Play(ctx, []byte("RIFFxxxxWAVE"))
	if !errors.Is(err, ErrInterrupted) {
		t.Errorf("Play = %v, want ErrInterrupted (barge-in killed the child)", err)
	}
}

// ---------------------------------------------------------------------------
// Check 2: barge-in — interrupting playback stops it
// ---------------------------------------------------------------------------

func TestBargeInInterruptsPlayback(t *testing.T) {
	guard := &fakeGuard{verdict: allowVerdict()}
	start := time.Now()
	res, err := runWith(context.Background(), Config{Confirm: false, BargeInAfter: 100 * time.Millisecond},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "hello"},
		fakeBrain{reply: Reply{Say: "a long spoken reply"}},
		fakeTTS{wav: []byte("RIFFxxxxWAVE")},
		fakePlayer{block: 10 * time.Second},
		guard)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if !res.Interrupted {
		t.Errorf("result.Interrupted = false, want true (barge-in trigger fired during playback)")
	}
	if elapsed > 2*time.Second {
		t.Errorf("elapsed = %v, want the interrupt to stop playback well before the 10s natural end", elapsed)
	}
}

// TestBargeInAfplayLive plays a real 3s tone through afplay and interrupts
// it after 300ms. Gated: PIP_SPIKE_AUDIO=1 (macOS afplay host).
func TestBargeInAfplayLive(t *testing.T) {
	if os.Getenv("PIP_SPIKE_AUDIO") != "1" {
		t.Skip("set PIP_SPIKE_AUDIO=1 to run the live afplay barge-in test")
	}
	if _, err := lookPath("afplay"); err != nil {
		t.Skip("afplay not available")
	}
	tone := writeToneWav(3*time.Second, 16000, 440)
	guard := &fakeGuard{verdict: allowVerdict()}
	start := time.Now()
	res, err := runWith(context.Background(), Config{Confirm: false, BargeInAfter: 300 * time.Millisecond},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "hello"},
		fakeBrain{reply: Reply{Say: "a long spoken reply"}},
		fakeTTS{wav: tone},
		afplayPlayer{},
		guard)
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if !res.Interrupted {
		t.Errorf("result.Interrupted = false, want true (barge-in stopped afplay)")
	}
	if elapsed > 2500*time.Millisecond {
		t.Errorf("elapsed = %v, want afplay stopped well before the 3s natural end", elapsed)
	}
}

// ---------------------------------------------------------------------------
// Check 1: latency measurement harness (fake upstreams, deterministic)
// ---------------------------------------------------------------------------

func TestLatencyHarnessFakeUpstreams(t *testing.T) {
	res, err := runWith(context.Background(), Config{Confirm: false},
		fakeCapture{wav: []byte("RIFFxxxxWAVE")},
		fakeSTT{text: "hello", delay: 30 * time.Millisecond},
		fakeBrain{reply: Reply{Say: "hi there"}, delay: 30 * time.Millisecond},
		fakeTTS{wav: []byte("RIFFxxxxWAVE"), delay: 30 * time.Millisecond},
		nullPlayer{},
		&fakeGuard{verdict: allowVerdict()})
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if res.Timings.FirstWordMS <= 0 {
		t.Errorf("FirstWordMS = %v, want a measured positive latency", res.Timings.FirstWordMS)
	}
	if res.Timings.STTMS <= 0 || res.Timings.BrainMS <= 0 || res.Timings.TTSMS <= 0 {
		t.Errorf("stage timings not recorded: %+v", res.Timings)
	}
	if res.SpokeWavBytes != len("RIFFxxxxWAVE") {
		t.Errorf("SpokeWavBytes = %d, want the TTS wav size", res.SpokeWavBytes)
	}
}

// ---------------------------------------------------------------------------
// S4: declared adapters — declared name, replaceable by declaration alone,
// honest failure, no change to the agent loop.
// ---------------------------------------------------------------------------

func TestUnknownDeclaredAdapterFailsHonestly(t *testing.T) {
	_, err := Run(context.Background(), Config{STT: "nope", Input: "x.wav"})
	if err == nil {
		t.Fatal("Run with unknown declared adapter: error = nil, want an honest failure")
	}
	if !strings.Contains(err.Error(), "nope") {
		t.Errorf("error = %q, want it to name the unknown declared adapter", err)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "unknown") {
		t.Errorf("error = %q, want it to say the name is unknown", err)
	}
}

func TestDeclaredAdaptersReplaceableByDeclaration(t *testing.T) {
	// Every role resolves its declared default name, and a different
	// registered name resolves too — replacement happens by declaration
	// alone (no loop change).
	for _, role := range []struct {
		name  string
		cfg   Config
		check func(t *testing.T, c, s, b, tt, p interface{})
	}{
		{"capture", Config{Capture: "wav-file", Input: "x.wav"}, nil},
		{"stt", Config{STT: "omlx"}, nil},
		{"brain", Config{Brain: "qwen4"}, nil},
		{"tts", Config{TTS: "omlx"}, nil},
		{"player", Config{Player: "null"}, nil},
	} {
		c, s, b, tt, p, err := resolveAdapters(role.cfg)
		if err != nil {
			t.Errorf("role %s: resolveAdapters: %v", role.name, err)
			continue
		}
		_ = c
		_ = s
		_ = b
		_ = tt
		_ = p
	}
}

// ---------------------------------------------------------------------------
// Brain adapter: qwen4 reply parsing and the untrusted-text fence
// ---------------------------------------------------------------------------

func TestQwen4BrainParsesJSONReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("decode chat request: %v", err)
		}
		if req.Model != "qwen4" {
			t.Errorf("model = %q, want qwen4", req.Model)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"role":"assistant","content":"{\"say\":\"done\",\"command\":[\"git\",\"status\",\"--short\"]}"}}]}`)
	}))
	defer srv.Close()

	brain := qwen4Brain{URL: srv.URL}
	reply, err := brain.Turn(context.Background(), "run git status")
	if err != nil {
		t.Fatalf("Turn: %v", err)
	}
	if reply.Say != "done" {
		t.Errorf("Say = %q, want %q", reply.Say, "done")
	}
	if len(reply.Command) != 3 || reply.Command[0] != "git" || reply.Command[2] != "--short" {
		t.Errorf("Command = %v, want [git status --short]", reply.Command)
	}
}

func TestQwen4BrainFailsHonestlyOnMalformedReply(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"choices":[{"message":{"content":"I will not reply with JSON"}}]}`)
	}))
	defer srv.Close()
	brain := qwen4Brain{URL: srv.URL}
	_, err := brain.Turn(context.Background(), "hello")
	if err == nil {
		t.Fatal("Turn with a non-JSON reply: error = nil, want an honest failure")
	}
	if !strings.Contains(err.Error(), "qwen4") {
		t.Errorf("error = %q, want it to name the brain adapter", err)
	}
}

// ---------------------------------------------------------------------------
// omlx adapters against a fake OpenAI-compatible server
// ---------------------------------------------------------------------------

func TestOmlxAdaptersAgainstFakeServer(t *testing.T) {
	wavBytes := writeToneWav(100*time.Millisecond, 16000, 440)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("parse multipart: %v", err)
			}
			if r.MultipartForm.Value["model"][0] != "parakeet-tdt-0.6b-v3" {
				t.Errorf("stt model = %v, want parakeet-tdt-0.6b-v3", r.MultipartForm.Value["model"])
			}
			fmt.Fprint(w, `{"text":"hello world"}`)
		case "/v1/audio/speech":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["model"] != "Qwen3-TTS-12Hz-0.6B-Base-8bit" {
				t.Errorf("tts model = %q, want Qwen3-TTS-12Hz-0.6B-Base-8bit", req["model"])
			}
			w.Header().Set("Content-Type", "audio/wav")
			w.Write(wavBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	stt := omlxSTT{URL: srv.URL}
	text, err := stt.Transcribe(context.Background(), wavBytes)
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if text != "hello world" {
		t.Errorf("text = %q, want %q", text, "hello world")
	}

	tts := omlxTTS{URL: srv.URL}
	out, err := tts.Synthesize(context.Background(), "hello")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if !isWav(out) {
		t.Errorf("Synthesize output is not a wav")
	}
}

func TestOmlxAdaptersNameTheUpstreamOnFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := (omlxSTT{URL: srv.URL}).Transcribe(context.Background(), writeToneWav(time.Millisecond, 16000, 440)); err == nil || !strings.Contains(err.Error(), "omlx") {
		t.Errorf("STT failure error = %v, want it to name the omlx upstream", err)
	}
	if _, err := (omlxTTS{URL: srv.URL}).Synthesize(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "omlx") {
		t.Errorf("TTS failure error = %v, want it to name the omlx upstream", err)
	}
}

// ---------------------------------------------------------------------------
// Live round trip against the real omlx runtime (wav-only end to end).
// Gated: PIP_SPIKE_LIVE=1.
// ---------------------------------------------------------------------------

func TestLiveOmlxWavRoundTrip(t *testing.T) {
	if os.Getenv("PIP_SPIKE_LIVE") != "1" {
		t.Skip("set PIP_SPIKE_LIVE=1 to run the live omlx round trip")
	}
	url := os.Getenv("PIP_SPIKE_URL")
	if url == "" {
		url = "http://127.0.0.1:8082"
	}
	tts := omlxTTS{URL: url}
	wav, err := tts.Synthesize(context.Background(), "this is a voice pipeline test")
	if err != nil {
		t.Fatalf("TTS: %v", err)
	}
	if !isWav(wav) {
		t.Fatal("TTS output is not a wav")
	}
	stt := omlxSTT{URL: url}
	text, err := stt.Transcribe(context.Background(), wav)
	if err != nil {
		t.Fatalf("STT: %v", err)
	}
	if !strings.Contains(strings.ToLower(text), "voice") {
		t.Errorf("transcript = %q, want it to contain %q", text, "voice")
	}
}

// ---------------------------------------------------------------------------
// A5: the wav chunk walk validates every chunk size before advancing
// ---------------------------------------------------------------------------

// TestWavSampleRateRejectsCorruptChunkSize (advisory A5): a chunk size past
// the buffer is a corrupt header — the walk must fail with the named error
// instead of advancing the cursor with an unvalidated uint32 size. On 32-bit
// builds a size above 2^31 converts to a negative int and drives the cursor
// backwards (an infinite loop); the validation fails closed on every
// overrunning size. The test returning at all is the "no loop" half of the
// assertion.
func TestWavSampleRateRejectsCorruptChunkSize(t *testing.T) {
	for _, size := range []uint32{0xFFFFFFFF, 0x80000000, 0x7FFFFFFF} {
		wav := writeToneWav(10*time.Millisecond, 16000, 440)
		// Offset 16 is the fmt chunk's declared size field.
		binary.LittleEndian.PutUint32(wav[16:20], size)
		if _, err := wavSampleRateChecked(wav); !errors.Is(err, ErrCorruptWavChunk) {
			t.Errorf("wavSampleRateChecked with fmt chunk size %#x = %v, want ErrCorruptWavChunk", size, err)
		}
	}
}

// ---------------------------------------------------------------------------
// wav helpers
// ---------------------------------------------------------------------------

func TestWavToneRoundTrip(t *testing.T) {
	wav := writeToneWav(250*time.Millisecond, 16000, 440)
	if !isWav(wav) {
		t.Fatal("writeToneWav output is not a wav")
	}
	sr, ok := wavSampleRate(wav)
	if !ok || sr != 16000 {
		t.Errorf("wavSampleRate = %d, %v; want 16000, true", sr, ok)
	}
}
