// Command pip is PIP's CLI entry point. It runs the provider-agnostic mini
// loop on a repo and prints the report to stdout.
//
// Usage: pip -prompt <text> -repo <path> [-resolver faust|stub] [-faust-bin <path>]
//
// The production wiring (-resolver faust, the default) resolves the repo's
// contract through the jai_faust binary and executes every command line
// through the guard gate: each command passes `jai_faust guard --stage
// pre-tool` first, in one deterministic verdict; a deny blocks execution.
// The faust binary path is configurable: -faust-bin, then env PIP_FAUST_BIN,
// then resolved from PATH. -resolver stub keeps the T1 deterministic stub
// wiring for tests.
//
// Exit codes:
//
//	0  ok — the loop completed and the report was printed
//	1  usage error — missing or invalid flags
//	2  loop failure — contract resolution, the guard gate (a deny blocks
//	   execution) or the loop itself failed
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip", flag.ContinueOnError)
	fs.SetOutput(stderr)
	prompt := fs.String("prompt", "", "prompt for the loop")
	repo := fs.String("repo", "", "path to the working repo")
	resolver := fs.String("resolver", "faust", "contract resolver: faust (production) or stub (tests/determinism)")
	faustBin := fs.String("faust-bin", os.Getenv("PIP_FAUST_BIN"), "jai_faust binary path (default: env PIP_FAUST_BIN, then PATH)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip -prompt <text> -repo <path> [-resolver faust|stub] [-faust-bin <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Runs the provider-agnostic mini loop and prints the report to stdout.")
		fmt.Fprintln(stderr, "The faust wiring resolves the contract through jai_faust and gates every")
		fmt.Fprintln(stderr, "command line through `jai_faust guard --stage pre-tool`; a deny blocks execution.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  loop failure (including a guard deny)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *prompt == "" || *repo == "" {
		fmt.Fprintln(stderr, "pip: -prompt and -repo are required")
		fs.Usage()
		return 1
	}
	switch *resolver {
	case "faust", "stub":
	default:
		fmt.Fprintf(stderr, "pip: -resolver must be faust or stub, got %q\n", *resolver)
		fs.Usage()
		return 1
	}

	ctx := context.Background()
	var rep agent.Report
	var err error
	switch *resolver {
	case "stub":
		// T1 deterministic wiring: stub provider + stub resolver, no command
		// execution. Kept for tests and determinism.
		rep, err = agent.Run(ctx, *prompt, *repo, agent.StubProvider{}, agent.StubResolver{})
	case "faust":
		// Production wiring (S3): faust-backed contract resolver, and every
		// command line the loop executes passes the guard gate first. The
		// guard is a decision gate, not a sandbox: allow passes through.
		client := &faust.Client{Bin: *faustBin}
		guarded := agent.GatedExecutor{
			Guard: agent.FaustGuard{Client: client, Dir: *repo},
			Inner: agent.ShellExecutor{Dir: *repo},
		}
		rep, err = agent.RunGated(ctx, *prompt, *repo, agent.CommandProvider{}, agent.FaustResolver{Client: client}, guarded)
	}
	if err != nil {
		fmt.Fprintf(stderr, "pip: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, rep.Render())
	return 0
}
