// Package agent implements PIP's provider-agnostic mini loop: receive a
// prompt, resolve the working repo's contract, plan, act, report.
//
// The loop knows only two seams:
//
//   - ContractResolver: how the working repo's contract is resolved. T1
//     ships a stub; the faust-backed resolver (FaustResolver, faust.go)
//     replaces it in the production wiring; the stub stays for tests and
//     determinism.
//   - Provider: how work is planned and acted on. Providers connect through
//     this interface; no provider-specific code lives in the loop.
package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DeclaredCommand is one command declared in the working repo's contract
// (faust show data.commands.<name>): the command line plus the attributes
// the executor must honor (R3-declared-command-attrs-dropped).
type DeclaredCommand struct {
	// Cmd is the command line the loop executes.
	Cmd string
	// Cwd is the working directory for the command; empty means the
	// executor's own directory applies.
	Cwd string
	// Env carries extra environment variables for the command, on top
	// of the executor's own environment; empty means none.
	Env map[string]string
	// TimeoutS bounds the command when present and positive; zero means
	// the executor's default deadline applies.
	TimeoutS int
}

// Contract is the resolved working-repo contract.
type Contract struct {
	RepoPath string
	Name     string
	Tasks    []string
	// Purpose is the contract's purpose text (faust show data.purpose).
	Purpose string
	// Capabilities lists the resolved capabilities as "id:grant_status",
	// with the store-computed grant status from faust session --json.
	Capabilities []string
	// Commands maps declared command names to their declared commands
	// (faust show data.commands), carrying the command line plus the
	// cwd/env/timeout_s attributes the executor must honor.
	Commands map[string]DeclaredCommand
}

// ContractResolver resolves the working repo's contract.
type ContractResolver interface {
	Resolve(ctx context.Context, repoPath string) (Contract, error)
}

// Provider is the seam through which the loop reaches a model provider.
// The loop is provider-agnostic: it calls only these methods and never
// references a concrete provider.
type Provider interface {
	// Name identifies the provider in the report.
	Name() string
	// Plan turns the prompt and the resolved contract into ordered steps.
	Plan(ctx context.Context, prompt string, c Contract) ([]string, error)
	// Act executes one plan step and returns its observation.
	Act(ctx context.Context, prompt string, step string) (string, error)
}

// Report is the loop's final output. Render is deterministic: the same
// input always produces byte-identical text.
type Report struct {
	Provider string
	Repo     string
	Prompt   string
	Contract Contract
	Plan     []string
	Results  []string
}

// Render formats the report as stable, deterministic text.
func (r Report) Render() string {
	var b strings.Builder
	b.WriteString("PIP report\n")
	fmt.Fprintf(&b, "provider: %s\n", r.Provider)
	fmt.Fprintf(&b, "repo: %s\n", r.Repo)
	fmt.Fprintf(&b, "prompt: %s\n", r.Prompt)
	fmt.Fprintf(&b, "contract: %s (%d task(s))\n", r.Contract.Name, len(r.Contract.Tasks))
	b.WriteString("plan:\n")
	for i, s := range r.Plan {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, s)
	}
	b.WriteString("actions:\n")
	for i, res := range r.Results {
		fmt.Fprintf(&b, "  %d. %s\n", i+1, res)
	}
	b.WriteString("status: ok\n")
	return b.String()
}

// Run executes the mini loop: resolve the contract, plan, act, report.
func Run(ctx context.Context, prompt, repo string, p Provider, r ContractResolver) (Report, error) {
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
		out, err := p.Act(ctx, prompt, step)
		if err != nil {
			return Report{}, fmt.Errorf("act %q: %w", step, err)
		}
		rep.Results = append(rep.Results, fmt.Sprintf("%s => %s", step, out))
	}
	return rep, nil
}

// StubProvider is a deterministic stand-in used until the declared connector
// arrives (T3). It contains no provider-specific logic.
type StubProvider struct{}

// Name implements Provider.
func (StubProvider) Name() string { return "stub" }

// Plan implements Provider deterministically.
func (StubProvider) Plan(ctx context.Context, prompt string, c Contract) ([]string, error) {
	return []string{
		"inspect contract " + c.Name,
		"apply prompt: " + prompt,
		"verify outcome",
	}, nil
}

// Act implements Provider deterministically.
func (StubProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "ok: " + step, nil
}

// StubResolver resolves a repo's contract by reading TASK.md. It is the T1
// stub, kept for tests and determinism; the production wiring uses the
// faust-backed FaustResolver (faust.go).
type StubResolver struct{}

// Resolve implements ContractResolver.
func (StubResolver) Resolve(ctx context.Context, repoPath string) (Contract, error) {
	info, err := os.Stat(repoPath)
	if err != nil {
		return Contract{}, fmt.Errorf("repo %q: %w", repoPath, err)
	}
	if !info.IsDir() {
		return Contract{}, fmt.Errorf("repo %q: not a directory", repoPath)
	}
	data, err := os.ReadFile(filepath.Join(repoPath, "TASK.md"))
	if err != nil {
		return Contract{}, fmt.Errorf("repo %q: TASK.md: %w", repoPath, err)
	}
	var tasks []string
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "- ") {
			tasks = append(tasks, strings.TrimSpace(line[2:]))
		}
	}
	return Contract{
		RepoPath: filepath.Clean(repoPath),
		Name:     filepath.Base(filepath.Clean(repoPath)),
		Tasks:    tasks,
	}, nil
}
