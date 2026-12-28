// Package faust is PIP's client for the jai_faust binary: the faust-based
// harness wiring.
//
// PIP consumes jai_faust strictly as a separate binary over its public
// interfaces — `show --json`, `session --json`, `plan --json`,
// `show --task "<task>"` and `guard --stage pre-tool` — and never imports,
// modifies, patches or forks it. Every read with `--json` emits exactly one
// JSON document with the faust/v1 envelope on stdout (jai_faust SPEC §4.2);
// this client parses that envelope and maps the stable exit codes (SPEC
// §4.4, invariant 2) to typed errors:
//
//	0  ok
//	1  usage                    → *UsageError
//	2  invalid config           → *ConfigInvalidError
//	3  not found                → *NotFoundError
//	4  external tool failure    → *ExternalFailureError
//	5  capability not granted   → *CapabilityNotGrantedError
//
// No code is ever invented inside 0-5. A missing or unrunnable binary is a
// local condition (*BinaryError) and never masquerades as a faust exit code.
//
// The guard is a decision gate, not a sandbox: GuardPreTool serves one
// deterministic verdict per command line. A deny verdict (exit 5) is a
// verdict, not an error; any other failure is an error and the caller (the
// gate in internal/agent) fails closed.
package faust

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// Exit codes are the stable faust contract (jai_faust SPEC §4.4, invariant
// 2): the meaning never changes inside a major version, and no code is ever
// added inside 0-5.
const (
	ExitOK                   = 0
	ExitUsage                = 1
	ExitConfigInvalid        = 2
	ExitNotFound             = 3
	ExitExternalFailure      = 4
	ExitCapabilityNotGranted = 5
)

// Schema is the faust/v1 envelope schema identifier (SPEC §4.2).
const Schema = "faust/v1"

// Envelope is the faust/v1 document every `--json` read emits on stdout
// (SPEC §4.2): every member is always present, success or failure. Data is
// kept raw so each caller decodes only the keys it consumes.
type Envelope struct {
	Schema   string          `json:"schema"`
	Command  string          `json:"command"`
	OK       bool            `json:"ok"`
	Data     json.RawMessage `json:"data"`
	Warnings []string        `json:"warnings"`
	Error    *EnvelopeError  `json:"error"`
	Meta     Meta            `json:"meta"`
	Next     []NextEntry     `json:"next"`
}

// EnvelopeError is the envelope's error member (SPEC §4.2).
type EnvelopeError struct {
	Code       string         `json:"code"`
	Message    string         `json:"message"`
	Path       string         `json:"path,omitempty"`
	Field      string         `json:"field,omitempty"`
	Hint       string         `json:"hint,omitempty"`
	Retryable  bool           `json:"retryable"`
	Violations []Violation    `json:"violations,omitempty"`
	Details    map[string]any `json:"details,omitempty"`
}

// Meta mirrors the process exit code so a wrapper that loses the exit code
// can recover it from stdout (SPEC §4.2).
type Meta struct {
	ExitCode int `json:"exit_code"`
}

// NextEntry is one additive remediation entry (SPEC §4.2).
type NextEntry struct {
	By          string  `json:"by"`
	Command     *string `json:"command"`
	Description string  `json:"description"`
}

// Violation is one violation entry on the faust wire. The members are a
// superset populated per producer: guard verdicts (jai_faust
// internal/guard.Violation) carry code/pattern/input/boundary/rule/reason;
// validate envelopes (jai_faust internal/manifest.Issue) carry
// code/message/field. The `code` member is the violation's identity and is
// always emitted; every other member is omitempty, so a producer that does
// not populate one emits no JSON for it.
type Violation struct {
	Code     string `json:"code"`
	Message  string `json:"message,omitempty"`
	Field    string `json:"field,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
	Input    string `json:"input,omitempty"`
	Boundary string `json:"boundary,omitempty"`
	Rule     string `json:"rule,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// GuardVerdict is the data payload of a `guard --stage pre-tool` verdict
// (jai_faust internal/cli preToolData): the decision, the violations with
// their named rules and reasons, and the additive remediation strings.
type GuardVerdict struct {
	Stage      string      `json:"stage"`
	Decision   string      `json:"decision"`
	Violations []Violation `json:"violations"`
	Limits     []string    `json:"limits"`
	Next       []string    `json:"next"`
	Provenance string      `json:"provenance"`
}

// Reason renders the verdict's violation reasons as one deterministic
// string; empty when the verdict carries none.
func (v GuardVerdict) Reason() string {
	reasons := make([]string, 0, len(v.Violations))
	for _, viol := range v.Violations {
		if viol.Reason != "" {
			reasons = append(reasons, viol.Reason)
		}
	}
	return strings.Join(reasons, "; ")
}

// FaustError is a typed error mapped from a faust exit code. It never
// wraps a code outside 0-5: the mapping is fixed by the contract.
type FaustError interface {
	error
	// ExitCode is the faust exit code this error maps from (1-5).
	ExitCode() int
	// Envelope is the parsed failure envelope, or nil when stdout carried
	// no parseable faust/v1 document.
	Envelope() *Envelope
}

// exitError is the shared body of the five typed exit-code errors.
type exitError struct {
	exit int
	env  *Envelope
}

func (e *exitError) ExitCode() int       { return e.exit }
func (e *exitError) Envelope() *Envelope { return e.env }
func (e *exitError) message() string {
	if e.env != nil && e.env.Error != nil && e.env.Error.Message != "" {
		return e.env.Error.Message
	}
	return exitName(e.exit)
}

func exitName(exit int) string {
	switch exit {
	case ExitUsage:
		return "usage"
	case ExitConfigInvalid:
		return "invalid config"
	case ExitNotFound:
		return "not found"
	case ExitExternalFailure:
		return "external tool failure"
	case ExitCapabilityNotGranted:
		return "capability not granted"
	}
	return fmt.Sprintf("faust exit %d", exit)
}

// UsageError is exit 1: the faust command was misused.
type UsageError struct{ exitError }

func (e *UsageError) Error() string { return fmt.Sprintf("faust: usage: %s", e.message()) }

// ConfigInvalidError is exit 2: the manifest or machine config is invalid.
type ConfigInvalidError struct{ exitError }

func (e *ConfigInvalidError) Error() string {
	return fmt.Sprintf("faust: invalid config: %s", e.message())
}

// NotFoundError is exit 3: the manifest or a requested entity was not found.
type NotFoundError struct{ exitError }

func (e *NotFoundError) Error() string { return fmt.Sprintf("faust: not found: %s", e.message()) }

// ExternalFailureError is exit 4: an external tool failed.
type ExternalFailureError struct{ exitError }

func (e *ExternalFailureError) Error() string {
	return fmt.Sprintf("faust: external tool failure: %s", e.message())
}

// CapabilityNotGrantedError is exit 5: a capability was requested without a
// matching machine grant. (A guard deny verdict is NOT this error: it is a
// verdict served by GuardPreTool, not a failure.)
type CapabilityNotGrantedError struct{ exitError }

func (e *CapabilityNotGrantedError) Error() string {
	return fmt.Sprintf("faust: capability not granted: %s", e.message())
}

// MalformedError is a local parse failure: stdout was not exactly one
// faust/v1 JSON document, or the document contradicted the exit code. It
// carries no faust exit code.
type MalformedError struct {
	Reason string
	Raw    string
}

func (e *MalformedError) Error() string {
	raw := e.Raw
	if len(raw) > 120 {
		raw = raw[:120] + "…"
	}
	return fmt.Sprintf("faust: malformed envelope: %s (stdout: %q)", e.Reason, raw)
}

// BinaryError is a local condition: the jai_faust binary could not be found
// or run. It is deliberately NOT a FaustError — a missing binary never
// masquerades as a faust exit code inside 0-5.
type BinaryError struct {
	Path string
	Err  error
}

func (e *BinaryError) Error() string {
	return fmt.Sprintf("faust: cannot run jai_faust binary %q: %v", e.Path, e.Err)
}

func (e *BinaryError) Unwrap() error { return e.Err }

// MapExit maps a faust exit code to its typed error. Code 0 maps to nil;
// codes outside 0-5 are local anomalies and never silently accepted.
func MapExit(exit int, env *Envelope) error {
	switch exit {
	case ExitOK:
		return nil
	case ExitUsage:
		return &UsageError{exitError{exit: exit, env: env}}
	case ExitConfigInvalid:
		return &ConfigInvalidError{exitError{exit: exit, env: env}}
	case ExitNotFound:
		return &NotFoundError{exitError{exit: exit, env: env}}
	case ExitExternalFailure:
		return &ExternalFailureError{exitError{exit: exit, env: env}}
	case ExitCapabilityNotGranted:
		return &CapabilityNotGrantedError{exitError{exit: exit, env: env}}
	}
	return fmt.Errorf("faust: unknown exit code %d (the contract fixes 0-5; no code is ever added inside it)", exit)
}

// ParseEnvelope parses stdout as exactly one faust/v1 JSON document
// (SPEC §4.2). Anything else — invalid JSON, a foreign schema, a non-object
// document — is a *MalformedError.
func ParseEnvelope(stdout []byte) (*Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(stdout, &env); err != nil {
		return nil, &MalformedError{Reason: fmt.Sprintf("stdout is not one JSON document: %v", err), Raw: string(stdout)}
	}
	if env.Schema != Schema {
		return nil, &MalformedError{Reason: fmt.Sprintf("schema = %q, want %q", env.Schema, Schema), Raw: string(stdout)}
	}
	return &env, nil
}

// Client invokes the jai_faust binary over its public interfaces. Bin is
// the binary path; when empty it is resolved from PATH ("jai_faust") at
// call time. Every invocation runs with its working directory set to the
// target repo, so faust's default `./jai_faust.yml` resolves there.
type Client struct {
	// Bin is the jai_faust binary path (flag -faust-bin or env
	// PIP_FAUST_BIN in cmd/pip). Empty resolves from PATH at call time.
	Bin string
}

// binary resolves the binary path, failing with *BinaryError when it cannot
// be found.
func (c *Client) binary() (string, error) {
	if c.Bin != "" {
		return c.Bin, nil
	}
	path, err := exec.LookPath("jai_faust")
	if err != nil {
		return "", &BinaryError{Path: "jai_faust (PATH)", Err: err}
	}
	return path, nil
}

// run invokes the binary once in dir and returns the parsed envelope (when
// stdout carried one), the process exit code, and any local execution error.
func (c *Client) run(ctx context.Context, dir string, stdin []byte, args ...string) (*Envelope, int, error) {
	bin, err := c.binary()
	if err != nil {
		return nil, 0, err
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	// Bound the I/O drain too (R4-no-subprocess-deadline): with a caller
	// deadline, WaitDelay caps how long Wait reads the output pipes after
	// the context is done or the process exits — a child process that
	// outlives the killed binary and holds the pipes must not pin the call
	// past the deadline. No deadline keeps the default read-until-EOF
	// behavior for callers that carry none.
	if deadline, ok := ctx.Deadline(); ok {
		cmd.WaitDelay = time.Until(deadline)
	}
	cmd.Dir = dir
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}

	var exitErr *exec.ExitError
	switch {
	case runErr != nil && !errors.As(runErr, &exitErr):
		// The binary could not be started or was killed by a signal: a
		// local condition, never a faust exit code.
		return nil, 0, &BinaryError{Path: bin, Err: runErr}
	case exitErr != nil:
		// The binary ran and served an exit code.
	default:
		// Exit 0.
	}

	env, parseErr := ParseEnvelope(stdout.Bytes())
	if parseErr != nil {
		// A failure path may carry no parseable document; the exit code
		// still maps. On a success path the document is mandatory.
		if runErr == nil {
			return nil, 0, parseErr
		}
		env = nil
	}
	exit := 0
	if exitErr != nil {
		exit = exitErr.ExitCode()
	}
	return env, exit, nil
}

// read invokes one `--json` read command and returns its envelope. A
// non-zero exit maps to the typed error fixed by the contract.
func (c *Client) read(ctx context.Context, dir string, args ...string) (*Envelope, error) {
	env, exit, err := c.run(ctx, dir, nil, args...)
	if err != nil {
		return nil, err
	}
	if exit != ExitOK {
		return nil, MapExit(exit, env)
	}
	if env == nil {
		return nil, &MalformedError{Reason: "exit 0 with no envelope", Raw: ""}
	}
	if !env.OK {
		return nil, &MalformedError{Reason: fmt.Sprintf("exit 0 but envelope ok=false (error code %q)", env.ErrorCode()), Raw: ""}
	}
	return env, nil
}

// ErrorCode is the envelope error's code, or "" when there is none.
func (e *Envelope) ErrorCode() string {
	if e == nil || e.Error == nil {
		return ""
	}
	return e.Error.Code
}

// Show reads the working repo's contract: `jai_faust show --json`.
func (c *Client) Show(ctx context.Context, dir string) (*Envelope, error) {
	return c.read(ctx, dir, "show", "--json")
}

// Session reads the resolved session document: `jai_faust session --json`.
// Capabilities carry the store-computed grant status.
func (c *Client) Session(ctx context.Context, dir string) (*Envelope, error) {
	return c.read(ctx, dir, "session", "--json")
}

// Plan reads the resolved landing plan: `jai_faust plan --json`.
func (c *Client) Plan(ctx context.Context, dir string) (*Envelope, error) {
	return c.read(ctx, dir, "plan", "--json")
}

// ShowTask reads the task-routed contract slice:
// `jai_faust show --task "<task>" --json`.
func (c *Client) ShowTask(ctx context.Context, dir, task string) (*Envelope, error) {
	return c.read(ctx, dir, "show", "--task", task, "--json")
}

// Validate runs `jai_faust validate --manifest <path> --json` in dir. Both
// exit 0 and exit 2 return the parsed envelope with a nil error: exit 2 is
// the config iteration loop's input (the envelope's error.violations carries
// the violations to fix, jai_faust internal/manifest.Issue wire shape), and
// every other non-zero exit maps to its typed error via MapExit (exit 3
// not_found is the propose path: no manifest exists yet). Exit 0 requires
// ok=true — a disagreement fails closed as a *MalformedError.
func (c *Client) Validate(ctx context.Context, dir, manifestPath string) (*Envelope, error) {
	env, exit, err := c.run(ctx, dir, nil, "validate", "--manifest", manifestPath, "--json")
	if err != nil {
		return nil, err
	}
	if exit == ExitConfigInvalid {
		if env == nil {
			return nil, &MalformedError{Reason: "validate exit 2 with no envelope", Raw: ""}
		}
		return env, nil
	}
	if exit != ExitOK {
		return nil, MapExit(exit, env)
	}
	if env == nil {
		return nil, &MalformedError{Reason: "validate exit 0 with no envelope", Raw: ""}
	}
	if !env.OK {
		return nil, &MalformedError{
			Reason: fmt.Sprintf("validate exit 0 but envelope ok=false (error code %q): fail closed", env.ErrorCode()),
			Raw:    "",
		}
	}
	return env, nil
}

// GrantPropose runs `jai_faust grant --propose <cap-id>... --requested-by
// <by> --context <ctx> --json` in dir: the agent asks, the owner disposes.
// It records what was requested and by whom; it grants nothing — every
// consumption point keeps refusing (exit 5) until the owner runs `grant
// --allow` (the propose-only grant boundary). PIP NEVER calls `grant
// --allow`: this method exists only to write proposals. Exit 0 returns the
// envelope; every other exit maps to its typed error (exit 3: a capability
// is not declared in the manifest).
func (c *Client) GrantPropose(ctx context.Context, dir string, capIDs []string, requestedBy, context string) (*Envelope, error) {
	args := []string{"grant"}
	for _, id := range capIDs {
		args = append(args, "--propose", id)
	}
	args = append(args, "--requested-by", requestedBy, "--context", context, "--json")
	env, exit, err := c.run(ctx, dir, nil, args...)
	if err != nil {
		return nil, err
	}
	if exit != ExitOK {
		return nil, MapExit(exit, env)
	}
	if env == nil {
		return nil, &MalformedError{Reason: "grant --propose exit 0 with no envelope", Raw: ""}
	}
	if !env.OK {
		return nil, &MalformedError{
			Reason: fmt.Sprintf("grant --propose exit 0 but envelope ok=false (error code %q): fail closed", env.ErrorCode()),
			Raw:    "",
		}
	}
	return env, nil
}

// GuardPreTool judges one command line: `jai_faust guard --stage pre-tool
// --json`, the command line fed on stdin (the harness wiring the gate
// documents). It serves the deterministic verdict:
//
//   - exit 0: the allow verdict (data.decision must be "allow");
//   - exit 5: the deny verdict (data.decision must be "deny") — a verdict,
//     not an error;
//   - any other non-zero exit: the typed error fixed by the contract.
//
// An inconsistent document (exit 0 with decision deny, or exit 5 with
// decision allow) fails closed as a *MalformedError: the gate must never
// serve an allow it cannot trust.
func (c *Client) GuardPreTool(ctx context.Context, dir, cmdline string) (GuardVerdict, error) {
	env, exit, err := c.run(ctx, dir, []byte(cmdline+"\n"), "guard", "--stage", "pre-tool", "--json")
	if err != nil {
		return GuardVerdict{}, err
	}
	if exit != ExitOK && exit != ExitCapabilityNotGranted {
		return GuardVerdict{}, MapExit(exit, env)
	}
	if env == nil {
		return GuardVerdict{}, &MalformedError{Reason: fmt.Sprintf("guard exit %d with no envelope", exit), Raw: ""}
	}
	// The envelope's ok flag must agree with the verdict path: the allow
	// path (exit 0) carries ok=true, the deny path (exit 5) carries
	// ok=false with the guard_violations error. A disagreement is an
	// inconsistent document and fails closed — the gate must never serve
	// an allow it cannot trust (R3-guard-envelope-ok-unchecked /
	// R4-guard-ok-flag-unchecked).
	if exit == ExitOK && !env.OK {
		return GuardVerdict{}, &MalformedError{
			Reason: fmt.Sprintf("guard allow path (exit 0) with envelope ok=false (error code %q): fail closed", env.ErrorCode()),
			Raw:    "",
		}
	}
	if exit == ExitCapabilityNotGranted && env.OK {
		return GuardVerdict{}, &MalformedError{
			Reason: "guard deny path (exit 5) with envelope ok=true: fail closed",
			Raw:    "",
		}
	}
	var verdict GuardVerdict
	if len(env.Data) == 0 || string(env.Data) == "null" {
		return GuardVerdict{}, &MalformedError{Reason: "guard verdict carries no data", Raw: ""}
	}
	if err := json.Unmarshal(env.Data, &verdict); err != nil {
		return GuardVerdict{}, &MalformedError{Reason: fmt.Sprintf("guard verdict data: %v", err), Raw: string(env.Data)}
	}
	if verdict.Stage != "pre-tool" {
		return GuardVerdict{}, &MalformedError{Reason: fmt.Sprintf("verdict stage = %q, want pre-tool", verdict.Stage), Raw: ""}
	}
	wantDecision := "allow"
	if exit == ExitCapabilityNotGranted {
		wantDecision = "deny"
	}
	if verdict.Decision != wantDecision {
		return GuardVerdict{}, &MalformedError{
			Reason: fmt.Sprintf("exit %d with decision %q, want %q (fail closed)", exit, verdict.Decision, wantDecision),
			Raw:    "",
		}
	}
	return verdict, nil
}
