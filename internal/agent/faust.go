package agent

// Faust wiring (T2, spec S3 / roadmap PIP-03): the faust-backed
// ContractResolver, the guard gate in front of every command line PIP
// executes, and the gated loop path.
//
// The faust invariants that bind PIP (master skill §Faust contract
// consumption rules) hold here: reads never execute (the client only invokes
// show/session/plan/guard reads), there is no daemon (every call is one
// process invocation that exits), PIP never creates or auto-grants (nothing
// in this file writes grants; at most `grant --propose` for the owner, which
// PIP does not even invoke), and PIP never modifies, patches or forks
// jai_faust (the client only runs its public interfaces).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"

	"github.com/Javi3Code/jai_pip/internal/faust"
)

// FaustResolver is the ContractResolver backed by faust: it replaces
// StubResolver in the production wiring (the stub stays for tests and
// determinism). It reads the contract through the public interfaces:
//
//   - `show --json`    — contract identity (name, purpose) and declared commands;
//   - `session --json` — capabilities with the store-computed grant status;
//   - `plan --json`    — the declared context.tasks routes (the contract's tasks).
//
// Every read consumes the faust/v1 envelope and honors exit codes 0-5 via
// the typed errors of internal/faust.
type FaustResolver struct {
	Client *faust.Client
}

// Resolve implements ContractResolver.
func (r FaustResolver) Resolve(ctx context.Context, repoPath string) (Contract, error) {
	if r.Client == nil {
		return Contract{}, fmt.Errorf("faust resolver: nil client")
	}
	info, err := os.Stat(repoPath)
	if err != nil {
		return Contract{}, fmt.Errorf("repo %q: %w", repoPath, err)
	}
	if !info.IsDir() {
		return Contract{}, fmt.Errorf("repo %q: not a directory", repoPath)
	}

	showEnv, err := r.Client.Show(ctx, repoPath)
	if err != nil {
		return Contract{}, fmt.Errorf("faust show: %w", err)
	}
	var showData struct {
		Name     string `json:"name"`
		Short    string `json:"short"`
		Purpose  string `json:"purpose"`
		Commands map[string]struct {
			Cmd string `json:"cmd"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(showEnv.Data, &showData); err != nil {
		return Contract{}, fmt.Errorf("faust show data: %w", err)
	}

	sessEnv, err := r.Client.Session(ctx, repoPath)
	if err != nil {
		return Contract{}, fmt.Errorf("faust session: %w", err)
	}
	var sessData struct {
		Capabilities []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"capabilities"`
	}
	if err := json.Unmarshal(sessEnv.Data, &sessData); err != nil {
		return Contract{}, fmt.Errorf("faust session data: %w", err)
	}

	planEnv, err := r.Client.Plan(ctx, repoPath)
	if err != nil {
		return Contract{}, fmt.Errorf("faust plan: %w", err)
	}
	var planData struct {
		ContextRoutes []string `json:"context_routes"`
	}
	if err := json.Unmarshal(planEnv.Data, &planData); err != nil {
		return Contract{}, fmt.Errorf("faust plan data: %w", err)
	}

	name := showData.Name
	if name == "" {
		name = showData.Short
	}
	commands := make(map[string]string, len(showData.Commands))
	for cmdName, cmd := range showData.Commands {
		commands[cmdName] = cmd.Cmd
	}
	capabilities := make([]string, 0, len(sessData.Capabilities))
	for _, cap := range sessData.Capabilities {
		capabilities = append(capabilities, cap.ID+":"+cap.Status)
	}
	return Contract{
		RepoPath:     filepath.Clean(repoPath),
		Name:         name,
		Tasks:        planData.ContextRoutes,
		Purpose:      showData.Purpose,
		Capabilities: capabilities,
		Commands:     commands,
	}, nil
}

// Guard is the pre-tool decision gate: one command line in, one
// deterministic faust verdict out. Any error is a fail-closed signal — the
// gate denies; it never falls back to allow and never retries around the
// verdict.
type Guard interface {
	Verdict(ctx context.Context, cmdline string) (faust.GuardVerdict, error)
}

// FaustGuard adapts a faust.Client to Guard, judging command lines against
// the working repo's manifest via `jai_faust guard --stage pre-tool`.
type FaustGuard struct {
	Client *faust.Client
	Dir    string
}

// Verdict implements Guard.
func (g FaustGuard) Verdict(ctx context.Context, cmdline string) (faust.GuardVerdict, error) {
	if g.Client == nil {
		return faust.GuardVerdict{}, fmt.Errorf("faust guard: nil client")
	}
	return g.Client.GuardPreTool(ctx, g.Dir, cmdline)
}

// Executor is the seam through which the loop executes command lines. In
// production the loop's executor is a GatedExecutor, so every command line
// passes the faust guard gate before execution.
type Executor interface {
	Execute(ctx context.Context, cmdline string) (string, error)
}

// ShellExecutor executes a command line through the system shell in Dir.
type ShellExecutor struct {
	Dir string
}

// Execute implements Executor.
func (s ShellExecutor) Execute(ctx context.Context, cmdline string) (string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdline)
	cmd.Dir = s.Dir
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%q: %w", cmdline, err)
	}
	return out.String(), nil
}

// GatedExecutor is PIP's PEP: every command line passes
// `jai_faust guard --stage pre-tool` before execution, in one deterministic
// verdict. A deny verdict blocks execution; an allow verdict does not cage —
// the guard is a decision gate, not a sandbox. Any guard failure fails
// closed: the command does not run.
type GatedExecutor struct {
	Guard Guard
	Inner Executor
}

// Execute implements Executor: gate first, then the inner executor.
func (g GatedExecutor) Execute(ctx context.Context, cmdline string) (string, error) {
	if g.Guard == nil || g.Inner == nil {
		return "", fmt.Errorf("gated executor: nil guard or inner executor")
	}
	verdict, err := g.Guard.Verdict(ctx, cmdline)
	if err != nil {
		return "", fmt.Errorf("guard fail closed for %q: %w", cmdline, err)
	}
	if verdict.Decision != "allow" {
		reason := verdict.Reason()
		if reason == "" {
			reason = fmt.Sprintf("decision %q", verdict.Decision)
		}
		return "", fmt.Errorf("guard denied %q: %s", cmdline, reason)
	}
	return g.Inner.Execute(ctx, cmdline)
}

// CommandProvider plans the repo's declared commands as ordered steps: each
// step is one declared command line, ordered deterministically by command
// name. It is the deterministic stand-in for the declared connector (T3):
// the loop executes each step through its Executor seam (gated in
// production), so every command PIP runs is preceded by a guard verdict.
type CommandProvider struct{}

// Name implements Provider.
func (CommandProvider) Name() string { return "commands" }

// Plan implements Provider deterministically: sorted by command name.
func (CommandProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	names := make([]string, 0, len(c.Commands))
	for name := range c.Commands {
		names = append(names, name)
	}
	sort.Strings(names)
	steps := make([]string, 0, len(names))
	for _, name := range names {
		steps = append(steps, c.Commands[name])
	}
	return steps, nil
}

// Act implements Provider. CommandProvider has no execution path of its
// own: it executes through the loop's Executor seam (RunGated), which is
// where the guard gate lives.
func (CommandProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "", fmt.Errorf("commands provider executes through the loop executor (use RunGated)")
}

// RunGated executes the mini loop with a command-execution seam: planning
// goes through the Provider; every command line the loop executes in the act
// phase goes through ex. In production ex is a GatedExecutor, so every
// command PIP executes is preceded by a guard verdict and a deny blocks
// execution. Plan steps are command lines.
func RunGated(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, ex Executor) (Report, error) {
	contract, err := r.Resolve(ctx, repo)
	if err != nil {
		return Report{}, fmt.Errorf("resolve contract: %w", err)
	}
	plan, err := p.Plan(ctx, prompt, contract)
	if err != nil {
		return Report{}, fmt.Errorf("plan: %w", err)
	}
	rep := Report{
		Provider: p.Name(),
		Repo:     filepath.Clean(repo),
		Prompt:   prompt,
		Contract: contract,
		Plan:     plan,
	}
	for _, step := range plan {
		out, err := ex.Execute(ctx, step)
		if err != nil {
			return Report{}, fmt.Errorf("act %q: %w", step, err)
		}
		rep.Results = append(rep.Results, fmt.Sprintf("%s => %s", step, out))
	}
	return rep, nil
}
