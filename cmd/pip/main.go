// Command pip is PIP's CLI entry point. It runs the provider-agnostic mini
// loop on a repo and prints the report to stdout.
//
// Usage: pip -prompt <text> -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>]
//
// The provider connector is declared, the provider is not baked in (S2):
// -provider names a registered connector (stub, echo, commands, or the
// default jai_inference), over env PIP_PROVIDER, over the default
// "jai_inference". The default connector resolves to jai-inference's
// omlx-client transport (`chat --envelope`); when omlx-client is
// unavailable the run fails honestly with exit 2 naming the missing
// transport — never a silent fallback, never a fake success. An explicitly
// declared unknown or empty connector is a usage error.
//
// The production wiring (-resolver faust, the default) resolves the repo's
// contract through the jai_faust binary and executes every command line
// through the guard gate: each command passes `jai_faust guard --stage
// pre-tool` first, in one deterministic verdict; a deny blocks execution.
// The faust binary path is configurable: -faust-bin, then env PIP_FAUST_BIN,
// then resolved from PATH. -resolver stub keeps the T1 deterministic stub
// wiring for tests. The provider connector is orthogonal to the resolver.
//
// Exit codes:
//
//	0  ok — the loop completed and the report was printed
//	1  usage error — missing or invalid flags, or a declared connector
//	   that is not registered
//	2  loop failure — contract resolution, the guard gate (a deny blocks
//	   execution), an unavailable transport (e.g. omlx-client missing for
//	   the default jai_inference connector), or the loop itself failed
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/provider"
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
	providerFlag := fs.String("provider", provider.DefaultName, "declared provider connector (default: jai_inference; env PIP_PROVIDER)")
	faustBin := fs.String("faust-bin", os.Getenv("PIP_FAUST_BIN"), "jai_faust binary path (default: env PIP_FAUST_BIN, then PATH)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip -prompt <text> -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Runs the provider-agnostic mini loop and prints the report to stdout.")
		fmt.Fprintln(stderr, "The provider connector is declared (-provider, env PIP_PROVIDER, default")
		fmt.Fprintln(stderr, "jai_inference); the loop speaks only the provider interface. The default")
		fmt.Fprintln(stderr, "connector resolves to jai-inference's omlx-client transport; when")
		fmt.Fprintln(stderr, "omlx-client is unavailable the run fails honestly with exit 2.")
		fmt.Fprintln(stderr, "The faust wiring resolves the contract through jai_faust and gates every")
		fmt.Fprintln(stderr, "command line through `jai_faust guard --stage pre-tool`; a deny blocks execution.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error (including an unknown or empty declared connector)")
		fmt.Fprintln(stderr, "  2  loop failure (including a guard deny or an unavailable transport)")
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

	// Declare the provider connector (S2): the -provider flag wins over env
	// PIP_PROVIDER, which wins over the default name. "Flag was set" is the
	// declaration signal, even when the value is empty: a declared name that
	// is not registered — including a declared-but-empty one — is a usage
	// error (exit 1). The undeclared default is always registered, so a
	// resolve failure here always means an explicit or env declaration.
	// Never a silent fallback, never a fake success.
	explicitProvider := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "provider" {
			explicitProvider = true
		}
	})
	envProvider := provider.DeclaredFromEnv()
	declared := provider.DeclaredName(explicitProvider, *providerFlag, envProvider)
	reg := provider.Default()
	p, perr := reg.Resolve(declared)
	if perr != nil {
		fmt.Fprintf(stderr, "pip: %v\n", perr)
		fs.Usage()
		return 1
	}

	ctx := context.Background()
	var rep agent.Report
	var err error
	switch *resolver {
	case "stub":
		// Stub wiring: the contract is resolved from the repo's TASK.md
		// without invoking jai_faust, and no command line passes the guard
		// gate. It is NOT hermetic (R2-STUB-DETERMINISM-CLAIM): the declared
		// connector still runs — with the default jai_inference connector
		// the run shells out to omlx-client (failing honestly with exit 2
		// when it is unavailable), and other connectors bring their own
		// execution behavior. Kept for tests that need a faust-free contract
		// source.
		rep, err = agent.Run(ctx, *prompt, *repo, p, agent.StubResolver{})
	case "faust":
		// Production wiring (S3): faust-backed contract resolver, and every
		// command line the loop executes passes the guard gate first. The
		// guard is a decision gate, not a sandbox: allow passes through.
		// The declared connector fills the Provider seam; the guard-gated
		// executor seam is unchanged.
		client := &faust.Client{Bin: *faustBin}
		guarded := agent.GatedExecutor{
			Guard: agent.FaustGuard{Client: client, Dir: *repo},
			Inner: agent.ShellExecutor{Dir: *repo},
		}
		rep, err = agent.RunGated(ctx, *prompt, *repo, p, agent.FaustResolver{Client: client}, guarded)
	}
	if err != nil {
		fmt.Fprintf(stderr, "pip: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, rep.Render())
	return 0
}
