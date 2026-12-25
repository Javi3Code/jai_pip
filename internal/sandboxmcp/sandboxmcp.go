// Package sandboxmcp is PIP's client for the jai_sandbox MCP boundary: one
// isolated exec over the jai_sandbox MCP server's (Go, cmd/jai-sandbox-mcp)
// stdio surface, in Go stdlib only.
//
// PIP consumes jai_sandbox strictly as a separate binary over the shared
// JAI_SANDBOX_MCP_BIN convention (jai_sandbox README, "MCP boundary —
// client convention (consumers)"): this client spawns the server binary,
// performs the `initialize` handshake (protocolVersion 2025-06-18) over
// newline-delimited JSON-RPC 2.0 on stdio, and drives one `tools/call
// sandbox_exec`. PIP never builds or vendors the server; the runtime
// dependency is the microsandbox `msb` CLI on PATH, which the server
// itself requires.
//
// Binary resolution mirrors pip's flag→env→PATH convention: the explicit
// Bin (a flag, when wired) wins, then env PIP_SANDBOX_MCP_BIN, then the
// shared convention env JAI_SANDBOX_MCP_BIN, then PATH — first the legacy
// name jai_sandbox_mcp_server, then the shipped name jai-sandbox-mcp (the
// binary the jai_sandbox repo builds from cmd/jai-sandbox-mcp). A missing
// binary is an honest *BinaryError naming the resolution surface — never a
// silent fallback, never a fake success.
//
// Fail-closed mapping (the convention's client rule: only a complete,
// well-formed response line may be trusted):
//
//   - success result {exitCode, signal, stdout, stderr} → Outcome success
//     (a non-zero exit code is data, still a success outcome);
//   - deny result {isError:true, denied} → Outcome denied — a verdict,
//     not an error (like the faust guard deny);
//   - JSON-RPC error, session timeout, transport loss, unexpected EOF,
//     malformed stdout, a foreign initialize handshake, an abnormal server
//     exit, or a missing binary → Outcome error, NEVER success.
//
// The egress policy is derived SERVER-SIDE from the allow list only. This
// client always sends allow=[] (deny-by-default) and never sends any
// client-supplied policy: a policy object is a bypass the server rejects
// with JSON-RPC error -32602, and PIP never offers one.
package sandboxmcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ProtocolVersion is the MCP protocol version the boundary speaks (the
// shared convention, jai_sandbox README).
const ProtocolVersion = "2025-06-18"

// The binary resolution surface: the shared convention env var and pip's
// override env var, then PATH.
const (
	// SharedBinEnvVar is the shared convention: the absolute path to the
	// built MCP server binary (jai_sandbox README).
	SharedBinEnvVar = "JAI_SANDBOX_MCP_BIN"
	// BinEnvVar is pip's override of the shared convention.
	BinEnvVar = "PIP_SANDBOX_MCP_BIN"
	// pathBinaryName and pathBinaryNameAlt are the PATH fallback names,
	// tried in this order. pathBinaryNameAlt is the shipped name: the
	// jai_sandbox repo builds cmd/jai-sandbox-mcp (hyphenated); the
	// underscore name is the legacy fallback. PATH is a convenience
	// fallback only — the client never builds or vendors the server.
	pathBinaryName    = "jai_sandbox_mcp_server"
	pathBinaryNameAlt = "jai-sandbox-mcp"
)

// DefaultTimeout is the session timeout when Client.Timeout is unset: a
// cold sandbox image pull can be slow (the jai_sandbox reference client
// allows 5 minutes).
const DefaultTimeout = 5 * time.Minute

// maxLineSize bounds one JSON-RPC line on stdout; a larger line is a
// transport anomaly and fails closed.
const maxLineSize = 16 * 1024 * 1024

// Kind is the fail-closed outcome kind of one sandbox_exec.
type Kind int

const (
	// KindSuccess is a complete, well-formed success result. A non-zero
	// exit code inside it is data, not a failure of the boundary.
	KindSuccess Kind = iota
	// KindDenied is the server's fail-closed deny verdict
	// {isError:true, denied} — a verdict, not an error.
	KindDenied
	// KindError is every other failure: a JSON-RPC error, a session
	// timeout, transport loss, unexpected EOF, malformed stdout, a foreign
	// handshake, an abnormal server exit, or a missing binary. Never a
	// success.
	KindError
)

func (k Kind) String() string {
	switch k {
	case KindSuccess:
		return "success"
	case KindDenied:
		return "denied"
	case KindError:
		return "error"
	}
	return fmt.Sprintf("kind(%d)", int(k))
}

// Result is the sandbox_exec success payload: {exitCode, signal, stdout,
// stderr}. exitCode/signal are null when the process was signal-killed or
// the exit status is unknown.
type Result struct {
	ExitCode *int   `json:"exitCode"`
	Signal   *int   `json:"signal"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
}

// Outcome is the fail-closed result of one sandbox_exec: exactly one of
// Result (KindSuccess), Denied (KindDenied) or Err (KindError) is
// populated.
type Outcome struct {
	Kind   Kind
	Result *Result
	Denied string
	Err    error
}

// BinaryError is a local condition: the jai_sandbox MCP server binary
// could not be found or run. It never masquerades as a server verdict.
type BinaryError struct {
	Path string
	Err  error
}

func (e *BinaryError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("sandboxmcp: cannot run jai_sandbox MCP server binary %q: %v", e.Path, e.Err)
	}
	return fmt.Sprintf("sandboxmcp: jai_sandbox MCP server binary not found: set %s (the shared convention) or %s, or put %q or %q on PATH", SharedBinEnvVar, BinEnvVar, pathBinaryName, pathBinaryNameAlt)
}

func (e *BinaryError) Unwrap() error { return e.Err }

// RPCError is a JSON-RPC error object from the server (e.g. -32602 for a
// client-supplied policy — the server rejects the bypass, never executes
// it).
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("JSON-RPC error %d: %s", e.Code, e.Message)
}

// Client invokes the jai_sandbox MCP server over its stdio surface. Bin is
// the server binary path (a flag, when wired); when empty it is resolved
// from env PIP_SANDBOX_MCP_BIN, then the shared convention env
// JAI_SANDBOX_MCP_BIN, then PATH (jai_sandbox_mcp_server, then the shipped
// name jai-sandbox-mcp) at call time. Timeout bounds one session
// (initialize + tools/call); zero or negative selects DefaultTimeout.
type Client struct {
	Bin     string
	Timeout time.Duration
}

// binary resolves the server binary: Bin → PIP_SANDBOX_MCP_BIN →
// JAI_SANDBOX_MCP_BIN → PATH jai_sandbox_mcp_server → PATH jai-sandbox-mcp.
// A missing binary is an honest *BinaryError naming the resolution surface.
func (c *Client) binary() (string, error) {
	if c.Bin != "" {
		return c.Bin, nil
	}
	if v := os.Getenv(BinEnvVar); v != "" {
		return v, nil
	}
	if v := os.Getenv(SharedBinEnvVar); v != "" {
		return v, nil
	}
	for _, name := range []string{pathBinaryName, pathBinaryNameAlt} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", &BinaryError{}
}

// execArguments is the sandbox_exec argument object, nested under
// `arguments` in the standard MCP tools/call envelope. Allow is always the
// empty list (deny-by-default): the egress policy is derived server-side
// from allow only, and a client-supplied policy is a bypass the server
// rejects.
type execArguments struct {
	Command   []string `json:"command"`
	Allow     []string `json:"allow"`
	TimeoutMs *int     `json:"timeoutMs,omitempty"`
}

// toolsCallParams is the standard MCP envelope: the tool name flat on
// params, the tool arguments nested under `arguments`.
type toolsCallParams struct {
	Name      string        `json:"name"`
	Arguments execArguments `json:"arguments"`
}

// rpcRequest is one newline-delimited JSON-RPC 2.0 message. ID is omitted
// for notifications (which owe no response).
type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id,omitempty"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

// rpcResponse is one response line from the server.
type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *RPCError       `json:"error"`
}

// initializeParams is the MCP initialize handshake payload.
type initializeParams struct {
	ProtocolVersion string         `json:"protocolVersion"`
	Capabilities    map[string]any `json:"capabilities"`
	ClientInfo      clientInfo     `json:"clientInfo"`
}

type clientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Exec runs ONE isolated exec through the boundary: it spawns the server,
// performs the initialize handshake, and drives one `tools/call
// sandbox_exec` with the standard nested envelope — allow always []
// (deny-by-default), no client-supplied policy ever sent. timeoutMs is the
// optional guest timeout in milliseconds; zero or negative omits it (the
// server default applies).
//
// The mapping is fail closed: only a complete, well-formed success result
// is a success outcome; the server's deny result is a denied verdict;
// everything else (JSON-RPC error, timeout, transport loss, unexpected
// EOF, malformed stdout, foreign handshake, abnormal server exit, missing
// binary) is an error outcome — never a success.
//
// Every failure path reaps the child process and closes the pipes: a
// failed session never leaves a zombie or a leaked stdout/stderr pipe.
func (c *Client) Exec(ctx context.Context, command []string, timeoutMs int) (Outcome, error) {
	fail := func(err error) (Outcome, error) {
		return Outcome{Kind: KindError, Err: err}, err
	}
	bin, err := c.binary()
	if err != nil {
		return fail(err)
	}
	if len(command) == 0 {
		return fail(errors.New("sandboxmcp: sandbox_exec requires a non-empty command"))
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(&BinaryError{Path: bin, Err: err})
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(&BinaryError{Path: bin, Err: err})
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf
	if err := cmd.Start(); err != nil {
		return fail(&BinaryError{Path: bin, Err: err})
	}
	// reap closes the pipes and reaps the child process. EVERY failure
	// path after Start must reap: returning without cmd.Wait() leaves the
	// killed child a zombie and leaks its stdout/stderr copy goroutines
	// (review advisory A2). The success path reaps exactly once, at step 3.
	reap := func() {
		stdin.Close()
		_ = cmd.Wait()
	}

	args := execArguments{Command: command, Allow: []string{}}
	if timeoutMs > 0 {
		args.TimeoutMs = &timeoutMs
	}
	requests := []rpcRequest{
		{
			JSONRPC: "2.0",
			ID:      1,
			Method:  "initialize",
			Params: initializeParams{
				ProtocolVersion: ProtocolVersion,
				Capabilities:    map[string]any{},
				ClientInfo:      clientInfo{Name: "pip", Version: "0.0.0"},
			},
		},
		// The MCP initialized notification: it owes no response.
		{JSONRPC: "2.0", Method: "notifications/initialized"},
		{
			JSONRPC: "2.0",
			ID:      2,
			Method:  "tools/call",
			Params:  toolsCallParams{Name: "sandbox_exec", Arguments: args},
		},
	}
	// Session shape (the jai_sandbox reference client): write the request
	// lines in order, close stdin (EOF), collect the responses — the
	// server flushes after every response.
	for _, req := range requests {
		line, err := json.Marshal(req)
		if err != nil {
			reap()
			return fail(fmt.Errorf("sandboxmcp: encoding request %s: %w", req.Method, err))
		}
		if _, err := stdin.Write(append(line, '\n')); err != nil {
			reap()
			return fail(&transportError{Bin: bin, Err: fmt.Errorf("writing request %s: %w", req.Method, err), Stderr: stderrBuf.String()})
		}
	}
	stdin.Close()

	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineSize)

	// 1. The initialize handshake: the response must be well-formed,
	// carry our id, and negotiate the convention's protocol version.
	initLine, err := nextLine(sc)
	if err != nil {
		reap()
		return fail(&transportError{Bin: bin, Err: err, Stderr: stderrBuf.String()})
	}
	initResp, err := parseResponse(initLine)
	if err != nil {
		reap()
		return fail(err)
	}
	if initResp.Error != nil {
		reap()
		return fail(fmt.Errorf("sandboxmcp: initialize failed: %w", initResp.Error))
	}
	if !idMatches(initResp.ID, 1) {
		reap()
		return fail(fmt.Errorf("sandboxmcp: initialize response id = %s, want 1: fail closed", initResp.ID))
	}
	var initResult struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	if err := json.Unmarshal(initResp.Result, &initResult); err != nil {
		reap()
		return fail(fmt.Errorf("sandboxmcp: initialize result is malformed: %w", err))
	}
	if initResult.ProtocolVersion != ProtocolVersion {
		reap()
		return fail(fmt.Errorf("sandboxmcp: initialize negotiated protocolVersion %q, want %q: fail closed", initResult.ProtocolVersion, ProtocolVersion))
	}

	// 2. The tools/call response: well-formed, our id, mapped fail closed.
	callLine, err := nextLine(sc)
	if err != nil {
		reap()
		return fail(&transportError{Bin: bin, Err: err, Stderr: stderrBuf.String()})
	}
	callResp, err := parseResponse(callLine)
	if err != nil {
		reap()
		return fail(err)
	}
	if callResp.Error != nil {
		reap()
		return fail(fmt.Errorf("sandboxmcp: sandbox_exec: %w", callResp.Error))
	}
	if !idMatches(callResp.ID, 2) {
		reap()
		return fail(fmt.Errorf("sandboxmcp: tools/call response id = %s, want 2: fail closed", callResp.ID))
	}
	outcome, err := mapToolResult(callResp.Result)
	if err != nil {
		reap()
		return fail(err)
	}

	// 3. The session must end cleanly: a timeout, a killed server, or a
	// non-zero exit is a transport-level failure — never a success.
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return fail(fmt.Errorf("sandboxmcp: session timed out after %s: %w", timeout, ctx.Err()))
	}
	if waitErr != nil {
		return fail(&transportError{Bin: bin, Err: fmt.Errorf("MCP server exited abnormally: %w", waitErr), Stderr: stderrBuf.String()})
	}
	return outcome, nil
}

// transportError is a session-level transport failure: the server could
// not be talked to (write failure, unexpected EOF, abnormal exit). Per the
// convention it is a failure — deny, never success.
type transportError struct {
	Bin    string
	Err    error
	Stderr string
}

func (e *transportError) Error() string {
	msg := fmt.Sprintf("sandboxmcp: MCP server transport failure (%s): %v", e.Bin, e.Err)
	if tail := strings.TrimSpace(e.Stderr); tail != "" {
		if len(tail) > 200 {
			tail = tail[len(tail)-200:]
		}
		msg += fmt.Sprintf(" (stderr: %s)", tail)
	}
	return msg
}

func (e *transportError) Unwrap() error { return e.Err }

// nextLine reads the next non-empty stdout line. An unexpected EOF or a
// scanner failure is a transport loss.
func nextLine(sc *bufio.Scanner) (string, error) {
	for sc.Scan() {
		if line := strings.TrimSpace(sc.Text()); line != "" {
			return line, nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", fmt.Errorf("reading server stdout: %w", err)
	}
	return "", errors.New("unexpected EOF: the server closed stdout without a complete response line")
}

// parseResponse parses one response line as JSON-RPC 2.0. Anything else —
// invalid JSON, a foreign jsonrpc version — is malformed and fails closed.
func parseResponse(line string) (*rpcResponse, error) {
	var resp rpcResponse
	if err := json.Unmarshal([]byte(line), &resp); err != nil {
		return nil, fmt.Errorf("sandboxmcp: malformed response line: %w (line: %q)", err, truncate(line, 120))
	}
	if resp.JSONRPC != "2.0" {
		return nil, fmt.Errorf("sandboxmcp: malformed response line: jsonrpc = %q, want 2.0", resp.JSONRPC)
	}
	return &resp, nil
}

// idMatches reports whether a response id equals the wanted request id.
func idMatches(id json.RawMessage, want int) bool {
	var got int
	return id != nil && json.Unmarshal(id, &got) == nil && got == want
}

// mapToolResult maps the tools/call result fail closed:
//
//   - {isError:true, denied} → denied verdict;
//   - a complete success result {exitCode, signal, stdout, stderr} →
//     success (a non-zero exit code is data);
//   - anything else (a missing or malformed result, a deny without a
//     denied reason) → error, never success.
func mapToolResult(raw json.RawMessage) (Outcome, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return Outcome{}, fmt.Errorf("sandboxmcp: sandbox_exec result is missing")
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return Outcome{}, fmt.Errorf("sandboxmcp: sandbox_exec result is malformed: %w", err)
	}
	if rawIsError, ok := keys["isError"]; ok {
		var isError bool
		if err := json.Unmarshal(rawIsError, &isError); err != nil {
			return Outcome{}, fmt.Errorf("sandboxmcp: sandbox_exec result isError is malformed: %w", err)
		}
		if !isError {
			return Outcome{}, fmt.Errorf("sandboxmcp: sandbox_exec result isError=false: unexpected shape, fail closed")
		}
		deniedRaw, ok := keys["denied"]
		if !ok {
			return Outcome{}, fmt.Errorf("sandboxmcp: deny result carries no denied reason: fail closed")
		}
		var denied string
		if err := json.Unmarshal(deniedRaw, &denied); err != nil {
			return Outcome{}, fmt.Errorf("sandboxmcp: deny result denied is malformed: %w", err)
		}
		return Outcome{Kind: KindDenied, Denied: denied}, nil
	}
	// A success result must carry every member; a partial document is
	// malformed and fails closed.
	for _, key := range []string{"exitCode", "signal", "stdout", "stderr"} {
		if _, ok := keys[key]; !ok {
			return Outcome{}, fmt.Errorf("sandboxmcp: success result missing %q: fail closed", key)
		}
	}
	var res Result
	if err := json.Unmarshal(raw, &res); err != nil {
		return Outcome{}, fmt.Errorf("sandboxmcp: success result is malformed: %w", err)
	}
	return Outcome{Kind: KindSuccess, Result: &res}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
