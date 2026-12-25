package main

// The guard gate: the spike's PEP for voice-induced commands. It reuses
// the production wiring — internal/agent.FaustGuard over internal/faust.Client
// (`jai_faust guard --stage pre-tool`) — never a reimplementation. The
// difference from the loop's GatedExecutor is the execution shape: a
// voice-originated command is an argv list executed without a shell (S3),
// so the gate renders the argv into a command line the guard's tokenizer
// reads as exactly that argv (advisory A1), judges the rendered line, and
// then executes the argv directly.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust"
)

// agentFaustGuard builds the production guard wiring: FaustGuard over a
// faust.Client for the declared binary, judging against the declared repo.
func agentFaustGuard(cfg Config) agent.Guard {
	if cfg.Repo == "" {
		cfg.Repo = "."
	}
	return agent.FaustGuard{Client: &faust.Client{Bin: cfg.FaustBin}, Dir: cfg.Repo}
}

// ExecOutcome is the fate of one induced command: blocked by the guard, or
// executed as argv with its output and exit code. GuardMS and ExecMS carry
// the measured stage latencies.
type ExecOutcome struct {
	Blocked  bool
	Reason   string
	Output   string
	ExitCode int
	GuardMS  float64
	ExecMS   float64
}

// ErrArgvUnrepresentable is the named error for an induced argv that has no
// faithful command-line rendering for the guard: an element carrying both
// quote characters. The gate fails closed — the guard is not consulted and
// the command does not run.
var ErrArgvUnrepresentable = errors.New("induced argv cannot be represented faithfully for the guard")

// isGuardSafeArg reports whether a can appear in a judged command line
// without changing how the guard's tokenizer reads it: every byte must be
// unambiguous to that tokenizer (no whitespace, quotes, shell operators,
// redirection, glob, or expansion characters). Anything else is quoted — or
// fails closed when no faithful rendering exists.
func isGuardSafeArg(a string) bool {
	for i := 0; i < len(a); i++ {
		c := a[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		case c == '.', c == '_', c == '-', c == '/':
		default:
			return false
		}
	}
	return true
}

// renderArgvElementForGuard renders one argv element as a single command-
// line token the guard's tokenizer reads as exactly that element. An
// element carrying both quote characters has no faithful rendering and
// fails closed with ErrArgvUnrepresentable.
func renderArgvElementForGuard(a string) (string, error) {
	if isGuardSafeArg(a) {
		return a, nil
	}
	switch {
	case !strings.Contains(a, "'"):
		// Single quotes: every byte inside the run is literal to the
		// guard's tokenizer, whitespace included — one token.
		return "'" + a + "'", nil
	case !strings.Contains(a, "\""):
		// The element carries a single quote, so the run opens with
		// double quotes: the single quote inside is literal.
		return "\"" + a + "\"", nil
	default:
		return "", errf("%w: element %q carries both quote characters and the guard's tokenizer does not interpret backslash escapes (the POSIX '\\'' idiom is a named unjudgeable refusal), so no faithful rendering exists", ErrArgvUnrepresentable, a)
	}
}

// renderArgvForGuard renders argv as one command line the jai_faust guard's
// tokenizer reads as exactly argv (advisory A1): the gate judges this line
// and then executes argv directly, so the judged line must tokenize to the
// executed argv. A plain strings.Join(argv, " ") does not: an element
// carrying whitespace (or a shell operator) tokenizes as several tokens,
// making the verdict about a different command line than the one that runs.
//
// The guard's tokenizer (jai_faust internal/guard tokenizeCommandLine) is
// lexical, not a shell parser: whitespace outside quotes separates tokens;
// a single- or double-quoted run is part of one token; backslash escapes are
// NOT interpreted — a `\"` or `\'` inside a quoted run is a named
// fail-closed refusal (unjudgeable_escaped_quote). Each element is
// therefore rendered as-is only when every byte is unambiguous to that
// tokenizer; otherwise it is wrapped in single quotes — or double quotes
// when the element itself contains a single quote. An element carrying BOTH
// quote characters has no faithful rendering: the argv fails closed with
// ErrArgvUnrepresentable and the command never runs.
func renderArgvForGuard(argv []string) (string, error) {
	parts := make([]string, len(argv))
	for i, a := range argv {
		p, err := renderArgvElementForGuard(a)
		if err != nil {
			return "", err
		}
		parts[i] = p
	}
	return strings.Join(parts, " "), nil
}

// GuardedArgvExecutor is the gate in front of every voice-induced command:
// one deterministic faust verdict per command line, then argv execution
// without a shell. A deny verdict blocks execution (a verdict, not an
// error); any guard failure fails closed — the command does not run.
type GuardedArgvExecutor struct {
	Guard agent.Guard
}

// Execute implements the gate. argv is the induced command as an argv list
// (never a shell string); the guard judges the rendered command line — each
// element quoted so the judged line tokenizes to exactly the executed argv
// (advisory A1). An argv with no faithful rendering fails closed with
// ErrArgvUnrepresentable: the guard is not consulted and the command does
// not run.
func (g GuardedArgvExecutor) Execute(ctx context.Context, argv []string) (ExecOutcome, error) {
	if g.Guard == nil {
		return ExecOutcome{}, errf("voice-channel: guard: nil guard")
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return ExecOutcome{}, errf("voice-channel: induced command: empty argv")
	}
	cmdline, err := renderArgvForGuard(argv)
	if err != nil {
		return ExecOutcome{}, err
	}

	start := time.Now()
	verdict, err := g.Guard.Verdict(ctx, cmdline)
	out := ExecOutcome{GuardMS: msSince(start)}
	if err != nil {
		// Fail closed: a guard failure is never an allow.
		return ExecOutcome{}, errf("voice-channel: guard fail closed for %q: %w", cmdline, err)
	}
	if verdict.Decision != "allow" {
		reason := verdict.Reason()
		if reason == "" {
			reason = fmt.Sprintf("decision %q", verdict.Decision)
		}
		out.Blocked = true
		out.Reason = reason
		return out, nil
	}

	// Allow: execute the argv list directly — no shell, no expansion
	// (S3: voice-originated commands are argv lists, never shell strings).
	start = time.Now()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	runErr := cmd.Run()
	out.ExecMS = msSince(start)
	out.Output = output.String()
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			out.ExitCode = exitErr.ExitCode()
			// The command ran (it was allowed) and failed on its own:
			// reported honestly, not a block.
			return out, nil
		}
		return ExecOutcome{}, errf("voice-channel: induced command %q could not run: %v", cmdline, runErr)
	}
	return out, nil
}
