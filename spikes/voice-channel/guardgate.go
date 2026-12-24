package main

// The guard gate: the spike's PEP for voice-induced commands. It reuses
// the production wiring — internal/agent.FaustGuard over internal/faust.Client
// (`jai_faust guard --stage pre-tool`) — never a reimplementation. The
// difference from the loop's GatedExecutor is the execution shape: a
// voice-originated command is an argv list executed without a shell (S3),
// so the gate judges the joined command line and then executes the argv
// directly.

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

// GuardedArgvExecutor is the gate in front of every voice-induced command:
// one deterministic faust verdict per command line, then argv execution
// without a shell. A deny verdict blocks execution (a verdict, not an
// error); any guard failure fails closed — the command does not run.
type GuardedArgvExecutor struct {
	Guard agent.Guard
}

// Execute implements the gate. argv is the induced command as an argv list
// (never a shell string); the guard judges the joined command line.
func (g GuardedArgvExecutor) Execute(ctx context.Context, argv []string) (ExecOutcome, error) {
	if g.Guard == nil {
		return ExecOutcome{}, errf("voice-channel: guard: nil guard")
	}
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return ExecOutcome{}, errf("voice-channel: induced command: empty argv")
	}
	cmdline := strings.Join(argv, " ")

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
