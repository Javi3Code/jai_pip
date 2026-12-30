package agent

// Faust wiring: the faust-backed ContractResolver, the guard gate in front
// of every command line PIP executes, and the gated loop path.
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
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/session"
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
			Cmd      string            `json:"cmd"`
			Cwd      string            `json:"cwd"`
			Env      map[string]string `json:"env"`
			TimeoutS int               `json:"timeout_s"`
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
	commands := make(map[string]DeclaredCommand, len(showData.Commands))
	for cmdName, cmd := range showData.Commands {
		// Honor the declared attributes (R3-declared-command-attrs-dropped):
		// cwd, env and timeout_s travel with the command line to the
		// executor instead of being discarded.
		commands[cmdName] = DeclaredCommand{
			Cmd:      cmd.Cmd,
			Cwd:      cmd.Cwd,
			Env:      cmd.Env,
			TimeoutS: cmd.TimeoutS,
		}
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
// passes the faust guard gate before execution. attrs carries the declared
// command's attributes (cwd/env/timeout_s) when the step is a declared
// command; the zero value means no declared attributes.
type Executor interface {
	Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error)
}

const (
	// maxCommandOutputBytes bounds how much of one gated command's
	// combined output PIP ingests into memory: declared commands are
	// build/test-style lines whose useful output is small, so 1 MiB is a
	// generous ceiling. Output beyond the bound fails with a named error
	// instead of growing PIP without bound
	// (R4-unbounded-command-output).
	maxCommandOutputBytes = 1 << 20

	// defaultCommandTimeout bounds one gated command when the caller's
	// context carries no deadline of its own and the declared command
	// carries no timeout_s: a declared build/test command still running
	// after this long is a hung step and fails honestly (exit 2)
	// (R4-no-exec-deadline).
	defaultCommandTimeout = 5 * time.Minute
)

// ErrCommandOutputBound is the named error for command output that exceeds
// the ingestion bound (R4-unbounded-command-output).
var ErrCommandOutputBound = errors.New("command output exceeded the ingestion bound")

// ErrCwdEscapesRepo is the named error for a declared command cwd that
// resolves outside the repo root (the fail-closed boundary): the command
// does not run — a manifest cannot place execution outside the repository
// it declares.
var ErrCwdEscapesRepo = errors.New("declared cwd escapes the repo root")

// resolveExistingPath resolves symlinks in p: the deepest existing ancestor
// is resolved and the missing tail re-appended, so a declared cwd that does
// not exist yet is still compared on the same footing as the repo root.
//
// The second return value reports whether resolution succeeded. It fails
// closed (false) when a symlink in the path has no target to resolve to
// (R1-cwd-final-component-symlink):
//
//   - the final component is a symlink that cannot be resolved (its target
//     is dangling or unresolvable): fails closed, because a verdict computed
//     on the symlink path says nothing about where the child actually
//     chdirs once the target exists;
//   - an ancestor component is a dangling symlink: same fail-closed rule.
//
// Residual TOCTOU window: the verdict is computed on the resolved target at
// check time. A target created or retargeted between this check and the
// child's chdir is not re-checked; the boundary narrows the attack surface
// to that window but does not close it.
func resolveExistingPath(p string) (string, bool) {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r, true
	}
	// Final component is a symlink that EvalSymlinks could not resolve: its
	// target is dangling or otherwise unresolvable, so there is no resolved
	// target to compute a verdict on. Fail closed (R1-cwd-final-component-
	// symlink). The "verdict computed on the resolved target" path this
	// branch used to document is unreachable — EvalSymlinks(p) only fails
	// for a symlink when its target is unresolvable, in which case
	// EvalSymlinks(target) fails again — so it is removed; the
	// dangling-symlink fail-closed behavior is preserved and pinned by
	// TestShellExecutorRejectsDanglingSymlinkDeclaredCwd.
	if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "", false
	}
	var tail []string
	cur := p
	for {
		tail = append(tail, filepath.Base(cur))
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p), true
		}
		if r, err := filepath.EvalSymlinks(parent); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				r = filepath.Join(r, tail[i])
			}
			return r, true
		}
		// The ancestor cannot be resolved: if it is a symlink it dangles —
		// fail closed rather than compute the verdict on the symlink path.
		if fi, err := os.Lstat(parent); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return "", false
		}
		cur = parent
	}
}

// caseSensitivityProbe determines whether the filesystem holding the given
// path is case-insensitive. It is a package-level func var — the
// injection seam — so tests on case-sensitive hosts can exercise the
// case-insensitive allow branch without skipping. The production value is
// probeCaseSensitivity, which probes the filesystem holding the path
// read-only. The seam is consulted per check (no process-global cache), so
// the verdict is never a single bool that goes stale across volumes.
var caseSensitivityProbe = probeCaseSensitivity

// probeCaseSensitivity probes read-only whether the filesystem holding
// rootPath is case-insensitive (macOS APFS default, Windows NTFS): it
// examines the filesystem that actually holds the repo root, never TMPDIR,
// and never writes into any repository. It stats a case-variant of the
// existing rootPath and compares directory identity with os.SameFile:
//
//   - the case-variant does not exist: the filesystem distinguishes case
//     (case-sensitive);
//   - the case-variant exists and is the same directory (same inode): the
//     filesystem folds case (case-insensitive);
//   - the case-variant exists but is a different directory: a genuinely
//     distinct path, i.e. a case-sensitive filesystem where both cases exist.
//
// When the repo-root path contains no cased runes, the comparison is derived
// from the case-folded form of the path rather than from cased runes present
// in it: the folded form of a cased-free path
// is the path itself, so the comparison is degenerate (the same directory)
// and the probe reports case-insensitive — keeping the case-fold allow
// branch reachable on case-insensitive hosts instead of degrading. On a
// case-sensitive host the false case-insensitive verdict cannot false-allow:
// the case-folded allow is corroborated by directory identity, and a
// case-differing in-repo path on a case-sensitive filesystem is a different
// (non-existent) directory, which fails closed.
func probeCaseSensitivity(rootPath string) (bool, error) {
	base, err := os.Stat(rootPath)
	if err != nil {
		return false, fmt.Errorf("stat repo root %q: %w", rootPath, err)
	}
	variant, ok := caseVariant(rootPath)
	if !ok {
		// No cased runes in the path — derive the comparison from the
		// case-folded form instead of degrading (the folded form of a
		// cased-free path is the path itself).
		variant = strings.ToLower(rootPath)
	}
	v, err := os.Stat(variant)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil // case-sensitive: the case-variant does not exist
		}
		return false, fmt.Errorf("stat case-variant %q: %w", variant, err)
	}
	return os.SameFile(base, v), nil
}

// caseVariant returns p with the case of its first cased rune flipped, and
// reports whether such a variant could be derived.
func caseVariant(p string) (string, bool) {
	for i, r := range p {
		if !unicode.IsLetter(r) {
			continue
		}
		var flipped rune
		if unicode.IsUpper(r) {
			flipped = unicode.ToLower(r)
		} else {
			flipped = unicode.ToUpper(r)
		}
		if flipped == r {
			continue
		}
		return p[:i] + string(flipped) + p[i+len(string(r)):], true
	}
	return "", false
}

// caseFoldCorroborated reports whether a case-folded containment allow of
// declared — which case-folds to inRepo under the repo root — is
// corroborated by directory identity. Case-folded containment alone
// must not allow: a declared cwd that names a DIFFERENT directory than the
// in-repo path it case-folds to is rejected fail-closed on case-sensitive
// filesystems, so a case-differing path naming a directory outside the repo
// cannot be false-allowed.
//
//   - the declared cwd does not exist: it names no directory, so there is
//     no different-directory false-allow to guard against; it is within the
//     case-folded repo boundary (and a non-existent cwd cannot execute), so
//     the case-folded containment stands;
//   - the declared cwd exists but the in-repo path does not: they are not
//     the same directory — not corroborated;
//   - both exist: corroborated only when they are the same directory
//     (os.SameFile).
//
// The second return value carries the stat error when a verdict degraded:
// only "not exist" is treated as non-existence; any other stat error is
// surfaced rather than silently classified as a non-existence verdict, so
// the caller can fall back to the exact comparison and name the degradation
// in ErrCwdEscapesRepo.
func caseFoldCorroborated(declared, inRepo string) (bool, error) {
	d, err1 := os.Stat(declared)
	if err1 != nil {
		if errors.Is(err1, os.ErrNotExist) {
			return true, nil // declared cwd does not exist: names no directory
		}
		// A degraded stat is not a silent non-existence verdict.
		return false, fmt.Errorf("stat declared cwd %q: %w", declared, err1)
	}
	i, err2 := os.Stat(inRepo)
	if err2 != nil {
		if errors.Is(err2, os.ErrNotExist) {
			return false, nil // not the same directory: not corroborated
		}
		// A degraded stat is not a silent not-corroborated verdict.
		return false, fmt.Errorf("stat in-repo path %q: %w", inRepo, err2)
	}
	return os.SameFile(d, i), nil
}

// pathEscapes reports whether dir resolves outside root via filepath.Rel.
func pathEscapes(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return true
	}
	return rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// absResolved makes a symlink-resolved path absolute on the same resolved
// footing: a relative path is anchored to the physical process cwd —
// os.Getwd resolved through symlinks — instead of the logical PWD.
// filepath.Abs trusts the logical PWD (os.Getwd returns $PWD when it names
// the same directory), so a launch path with symlink components (a symlinked
// PWD or a relative repo root) would keep one side on the symlinked path
// while the other side is resolved by EvalSymlinks — the two sides diverge
// and an in-repo declared cwd is false-rejected. Anchoring both sides
// of the containment comparison to the resolved cwd keeps them on one
// footing. Absolute paths are already resolved by resolveExistingPath and
// are only cleaned.
func absResolved(p string) (string, error) {
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	// Resolve the logical cwd through symlinks so the anchor matches the
	// EvalSymlinks-resolved declared cwd.
	if phys, err := filepath.EvalSymlinks(cwd); err == nil {
		cwd = phys
	}
	return filepath.Join(cwd, p), nil
}

// cwdEscapesRepo reports whether dir resolves outside repoRoot. Both sides
// are resolved through symlinks (a symlinked repo root must not produce a
// false escape verdict); a pair that cannot be related fails closed.
//
// Both sides are absolutized before the Rel comparison (R3-cwd-boundary-
// relative-repo-root): a relative executor dir combined with an absolute
// declared cwd is an unrelatable pair for filepath.Rel even when the
// declared cwd is inside the repo. The absolutization anchors relative
// paths to the physical (symlink-resolved) process cwd, not the logical
// PWD, so a launch path with symlink components does not diverge from the
// resolved declared cwd.
//
// When the exact comparison says escape, the case-folding path is
// considered (R3-cwd-boundary-case-folding): a declared cwd differing only
// in case from the repo root path may name the same directory on a
// case-insensitive filesystem and must not be false-rejected. The
// case-sensitivity determination probes the filesystem holding the repo
// root, and a case-folded allow is corroborated by directory identity so a
// case-differing path naming a different directory outside the repo is
// rejected fail-closed. The second return value carries the probe error
// when the determination degraded, so the caller can name it.
func cwdEscapesRepo(repoRoot, dir string) (bool, error) {
	rootResolved, rootOK := resolveExistingPath(repoRoot)
	dirResolved, dirOK := resolveExistingPath(dir)
	if !rootOK || !dirOK {
		// Fail closed: a dangling symlink in either path has no resolved
		// target to compare on (R1-cwd-final-component-symlink).
		return true, nil
	}
	absRoot, err := absResolved(rootResolved)
	if err != nil {
		return true, nil
	}
	absDir, err := absResolved(dirResolved)
	if err != nil {
		return true, nil
	}
	if !pathEscapes(absRoot, absDir) {
		return false, nil // exact containment: inside the repo
	}
	// The exact comparison says escape. Consider case-folding, but only with
	// the filesystem that holds the repo root and corroborated by directory
	// identity.
	caseInsensitive, probeErr := caseSensitivityProbe(absRoot)
	if probeErr != nil {
		// No silent degradation — fall back to the exact comparison
		// (which says escape) and surface the probe failure to the caller.
		return true, probeErr
	}
	if !caseInsensitive {
		return true, nil
	}
	foldedRoot := strings.ToLower(absRoot)
	foldedDir := strings.ToLower(absDir)
	if pathEscapes(foldedRoot, foldedDir) {
		return true, nil
	}
	// Case-folded containment would allow. Corroborate with directory
	// identity: the declared cwd must be the same directory as the
	// in-repo path it case-folds to.
	rel, err := filepath.Rel(foldedRoot, foldedDir)
	if err != nil {
		return true, nil
	}
	corroborated, corrErr := caseFoldCorroborated(absDir, filepath.Join(absRoot, rel))
	if corrErr != nil {
		// The corroboration verdict degraded — no silent non-existence
		// verdict. Fall back to the exact comparison (which says escape) and
		// surface the degradation so the caller names it.
		return true, corrErr
	}
	if !corroborated {
		return true, nil
	}
	return false, nil
}

// limitedBuffer is a bytes.Buffer that ingests at most limit bytes: it
// bounds a child's output the way io.LimitReader bounds a read, so a
// command that streams an unbounded reply cannot grow PIP's memory.
// Writes beyond the limit are dropped and flagged; the caller turns the
// flag into an honest, named error. (Same pattern as the transport
// adapters in internal/provider.)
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

// String returns the ingested bytes.
func (l *limitedBuffer) String() string { return l.buf.String() }

// ShellExecutor executes a command line through the system shell in Dir.
// Dir is the repo root PIP was given: it anchors both the default working
// directory and the resolution of a declared command's relative cwd, and it
// is the boundary a declared cwd may not escape.
type ShellExecutor struct {
	Dir string
	// timeout bounds one command when the caller's context carries no
	// deadline of its own and the declared command carries no timeout_s;
	// zero means the package default (defaultCommandTimeout).
	// Unexported: tests may shorten it, the CLI never sets it.
	timeout time.Duration
}

// Execute implements Executor: it honors the declared command's attributes
// (cwd, env, timeout_s — R3-declared-command-attrs-dropped), bounds the
// invocation with a deadline (R4-no-exec-deadline), and bounds the
// ingested output (R4-unbounded-command-output).
func (s ShellExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	dir := s.Dir
	if attrs.Cwd != "" {
		// The declared cwd resolves against the repo root the executor
		// was configured with (the repo PIP was given), not against the
		// pip process cwd: "." runs at the repo root, "sub" at repo/sub.
		// An absolute declared cwd inside the repo keeps its existing
		// semantics (used as-is).
		if filepath.IsAbs(attrs.Cwd) {
			dir = attrs.Cwd
		} else {
			dir = filepath.Join(s.Dir, attrs.Cwd)
		}
		// Fail-closed boundary: a declared cwd that resolves outside
		// the repo root — relative ("../…") or absolute outside the repo
		// root — is rejected with a named error and the command does not
		// run. When the case-sensitivity determination degraded, the error
		// names it instead of degrading silently.
		escapes, probeErr := cwdEscapesRepo(s.Dir, dir)
		if escapes {
			if probeErr != nil {
				err := fmt.Errorf("%w: declared cwd %q resolves to %q, outside the repo root %q (case-sensitivity probe degraded, exact comparison applied: %v)",
					ErrCwdEscapesRepo, attrs.Cwd, dir, s.Dir, probeErr)
				recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
				return "", err
			}
			err := fmt.Errorf("%w: declared cwd %q resolves to %q, outside the repo root %q",
				ErrCwdEscapesRepo, attrs.Cwd, dir, s.Dir)
			recordExecResult(ctx, execRecord{seen: true, failed: true, reason: err.Error()})
			return "", err
		}
	}
	// Bound the invocation: the declared command's timeout_s wins when
	// present; otherwise a caller deadline wins; otherwise the package
	// default applies so a hung command cannot pin the run forever.
	if d := time.Duration(attrs.TimeoutS) * time.Second; d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	} else if _, ok := ctx.Deadline(); !ok {
		timeout := s.timeout
		if timeout == 0 {
			timeout = defaultCommandTimeout
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdline)
	cmd.Dir = dir
	if len(attrs.Env) > 0 {
		env := os.Environ()
		keys := make([]string, 0, len(attrs.Env))
		for k := range attrs.Env {
			keys = append(keys, k)
		}
		sort.Strings(keys) // deterministic env order
		for _, k := range keys {
			env = append(env, k+"="+attrs.Env[k])
		}
		cmd.Env = env
	}
	var out limitedBuffer
	out.limit = maxCommandOutputBytes
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			// Deadline or cancellation: name it honestly.
			err := fmt.Errorf("%q: %w", cmdline, ctxErr)
			recordExecResult(ctx, execRecord{seen: true, ran: true, failed: true, reason: err.Error(), output: out.String()})
			return out.String(), err
		}
		err := fmt.Errorf("%q: %w", cmdline, err)
		// The exit code is observed when the child really exited with a
		// status: the card carries it when known and never invents one.
		var code *int
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			code = exitCodePtr(exitErr.ExitCode())
		}
		recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: code, failed: true, reason: err.Error(), output: out.String()})
		return out.String(), err
	}
	if out.over {
		err := fmt.Errorf("%q: %w (%d bytes)", cmdline, ErrCommandOutputBound, maxCommandOutputBytes)
		// The child really exited 0 but the observation was refused: the
		// card is honest about both.
		recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: exitCodePtr(0), failed: true, reason: err.Error()})
		return "", err
	}
	result := out.String()
	recordExecResult(ctx, execRecord{seen: true, ran: true, exitCode: exitCodePtr(0), output: result})
	return result, nil
}

// GatedExecutor is PIP's PEP: every command line passes
// `jai_faust guard --stage pre-tool` before execution, in one deterministic
// verdict. A deny verdict blocks execution; an allow verdict does not cage —
// the guard is a decision gate, not a sandbox. Any guard failure fails
// closed: the command does not run.
//
// Events is the optional session event stream: when set, the guard verdict
// is emitted (GUARD_ALLOWED on allow, GUARD_DENIED with outcome deny/error
// otherwise). Emission is behavior-neutral (S3): a nil or broken emitter
// never changes the verdict path.
type GatedExecutor struct {
	Guard Guard
	Inner Executor
	// Events carries the session event stream; nil keeps the gate silent.
	Events *events.Emitter
}

// Execute implements Executor: gate first, then the inner executor with
// the declared command's attributes.
func (g GatedExecutor) Execute(ctx context.Context, cmdline string, attrs DeclaredCommand) (string, error) {
	if g.Guard == nil || g.Inner == nil {
		err := fmt.Errorf("gated executor: nil guard or inner executor")
		recordGuardDenied(ctx, err.Error(), true)
		return "", err
	}
	guardStart := time.Now()
	verdict, err := g.Guard.Verdict(ctx, cmdline)
	if err != nil {
		g.Events.Emit(events.GuardDenied, map[string]any{
			"cmdline":     cmdline,
			"outcome":     "error",
			"duration_ms": durationMS(guardStart),
			"error":       err.Error(),
		})
		err = fmt.Errorf("guard fail closed for %q: %w", cmdline, err)
		recordGuardDenied(ctx, err.Error(), true)
		return "", err
	}
	if verdict.Decision != "allow" {
		reason := verdict.Reason()
		if reason == "" {
			reason = fmt.Sprintf("decision %q", verdict.Decision)
		}
		g.Events.Emit(events.GuardDenied, map[string]any{
			"cmdline":     cmdline,
			"outcome":     "deny",
			"decision":    verdict.Decision,
			"reason":      reason,
			"duration_ms": durationMS(guardStart),
		})
		recordGuardDenied(ctx, guardDenialReason(verdict), guardVerdictUncertain(verdict))
		return "", fmt.Errorf("guard denied %q: %s", cmdline, reason)
	}
	g.Events.Emit(events.GuardAllowed, map[string]any{
		"cmdline":     cmdline,
		"outcome":     "allow",
		"duration_ms": durationMS(guardStart),
	})
	recordGuardAllowed(ctx)
	return g.Inner.Execute(ctx, cmdline, attrs)
}

// CommandProvider plans the repo's declared commands as ordered steps: each
// step is one declared command line, ordered deterministically by command
// name. It is the deterministic stand-in for the declared connector:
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
		steps = append(steps, c.Commands[name].Cmd)
	}
	return steps, nil
}

// ErrCommandProviderCannotAct is the named error CommandProvider.Act
// returns (R2-MISLEADING-PROVIDER-ACT): the commands provider has no
// execution path of its own — its plan steps are the repo's declared
// command lines, and executing them requires the faust guard gate, which
// only the gated loop (RunGated) provides. A direct Act would run declared
// commands with no guard verdict, so Act refuses honestly with this named
// error instead of pretending to execute.
var ErrCommandProviderCannotAct = errors.New("commands provider cannot act directly: its steps are declared command lines that must pass the faust guard gate, which only the gated loop (RunGated) provides; direct execution would bypass the gate — use the gated wiring (-resolver faust) or a provider with its own execution path (stub, echo, jai_inference)")

// Act implements Provider. CommandProvider has no execution path of its
// own: its steps are the repo's declared command lines, and executing them
// requires the guard gate that only the gated loop provides. Act refuses
// with the named error naming exactly that, instead of a misleading
// "executes through the loop executor" claim (R2-MISLEADING-PROVIDER-ACT).
func (CommandProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "", fmt.Errorf("%w (step %q)", ErrCommandProviderCannotAct, step)
}

// RunGated executes the mini loop with a command-execution seam: planning
// goes through the Provider; every command line the loop executes in the act
// phase goes through ex. In production ex is a GatedExecutor, so every
// command PIP executes is preceded by a guard verdict and a deny blocks
// execution. Plan steps are command lines. RunGated shares the single loop
// implementation (runLoop in agent.go) with the non-gated Run — the gate is
// the seam, not a duplicated loop (R2-DUP-LOOP). The event stream stays
// silent (nil emitter); RunGatedEvents adds the stream.
func RunGated(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, ex Executor) (Report, error) {
	return RunGatedEvents(ctx, prompt, repo, p, r, ex, nil)
}

// RunGatedEvents is RunGated with the session event stream: em carries the
// emitter (nil keeps the stream silent). Emission is behavior-neutral (S3).
// Memory retrieval is off (MEMORY_RETRIEVED reports skipped honestly) and
// trust verification is off (TRUST_VERIFIED reports skipped honestly): the
// production wiring uses RunGatedEventsPersisted, which carries the
// resolved memory adapter and trust declaration.
func RunGatedEvents(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, ex Executor, em *events.Emitter) (Report, error) {
	return runLoop(ctx, prompt, repo, p, r, func(ctx context.Context, step string, attrs DeclaredCommand) (string, error) {
		return ex.Execute(ctx, step, attrs)
	}, em, nil, "", nil, TrustVerify{}, turnPlanAct)
}

// RunGatedEventsPersisted is RunGatedEvents with the durable session state
// store (S3): st carries the store (nil keeps persistence off — behavior
// byte-identical) and sessionID the id the record is written under (empty
// with an enabled store declares a fresh one). The record is written at
// step boundaries so a cancelled or crashed run leaves a resumable record;
// persistence is behavior-neutral — a broken sink is counted and ignored,
// never fails a run.
//
// mem carries the resolved memory adapter (S3): when declared, the loop
// retrieves the memory context bundle for the prompt before the first model
// call (best-effort — a failed retrieval is reported honestly and never
// fails the run) and injects it into the per-call context of every Plan/Act
// call (WithMemoryContext); a nil adapter reports the honest skipped
// outcome.
//
// tv carries the trust verification declaration (S4): when the trust
// adapter is resolved and a manifest is declared, the loop verifies the
// working repo through the adapter before executing any command —
// fail-closed: a mismatch or any adapter failure stops the run before the
// first command and surfaces the named error; an unresolved trust role or
// no declared manifest reports the honest skipped outcome.
func RunGatedEventsPersisted(ctx context.Context, prompt, repo string, p Provider, r ContractResolver, ex Executor, em *events.Emitter, st *session.Store, sessionID string, mem memory.Adapter, tv TrustVerify) (Report, error) {
	return runLoop(ctx, prompt, repo, p, r, func(ctx context.Context, step string, attrs DeclaredCommand) (string, error) {
		return ex.Execute(ctx, step, attrs)
	}, em, st, sessionID, mem, tv, turnPlanAct)
}
