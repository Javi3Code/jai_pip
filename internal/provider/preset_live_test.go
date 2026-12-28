package provider

// Opt-in live proof that the local machine preset's «User reflection»
// data block reaches the real transport prompt (odd/tasks/pip-pending-
// refinements.md, S5 / task T3). The offline prompt-composition contract is
// already pinned deterministically by preset_prompt_test.go against the
// fake omlx-client; this test closes the remaining gap: with a real
// preset instanced through the real store, the exact prompt the provider
// hands to `omlx-client chat --envelope` — as observed at the transport
// boundary — carries the delimited reflection block, and the reply comes
// from the real local model, never a fake.
//
// The test is opt-in: it skips cleanly unless PIP_PROVIDER_LIVE=1, so the
// normal suite never touches the real models, the network or machine
// state. On the machine that hosts the local omlx forwarder, run it with:
//
//	PIP_PROVIDER_LIVE=1 go test -count=1 -run TestLivePresetReflectionReachesTransportPrompt -v ./internal/provider/
//
// Strategy — honest simulation around the real transport: the provider
// executes `omlx-client chat --envelope <prompt>` (the exact argv pinned
// in jai_inference.go), resolving "omlx-client" from PATH because Bin is
// empty. This test builds a PATH shim directory in t.TempDir() placed
// before the real omlx-client: a tiny executable shim named omlx-client
// that records its argv (NUL-separated, one invocation per log) to a temp
// file and forwards execution to the real omlx-client binary, so the loop
// gets a real reply from the real local model. The provider then runs a
// Plan against a temp preset instanced through the real store (a notes
// field carrying a distinctive marker), and the recorded prompt is
// asserted: it carries the delimited «User reflection» block (exact
// markers per the provider code: preset.ReflectionMarkerOpen/Close) with
// the marker field, and the transport answered honestly — a non-empty
// observed model identity from the real reply envelope, never a fake.
//
// Real-binary resolution convention (documented):
//
//	PIP_OMLX_CLIENT_REAL — optional explicit path to the real omlx-client
//	                       binary. When unset, the real binary is resolved
//	                       with exec.LookPath BEFORE the shim directory is
//	                       prepended to PATH, so the shim never recurses
//	                       into itself.
//	PIP_LIVE_OMLX_URL    — optional omlx base URL forwarded to the shim as
//	                       OMLX_BASE_URL (the real binary's own override);
//	                       when unset the real binary uses its own config,
//	                       which defaults to the loopback forwarder on
//	                       127.0.0.1:8082.
//
// Timeout: generous by design — a cold local model load can exceed 60s
// (warm calls are ~sub-second), so every live inference call is bounded
// by 3 minutes and the failure surfaces the provider's honest named
// transport error, never a swallowed or retried one. A second bounded
// check runs the same transport with no preset declared and pins that no
// reflection block rides (the honest none state through the real path).
//
// Test-first nuance: the behavior under test (prompt composition) has no
// meaningful deterministic RED here — the offline preset_prompt_test.go
// suite already pins the composition against the fake transport, and this
// live test's RED phase is the skip itself (the default suite never runs
// it); the live run is the functional verification, observed honestly
// below and in the task report.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/preset"
)

// livePresetCallTimeout bounds one live inference call: cold local model
// loads can exceed 60s (warm ~sub-second), so 3 minutes is generous while
// still failing a genuinely hung transport honestly.
const livePresetCallTimeout = 3 * time.Minute

// liveShimScript is the PATH shim around the real omlx-client: it records
// its argv (NUL-separated — the prompt is multi-line, so line-based
// logging would corrupt it) to $PIP_LIVE_SHIM_LOG and forwards execution
// to the real binary via $PIP_OMLX_CLIENT_REAL, preserving stdio and the
// exit code, so the loop gets a real reply. One invocation per log file:
// the test points PIP_LIVE_SHIM_LOG at a fresh file per phase.
const liveShimScript = `#!/bin/sh
# opt-in live shim around the real omlx-client (internal/provider/preset_live_test.go).
printf '%s\0' "$@" > "$PIP_LIVE_SHIM_LOG"
exec "$PIP_OMLX_CLIENT_REAL" "$@"
`

// liveRealOmlxClient resolves the real omlx-client binary path: the
// PIP_OMLX_CLIENT_REAL override wins when set; otherwise the binary is
// resolved from PATH BEFORE the shim directory is prepended (the shim must
// never resolve to itself). A missing binary is an honest failure, never a
// silent skip of a requested live run.
func liveRealOmlxClient(t *testing.T) string {
	t.Helper()
	if v := os.Getenv("PIP_OMLX_CLIENT_REAL"); v != "" {
		if _, err := os.Stat(v); err != nil {
			t.Fatalf("PIP_OMLX_CLIENT_REAL=%q: %v", v, err)
		}
		return v
	}
	path, err := exec.LookPath("omlx-client")
	if err != nil {
		t.Fatalf("resolve the real omlx-client from PATH (set PIP_OMLX_CLIENT_REAL to override): %v", err)
	}
	return path
}

// livePrepareShim builds the shim directory, writes the shim named
// omlx-client, points the recording env and the real-binary override at
// it, and prepends the directory to PATH so the provider's PATH resolution
// (Bin empty) lands on the shim. It returns the log path the shim records
// the next invocation to.
func livePrepareShim(t *testing.T, realBin string) string {
	t.Helper()
	dir := t.TempDir()
	shim := filepath.Join(dir, "omlx-client")
	if err := os.WriteFile(shim, []byte(liveShimScript), 0o755); err != nil {
		t.Fatalf("write omlx-client shim: %v", err)
	}
	// The shim forwards to the real binary via this documented override —
	// exported here so the shim never recurses into the PATH-resolved
	// omlx-client (itself).
	t.Setenv("PIP_OMLX_CLIENT_REAL", realBin)
	logPath := filepath.Join(dir, "argv.log")
	t.Setenv("PIP_LIVE_SHIM_LOG", logPath)
	if url := os.Getenv("PIP_LIVE_OMLX_URL"); url != "" {
		// Forward the optional base-URL override to the real binary via its
		// own documented override (OMLX_BASE_URL).
		t.Setenv("OMLX_BASE_URL", url)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return logPath
}

// liveReadRecordedPrompt reads the shim's NUL-separated argv log and
// returns the prompt argument of the one recorded `chat --envelope`
// invocation, asserting the documented argv shape.
func liveReadRecordedPrompt(t *testing.T, logPath string) string {
	t.Helper()
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("read the shim argv log %s: %v", logPath, err)
	}
	args := strings.Split(string(data), "\x00")
	// Split keeps a trailing empty element for the final NUL; drop it.
	if len(args) > 0 && args[len(args)-1] == "" {
		args = args[:len(args)-1]
	}
	if len(args) != 3 || args[0] != "chat" || args[1] != "--envelope" {
		t.Fatalf("the shim recorded argv %q, want exactly [chat --envelope <prompt>]", args)
	}
	return args[2]
}

// TestLivePresetReflectionReachesTransportPrompt proves through the real
// transport boundary: with a machine preset instanced through the real
// store, the exact prompt the provider hands to the real omlx-client
// carries the delimited «User reflection» data block with the declared
// marker field, and the reply is the real model's — an observed model
// identity from the real envelope, never a fake. It skips cleanly unless
// PIP_PROVIDER_LIVE=1 — the normal suite never runs it.
func TestLivePresetReflectionReachesTransportPrompt(t *testing.T) {
	if os.Getenv("PIP_PROVIDER_LIVE") != "1" {
		t.Skip("set PIP_PROVIDER_LIVE=1 to run the opt-in live preset delivery proof against the real local omlx transport")
	}

	realBin := liveRealOmlxClient(t)
	logPath := livePrepareShim(t, realBin)

	// Instance a temp preset through the real store (the only honest way:
	// strict validation, atomic write) carrying a distinctive marker in the
	// notes field — unique per run, so the assertion can never pass on a
	// stale block from another run.
	marker := fmt.Sprintf("LIVE-REFLECTION-MARKER-%d", time.Now().UnixNano())
	presetPath := filepath.Join(t.TempDir(), "pip-preset.json")
	if err := preset.NewStore(presetPath).Save(preset.Preset{
		Version: preset.Version,
		User:    preset.User{Notes: marker},
	}); err != nil {
		t.Fatalf("instance preset: %v", err)
	}

	// Bin stays empty: the provider resolves "omlx-client" from PATH at
	// call time — the shim — proving the real delivery path end to end.
	p := &JaiInferenceProvider{PresetPath: presetPath}
	ctx, cancel := context.WithTimeout(t.Context(), livePresetCallTimeout)
	defer cancel()
	start := time.Now()
	steps, err := p.Plan(ctx, "Reply with the single step: say hello.", agent.Contract{
		Name:  "live-preset-probe",
		Tasks: []string{"probe the real transport"},
	})
	if err != nil {
		t.Fatalf("Plan against the real omlx transport (real binary %s): %v", realBin, err)
	}
	elapsed := time.Since(start).Round(time.Millisecond)

	// The real transport answered honestly: the provider observed a model
	// identity from the real reply envelope (empty would mean no reply
	// carried one — the shim fabricates nothing), and the plan came back
	// with real steps.
	if model := p.Model(); model == "" {
		t.Error("the live reply envelope carried no observed model identity — the transport did not answer with a real envelope")
	} else {
		t.Logf("observed model: %s (real transport, %s)", model, elapsed)
	}
	if len(steps) == 0 {
		t.Fatal("the live Plan returned no steps")
	}
	t.Logf("observed plan steps: %q", steps)

	// The recorded prompt — the exact prompt the provider handed to the
	// real omlx-client — carries the delimited «User reflection» block with
	// the marker field, between the exact markers the provider code uses.
	prompt := liveReadRecordedPrompt(t, logPath)
	openIdx := strings.Index(prompt, preset.ReflectionMarkerOpen)
	closeIdx := strings.Index(prompt, preset.ReflectionMarkerClose)
	if openIdx < 0 || closeIdx <= openIdx {
		t.Fatalf("the transport prompt carries no delimited reflection block (markers %q/%q):\n%s", preset.ReflectionMarkerOpen, preset.ReflectionMarkerClose, prompt)
	}
	section := prompt[openIdx+len(preset.ReflectionMarkerOpen) : closeIdx]
	if !strings.Contains(section, "notes: "+marker) {
		t.Errorf("the reflection block does not carry the marker notes field %q:\n%s", marker, section)
	}
	if !strings.Contains(prompt, "User reflection (owner-declared machine preset") {
		t.Errorf("the reflection block is not labelled:\n%s", prompt)
	}
	t.Logf("reflection block delivered through the real transport (%s)", elapsed)

	// Second bounded check — the honest none state through the real path:
	// with no preset declared, the recorded prompt carries no reflection
	// block at all (byte-identical prompt composition, proven live).
	noPresetLog := filepath.Join(t.TempDir(), "argv.log")
	t.Setenv("PIP_LIVE_SHIM_LOG", noPresetLog)
	p2 := &JaiInferenceProvider{}
	ctx2, cancel2 := context.WithTimeout(t.Context(), livePresetCallTimeout)
	defer cancel2()
	if _, err := p2.Plan(ctx2, "Reply with the single step: say hello.", agent.Contract{Name: "live-preset-probe"}); err != nil {
		t.Fatalf("Plan without a preset against the real omlx transport: %v", err)
	}
	prompt2 := liveReadRecordedPrompt(t, noPresetLog)
	if strings.Contains(prompt2, "USER_REFLECTION") {
		t.Errorf("a run without a preset carries a reflection block through the real transport:\n%s", prompt2)
	}
	t.Log("no-preset run: no reflection block rode the real transport prompt")
}
