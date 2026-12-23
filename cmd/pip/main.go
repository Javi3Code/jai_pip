// Command pip is PIP's CLI entry point. It runs the provider-agnostic mini
// loop on a repo and prints the report to stdout.
//
// Usage: pip -prompt <text> -repo <path>
//
// Exit codes:
//
//	0  ok — the loop completed and the report was printed
//	1  usage error — missing or invalid flags
//	2  loop failure — contract resolution or the loop itself failed
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip", flag.ContinueOnError)
	fs.SetOutput(stderr)
	prompt := fs.String("prompt", "", "prompt for the loop")
	repo := fs.String("repo", "", "path to the working repo")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip -prompt <text> -repo <path>")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Runs the provider-agnostic mini loop and prints the report to stdout.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  loop failure")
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
	rep, err := agent.Run(context.Background(), *prompt, *repo, agent.StubProvider{}, agent.StubResolver{})
	if err != nil {
		fmt.Fprintf(stderr, "pip: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, rep.Render())
	return 0
}
