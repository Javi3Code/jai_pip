package sandboxmcp

// Tests for the jai_sandbox CLI boundary client.
//
// Hermetic: the fake jai-sandbox CLI is a shell script written into a temp
// dir that emits exactly the documented CLI contract — stdout carries ONLY
// one JSON result document, exit 0 = the boundary answered (the guest exit
// code is INSIDE the JSON), exit 1 = denied {"isError":true,"denied"},
// exit 2 = usage {"isError":true,"denied":"usage: ..."} — so no test
// requires the real jai-sandbox binary, msb, or the network.
//
// Coverage (odd/tasks/pip-synergy-refresh S3): the fail-closed mapping of
// the CLI contract (success / guest-exit-is-data / denied verdict / usage
// error / malformed stdout / empty stdout / abnormal exit / timeout), the
// argv construction (exec [--timeout-ms N] [--image IMG] -- <argv...>,
// NEVER --allow — deny-by-default egress, no client-supplied policy; the
// owner-declared image rides as --image <IMG> after --timeout-ms and
// before the --mount pairs, validated fail closed before any spawn), the honest
// binary resolution (Bin → PIP_SANDBOX_BIN → PATH jai-sandbox; absent
// binary = named error naming the retired MCP surface), and reaping.
// The real-boundary test SKIPS CLEANLY when the binary or msb is absent,
// exactly like the jai_sandbox integration gate.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeCLIModeEnv selects the fake CLI's behavior mode.
const fakeCLIModeEnv = "SANDBOXCLI_TEST_MODE"

// fakeCLICaptureEnv names the file the fake CLI writes its raw argv to, so
// tests can assert the exact invocation (exec [--timeout-ms N] -- argv...,
// no --allow, no policy flag).
const fakeCLICaptureEnv = "SANDBOXCLI_TEST_CAPTURE"

// fakeCLIPidEnv names the file the fake CLI writes its pid to, so a test
// can assert the client reaped it (no zombie) after a failed session.
const fakeCLIPidEnv = "SANDBOXCLI_TEST_SERVER_PID"

// fakeCLIChildPidEnv names the file the fake CLI's timeout-mode CHILD
// writes its pid to, so a test can prove the timeout kills the CLI's WHOLE
// process group: the spawned child is dead after the session dies (no
// orphan holds the result pipes or keeps running).
const fakeCLIChildPidEnv = "SANDBOXCLI_TEST_CHILD_PID"

// fakeCLI writes the fake jai-sandbox CLI script into a fresh temp dir and
// wires the mode/capture/pid env vars. It returns the script path (usable
// as Client.Bin or as a PATH binary) and the capture path.
func fakeCLI(t *testing.T, mode string) (bin, capture string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "jai-sandbox")
	script := `#!/bin/sh
if [ -n "$` + fakeCLICaptureEnv + `" ]; then printf '%s\n' "$@" > "$` + fakeCLICaptureEnv + `"; fi
if [ -n "$` + fakeCLIPidEnv + `" ]; then printf '%s' "$$" > "$` + fakeCLIPidEnv + `"; fi
case "$` + fakeCLIModeEnv + `" in
success) printf '%s\n' '{"exitCode":0,"signal":null,"stdout":"hi\n","stderr":""}'; exit 0 ;;
exitcode-data) printf '%s\n' '{"exitCode":3,"signal":null,"stdout":"three\n","stderr":""}'; exit 0 ;;
deny) printf '%s\n' '{"isError":true,"denied":"egress policy denied the spawn"}'; exit 1 ;;
usage) printf '%s\n' '{"isError":true,"denied":"usage: unknown flag --policy"}'; printf '%s\n' 'usage: unknown flag --policy' >&2; exit 2 ;;
malformed) printf '%s\n' 'this is not JSON'; exit 0 ;;
empty) exit 0 ;;
abnormal) printf '%s\n' '{"exitCode":0,"signal":null,"stdout":"hi\n","stderr":""}'; exit 3 ;;
iserror-at-zero) printf '%s\n' '{"isError":true,"denied":"weird deny at exit 0"}'; exit 0 ;;
timeout) ( sleep 60 ) & cp=$!; if [ -n "$` + fakeCLIChildPidEnv + `" ]; then printf '%s' "$cp" > "$` + fakeCLIChildPidEnv + `"; fi; sleep 60 ;;
mount-denied) printf '%s\n' '{"isError":true,"denied":"usage: --mount requires JAI_SANDBOX_MOUNT_ROOTS to include the mount source"}'; printf '%s\n' 'usage: --mount requires JAI_SANDBOX_MOUNT_ROOTS to include the mount source' >&2; exit 2 ;;
*) printf '%s\n' 'fake cli: unknown mode' >&2; exit 2 ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake CLI script: %v", err)
	}
	capture = filepath.Join(dir, "args.txt")
	t.Setenv(fakeCLIModeEnv, mode)
	t.Setenv(fakeCLICaptureEnv, capture)
	return bin, capture
}

// readCapture reads the fake CLI's captured argv (one argument per line).
func readCapture(t *testing.T, capture string) []string {
	t.Helper()
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured argv: %v", err)
	}
	return strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
}

// TestExecSuccessMapping pins the success mapping of the CLI contract:
// exit 0 with the complete success document {exitCode, signal, stdout,
// stderr} is a success outcome, and the invocation is the documented argv
// shape — exec -- <argv...>, timeoutMs omitted when unset, NEVER --allow
// (deny-by-default egress: no egress flag, no client-supplied policy).
func TestExecSuccessMapping(t *testing.T) {
	bin, capture := fakeCLI(t, "success")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err != nil {
		t.Fatalf("Exec: unexpected error: %v", err)
	}
	if outcome.Kind != KindSuccess {
		t.Fatalf("outcome kind = %v, want success (denied=%q err=%v)", outcome.Kind, outcome.Denied, outcome.Err)
	}
	if outcome.Result == nil {
		t.Fatal("success outcome carries no result")
	}
	if outcome.Result.ExitCode == nil || *outcome.Result.ExitCode != 0 {
		t.Errorf("exitCode = %v, want 0", outcome.Result.ExitCode)
	}
	if outcome.Result.Stdout != "hi\n" {
		t.Errorf("stdout = %q, want %q", outcome.Result.Stdout, "hi\n")
	}

	args := readCapture(t, capture)
	want := []string{"exec", "--", "echo", "hi"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v", args, want)
	}
	for _, a := range args {
		if a == "--allow" {
			t.Errorf("argv carries --allow: the client must never supply an egress policy (deny-by-default): %v", args)
		}
		if strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
			t.Errorf("argv carries a policy surface (bypass): %v", args)
		}
	}
}

// TestExecTimeoutFlagSent pins the optional guest timeout: when timeoutMs
// is set it rides as --timeout-ms N BEFORE the `--` terminator.
func TestExecTimeoutFlagSent(t *testing.T) {
	bin, capture := fakeCLI(t, "success")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	if _, err := c.Exec(context.Background(), []string{"echo", "hi"}, 1500); err != nil {
		t.Fatalf("Exec: unexpected error: %v", err)
	}
	args := readCapture(t, capture)
	idx := -1
	for i, a := range args {
		if a == "--" {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Fatalf("argv carries no `--` terminator: %v", args)
	}
	if idx != 3 || args[1] != "--timeout-ms" || args[2] != "1500" {
		t.Errorf("argv = %v, want [exec --timeout-ms 1500 -- echo hi]", args)
	}
}

// TestExecOptionsMountsRendered pins the mount rendering (S2): each mount
// rides as its own `--mount <src>:<dst>[:ro]` flag+value pair between the
// optional --timeout-ms and the `--` terminator, in order, and NEVER
// --allow (deny-by-default egress — a mount is a filesystem surface, never
// an egress-policy surface).
func TestExecOptionsMountsRendered(t *testing.T) {
	bin, capture := fakeCLI(t, "success")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}
	opts := ExecOptions{Mounts: []Mount{
		{Src: "/host/repo", Dst: "/work", ReadOnly: true},
		{Src: "/host/tools", Dst: "/tools"},
	}}
	outcome, err := c.ExecWithOptions(context.Background(), []string{"sh", "-c", "echo hi"}, 1500, opts)
	if err != nil {
		t.Fatalf("ExecWithOptions: unexpected error: %v", err)
	}
	if outcome.Kind != KindSuccess {
		t.Fatalf("outcome kind = %v, want success", outcome.Kind)
	}
	args := readCapture(t, capture)
	want := []string{"exec", "--timeout-ms", "1500",
		"--mount", "/host/repo:/work:ro",
		"--mount", "/host/tools:/tools",
		"--", "sh", "-c", "echo hi"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v", args, want)
	}
	for _, a := range args {
		if a == "--allow" || strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
			t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
		}
	}
}

// TestExecOptionsZeroValueByteIdentical pins the PRESERVE rule of the
// options seam: the zero ExecOptions renders exactly the plain argv —
// byte-identical to Exec without options (exec [--timeout-ms N] -- argv).
func TestExecOptionsZeroValueByteIdentical(t *testing.T) {
	bin, capture := fakeCLI(t, "success")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}
	if _, err := c.ExecWithOptions(context.Background(), []string{"echo", "hi"}, 0, ExecOptions{}); err != nil {
		t.Fatalf("ExecWithOptions: unexpected error: %v", err)
	}
	args := readCapture(t, capture)
	want := []string{"exec", "--", "echo", "hi"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("argv = %v, want %v (zero options must be byte-identical to the plain exec)", args, want)
	}
}

// TestExecOptionsImageRendered pins the image rendering (S2): the
// owner-declared image rides as the `--image <IMG>` flag+value pair AFTER
// the optional --timeout-ms and BEFORE the --mount pairs and the `--`
// terminator — deterministically, once, and NEVER --allow (deny-by-default
// egress: an image is a guest-environment surface, never an egress-policy
// surface). The unset image (empty) renders no --image at all: the argv
// stays byte-identical to the plain invocation (the CLI default image
// applies).
func TestExecOptionsImageRendered(t *testing.T) {
	cases := []struct {
		name      string
		timeoutMs int
		opts      ExecOptions
		want      []string
	}{
		{
			name:      "image alone, no timeout",
			timeoutMs: 0,
			opts:      ExecOptions{Image: "golang:1.27"},
			want:      []string{"exec", "--image", "golang:1.27", "--", "sh", "-c", "echo hi"},
		},
		{
			name:      "image with tag and digest-free reference",
			timeoutMs: 0,
			opts:      ExecOptions{Image: "golang:1.27-alpine"},
			want:      []string{"exec", "--image", "golang:1.27-alpine", "--", "sh", "-c", "echo hi"},
		},
		{
			name:      "image rides after --timeout-ms and before the --mount pairs",
			timeoutMs: 1500,
			opts: ExecOptions{
				Image: "golang:1.27",
				Mounts: []Mount{
					{Src: "/host/repo", Dst: "/work", ReadOnly: true},
					{Src: "/host/tools", Dst: "/tools"},
				},
			},
			want: []string{"exec", "--timeout-ms", "1500", "--image", "golang:1.27",
				"--mount", "/host/repo:/work:ro",
				"--mount", "/host/tools:/tools",
				"--", "sh", "-c", "echo hi"},
		},
		{
			name:      "unset image renders no --image (byte-identical to the plain argv)",
			timeoutMs: 1500,
			opts:      ExecOptions{Mounts: []Mount{{Src: "/host/repo", Dst: "/work", ReadOnly: true}}},
			want:      []string{"exec", "--timeout-ms", "1500", "--mount", "/host/repo:/work:ro", "--", "sh", "-c", "echo hi"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, capture := fakeCLI(t, "success")
			c := &Client{Bin: bin, Timeout: 15 * time.Second}
			outcome, err := c.ExecWithOptions(context.Background(), []string{"sh", "-c", "echo hi"}, tc.timeoutMs, tc.opts)
			if err != nil {
				t.Fatalf("ExecWithOptions: unexpected error: %v", err)
			}
			if outcome.Kind != KindSuccess {
				t.Fatalf("outcome kind = %v, want success", outcome.Kind)
			}
			args := readCapture(t, capture)
			if strings.Join(args, "\x00") != strings.Join(tc.want, "\x00") {
				t.Errorf("argv = %v, want %v", args, tc.want)
			}
			imageCount := 0
			for _, a := range args {
				if a == "--allow" || strings.HasPrefix(a, "--allow=") || a == "--policy" || strings.HasPrefix(a, "--policy=") {
					t.Errorf("argv carries an egress-policy surface (bypass): %v", args)
				}
				if a == "--image" || strings.HasPrefix(a, "--image=") {
					imageCount++
				}
			}
			wantImage := 0
			if tc.opts.Image != "" {
				wantImage = 1
			}
			if imageCount != wantImage {
				t.Errorf("argv carries %d --image occurrences, want %d: %v", imageCount, wantImage, args)
			}
		})
	}
}

// TestExecImageValidationFailsClosed pins the image validation (S2): an
// invalid image — carrying whitespace, control characters, or a leading '-'
// (a leading '-' would let the value be parsed as a CLI flag — an image is
// data, never a flag) — fails closed with the named ErrImageInvalid BEFORE
// any spawn: the fake CLI is never invoked (no captured argv), the exec
// does not run rather than guess.
func TestExecImageValidationFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		image string
	}{
		{"leading dash", "--allow"},
		{"leading dash flag form", "--image=golang:1.27"},
		{"leading minus", "-x"},
		{"inner space", "golang:1.27 extra"},
		{"leading space", " golang:1.27"},
		{"trailing tab", "golang:1.27\t"},
		{"newline inside", "golang\n:1.27"},
		{"NUL inside", "golang\x00:1.27"},
		{"DEL control char", "golang:1.27\x7f"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, capture := fakeCLI(t, "success") // would answer fine; must never be reached
			c := &Client{Bin: bin, Timeout: 15 * time.Second}
			outcome, err := c.ExecWithOptions(context.Background(), []string{"echo", "hi"}, 0, ExecOptions{Image: tc.image})
			if err == nil {
				t.Fatal("invalid image returned no error")
			}
			if outcome.Kind != KindError {
				t.Errorf("outcome kind = %v, want error", outcome.Kind)
			}
			if !errors.Is(err, ErrImageInvalid) {
				t.Errorf("error does not wrap ErrImageInvalid: %v", err)
			}
			if _, statErr := os.Stat(capture); statErr == nil {
				t.Error("the CLI was spawned despite the invalid image")
			}
		})
	}
}

// TestExecMountValidationFailsClosed pins the mount validation: a mount
// with a relative or empty src/dst, or carrying whitespace, control
// characters or a colon (ambiguous inside the single `src:dst[:ro]` argv
// element), fails closed with the named ErrMountInvalid BEFORE any spawn.
func TestExecMountValidationFailsClosed(t *testing.T) {
	cases := []struct {
		name  string
		mount Mount
	}{
		{"empty src", Mount{Src: "", Dst: "/work"}},
		{"empty dst", Mount{Src: "/host/repo", Dst: ""}},
		{"relative src", Mount{Src: "repo", Dst: "/work"}},
		{"relative dst", Mount{Src: "/host/repo", Dst: "work"}},
		{"src whitespace", Mount{Src: "/ho st", Dst: "/work"}},
		{"dst whitespace", Mount{Src: "/host/repo", Dst: "/wo rk"}},
		{"src colon", Mount{Src: "/ho:st", Dst: "/work"}},
		{"dst colon", Mount{Src: "/host/repo", Dst: "/wo:rk"}},
		{"src control char", Mount{Src: "/ho\nst", Dst: "/work"}},
		{"dst control char", Mount{Src: "/host/repo", Dst: "/wo\t/rk"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin, capture := fakeCLI(t, "success") // would answer fine; must never be reached
			c := &Client{Bin: bin, Timeout: 15 * time.Second}
			outcome, err := c.ExecWithOptions(context.Background(), []string{"echo", "hi"}, 0, ExecOptions{Mounts: []Mount{tc.mount}})
			if err == nil {
				t.Fatal("invalid mount returned no error")
			}
			if outcome.Kind != KindError {
				t.Errorf("outcome kind = %v, want error", outcome.Kind)
			}
			if !errors.Is(err, ErrMountInvalid) {
				t.Errorf("error does not wrap ErrMountInvalid: %v", err)
			}
			if _, statErr := os.Stat(capture); statErr == nil {
				t.Error("the CLI was spawned despite the invalid mount")
			}
		})
	}
}

// TestExecUsageErrorSurfacesMountRootsDenial pins the honest surfacing of a
// CLI mount denial (exit 2 usage): the CLI denial text names the owner
// action (JAI_SANDBOX_MOUNT_ROOTS) and surfaces verbatim in the error —
// never hidden, never a fallback.
func TestExecUsageErrorSurfacesMountRootsDenial(t *testing.T) {
	bin, _ := fakeCLI(t, "mount-denied")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}
	outcome, err := c.ExecWithOptions(context.Background(), []string{"sh", "-c", "echo hi"}, 0,
		ExecOptions{Mounts: []Mount{{Src: "/host/repo", Dst: "/work", ReadOnly: true}}})
	if err == nil {
		t.Fatal("mount denial returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	for _, want := range []string{"usage", "JAI_SANDBOX_MOUNT_ROOTS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q: %v", want, err)
		}
	}
}

// TestExecDeniedMapping pins the denied mapping of the CLI contract: exit 1
// with {"isError":true,"denied":"..."} is a denied verdict — never a
// success, and not an error either (a verdict, like the faust guard deny).
func TestExecDeniedMapping(t *testing.T) {
	bin, _ := fakeCLI(t, "deny")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"wget", "https://example.com"}, 0)
	if err != nil {
		t.Fatalf("Exec: a deny verdict is not an error: %v", err)
	}
	if outcome.Kind != KindDenied {
		t.Fatalf("outcome kind = %v, want denied (err=%v)", outcome.Kind, outcome.Err)
	}
	if outcome.Denied != "egress policy denied the spawn" {
		t.Errorf("denied reason = %q", outcome.Denied)
	}
	if outcome.Result != nil {
		t.Errorf("denied outcome carries a result: %+v", outcome.Result)
	}
}

// TestExecUsageErrorIsError pins the usage mapping: exit 2 (usage/invalid
// input — the client built a bad invocation, e.g. an unknown flag) is an
// error outcome, never a success.
func TestExecUsageErrorIsError(t *testing.T) {
	bin, _ := fakeCLI(t, "usage")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("usage error outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if outcome.Result != nil {
		t.Errorf("error outcome carries a result: %+v", outcome.Result)
	}
	if !strings.Contains(err.Error(), "usage") {
		t.Errorf("error does not name the usage condition: %v", err)
	}
}

// TestExecMalformedStdout pins the malformed-stdout mapping: exit 0 with a
// stdout that is not the complete success document is an error outcome —
// never a success (the consumer rule: only a complete, well-formed JSON
// document may be trusted).
func TestExecMalformedStdout(t *testing.T) {
	bin, _ := fakeCLI(t, "malformed")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("malformed stdout outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecEmptyStdout pins the empty-stdout mapping: exit 0 with no stdout
// at all is an error outcome — never a success.
func TestExecEmptyStdout(t *testing.T) {
	bin, _ := fakeCLI(t, "empty")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("empty stdout outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecAbnormalExit pins the consumer fail-closed rule: a non-zero CLI
// exit is a failure even when stdout carried a well-formed success document
// — never a success.
func TestExecAbnormalExit(t *testing.T) {
	bin, _ := fakeCLI(t, "abnormal")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("abnormal exit outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if outcome.Result != nil {
		t.Errorf("error outcome carries a result: %+v", outcome.Result)
	}
}

// TestExecIsErrorAtExitZero pins the defensive mapping: a deny-shaped
// document at exit 0 is an unexpected shape — an error outcome, never a
// success and never a trusted verdict.
func TestExecIsErrorAtExitZero(t *testing.T) {
	bin, _ := fakeCLI(t, "iserror-at-zero")
	c := &Client{Bin: bin, Timeout: 15 * time.Second}

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("isError-at-exit-0 outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecTimeout pins the session timeout: a CLI that never answers fires
// the client timeout as an error outcome — never a success.
func TestExecTimeout(t *testing.T) {
	bin, _ := fakeCLI(t, "timeout")
	c := &Client{Bin: bin, Timeout: 300 * time.Millisecond}
	start := time.Now()
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("timeout outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("timeout took %v; the session timeout did not fire", elapsed)
	}
}

// TestExecEmptyCommandRejected pins the local validation: an empty command
// is refused honestly without spawning the CLI.
func TestExecEmptyCommandRejected(t *testing.T) {
	bin, capture := fakeCLI(t, "success") // would answer fine; must never be reached
	c := &Client{Bin: bin, Timeout: 15 * time.Second}
	outcome, err := c.Exec(context.Background(), nil, 0)
	if err == nil {
		t.Fatal("empty command returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if !strings.Contains(err.Error(), "command") {
		t.Errorf("error does not name the command condition: %v", err)
	}
	if _, statErr := os.Stat(capture); statErr == nil {
		t.Error("the CLI was spawned despite the empty command")
	}
}

// TestExecTimeoutKillsProcessGroup pins the orphan guarantee: the timeout
// kills the CLI's WHOLE process group — a child the CLI spawned is dead
// after the session dies (no orphan holds the result pipes or keeps
// running). Regression pin on verified behavior (test-first nuance: the
// process-group kill landed with the CLI adaptation and the verifier
// recommended this durable probe; there is no meaningful RED to run — the
// non-vacuity is pinned inside the test instead: the probe records the
// CHILD's pid ($! of the backgrounded subshell, NOT the CLI shell's own
// pid — POSIX keeps $$ as the invoking shell's pid inside a subshell), so
// a direct-child-only kill would leave the recorded pid alive and this
// test would fail.
func TestExecTimeoutKillsProcessGroup(t *testing.T) {
	bin, _ := fakeCLI(t, "timeout")
	cliPidFile := filepath.Join(t.TempDir(), "cli.pid")
	childPidFile := filepath.Join(t.TempDir(), "child.pid")
	t.Setenv(fakeCLIPidEnv, cliPidFile)
	t.Setenv(fakeCLIChildPidEnv, childPidFile)
	if _, err := (&Client{Bin: bin, Timeout: 300 * time.Millisecond}).
		Exec(context.Background(), []string{"echo", "hi"}, 0); err == nil {
		t.Fatal("timeout returned no error")
	}
	cliPid := waitServerPid(t, cliPidFile)
	pid := waitServerPid(t, childPidFile)
	if pid == cliPid {
		t.Fatal("recorded child pid equals the CLI shell pid: the probe would be vacuous")
	}
	time.Sleep(500 * time.Millisecond)
	p, _ := os.FindProcess(pid)
	if err := p.Signal(syscall.Signal(0)); err == nil {
		t.Errorf("CLI process group still alive after timeout (pid %d): orphan", pid)
	}
}

// TestBinaryResolution pins the flag→env→PATH resolution: the explicit Bin
// wins, then env PIP_SANDBOX_BIN, then PATH jai-sandbox (the binary the
// jai_sandbox repo builds from cmd/jai-sandbox — the MCP stdio surface was
// retired, so the retired server names are NOT resolution surfaces); with
// none available the failure is honest and names the resolution surface,
// the retired MCP seam and what the owner must do.
func TestBinaryResolution(t *testing.T) {
	t.Setenv(BinEnvVar, "/declared/pip-bin")

	if got, err := (&Client{Bin: "/flag/bin"}).binary(); err != nil || got != "/flag/bin" {
		t.Errorf("Bin = %q (err %v), want /flag/bin", got, err)
	}
	if got, err := (&Client{}).binary(); err != nil || got != "/declared/pip-bin" {
		t.Errorf("PIP env = %q (err %v), want /declared/pip-bin", got, err)
	}

	// PATH fallback: a jai-sandbox binary on PATH resolves (the client never
	// builds or vendors the CLI).
	dir := t.TempDir()
	bin := filepath.Join(dir, "jai-sandbox")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake PATH binary: %v", err)
	}
	t.Setenv(BinEnvVar, "")
	t.Setenv("PATH", dir)
	if got, err := (&Client{}).binary(); err != nil || got != bin {
		t.Errorf("PATH fallback = %q (err %v), want %q", got, err, bin)
	}

	// Nothing available: honest failure naming the resolution surface AND
	// the retired MCP seam with the owner action.
	t.Setenv("PATH", t.TempDir())
	_, err := (&Client{}).binary()
	if err == nil {
		t.Fatal("missing binary returned no error")
	}
	var binErr *BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error is not a *BinaryError: %T %v", err, err)
	}
	for _, want := range []string{BinEnvVar, "jai-sandbox", "MCP"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing-binary error does not name %q: %v", want, err)
		}
	}
}

// TestExecFailureReapsChild pins the reliability rule: every failing
// session reaps its child — no zombie left behind — and leaks no pipes (the
// client's fd table does not grow across repeated failed sessions). The
// fake CLI records its pid; after the failed session, Wait4 must report
// ECHILD (the client reaped it), never a zombie status.
func TestExecFailureReapsChild(t *testing.T) {
	modes := []string{"malformed", "empty", "usage", "abnormal", "iserror-at-zero", "timeout"}
	fdsBefore := openFDCount(t)
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			pidFile := filepath.Join(dir, "cli.pid")
			t.Setenv(fakeCLIPidEnv, pidFile)
			bin, _ := fakeCLI(t, mode)
			c := &Client{Bin: bin, Timeout: 300 * time.Millisecond}
			if _, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0); err == nil {
				t.Fatalf("mode %q: expected a failing session", mode)
			}
			pid := waitServerPid(t, pidFile)
			assertChildReaped(t, pid)
		})
	}
	if after := openFDCount(t); after-fdsBefore > 2 {
		t.Errorf("fd count grew from %d to %d across %d failed sessions: pipe leak", fdsBefore, after, len(modes))
	}
}

// waitServerPid reads the fake CLI's pid, polling until it appears.
func waitServerPid(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		raw, err := os.ReadFile(path)
		if err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil && pid > 0 {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake CLI never wrote its pid to %s: %v", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// assertChildReaped fails when the child is still a zombie (the client
// leaked it) and passes once Wait4 reports ECHILD — the client reaped it.
func assertChildReaped(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
		if err != nil {
			if errors.Is(err, syscall.ECHILD) {
				return // reaped by the client: no zombie, no leak
			}
			t.Fatalf("Wait4(%d): %v", pid, err)
		}
		if got != 0 {
			t.Fatalf("failed session left an unreaped child (pid %d): zombie leak", pid)
		}
		if time.Now().After(deadline) {
			t.Fatalf("child %d not reaped within 10s", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// openFDCount counts the test process's open file descriptors (the pipe
// leak check). It skips cleanly where /dev/fd is unavailable.
func openFDCount(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("fd leak check needs /dev/fd: %v", err)
	}
	return len(entries)
}

// TestRealBoundaryCLIExec is the exit proof against the real jai-sandbox
// CLI boundary (over msb). It SKIPS CLEANLY when PIP_SANDBOX_BIN (or msb on
// PATH) is absent — exactly like the jai_sandbox integration gate; a
// consumer skips cleanly when the boundary is absent, and PIP never fakes
// isolation.
func TestRealBoundaryCLIExec(t *testing.T) {
	bin := os.Getenv(BinEnvVar)
	if bin == "" {
		if p, err := exec.LookPath("jai-sandbox"); err == nil {
			bin = p
		}
	}
	if bin == "" {
		t.Skipf("set %s (or put jai-sandbox on PATH) to the built CLI binary to run the real-boundary test", BinEnvVar)
	}
	if _, err := exec.LookPath("msb"); err != nil {
		t.Skip("msb not on PATH: the real boundary requires the microsandbox CLI (v0.8.7)")
	}
	c := &Client{Bin: bin, Timeout: 5 * time.Minute}
	outcome, err := c.Exec(context.Background(), []string{"echo", "hello-from-sandbox"}, 30000)
	if err != nil {
		t.Fatalf("real-boundary exec failed: %v (kind %v, denied %q)", err, outcome.Kind, outcome.Denied)
	}
	if outcome.Kind != KindSuccess {
		t.Fatalf("outcome kind = %v, want success (denied %q)", outcome.Kind, outcome.Denied)
	}
	if outcome.Result.ExitCode == nil || *outcome.Result.ExitCode != 0 {
		t.Fatalf("exitCode = %v, want 0 (stderr %q)", outcome.Result.ExitCode, outcome.Result.Stderr)
	}
	if !strings.Contains(outcome.Result.Stdout, "hello-from-sandbox") {
		t.Errorf("stdout = %q, want it to carry hello-from-sandbox", outcome.Result.Stdout)
	}
}
