package config_test

// Durable regression probes from the independent verification wave of the
// config-flow hardening (parent-approved follow-up; single surface: this
// file). Each probe pins behavior the verifier observed on the delivered
// code: grant-retry exhaustion honesty, bounded I/O drain against an
// orphaned pipe holder, timeout errors naming the configured bound, and the
// grant-retry boundary at the failure-class level.
//
// These are regression pins on already-verified behavior — no RED is
// expected (the behaviors exist); non-vacuity is demonstrated by
// TestProbeNonVacuityGrantCountSanity during authoring (a deliberately wrong
// call-count expectation fails against the real 3-attempt implementation).
//
// Timing discipline: probes use only short injected CallTimeout bounds and
// stub scripts whose hanging children are killed at the deadline; the one
// orphaned background child (probe 2) self-terminates within its 15s sleep.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/config"
	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// writeStub writes an executable stub script in a fresh temp directory and
// returns its absolute path. Scratch stays in the system temp directory
// (t.TempDir, removed in teardown).
func writeStub(t *testing.T, script string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "stub.sh")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub script: %v", err)
	}
	return bin
}

// countCallsPrefix counts the recorded calls whose line starts with prefix.
func countCallsPrefix(calls []string, prefix string) int {
	n := 0
	for _, call := range calls {
		if strings.HasPrefix(call, prefix) {
			n++
		}
	}
	return n
}

// TestProbeGrantRetryExhaustionIsHonest pins the grant-retry exhaustion
// semantics: a `grant --propose` that always returns the envelope's
// retryable transient failure is retried exactly GrantProposeAttempts (3)
// times — immediately, with no sleep delay — and then fails honestly: the
// exhaustion error names the failure, the attempt count ("after 3 attempts")
// and the owner's direct propose command; no proposal path is reported; and
// `grant --allow` never appears in the call log.
func TestProbeGrantRetryExhaustionIsHonest(t *testing.T) {
	f, client := fausttest.New(t)
	repo := goRepo(t) // go.mod → verification.checks → checks/declared
	// Every grant invocation serves the same retryable transient failure.
	f.Set(t, "grant", fausttest.RetryableFailureDoc("grant --propose", 4), 4)

	var out, errBuf strings.Builder
	start := time.Now()
	res, err := config.Run(context.Background(), config.Options{Repo: repo, Client: client, Stdout: &out, Stderr: &errBuf})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Run succeeded on an always-retryable grant failure; want an honest exhaustion failure")
	}

	msg := err.Error()
	for _, want := range []string{
		"grant --propose checks/declared",
		"transient failure",
		"no proposal was recorded after 3 attempts",
		`jai_faust grant --propose checks/declared --requested-by pip --context "pip config flow"`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the exhaustion error does not name %q:\n%s", want, msg)
		}
	}

	calls := f.Calls(t)
	if n := countCallsPrefix(calls, "grant "); n != 3 {
		t.Errorf("grant calls = %d, want exactly 3 (the bounded retry budget): %v", n, calls)
	}
	joined := strings.Join(calls, "\n")
	if strings.Contains(joined, "--allow") {
		t.Errorf("PIP ran grant --allow — the propose-only boundary is broken; faust calls:\n%s", joined)
	}
	if res.ProposalsPath != "" {
		t.Errorf("ProposalsPath = %q, want empty: no proposal was recorded", res.ProposalsPath)
	}
	if len(res.ProposedCaps) != 1 || res.ProposedCaps[0] != "checks/declared" {
		t.Errorf("ProposedCaps = %v, want [checks/declared]", res.ProposedCaps)
	}
	// No sleep delay: the retries are immediate (a backoff-sleep design
	// would add ≥1s per retry, ≥2s total; a plain 3-call run completes in
	// a fraction of a second even with stub first-exec launch latency).
	if elapsed >= 2500*time.Millisecond {
		t.Errorf("grant retries took %s — retries must be immediate (no sleep delay)", elapsed)
	}
}

// TestProbeOrphanPipeHolderIsBounded pins the bounded I/O drain: a fake
// faust that exits 0 while an orphaned background child holds stdout open
// must not pin the flow past the injected per-call deadline. Without the
// WaitDelay bound the call blocks for the orphan's full lifetime (15s); with
// it the flow fails at the deadline (~1s) with the honest timeout error
// naming the bound — well under the orphan lifetime — and writes no manifest
// (no fake success).
func TestProbeOrphanPipeHolderIsBounded(t *testing.T) {
	repo := goRepo(t)
	bin := writeStub(t, `#!/bin/sh
# exit 0 immediately; an orphaned background child holds stdout open
sleep 15 &
exit 0
`)
	client := &faust.Client{Bin: bin}
	var out, errBuf strings.Builder
	start := time.Now()
	_, err := config.Run(context.Background(), config.Options{
		Repo: repo, Client: client, CallTimeout: 1 * time.Second, Stdout: &out, Stderr: &errBuf,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Run succeeded against an orphan-pipe-holding faust; want an honest timeout failure")
	}
	msg := err.Error()
	if !strings.Contains(msg, "timed out after 1s") {
		t.Errorf("the failure is not the honest timeout error naming the bound (1s):\n%s", msg)
	}
	// Bounded near the deadline, well under the orphan's 15s lifetime: a
	// leaked Wait would take the full 15s. The 1s budget leaves a wide
	// margin over the stub's first-exec launch latency, so the orphan
	// always exists before the deadline fires.
	if elapsed >= 4*time.Second {
		t.Errorf("Run took %s — the call was bounded by the orphan's lifetime (15s), not the 1s deadline", elapsed)
	}
	if _, statErr := os.Stat(filepath.Join(repo, config.ManifestFileName)); statErr == nil {
		t.Errorf("a manifest was written on the failed propose path — fake success")
	}
}

// TestProbeTimeoutErrorNamesTheBound pins the timeout error's honesty: a
// hanging faust call fails with the error naming the configured bound
// exactly (150ms) — never a bare ctx.Err() and never a fake success.
func TestProbeTimeoutErrorNamesTheBound(t *testing.T) {
	repo := goRepo(t)
	bin := writeStub(t, "#!/bin/sh\n# hangs past any bound\nsleep 30\n")
	client := &faust.Client{Bin: bin}
	var out, errBuf strings.Builder
	start := time.Now()
	_, err := config.Run(context.Background(), config.Options{
		Repo: repo, Client: client, CallTimeout: 150 * time.Millisecond, Stdout: &out, Stderr: &errBuf,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Run succeeded against a hanging faust; want an honest timeout failure")
	}
	msg := err.Error()
	if !strings.Contains(msg, "jai_faust call timed out after 150ms") {
		t.Errorf("the timeout error does not name the configured bound (150ms):\n%s", msg)
	}
	if elapsed >= 5*time.Second {
		t.Errorf("Run took %s — the deadline did not bound the flow", elapsed)
	}
}

// TestProbeGrantTimeoutIsNotRetried pins the grant-retry boundary at the
// failure-class level: a grant call that times out is a local condition with
// no faust envelope — it is NEVER retried. Exactly one grant call, and the
// failure honestly names the grant step and the bound.
func TestProbeGrantTimeoutIsNotRetried(t *testing.T) {
	repo := goRepo(t)
	logPath := filepath.Join(t.TempDir(), "calls.log")
	bin := writeStub(t, `#!/bin/sh
# hang on grant; serve valid envelopes for the reads and validate so the
# flow reaches the grant step
printf '%s\n' "$*" >> "`+logPath+`"
case "$1" in
grant)
	sleep 30
	;;
validate)
	cat <<'EOF'
{"schema":"faust/v1","command":"validate","ok":true,"data":{"valid":true},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}
EOF
	;;
*)
	cat <<'EOF'
{"schema":"faust/v1","command":"read","ok":true,"data":{},"warnings":[],"error":null,"meta":{"exit_code":0},"next":[]}
EOF
	;;
esac
exit 0
`)
	// The 1s budget leaves a wide margin over the stub's first-exec launch
	// latency, so the reads and validate serve their envelopes quickly even
	// on a loaded machine; the grant call hangs past any bound.
	client := &faust.Client{Bin: bin}
	var out, errBuf strings.Builder
	start := time.Now()
	res, err := config.Run(context.Background(), config.Options{
		Repo: repo, Client: client, CallTimeout: 1 * time.Second, Stdout: &out, Stderr: &errBuf,
	})
	elapsed := time.Since(start)
	if err == nil {
		t.Fatalf("Run succeeded against a hanging grant call; want an honest timeout failure")
	}

	msg := err.Error()
	for _, want := range []string{"grant --propose checks/declared", "timed out after 1s"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the failure does not name %q:\n%s", want, msg)
		}
	}

	// The flow reached the grant step (manifest written, validate served),
	// then hung exactly once on grant — never retried.
	if _, statErr := os.Stat(filepath.Join(repo, config.ManifestFileName)); statErr != nil {
		t.Errorf("the flow never reached the grant step (manifest missing): %v", statErr)
	}
	data, readErr := os.ReadFile(logPath)
	if readErr != nil {
		t.Fatalf("read stub call log: %v", readErr)
	}
	log := string(data)
	if n := countCallsPrefix(strings.Split(strings.TrimRight(log, "\n"), "\n"), "grant "); n != 1 {
		t.Errorf("grant calls = %d, want exactly 1 (a timed-out grant is a local condition, never retried):\n%s", n, log)
	}
	if strings.Contains(log, "--allow") {
		t.Errorf("PIP ran grant --allow — the propose-only boundary is broken; stub calls:\n%s", log)
	}
	if res.ProposalsPath != "" {
		t.Errorf("ProposalsPath = %q, want empty: no proposal was recorded", res.ProposalsPath)
	}
	if elapsed >= 6*time.Second {
		t.Errorf("Run took %s — the deadline did not bound the flow", elapsed)
	}
}
