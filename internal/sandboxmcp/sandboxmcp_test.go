package sandboxmcp

// Tests for the jai_sandbox MCP boundary client.
//
// Two layers, mirroring the repo's hermetic/skip-cleanly pattern
// (cmd/pip/hermetic_test.go) and the JAI_SANDBOX_INTEGRATION gate:
//
//   - Fail-closed mapping unit tests run against a FAKE MCP server with no
//     msb and no built binary: the fake server is this test binary
//     re-executed in server mode (TestMain intercepts the mode env var), so
//     the deny / JSON-RPC-error / malformed-stdout / transport-loss /
//     timeout / bad-handshake mappings are covered hermetically.
//   - The real-boundary test (one isolated exec through the actual jai_sandbox
//     MCP server (Go, cmd/jai-sandbox-mcp) over msb) SKIPS CLEANLY when
//     $JAI_SANDBOX_MCP_BIN or msb
//     is absent, exactly like the jai_sandbox integration gate.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fakeServerEnv selects the fake-server mode when this test binary is
// re-executed as the fake MCP server (TestMain).
const fakeServerEnv = "SANDBOXMCPT_TEST_SERVER"

// captureEnv names the file the fake server writes the raw tools/call
// params to, so tests can assert the exact wire envelope.
const captureEnv = "SANDBOXMCPT_TEST_CAPTURE"

// serverPidEnv names the file the fake server writes its own pid to, so a
// test can assert the client reaped it (no zombie) after a failed session.
const serverPidEnv = "SANDBOXMCPT_TEST_SERVER_PID"

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeServerEnv); mode != "" {
		os.Exit(fakeServer(mode))
	}
	os.Exit(m.Run())
}

// fakeServer is the fake MCP server: newline-delimited JSON-RPC 2.0 on
// stdio, one response per request, flush-after-every-response like the real
// server. The mode selects the tools/call behavior; the initialize
// handshake is answered per mode too (bad-init answers a foreign
// protocolVersion).
func fakeServer(mode string) int {
	if path := os.Getenv(serverPidEnv); path != "" {
		if f, err := os.Create(path); err == nil {
			fmt.Fprintf(f, "%d", os.Getpid())
			f.Close()
		}
	}
	respond := func(line string) { fmt.Fprintln(os.Stdout, line) }
	respondInitialize := func(id string) {
		version := "2025-06-18"
		if mode == "bad-init" {
			version = "1999-01-01"
		}
		respond(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q,"capabilities":{"tools":{"listChanged":false}},"serverInfo":{"name":"jai_sandbox","version":"0.1.0"}}}`, id, version))
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var msg struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			respond(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}`)
			continue
		}
		id := string(msg.ID)
		switch msg.Method {
		case "initialize":
			respondInitialize(id)
		case "notifications/initialized":
			// A notification owes no response.
		case "tools/call":
			if mode == "eof" {
				// Transport loss: exit without answering the call.
				os.Exit(0)
			}
			if mode == "timeout" {
				// Never answer: the client's session timeout must fire.
				time.Sleep(30 * time.Second)
				continue
			}
			if path := os.Getenv(captureEnv); path != "" {
				if err := os.WriteFile(path, msg.Params, 0o644); err != nil {
					fmt.Fprintf(os.Stderr, "fake server: capture: %v\n", err)
				}
			}
			switch mode {
			case "success":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":0,"signal":null,"stdout":"hi\n","stderr":""}}`)
			case "deny":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"isError":true,"denied":"egress policy denied the spawn"}}`)
			case "rpc-error":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"error":{"code":-32602,"message":"client-supplied policy is a bypass; rejected"}}`)
			case "malformed":
				respond("this is not JSON-RPC")
			case "id-mismatch":
				respond(`{"jsonrpc":"2.0","id":99,"result":{"exitCode":0,"signal":null,"stdout":"","stderr":""}}`)
			case "exit-nonzero":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":0,"signal":null,"stdout":"","stderr":""}}`)
				os.Exit(3)
			// A3: the untested mapToolResult fail-closed branches, one mode
			// per branch, plus the non-zero-exitCode-is-data success mapping.
			case "missing-member":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":0,"signal":null,"stdout":"hi\n"}}`)
			case "iserror-false":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"isError":false,"denied":"looks like a deny but is not"}}`)
			case "deny-no-reason":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"isError":true}}`)
			case "null-result":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":null}`)
			case "no-result":
				respond(`{"jsonrpc":"2.0","id":` + id + `}`)
			case "exitcode-data":
				respond(`{"jsonrpc":"2.0","id":` + id + `,"result":{"exitCode":3,"signal":null,"stdout":"three\n","stderr":""}}`)
			default:
				fmt.Fprintf(os.Stderr, "fake server: unknown mode %q\n", mode)
				os.Exit(2)
			}
		default:
			respond(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32601,"method":"%s","message":"method not found"}}`, id, msg.Method))
		}
	}
	return 0
}

// fakeClient returns a Client wired to this test binary re-executed as the
// fake MCP server in the given mode.
func fakeClient(t *testing.T, mode string) *Client {
	t.Helper()
	t.Setenv(fakeServerEnv, mode)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test binary: %v", err)
	}
	return &Client{Bin: exe, Timeout: 15 * time.Second}
}

// TestExecSuccessMapping pins the success mapping: a well-formed success
// result {exitCode, signal, stdout, stderr} is a success outcome, and the
// wire envelope is the standard NESTED one — name flat on params, tool
// arguments under `arguments`, allow always [] (deny-by-default), no
// client-supplied policy anywhere, timeoutMs omitted when unset.
func TestExecSuccessMapping(t *testing.T) {
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(captureEnv, capture)
	c := fakeClient(t, "success")

	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err != nil {
		t.Fatalf("Exec: unexpected error: %v", err)
	}
	if outcome.Kind != KindSuccess {
		t.Fatalf("outcome kind = %v, want success (denied=%q err=%v)", outcome.Kind, outcome.Denied, outcome.Err)
	}
	if outcome.Result == nil {
		t.Fatal("success outcome carries no result")
	}
	if outcome.Result.ExitCode == nil || *outcome.Result.ExitCode != 0 {
		t.Errorf("exitCode = %v, want 0", outcome.Result.ExitCode)
	}
	if outcome.Result.Stdout != "hi\n" {
		t.Errorf("stdout = %q, want %q", outcome.Result.Stdout, "hi\n")
	}

	// The wire envelope: nested arguments, deny-by-default allow.
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured tools/call params: %v", err)
	}
	var params map[string]json.RawMessage
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("captured params are not JSON: %v", err)
	}
	var name string
	if err := json.Unmarshal(params["name"], &name); err != nil || name != "sandbox_exec" {
		t.Errorf("params.name = %s (err %v), want sandbox_exec", raw, err)
	}
	argsRaw, ok := params["arguments"]
	if !ok {
		t.Fatalf("params.arguments missing (tool arguments must be NESTED under `arguments`): %s", raw)
	}
	var args map[string]json.RawMessage
	if err := json.Unmarshal(argsRaw, &args); err != nil {
		t.Fatalf("params.arguments is not an object: %v", err)
	}
	var command []string
	if err := json.Unmarshal(args["command"], &command); err != nil || !reflect.DeepEqual(command, []string{"echo", "hi"}) {
		t.Errorf("arguments.command = %s (err %v), want [echo hi]", args["command"], err)
	}
	allowRaw, ok := args["allow"]
	if !ok {
		t.Errorf("arguments.allow missing: deny-by-default must always send an explicit empty allow list: %s", argsRaw)
	} else {
		var allow []string
		if err := json.Unmarshal(allowRaw, &allow); err != nil || len(allow) != 0 {
			t.Errorf("arguments.allow = %s (err %v), want []", allowRaw, err)
		}
	}
	if _, ok := args["policy"]; ok {
		t.Errorf("arguments carries a client-supplied policy (bypass): %s", argsRaw)
	}
	if _, ok := params["policy"]; ok {
		t.Errorf("params carries a flat client-supplied policy (bypass): %s", raw)
	}
	if _, ok := args["timeoutMs"]; ok {
		t.Errorf("arguments.timeoutMs sent with timeoutMs=0, want omitted: %s", argsRaw)
	}
}

// TestExecTimeoutMsSent pins the optional timeoutMs argument: when set it
// rides inside the nested arguments.
func TestExecTimeoutMsSent(t *testing.T) {
	capture := filepath.Join(t.TempDir(), "params.json")
	t.Setenv(captureEnv, capture)
	c := fakeClient(t, "success")

	if _, err := c.Exec(context.Background(), []string{"echo", "hi"}, 1500); err != nil {
		t.Fatalf("Exec: unexpected error: %v", err)
	}
	raw, err := os.ReadFile(capture)
	if err != nil {
		t.Fatalf("read captured tools/call params: %v", err)
	}
	var params struct {
		Arguments struct {
			TimeoutMs *int `json:"timeoutMs"`
		} `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		t.Fatalf("captured params: %v", err)
	}
	if params.Arguments.TimeoutMs == nil || *params.Arguments.TimeoutMs != 1500 {
		t.Errorf("arguments.timeoutMs = %v, want 1500", params.Arguments.TimeoutMs)
	}
}

// TestExecDeniedMapping pins the deny mapping: the fail-closed deny result
// {isError:true, denied} is a denied verdict — never a success, and not an
// error either (a verdict, like the faust guard deny).
func TestExecDeniedMapping(t *testing.T) {
	c := fakeClient(t, "deny")
	outcome, err := c.Exec(context.Background(), []string{"wget", "https://example.com"}, 0)
	if err != nil {
		t.Fatalf("Exec: a deny verdict is not an error: %v", err)
	}
	if outcome.Kind != KindDenied {
		t.Fatalf("outcome kind = %v, want denied (err=%v)", outcome.Kind, outcome.Err)
	}
	if outcome.Denied != "egress policy denied the spawn" {
		t.Errorf("denied reason = %q", outcome.Denied)
	}
	if outcome.Result != nil {
		t.Errorf("denied outcome carries a result: %+v", outcome.Result)
	}
}

// TestExecRPCErrorMapping pins the JSON-RPC-error mapping: a JSON-RPC
// error (e.g. -32602 for a client-supplied policy) is an error outcome,
// never a success.
func TestExecRPCErrorMapping(t *testing.T) {
	c := fakeClient(t, "rpc-error")
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("JSON-RPC error outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if outcome.Err != err {
		t.Errorf("outcome.Err (%v) != returned error (%v)", outcome.Err, err)
	}
	if !strings.Contains(err.Error(), "-32602") {
		t.Errorf("error does not name the JSON-RPC code: %v", err)
	}
}

// TestExecMalformedStdoutMapping pins the malformed-stdout mapping: a
// response line that is not valid JSON-RPC is an error outcome, never a
// success.
func TestExecMalformedStdoutMapping(t *testing.T) {
	c := fakeClient(t, "malformed")
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("malformed stdout outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecTransportLossMapping pins the fail-closed transport rule: the
// server exiting without answering the call (unexpected EOF / transport
// loss) is a failure — never a success.
func TestExecTransportLossMapping(t *testing.T) {
	c := fakeClient(t, "eof")
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("transport loss outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecTimeoutMapping pins the timeout mapping: a server that never
// answers fires the session timeout as an error outcome, never a success.
func TestExecTimeoutMapping(t *testing.T) {
	c := fakeClient(t, "timeout")
	c.Timeout = 300 * time.Millisecond
	start := time.Now()
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("timeout outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("timeout took %v; the session timeout did not fire", elapsed)
	}
}

// TestExecBadInitializeMapping pins the handshake check: a server answering
// a foreign protocolVersion fails the session (fail closed), never proceeds
// to a success.
func TestExecBadInitializeMapping(t *testing.T) {
	c := fakeClient(t, "bad-init")
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("bad initialize outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if !strings.Contains(err.Error(), ProtocolVersion) {
		t.Errorf("error does not name the wanted protocol version: %v", err)
	}
}

// TestExecServerExitNonZeroMapping pins the abnormal-exit mapping: a server
// that exits non-zero is a transport-level failure even when its response
// lines were well-formed — never a success.
func TestExecServerExitNonZeroMapping(t *testing.T) {
	c := fakeClient(t, "exit-nonzero")
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("non-zero server exit outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecIDMismatchMapping pins the response-identity check: a response
// whose id does not match the request is not trusted — never a success.
func TestExecIDMismatchMapping(t *testing.T) {
	c := fakeClient(t, "id-mismatch")
	outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
	if err == nil {
		t.Fatal("id-mismatch outcome returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
}

// TestExecEmptyCommandRejected pins the local validation: an empty command
// is refused honestly without spawning the server.
func TestExecEmptyCommandRejected(t *testing.T) {
	c := fakeClient(t, "success") // would answer fine; must never be reached
	outcome, err := c.Exec(context.Background(), nil, 0)
	if err == nil {
		t.Fatal("empty command returned no error")
	}
	if outcome.Kind != KindError {
		t.Errorf("outcome kind = %v, want error", outcome.Kind)
	}
	if !strings.Contains(err.Error(), "command") {
		t.Errorf("error does not name the command condition: %v", err)
	}
}

// TestBinaryResolution pins the flag→env→PATH resolution: the explicit Bin
// wins, then PIP_SANDBOX_MCP_BIN, then the shared JAI_SANDBOX_MCP_BIN
// convention, then PATH — first the legacy name jai_sandbox_mcp_server, then
// the shipped name jai-sandbox-mcp (the binary the jai_sandbox repo builds
// from cmd/jai-sandbox-mcp); with none available the failure is honest and
// names the whole resolution surface.
func TestBinaryResolution(t *testing.T) {
	t.Setenv(BinEnvVar, "/declared/pip-bin")
	t.Setenv(SharedBinEnvVar, "/declared/shared-bin")

	if got, err := (&Client{Bin: "/flag/bin"}).binary(); err != nil || got != "/flag/bin" {
		t.Errorf("Bin = %q (err %v), want /flag/bin", got, err)
	}
	if got, err := (&Client{}).binary(); err != nil || got != "/declared/pip-bin" {
		t.Errorf("PIP env = %q (err %v), want /declared/pip-bin", got, err)
	}
	t.Setenv(BinEnvVar, "")
	if got, err := (&Client{}).binary(); err != nil || got != "/declared/shared-bin" {
		t.Errorf("shared env = %q (err %v), want /declared/shared-bin", got, err)
	}

	// PATH fallback: a pre-existing binary named jai_sandbox_mcp_server on
	// PATH resolves (the client never builds or vendors the server).
	dir := t.TempDir()
	bin := filepath.Join(dir, "jai_sandbox_mcp_server")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake PATH binary: %v", err)
	}
	t.Setenv(SharedBinEnvVar, "")
	t.Setenv("PATH", dir)
	if got, err := (&Client{}).binary(); err != nil || got != bin {
		t.Errorf("PATH fallback = %q (err %v), want %q", got, err, bin)
	}

	// The shipped name: the jai_sandbox repo builds cmd/jai-sandbox-mcp
	// (hyphenated). With only that name on PATH it resolves too.
	hdir := t.TempDir()
	hbin := filepath.Join(hdir, "jai-sandbox-mcp")
	if err := os.WriteFile(hbin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake hyphenated PATH binary: %v", err)
	}
	t.Setenv("PATH", hdir)
	if got, err := (&Client{}).binary(); err != nil || got != hbin {
		t.Errorf("shipped-name PATH fallback = %q (err %v), want %q", got, err, hbin)
	}

	// Precedence: when both PATH names exist, the first name in the
	// documented order (jai_sandbox_mcp_server) wins.
	both := t.TempDir()
	first := filepath.Join(both, "jai_sandbox_mcp_server")
	second := filepath.Join(both, "jai-sandbox-mcp")
	for _, p := range []string{first, second} {
		if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatalf("write PATH binaries: %v", err)
		}
	}
	t.Setenv("PATH", both)
	if got, err := (&Client{}).binary(); err != nil || got != first {
		t.Errorf("both PATH names present = %q (err %v), want the first documented name %q", got, err, first)
	}

	// Nothing available: honest failure naming the resolution surface —
	// both env vars AND both PATH names.
	t.Setenv("PATH", t.TempDir())
	_, err := (&Client{}).binary()
	if err == nil {
		t.Fatal("missing binary returned no error")
	}
	var binErr *BinaryError
	if !asBinaryError(err, &binErr) {
		t.Fatalf("error is not a *BinaryError: %T %v", err, err)
	}
	for _, want := range []string{SharedBinEnvVar, BinEnvVar, "jai_sandbox_mcp_server", "jai-sandbox-mcp"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("missing-binary error does not name %s: %v", want, err)
		}
	}
}

func asBinaryError(err error, target **BinaryError) bool {
	if e, ok := err.(*BinaryError); ok {
		*target = e
		return true
	}
	return false
}

// TestExecFailureReapsChild pins advisory A2 (reliability R3-002): every
// failing session reaps its child — no zombie left behind — and leaks no
// pipes (the client's fd table does not grow across repeated failed
// sessions). The fake server records its pid; after the failed session,
// Wait4 must report ECHILD (the client reaped it), never a zombie status.
func TestExecFailureReapsChild(t *testing.T) {
	modes := []string{"malformed", "id-mismatch", "eof", "rpc-error", "exit-nonzero", "bad-init"}
	fdsBefore := openFDCount(t)
	for _, mode := range modes {
		t.Run(mode, func(t *testing.T) {
			pidFile := filepath.Join(t.TempDir(), "server.pid")
			t.Setenv(serverPidEnv, pidFile)
			c := fakeClient(t, mode)
			if _, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0); err == nil {
				t.Fatalf("mode %q: expected a failing session", mode)
			}
			pid := waitServerPid(t, pidFile)
			assertChildReaped(t, pid)
		})
	}
	if after := openFDCount(t); after-fdsBefore > 2 {
		t.Errorf("fd count grew from %d to %d across %d failed sessions: pipe leak", fdsBefore, after, len(modes))
	}
}

// waitServerPid reads the fake server's pid, polling until it appears.
func waitServerPid(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		raw, err := os.ReadFile(path)
		if err == nil {
			if pid, perr := strconv.Atoi(strings.TrimSpace(string(raw))); perr == nil && pid > 0 {
				return pid
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake server never wrote its pid to %s: %v", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// assertChildReaped fails when the child is still a zombie (the client
// leaked it) and passes once Wait4 reports ECHILD — the client reaped it.
func assertChildReaped(t *testing.T, pid int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := syscall.Wait4(pid, nil, syscall.WNOHANG, nil)
		if err != nil {
			if errors.Is(err, syscall.ECHILD) {
				return // reaped by the client: no zombie, no leak
			}
			t.Fatalf("Wait4(%d): %v", pid, err)
		}
		if got != 0 {
			t.Fatalf("failed session left an unreaped child (pid %d): zombie leak", pid)
		}
		if time.Now().After(deadline) {
			t.Fatalf("child %d not reaped within 10s", pid)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// openFDCount counts the test process's open file descriptors (the pipe
// leak check). It skips cleanly where /dev/fd is unavailable.
func openFDCount(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		t.Skipf("fd leak check needs /dev/fd: %v", err)
	}
	return len(entries)
}

// TestExecMapToolResultFailClosed pins advisory A3 (reliability R3-003):
// every fail-closed branch of the tools/call result mapping fails closed
// with its named error — never a success, never a result.
func TestExecMapToolResultFailClosed(t *testing.T) {
	cases := []struct {
		mode    string
		wantErr string
	}{
		{"missing-member", `success result missing "stderr"`},
		{"iserror-false", "isError=false: unexpected shape"},
		{"deny-no-reason", "deny result carries no denied reason"},
		{"null-result", "result is missing"},
		{"no-result", "result is missing"},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			c := fakeClient(t, tc.mode)
			outcome, err := c.Exec(context.Background(), []string{"echo", "hi"}, 0)
			if err == nil {
				t.Fatalf("mode %q: fail-closed branch returned no error (kind %v, result %+v)", tc.mode, outcome.Kind, outcome.Result)
			}
			if outcome.Kind != KindError {
				t.Errorf("outcome kind = %v, want error", outcome.Kind)
			}
			if outcome.Result != nil {
				t.Errorf("error outcome carries a result: %+v", outcome.Result)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error does not name %q: %v", tc.wantErr, err)
			}
		})
	}
}

// TestExecNonZeroExitCodeIsData pins the success mapping's data rule: a
// non-zero exit code inside a complete success result is data — still a
// success outcome, never an error.
func TestExecNonZeroExitCodeIsData(t *testing.T) {
	c := fakeClient(t, "exitcode-data")
	outcome, err := c.Exec(context.Background(), []string{"sh", "-c", "exit 3"}, 0)
	if err != nil {
		t.Fatalf("Exec: unexpected error: %v", err)
	}
	if outcome.Kind != KindSuccess {
		t.Fatalf("outcome kind = %v, want success (a non-zero exit code is data)", outcome.Kind)
	}
	if outcome.Result.ExitCode == nil || *outcome.Result.ExitCode != 3 {
		t.Errorf("exitCode = %v, want 3", outcome.Result.ExitCode)
	}
}

// TestRealBoundarySandboxExec is the Fase 3 exit proof: ONE isolated exec
// through the real jai_sandbox MCP boundary (the jai_sandbox MCP server
// (Go, cmd/jai-sandbox-mcp) over msb). It SKIPS CLEANLY when the
// shared-convention binary or msb is
// absent — exactly like the jai_sandbox JAI_SANDBOX_INTEGRATION gate.
func TestRealBoundarySandboxExec(t *testing.T) {
	bin := os.Getenv(SharedBinEnvVar)
	if bin == "" {
		t.Skipf("set %s to the built MCP server binary (jai_sandbox convention) to run the real-boundary test", SharedBinEnvVar)
	}
	if _, err := exec.LookPath("msb"); err != nil {
		t.Skip("msb not on PATH: the real boundary requires the microsandbox CLI (v0.8.7)")
	}
	c := &Client{Bin: bin, Timeout: 5 * time.Minute}
	outcome, err := c.Exec(context.Background(), []string{"echo", "hello-from-sandbox"}, 30000)
	if err != nil {
		t.Fatalf("real-boundary exec failed: %v (kind %v, denied %q)", err, outcome.Kind, outcome.Denied)
	}
	if outcome.Kind != KindSuccess {
		t.Fatalf("outcome kind = %v, want success (denied %q)", outcome.Kind, outcome.Denied)
	}
	if outcome.Result.ExitCode == nil || *outcome.Result.ExitCode != 0 {
		t.Fatalf("exitCode = %v, want 0 (stderr %q)", outcome.Result.ExitCode, outcome.Result.Stderr)
	}
	if !strings.Contains(outcome.Result.Stdout, "hello-from-sandbox") {
		t.Errorf("stdout = %q, want it to carry hello-from-sandbox", outcome.Result.Stdout)
	}
}
