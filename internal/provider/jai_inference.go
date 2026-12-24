package provider

// JaiInferenceProvider is the transport adapter for the default declared
// connector "jai_inference" (feature odd/tasks/pip-jai-inference.md, T1):
// it speaks jai-inference's public omlx-client CLI surface —
// `omlx-client chat --envelope <prompt>`, which per
// providers/omlx/README.md (§chat) emits one `{model, text, usage}` object
// (implying --no-stream) and exits 0 on success, 1 on any error. PIP
// consumes only that documented public surface — never the proxy's private
// internals, never invented flags.
//
// Honesty (S3): a missing or failing omlx-client is an error naming the
// transport — never a silent fallback to another provider, never a fake
// success. The loop surfaces it as a loop failure (exit 2).
//
// One inference call per provider operation: Plan asks for the ordered
// steps, Act asks for one step's observation. The binary path is
// injectable (Bin, the internal/faust Client pattern); empty resolves
// "omlx-client" from PATH at call time, so tests run offline against a
// fake binary with no network and no real server.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

const (
	// maxReplyBytes bounds how much of one omlx-client reply PIP ingests
	// into memory: the documented envelope is a single small
	// {model, text, usage} JSON object, so 1 MiB is a generous ceiling.
	// A reply beyond the bound fails the run with a named error instead of
	// growing PIP without bound (R3-UNBOUNDED-CHILD-STDOUT /
	// R4-unbounded-envelope-buffer).
	maxReplyBytes = 1 << 20

	// omlxCallTimeout bounds one omlx-client invocation when the caller's
	// context carries no deadline of its own: a single non-streaming chat
	// completion against the local OMLX server; a call still running after
	// this long is a hung transport and fails honestly (exit 2)
	// (R4-omlx-no-deadline).
	omlxCallTimeout = 2 * time.Minute

	// maxEnvelopePreviewBytes bounds how much of a malformed reply the
	// diagnostic echoes — enough to recognize the shape, small enough to
	// keep the error readable. The cut is rune-aware so the preview never
	// contains invalid UTF-8 (R2-MAGIC-120-BYTE-CUT).
	maxEnvelopePreviewBytes = 120
)

// JaiInferenceProvider adapts the omlx-client CLI to agent.Provider.
type JaiInferenceProvider struct {
	// Bin is the omlx-client binary path. Empty resolves "omlx-client"
	// from PATH at call time.
	Bin string
	// callTimeout bounds one invocation when the caller's context carries
	// no deadline of its own; zero means the package default
	// (omlxCallTimeout). Unexported: tests may shorten it, the CLI never
	// sets it.
	callTimeout time.Duration
}

// limitedBuffer is a bytes.Buffer that ingests at most limit bytes: it
// bounds the child's stdout the way io.LimitReader bounds a read, so a
// transport that streams an unbounded reply cannot grow PIP's memory.
// Writes beyond the limit are dropped and flagged; the caller turns the
// flag into an honest, named error.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int64
	over  bool
}

// Write implements io.Writer, ingesting at most limit bytes.
func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.over {
		return len(p), nil
	}
	room := l.limit - int64(l.buf.Len())
	if int64(len(p)) <= room {
		return l.buf.Write(p)
	}
	l.buf.Write(p[:room])
	l.over = true
	return len(p), nil
}

// Name implements agent.Provider.
func (p *JaiInferenceProvider) Name() string { return DefaultName }

// Plan implements agent.Provider: one inference call asking for the
// ordered plan steps; the reply's non-empty lines are the steps.
func (p *JaiInferenceProvider) Plan(ctx context.Context, prompt string, c agent.Contract) ([]string, error) {
	text, err := p.chat(ctx, planPrompt(prompt, c))
	if err != nil {
		return nil, err
	}
	steps := splitLines(text)
	if len(steps) == 0 {
		return nil, fmt.Errorf("jai_inference: plan: omlx-client reply carried no steps")
	}
	return steps, nil
}

// Act implements agent.Provider: one inference call per step; the reply
// text is the observation.
func (p *JaiInferenceProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	text, err := p.chat(ctx, actPrompt(prompt, step))
	if err != nil {
		return "", err
	}
	if text == "" {
		return "", fmt.Errorf("jai_inference: act %q: omlx-client reply was empty", step)
	}
	return text, nil
}

// chat runs one `omlx-client chat --envelope <prompt>` invocation and
// returns the reply text from the `{model, text, usage}` envelope. Every
// failure names the transport: a missing binary, a non-zero exit (the
// endpoint being unavailable), a cancelled or timed-out call, an over-bound
// reply, or a malformed reply.
func (p *JaiInferenceProvider) chat(ctx context.Context, prompt string) (string, error) {
	bin, err := p.binary()
	if err != nil {
		return "", err
	}
	// Bound the invocation: a caller deadline wins; otherwise apply the
	// package default so a hung omlx-client cannot pin the run forever.
	if _, ok := ctx.Deadline(); !ok {
		timeout := p.callTimeout
		if timeout == 0 {
			timeout = omlxCallTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, bin, "chat", "--envelope", prompt)
	var stdout limitedBuffer
	stdout.limit = maxReplyBytes
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		// Honesty rule: the failure names the transport even when the
		// cause is cancellation or the call deadline
		// (R3-CTX-ERROR-DOES-NAME-TRANSPORT) — never a bare ctx.Err().
		return "", fmt.Errorf("jai_inference: omlx-client chat: %w", ctx.Err())
	}
	if stdout.over {
		return "", fmt.Errorf("jai_inference: omlx-client chat: reply exceeded the %d-byte ingestion bound", maxReplyBytes)
	}
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		// The binary could not be started: a local condition.
		return "", fmt.Errorf("jai_inference: cannot run omlx-client binary %q: %w", bin, runErr)
	}
	if exitErr != nil {
		reason := strings.TrimSpace(stderr.String())
		if reason == "" {
			reason = "no stderr"
		}
		return "", fmt.Errorf("jai_inference: omlx-client chat failed (exit %d): %s", exitErr.ExitCode(), reason)
	}
	var env struct {
		Model string          `json:"model"`
		Text  string          `json:"text"`
		Usage json.RawMessage `json:"usage"`
	}
	if err := json.Unmarshal(stdout.buf.Bytes(), &env); err != nil {
		raw := stdout.buf.String()
		if len(raw) > maxEnvelopePreviewBytes {
			// Cut on a rune boundary so the preview never contains invalid
			// UTF-8 (R2-MAGIC-120-BYTE-CUT).
			cut := maxEnvelopePreviewBytes
			for cut > 0 && !utf8.RuneStart(raw[cut]) {
				cut--
			}
			raw = raw[:cut] + "…"
		}
		return "", fmt.Errorf("jai_inference: omlx-client chat: malformed envelope: %v (stdout: %q)", err, raw)
	}
	return strings.TrimSpace(env.Text), nil
}

// binary resolves the omlx-client binary path, failing with an error naming
// the transport when it cannot be found.
func (p *JaiInferenceProvider) binary() (string, error) {
	if p.Bin != "" {
		return p.Bin, nil
	}
	path, err := exec.LookPath("omlx-client")
	if err != nil {
		return "", fmt.Errorf("jai_inference: omlx-client transport unavailable: %w", err)
	}
	return path, nil
}

// planPrompt builds the Plan inference prompt: the contract context plus
// the task, asking for one ordered step per line.
func planPrompt(prompt string, c agent.Contract) string {
	var b strings.Builder
	b.WriteString(agent.SystemPrompt)
	b.WriteString("\n\nYou are PIP, a mini agent working over a repository contract.\n")
	fmt.Fprintf(&b, "Repo: %s\n", c.Name)
	if len(c.Tasks) > 0 {
		b.WriteString("Tasks:\n")
		for _, task := range c.Tasks {
			fmt.Fprintf(&b, "- %s\n", task)
		}
	}
	fmt.Fprintf(&b, "Task: %s\n", prompt)
	b.WriteString("Reply with the ordered plan steps, one step per line, no numbering and no commentary.")
	return b.String()
}

// actPrompt builds the Act inference prompt for one plan step.
func actPrompt(prompt, step string) string {
	var b strings.Builder
	b.WriteString(agent.SystemPrompt)
	b.WriteString("\n\nYou are PIP, a mini agent working over a repository contract.\n")
	fmt.Fprintf(&b, "Task: %s\n", prompt)
	fmt.Fprintf(&b, "Step: %s\n", step)
	b.WriteString("Reply with the observation for this step.")
	return b.String()
}

// splitLines splits the reply text into trimmed non-empty lines.
func splitLines(text string) []string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}
