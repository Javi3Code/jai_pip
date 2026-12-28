// Package fathom is PIP's client for the jai_fathom discovery MCP surface:
// one bounded stdio session per operation against the `fathom-mcp-discovery`
// binary, in Go stdlib only.
//
// The discovery surface (jai_fathom core, bin `fathom-mcp-discovery` →
// dist/mcp/discovery-server.js) is a stdio MCP server — newline-delimited
// JSON-RPC 2.0 (the @modelcontextprotocol/sdk stdio transport): a client
// sends `initialize`, answers the handshake, sends the
// `notifications/initialized` notification, then issues requests
// (`tools/list`, `tools/call`). The surface exposes at most seven tools
// (fathom_discover, fathom_tools, fathom_invoke, fathom_element plus the
// three optional Rhizoma memory tools); this seam never hardcodes that list
// — Discover calls the server's own `tools/list` and parses what the server
// honestly answers.
//
// Binary resolution mirrors pip's flag→env→PATH convention (the
// internal/sandboxmcp precedent): the explicit Bin (a flag, when wired)
// wins, then env PIP_FATHOM_BIN, then PATH fathom-mcp-discovery. PIP never
// builds or vendors the binary; a missing binary is an honest *BinaryError
// naming the resolution surface and the owner action (build jai_fathom's
// discovery bin) — never a silent fallback, never a fabricated tool list.
//
// Fail-closed mapping (every failure is a NAMED error):
//
//   - missing or unrunnable binary → *BinaryError;
//   - malformed line, unexpected response shape (missing members, unknown
//     protocol version, id mismatch, pagination, oversized line), a
//     transport failure or a server that exits without answering →
//     *ProtocolError;
//   - a JSON-RPC error object answer → *RPCError;
//   - a session deadline → an error wrapping context.DeadlineExceeded
//     naming the timeout;
//   - an isError tool result (the surface's typed fail() discipline) →
//     *ToolError carrying the verbatim result document.
//
// Bounds: one JSON-RPC line is capped (maxLineBytes) — an oversized line is
// a named fail-closed error — and the captured stderr diagnostics are capped
// (maxStderrBytes): a breach observed by the end of the exchange fails the
// session with a named error even over a well-formed answer (capped
// diagnostics are never a clean session). One session is bounded by
// Client.Timeout (DefaultTimeout when unset): on the deadline the server's
// whole process group is killed — no orphan holds the pipes and nothing
// keeps running after its session died.
package fathom

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// BinEnvVar is pip's override for the jai_fathom discovery binary path
	// (flag → env → PATH).
	BinEnvVar = "PIP_FATHOM_BIN"

	// pathBinaryName is the PATH fallback name: the bin jai_fathom's core
	// package.json declares ("fathom-mcp-discovery" →
	// dist/mcp/discovery-server.js). PATH is a convenience fallback only —
	// the client never builds or vendors the binary.
	pathBinaryName = "fathom-mcp-discovery"

	// DefaultTimeout bounds one discovery session (spawn + handshake + one
	// call). A local node server handshake is fast; the bound covers a slow
	// cold start without letting a hung server pin the caller forever.
	DefaultTimeout = 30 * time.Second

	// maxLineBytes bounds one JSON-RPC line: the discovery tool listing
	// carries input schemas, but a larger single line is a transport anomaly
	// and fails closed. maxStderrBytes bounds the captured stderr
	// diagnostics (the server puts all diagnostics on stderr) the same way.
	maxLineBytes   = 4 << 20
	maxStderrBytes = 256 << 10
)

// supportedProtocolVersions are the MCP protocol versions the discovery
// surface accepts — the @modelcontextprotocol/sdk (v1.32.3, pinned in
// jai_fathom core) SUPPORTED_PROTOCOL_VERSIONS list. An initialize answer
// carrying any other version fails closed: the seam never guesses a
// dialect it cannot validate.
var supportedProtocolVersions = []string{
	"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05", "2024-10-07",
}

// negotiatedProtocolVersion is the version PIP requests in initialize (the
// SDK's DEFAULT_NEGOTIATED_PROTOCOL_VERSION — supported by every version
// above, so the handshake never depends on a future dialect).
const negotiatedProtocolVersion = "2025-03-26"

// BinaryError is a local condition: the fathom discovery binary could not be
// found or run. It never masquerades as a server verdict and never carries a
// fabricated tool list.
type BinaryError struct {
	Path string
	Err  error
}

func (e *BinaryError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("fathom: cannot run fathom discovery binary %q: %v", e.Path, e.Err)
	}
	return fmt.Sprintf(
		"fathom: fathom-mcp-discovery binary not found: set %s to the built jai_fathom discovery "+
			"binary (build it in the jai_fathom repo: cd core && pnpm build — the bin is "+
			"fathom-mcp-discovery → dist/mcp/discovery-server.js) or put %q on PATH",
		BinEnvVar, pathBinaryName)
}

func (e *BinaryError) Unwrap() error { return e.Err }

// ProtocolError is a transport/protocol anomaly: a malformed JSON-RPC line,
// an unexpected response shape (missing members, an unsupported protocol
// version, an id mismatch, an unsupported pagination cursor, an oversized
// line), or a server that exits without answering. Fail closed, never a
// partial success.
type ProtocolError struct{ Msg string }

func (e *ProtocolError) Error() string { return "fathom: " + e.Msg }

// RPCError is a JSON-RPC error object answer ({"code": N, "message": "..."}):
// the server rejected the request — a verdict from the transport, never a
// success.
type RPCError struct {
	Code    int
	Message string
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("fathom: discovery server answered a JSON-RPC error (code %d): %s", e.Code, e.Message)
}

// ToolError is the discovery surface's typed fail() discipline surfacing as a
// named error: a tools/call result carrying isError:true. Raw keeps the
// verbatim result document the server produced (the surface forwards real-
// server results exactly); Message carries the answer's text content.
type ToolError struct {
	Message string
	Raw     json.RawMessage
}

func (e *ToolError) Error() string {
	return "fathom: discovery tool answered isError: " + e.Message
}

// Tool is one entry of the discovery surface's own tool listing, parsed from
// the server's tools/list answer (name required; the rest carried when the
// server declares them). The seam never hardcodes the surface's tools.
type Tool struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// Discovery is the honest result of one discovery session: the server's own
// identity (serverInfo), the negotiated protocol version and the tools its
// tools/list answer carries — parsed from the server, never fabricated.
type Discovery struct {
	ServerName      string `json:"serverName"`
	ServerVersion   string `json:"serverVersion"`
	ProtocolVersion string `json:"protocolVersion"`
	ToolCount       int    `json:"toolCount"`
	Tools           []Tool `json:"tools"`
}

// ContentBlock is one entry of a tools/call result's content array.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// ToolCallResult is a successful tools/call answer (isError false).
type ToolCallResult struct {
	IsError bool           `json:"isError"`
	Content []ContentBlock `json:"content"`
}

// Client invokes the jai_fathom discovery surface: one spawn per operation.
// Bin is the discovery binary path (a flag, when wired); when empty it is
// resolved from env PIP_FATHOM_BIN, then PATH (fathom-mcp-discovery) at call
// time. Timeout bounds one session; zero or negative selects DefaultTimeout.
type Client struct {
	Bin     string
	Timeout time.Duration
}

// binary resolves the discovery binary: Bin → PIP_FATHOM_BIN → PATH
// fathom-mcp-discovery. A missing binary is an honest *BinaryError naming
// the resolution surface and the owner action — never a silent fallback.
func (c *Client) binary() (string, error) {
	if c.Bin != "" {
		return c.Bin, nil
	}
	if v := os.Getenv(BinEnvVar); v != "" {
		return v, nil
	}
	if path, err := exec.LookPath(pathBinaryName); err == nil {
		return path, nil
	}
	return "", &BinaryError{}
}

// Discover runs one bounded discovery session: spawn the discovery server,
// complete the MCP handshake (initialize → initialized notification), call
// the protocol-level tools/list and parse the server's honest answer — the
// discovery surface's own tools, never a hardcoded list. Every failure is a
// named error (BinaryError, ProtocolError, RPCError, timeout); a failure
// never returns a result.
func (c *Client) Discover(ctx context.Context) (*Discovery, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s, err := c.spawn(ctx, timeout)
	if err != nil {
		return nil, err
	}
	defer s.close()
	if err := s.handshake(); err != nil {
		return nil, err
	}
	result, err := s.request("tools/list", map[string]any{})
	if err != nil {
		return nil, err
	}
	// A stderr cap breach fails the session closed before the answer is
	// trusted: capped/truncated diagnostics are never a clean session.
	if err := s.stderrBoundError(); err != nil {
		return nil, err
	}
	return parseDiscovery(s, result)
}

// CallTool runs one bounded session calling a discovery-surface tool by name
// (tools/call). The result is the server's answer parsed honestly: a
// success result (isError false) is a ToolCallResult; an isError result —
// the surface's typed fail() discipline — is a named *ToolError carrying the
// verbatim result document. An empty tool name is a named error before any
// spawn.
func (c *Client) CallTool(ctx context.Context, name string, arguments map[string]any) (*ToolCallResult, error) {
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("fathom: CallTool requires a tool name")
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	s, err := c.spawn(ctx, timeout)
	if err != nil {
		return nil, err
	}
	defer s.close()
	if err := s.handshake(); err != nil {
		return nil, err
	}
	params := map[string]any{"name": name}
	if arguments != nil {
		params["arguments"] = arguments
	}
	result, err := s.request("tools/call", params)
	if err != nil {
		return nil, err
	}
	// A stderr cap breach fails the session closed before the answer is
	// trusted: capped/truncated diagnostics are never a clean session.
	if err := s.stderrBoundError(); err != nil {
		return nil, err
	}
	return parseCallResult(result)
}

// spawn resolves the binary and starts one discovery session: the server in
// its OWN process group (so a timed-out session kills its whole tree — no
// orphan holds the pipes) with bounded stdout line reads and bounded stderr
// capture. A deadline watcher kills the process group when the session ctx
// expires, so a hung server never outlives its session.
func (c *Client) spawn(ctx context.Context, timeout time.Duration) (*session, error) {
	bin, err := c.binary()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(bin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, &BinaryError{Path: bin, Err: err}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, &BinaryError{Path: bin, Err: err}
	}
	var stderr capBuffer
	stderr.limit, stderr.name = maxStderrBytes, "stderr"
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, &BinaryError{Path: bin, Err: err}
	}
	s := &session{cmd: cmd, ctx: ctx, stdin: stdin, stderr: &stderr, timeout: timeout}
	s.scanner = bufio.NewScanner(stdout)
	s.scanner.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	go func() {
		<-ctx.Done()
		// Deadline (or caller cancellation): kill the server's whole
		// process group, then the session's reads fail and the named
		// timeout/cancellation error surfaces.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}()
	return s, nil
}

// session is one spawned discovery server: the JSON-RPC request/response
// exchange over its stdio pipes.
type session struct {
	cmd     *exec.Cmd
	ctx     context.Context
	stdin   io.WriteCloser
	scanner *bufio.Scanner
	stderr  *capBuffer
	timeout time.Duration
	nextID  int

	serverName, serverVersion, protocolVersion string
}

// close kills the session's process group (idempotent: a timed-out session
// is already dead), closes stdin so a well-behaved server exits, and reaps.
func (s *session) close() {
	_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
	_ = s.stdin.Close()
	_ = s.cmd.Wait()
}

// request writes one JSON-RPC request and reads the matching answer: it
// skips server notifications (lines without an id), fails closed on a
// malformed line, an id mismatch, a missing jsonrpc version, an error
// object (a named *RPCError) or a result-less answer, and names the session
// timeout/cancellation when the ctx is done.
func (s *session) request(method string, params any) (json.RawMessage, error) {
	s.nextID++
	id := s.nextID
	line, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return nil, &ProtocolError{Msg: fmt.Sprintf("cannot encode the %q request: %v", method, err)}
	}
	if _, err := s.stdin.Write(append(line, '\n')); err != nil {
		return nil, s.transportError(fmt.Errorf("writing the %q request failed: %w", method, err))
	}
	for {
		raw, err := s.readLine()
		if err != nil {
			return nil, s.transportError(err)
		}
		result, err := s.matchResponse(id, raw)
		if errors.Is(err, errNotification) {
			continue // a server notification: skip it, keep waiting for the answer.
		}
		if err != nil {
			return nil, err
		}
		return result, nil
	}
}

// errNotification marks a line the client skips: a server notification
// (no id) — protocol-legal, never an answer.
var errNotification = errors.New("fathom: server notification (no id)")

// matchResponse validates one answer line against the expected request id
// and maps it: an error object is a named *RPCError; the result document is
// returned raw for the caller's strict parsing.
func (s *session) matchResponse(id int, raw []byte) (json.RawMessage, error) {
	var msg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &msg); err != nil {
		return nil, &ProtocolError{Msg: fmt.Sprintf("malformed JSON-RPC line: %v (line: %q)", err, truncate(string(raw), 120))}
	}
	if vRaw, ok := msg["jsonrpc"]; !ok {
		return nil, &ProtocolError{Msg: "JSON-RPC line carries no jsonrpc version: fail closed"}
	} else {
		var v string
		if err := json.Unmarshal(vRaw, &v); err != nil || v != "2.0" {
			return nil, &ProtocolError{Msg: fmt.Sprintf("JSON-RPC line carries jsonrpc %q, want \"2.0\": fail closed", string(vRaw))}
		}
	}
	idRaw, ok := msg["id"]
	if !ok {
		return nil, errNotification
	}
	var gotID int
	if err := json.Unmarshal(idRaw, &gotID); err != nil || gotID != id {
		return nil, &ProtocolError{Msg: fmt.Sprintf("answer id mismatch: expected %d, got %s: fail closed", id, truncate(string(idRaw), 40))}
	}
	if errRaw, ok := msg["error"]; ok {
		var rpcErr struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(errRaw, &rpcErr); err != nil {
			return nil, &ProtocolError{Msg: fmt.Sprintf("malformed JSON-RPC error object: %v (error: %q)", err, truncate(string(errRaw), 120))}
		}
		return nil, &RPCError{Code: rpcErr.Code, Message: rpcErr.Message}
	}
	resultRaw, ok := msg["result"]
	if !ok {
		return nil, &ProtocolError{Msg: "answer carries neither result nor error: fail closed"}
	}
	return resultRaw, nil
}

// readLine reads one bounded line from the server's stdout: EOF is the
// server closing the connection, an oversized token is the named line-bound
// breach, any other scanner error is a transport anomaly.
func (s *session) readLine() ([]byte, error) {
	if !s.scanner.Scan() {
		if err := s.scanner.Err(); err != nil {
			if errors.Is(err, bufio.ErrTooLong) {
				return nil, fmt.Errorf("discovery server line exceeded the %d-byte bound: %w", maxLineBytes, err)
			}
			return nil, err
		}
		return nil, errors.New("the discovery server closed the connection without answering")
	}
	return s.scanner.Bytes(), nil
}

// transportError maps a read/write failure through the session ctx: a
// deadline is the named session timeout (wrapping context.DeadlineExceeded),
// a cancellation is the named cancellation, anything else is a transport
// anomaly (*ProtocolError) carrying the bounded stderr diagnostics.
func (s *session) transportError(cause error) error {
	if err := s.ctx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("fathom: discovery session timed out: the server did not answer within %s: %w", s.timeout, err)
		}
		return fmt.Errorf("fathom: discovery session canceled: %w", err)
	}
	return &ProtocolError{Msg: fmt.Sprintf("discovery server transport failure: %v (stderr: %s)", cause, stderrTail(s.stderr.String()))}
}

// handshake completes the MCP initialize exchange: request initialize with
// the negotiated protocol version, validate the answer strictly (protocolVersion
// supported, capabilities and serverInfo present, serverInfo.name/version
// strings) and send the initialized notification.
func (s *session) handshake() error {
	params := map[string]any{
		"protocolVersion": negotiatedProtocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "pip", "version": "0.0.0"},
	}
	result, err := s.request("initialize", params)
	if err != nil {
		return err
	}
	keys, err := objectKeys(result)
	if err != nil {
		return err
	}
	for _, key := range []string{"protocolVersion", "capabilities", "serverInfo"} {
		if _, ok := keys[key]; !ok {
			return &ProtocolError{Msg: fmt.Sprintf("initialize result missing %q: fail closed", key)}
		}
	}
	var pv string
	if err := json.Unmarshal(keys["protocolVersion"], &pv); err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("initialize protocolVersion is not a string: %v (value: %q)", err, truncate(string(keys["protocolVersion"]), 40))}
	}
	if !slicesContains(supportedProtocolVersions, pv) {
		return &ProtocolError{Msg: fmt.Sprintf("initialize answered unsupported protocolVersion %q (supported: %s): fail closed", pv, strings.Join(supportedProtocolVersions, ", "))}
	}
	s.protocolVersion = pv
	siKeys, err := objectKeys(keys["serverInfo"])
	if err != nil {
		return err
	}
	for _, key := range []string{"name", "version"} {
		raw, ok := siKeys[key]
		if !ok {
			return &ProtocolError{Msg: fmt.Sprintf("serverInfo missing %q: fail closed", key)}
		}
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return &ProtocolError{Msg: fmt.Sprintf("serverInfo.%s is not a string: %v", key, err)}
		}
		if key == "name" {
			s.serverName = v
		} else {
			s.serverVersion = v
		}
	}
	// The initialized notification completes the handshake (no answer).
	notifyLine, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("cannot encode the initialized notification: %v", err)}
	}
	if _, err := s.stdin.Write(append(notifyLine, '\n')); err != nil {
		return &ProtocolError{Msg: fmt.Sprintf("writing the initialized notification failed: %v", err)}
	}
	return nil
}

// parseDiscovery maps the tools/list result strictly: tools must be an array
// of tool entries (name required, non-empty string; title/description
// optional strings; inputSchema an optional JSON object); a nextCursor is a
// pagination surface this bounded seam does not support — fail closed rather
// than truncate. Unknown extra fields on an entry are ignored (the MCP tool
// object carries more than the seam consumes); the consumed fields are
// strictly typed.
func parseDiscovery(s *session, result json.RawMessage) (*Discovery, error) {
	keys, err := objectKeys(result)
	if err != nil {
		return nil, err
	}
	if _, ok := keys["nextCursor"]; ok {
		return nil, &ProtocolError{Msg: "tools/list answered a nextCursor: pagination is not supported by this bounded seam — fail closed instead of truncating"}
	}
	toolsRaw, ok := keys["tools"]
	if !ok {
		return nil, &ProtocolError{Msg: `tools/list result carries no "tools": fail closed`}
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(toolsRaw, &entries); err != nil {
		return nil, &ProtocolError{Msg: fmt.Sprintf(`tools/list "tools" is not an array: %v`, err)}
	}
	tools := make([]Tool, 0, len(entries))
	for i, entry := range entries {
		tool, err := parseTool(entry)
		if err != nil {
			return nil, fmt.Errorf("fathom: tools/list entry %d: %w", i, err)
		}
		tools = append(tools, tool)
	}
	return &Discovery{
		ServerName:      s.serverName,
		ServerVersion:   s.serverVersion,
		ProtocolVersion: s.protocolVersion,
		ToolCount:       len(tools),
		Tools:           tools,
	}, nil
}

// parseTool maps one tools/list entry strictly: name required (non-empty
// string), title/description optional strings, inputSchema an optional JSON
// object.
func parseTool(raw json.RawMessage) (Tool, error) {
	keys, err := objectKeys(raw)
	if err != nil {
		return Tool{}, err
	}
	nameRaw, ok := keys["name"]
	if !ok {
		return Tool{}, &ProtocolError{Msg: `tool entry carries no "name": fail closed`}
	}
	var name string
	if err := json.Unmarshal(nameRaw, &name); err != nil || name == "" {
		return Tool{}, &ProtocolError{Msg: `tool entry "name" is not a non-empty string: fail closed`}
	}
	tool := Tool{Name: name}
	if v, ok := keys["title"]; ok {
		if err := json.Unmarshal(v, &tool.Title); err != nil {
			return Tool{}, &ProtocolError{Msg: fmt.Sprintf(`tool entry "title" is not a string: %v`, err)}
		}
	}
	if v, ok := keys["description"]; ok {
		if err := json.Unmarshal(v, &tool.Description); err != nil {
			return Tool{}, &ProtocolError{Msg: fmt.Sprintf(`tool entry "description" is not a string: %v`, err)}
		}
	}
	if v, ok := keys["inputSchema"]; ok {
		trimmed := bytes.TrimSpace(v)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			return Tool{}, &ProtocolError{Msg: `tool entry "inputSchema" is not a JSON object: fail closed`}
		}
		tool.InputSchema = append(json.RawMessage(nil), trimmed...)
	}
	return tool, nil
}

// parseCallResult maps a tools/call result strictly: content required (an
// array of blocks, each an object with a type string and an optional text
// string), isError an optional bool. An isError result is the surface's
// typed fail() discipline: a named *ToolError carrying the verbatim document
// and its text content — never a silent success.
func parseCallResult(result json.RawMessage) (*ToolCallResult, error) {
	keys, err := objectKeys(result)
	if err != nil {
		return nil, err
	}
	contentRaw, ok := keys["content"]
	if !ok {
		return nil, &ProtocolError{Msg: `tools/call result carries no "content": fail closed`}
	}
	var blocks []json.RawMessage
	if err := json.Unmarshal(contentRaw, &blocks); err != nil {
		return nil, &ProtocolError{Msg: fmt.Sprintf(`tools/call "content" is not an array: %v`, err)}
	}
	res := &ToolCallResult{Content: make([]ContentBlock, 0, len(blocks))}
	var texts []string
	for i, block := range blocks {
		bKeys, err := objectKeys(block)
		if err != nil {
			return nil, fmt.Errorf("fathom: tools/call content block %d: %w", i, err)
		}
		typeRaw, ok := bKeys["type"]
		if !ok {
			return nil, &ProtocolError{Msg: fmt.Sprintf("content block %d carries no type: fail closed", i)}
		}
		var blockType string
		if err := json.Unmarshal(typeRaw, &blockType); err != nil || blockType == "" {
			return nil, &ProtocolError{Msg: fmt.Sprintf("content block %d type is not a non-empty string: fail closed", i)}
		}
		cb := ContentBlock{Type: blockType}
		if v, ok := bKeys["text"]; ok {
			if err := json.Unmarshal(v, &cb.Text); err != nil {
				return nil, &ProtocolError{Msg: fmt.Sprintf("content block %d text is not a string: %v", i, err)}
			}
			if blockType == "text" {
				texts = append(texts, cb.Text)
			}
		}
		res.Content = append(res.Content, cb)
	}
	if v, ok := keys["isError"]; ok {
		if err := json.Unmarshal(v, &res.IsError); err != nil {
			return nil, &ProtocolError{Msg: fmt.Sprintf(`tools/call "isError" is not a bool: %v`, err)}
		}
	}
	if res.IsError {
		return nil, &ToolError{Message: strings.Join(texts, "\n"), Raw: append(json.RawMessage(nil), result...)}
	}
	return res, nil
}

// objectKeys parses one JSON object document and returns its top-level
// keys. Anything else — invalid JSON, a non-object — is malformed and fails
// closed.
func objectKeys(raw json.RawMessage) (map[string]json.RawMessage, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(raw, &keys); err != nil {
		return nil, &ProtocolError{Msg: fmt.Sprintf("malformed result document: %v (document: %q)", err, truncate(string(raw), 120))}
	}
	return keys, nil
}

// stderrBoundError reports a stderr cap breach as a named fail-closed error:
// the session's diagnostics are incomplete, so the answer is never trusted
// even when it is well-formed.
func (s *session) stderrBoundError() error {
	if s.stderr.breach.Load() {
		return &ProtocolError{Msg: fmt.Sprintf("discovery server %s exceeded the %d-byte bound: fail closed — capped diagnostics are never a clean session", s.stderr.name, maxStderrBytes)}
	}
	return nil
}

// capBuffer is the bounded stderr diagnostics capture: writes past the bound
// are refused and record a breach (atomic — the exec copy goroutine writes,
// the session reads at the end of the exchange). A recorded breach fails the
// session closed (stderrBoundError): capped/truncated diagnostics are never
// a clean session, even over a well-formed answer. (The protocol stream
// itself is bounded per line by the scanner's maxLineBytes.)
type capBuffer struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	limit  int
	name   string
	breach atomic.Bool
}

// boundError names the capture-bound breach: a transport anomaly, never a
// binary condition.
type boundError struct{ name string }

func (e *boundError) Error() string {
	return fmt.Sprintf("fathom: discovery server %s exceeded the bound: fail closed", e.name)
}

func (b *capBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len()+len(p) > b.limit {
		b.breach.Store(true)
		return 0, &boundError{name: b.name}
	}
	return b.buf.Write(p)
}

// String returns the captured diagnostics (for error messages).
func (b *capBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// stderrTail trims the captured stderr diagnostics for an error message (the
// server puts all diagnostics on stderr).
func stderrTail(stderr string) string {
	if tail := strings.TrimSpace(stderr); tail != "" {
		if len(tail) > 200 {
			tail = tail[len(tail)-200:]
		}
		return tail
	}
	return "-"
}

// slicesContains is the membership check for the supported protocol
// versions (kept local: stdlib-only surface, no dependency growth).
func slicesContains(list []string, v string) bool {
	for _, item := range list {
		if item == v {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
