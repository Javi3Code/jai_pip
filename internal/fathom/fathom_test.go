package fathom

// Hermetic tests for the jai_fathom discovery MCP seam: a fake stdio MCP
// server (a POSIX sh script with the behavior baked in, run from t.TempDir)
// answers the JSON-RPC handshake and the tools/list / tools/call requests,
// and every failure mode — malformed line, unsupported protocol version,
// JSON-RPC error object, oversized line, timeout, ISError answer, missing
// or unrunnable binary — must surface a NAMED error, never a fabricated
// success and never a hardcoded tool list.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeServerScript is the hermetic fake of the fathom discovery stdio MCP
// surface: it reads the initialize request, answers it, consumes the
// initialized notification, answers the next request (tools/list or
// tools/call) and then stays alive until the client kills its process
// group. The mode is baked into the script text (no env dependency), so
// several fake binaries can coexist in one test.
const fakeServerScript = `#!/bin/sh
# fake-fathom-discovery — hermetic fake of the jai_fathom discovery MCP stdio
# surface (JSON-RPC 2.0 over newline-delimited stdio). MODE selects the
# behavior; the default answers a well-formed handshake + tool listing.
MODE="__MODE__"
INIT='{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26","capabilities":{"tools":{"listChanged":false}},"serverInfo":{"name":"fathom-mcp-discovery","version":"0.0.0"}}}'
if [ "$MODE" = "hang" ]; then
  sleep 60
  exit 0
fi
read -r line || exit 1
case "$MODE" in
malformed)
  printf '%s\n' 'this is not json'
  sleep 60
  ;;
badprotocol)
  printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"1999-01-01","capabilities":{},"serverInfo":{"name":"fathom-mcp-discovery","version":"0.0.0"}}}'
  sleep 60
  ;;
missingmembers)
  printf '%s\n' '{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-03-26"}}'
  sleep 60
  ;;
rpcerror)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"error":{"code":-32601,"message":"Method not found"}}'
  sleep 60
  ;;
iserror)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"isError":true,"content":[{"type":"text","text":"integration_unavailable: no memory provider is configured"}]}}'
  sleep 60
  ;;
okcall)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"{\"tools\":[]}"}]}}'
  sleep 60
  ;;
line-bound)
  # A VALID-looking answer (well-formed JSON) whose single line exceeds the
  # client's maxLineBytes bound: the bound must fail the session closed with
  # a named error, not merely surface as malformed JSON.
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"fathom_tools","description":"'
  head -c 5242880 /dev/zero | tr '\0' 'd'
  printf '%s\n' '"}]}'}
  sleep 60
  ;;
stderr-bound)
  # Floods stderr past the client's maxStderrBytes bound BEFORE answering
  # validly: the breach must fail the session closed even though the answer
  # is well-formed (capped diagnostics are never a clean session).
  head -c 300000 /dev/zero | tr '\0' 'x' >&2
  sleep 1 # let the capture goroutine record the breach deterministically
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"fathom_tools"}]}}'
  sleep 60
  ;;
cursor)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"fathom_tools"}],"nextCursor":"page-2"}}'
  sleep 60
  ;;
shape-id)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":99,"result":{"tools":[]}}'
  sleep 60
  ;;
shape-nojsonrpc)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"id":2,"result":{"tools":[]}}'
  sleep 60
  ;;
shape-wrongjsonrpc)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"1.0","id":2,"result":{"tools":[]}}'
  sleep 60
  ;;
shape-noresult)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2}'
  sleep 60
  ;;
notify)
  # A server notification (no id) between the handshake and the answer: the
  # client must skip it and still parse the answer.
  printf '%s\n' "$INIT"
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"hello"}}'
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"only"}]}}'
  sleep 60
  ;;
emptyname)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":""}]}}'
  sleep 60
  ;;
ok)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"fathom_discover","title":"Discover fathom tools","description":"List the fathom tools.","inputSchema":{"type":"object","properties":{"query":{"type":"string"}}}},{"name":"fathom_tools","description":"Cheap full listing."},{"name":"fathom_invoke","inputSchema":{"type":"object"}}]}}'
  sleep 60
  ;;
*)
  printf 'fake-fathom-discovery: unknown mode %s\n' "$MODE" >&2
  exit 1
  ;;
esac
`

// writeFakeServer writes the fake discovery server under dir/name with the
// given mode baked in, executable, and returns its path.
func writeFakeServer(t *testing.T, dir, name, mode string) string {
	t.Helper()
	script := strings.Replace(fakeServerScript, "__MODE__", mode, 1)
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake fathom server %s: %v", path, err)
	}
	return path
}

func TestDiscoverListsServerToolsHonestly(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "ok")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	disc, err := client.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	// The tools come from the server's own tools/list answer — the fake
	// answers three, never the real surface's seven: no hardcoded list.
	if disc.ToolCount != 3 || len(disc.Tools) != 3 {
		t.Fatalf("tool count = %d/%d, want 3/3 (the server's honest answer)", disc.ToolCount, len(disc.Tools))
	}
	names := []string{disc.Tools[0].Name, disc.Tools[1].Name, disc.Tools[2].Name}
	want := []string{"fathom_discover", "fathom_tools", "fathom_invoke"}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("tool %d name = %q, want %q", i, names[i], want[i])
		}
	}
	if disc.Tools[0].Title != "Discover fathom tools" || disc.Tools[0].Description == "" {
		t.Fatalf("tool summary fields not carried: %+v", disc.Tools[0])
	}
	if len(disc.Tools[0].InputSchema) == 0 {
		t.Fatalf("inputSchema not carried for fathom_discover")
	}
	if disc.ServerName != "fathom-mcp-discovery" || disc.ServerVersion != "0.0.0" {
		t.Fatalf("serverInfo not carried: %q %q", disc.ServerName, disc.ServerVersion)
	}
	if disc.ProtocolVersion != "2025-03-26" {
		t.Fatalf("protocolVersion = %q, want 2025-03-26", disc.ProtocolVersion)
	}
}

func TestDiscoverMalformedLineIsNamedProtocolError(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "malformed")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
	if !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("error does not name the malformed line: %v", err)
	}
}

func TestDiscoverUnsupportedProtocolVersionFailsClosed(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "badprotocol")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
	if !strings.Contains(err.Error(), "protocolVersion") {
		t.Fatalf("error does not name the protocol version: %v", err)
	}
}

func TestDiscoverInitializeMissingMembersFailsClosed(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "missingmembers")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
}

func TestDiscoverJSONRPCErrorIsNamedRPCError(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "rpcerror")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var rpc *RPCError
	if !errors.As(err, &rpc) {
		t.Fatalf("error is %T (%v), want *RPCError", err, err)
	}
	if rpc.Code != -32601 || !strings.Contains(rpc.Message, "Method not found") {
		t.Fatalf("RPCError does not carry the error object: %+v", rpc)
	}
}

func TestDiscoverOversizedLineFailsClosed(t *testing.T) {
	// A valid-looking answer exceeding the line bound: the bound names
	// itself in the error — not merely "malformed JSON".
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "line-bound")
	client := &Client{Bin: bin, Timeout: 10 * time.Second}
	_, err := client.Discover(context.Background())
	if err == nil {
		t.Fatalf("Discover succeeded past the line bound: fail closed expected")
	}
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
	if !strings.Contains(err.Error(), "exceeded") || !strings.Contains(err.Error(), "bound") {
		t.Fatalf("error does not name the line bound: %v", err)
	}
}

func TestStderrBoundFailsClosed(t *testing.T) {
	// The server floods stderr past the bound BEFORE answering validly: the
	// breach fails the session closed with a named error — a capped/truncated
	// stderr is never a clean session, even over a well-formed answer.
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "stderr-bound")
	client := &Client{Bin: bin, Timeout: 10 * time.Second}
	_, err := client.Discover(context.Background())
	if err == nil {
		t.Fatalf("Discover succeeded over a breached stderr bound: fail closed expected")
	}
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
	if !strings.Contains(err.Error(), "bound") {
		t.Fatalf("error does not name the stderr bound: %v", err)
	}
}

func TestDiscoverPaginationCursorFailsClosed(t *testing.T) {
	// A nextCursor answer is a pagination surface the bounded seam does not
	// support: fail closed naming nextCursor rather than truncating.
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "cursor")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
	if !strings.Contains(err.Error(), "nextCursor") {
		t.Fatalf("error does not name nextCursor: %v", err)
	}
}

func TestAnswerShapeFailsClosed(t *testing.T) {
	// The answer-shape rules, each pinned: an id mismatch, a missing jsonrpc
	// version, a wrong jsonrpc version and an answer carrying neither result
	// nor error are all named *ProtocolError failures — never a partial
	// success.
	cases := []struct{ mode, want string }{
		{"shape-id", "id mismatch"},
		{"shape-nojsonrpc", "jsonrpc"},
		{"shape-wrongjsonrpc", "jsonrpc"},
		{"shape-noresult", "neither result nor error"},
	}
	for _, c := range cases {
		t.Run(c.mode, func(t *testing.T) {
			bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", c.mode)
			client := &Client{Bin: bin, Timeout: 5 * time.Second}
			_, err := client.Discover(context.Background())
			var proto *ProtocolError
			if !errors.As(err, &proto) {
				t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error does not name the %q rule: %v", c.want, err)
			}
		})
	}
}

func TestDiscoverSkipsServerNotification(t *testing.T) {
	// A server notification (no id) between the handshake and the answer is
	// protocol-legal: the client skips it and still parses the answer.
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "notify")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	disc, err := client.Discover(context.Background())
	if err != nil {
		t.Fatalf("Discover against a notifying server: %v", err)
	}
	if disc.ToolCount != 1 || len(disc.Tools) != 1 || disc.Tools[0].Name != "only" {
		t.Fatalf("answer after the notification not parsed: %+v", disc)
	}
}

func TestDiscoverEmptyToolNameFailsClosed(t *testing.T) {
	// A tool entry without a usable name fails closed — the seam never
	// carries an unnamed tool.
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "emptyname")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var proto *ProtocolError
	if !errors.As(err, &proto) {
		t.Fatalf("error is %T (%v), want *ProtocolError", err, err)
	}
	if !strings.Contains(err.Error(), "name") {
		t.Fatalf("error does not name the tool-name rule: %v", err)
	}
}

func TestDiscoverTimeoutIsNamed(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "hang")
	client := &Client{Bin: bin, Timeout: 250 * time.Millisecond}
	start := time.Now()
	_, err := client.Discover(context.Background())
	if err == nil {
		t.Fatalf("Discover succeeded against a hung server: fail closed expected")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error does not wrap context.DeadlineExceeded: %v", err)
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("error does not name the timeout: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("Discover took %s past the bound", elapsed)
	}
}

func TestCallToolSuccess(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "okcall")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	res, err := client.CallTool(context.Background(), "fathom_tools", nil)
	if err != nil {
		t.Fatalf("CallTool: %v", err)
	}
	if res.IsError {
		t.Fatalf("CallTool reported isError on a success answer: %+v", res)
	}
	if len(res.Content) != 1 || res.Content[0].Type != "text" || res.Content[0].Text != `{"tools":[]}` {
		t.Fatalf("content not carried: %+v", res.Content)
	}
}

func TestCallToolISErrorIsNamedToolError(t *testing.T) {
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "iserror")
	client := &Client{Bin: bin, Timeout: 5 * time.Second}
	_, err := client.CallTool(context.Background(), "fathom_semantic_search", map[string]any{"query": "x"})
	var toolErr *ToolError
	if !errors.As(err, &toolErr) {
		t.Fatalf("error is %T (%v), want *ToolError", err, err)
	}
	if !strings.Contains(toolErr.Message, "integration_unavailable") {
		t.Fatalf("ToolError does not carry the typed fail() text: %v", toolErr)
	}
	if len(toolErr.Raw) == 0 {
		t.Fatalf("ToolError carries no raw result document")
	}
	// The raw document stays parsable (the verbatim forwarded result).
	var raw map[string]any
	if err := json.Unmarshal(toolErr.Raw, &raw); err != nil {
		t.Fatalf("ToolError.Raw is not valid JSON: %v", err)
	}
}

func TestCallToolRequiresToolName(t *testing.T) {
	client := &Client{Timeout: time.Second}
	_, err := client.CallTool(context.Background(), "", nil)
	if err == nil || !strings.Contains(err.Error(), "tool name") {
		t.Fatalf("empty tool name must be a named error, got: %v", err)
	}
}

func TestBinaryResolutionPrecedence(t *testing.T) {
	dir := t.TempDir()
	okBin := writeFakeServer(t, dir, "explicit-ok", "ok")
	hangBin := writeFakeServer(t, dir, "env-hang", "hang")

	// 1. The explicit Bin wins over env PIP_FATHOM_BIN: the env points at a
	// hung server, the Bin at the healthy one — success proves the Bin won.
	t.Setenv("PIP_FATHOM_BIN", hangBin)
	client := &Client{Bin: okBin, Timeout: 5 * time.Second}
	if _, err := client.Discover(context.Background()); err != nil {
		t.Fatalf("explicit Bin did not win over env: %v", err)
	}

	// 2. Env wins over PATH: a hung fake named fathom-mcp-discovery sits on
	// PATH, the env points at the healthy one — success proves env won. The
	// host PATH stays too (the fake scripts need `sleep`), but the fake
	// binary leads and the host PATH carries no fathom-mcp-discovery.
	pathDir := t.TempDir()
	writeFakeServer(t, pathDir, "fathom-mcp-discovery", "hang")
	t.Setenv("PATH", pathDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("PIP_FATHOM_BIN", okBin)
	client = &Client{Timeout: 5 * time.Second}
	if _, err := client.Discover(context.Background()); err != nil {
		t.Fatalf("env PIP_FATHOM_BIN did not win over PATH: %v", err)
	}

	// 3. PATH fallback: no Bin, no env — the PATH binary (hung) is resolved
	// and the session times out: proof the PATH surface was consulted.
	t.Setenv("PIP_FATHOM_BIN", "")
	client = &Client{Timeout: 250 * time.Millisecond}
	if _, err := client.Discover(context.Background()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("PATH fallback did not resolve the PATH binary: %v", err)
	}
}

func TestMissingBinaryIsNamedBinaryError(t *testing.T) {
	t.Setenv("PIP_FATHOM_BIN", "")
	t.Setenv("PATH", t.TempDir()) // scrubbed: nothing resolvable on PATH
	client := &Client{Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var binErr *BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error is %T (%v), want *BinaryError", err, err)
	}
	msg := err.Error()
	for _, want := range []string{"PIP_FATHOM_BIN", "fathom-mcp-discovery", "pnpm build"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("BinaryError does not name %q (honest resolution surface + owner action): %v", want, err)
		}
	}
	// Never a fabricated tool list: no result is returned on failure.
}

func TestUnrunnableBinaryIsNamedBinaryError(t *testing.T) {
	dir := t.TempDir() // a directory is not a runnable binary
	client := &Client{Bin: dir, Timeout: 5 * time.Second}
	_, err := client.Discover(context.Background())
	var binErr *BinaryError
	if !errors.As(err, &binErr) {
		t.Fatalf("error is %T (%v), want *BinaryError", err, err)
	}
	if binErr.Err == nil {
		t.Fatalf("BinaryError carries no underlying spawn error")
	}
}

func TestSpawnFailureLeavesNoProcess(t *testing.T) {
	// After a timed-out session the server process must be gone: the seam
	// kills the whole process group, never orphans the server.
	bin := writeFakeServer(t, t.TempDir(), "fake-fathom-discovery", "hang")
	client := &Client{Bin: bin, Timeout: 250 * time.Millisecond}
	_, err := client.Discover(context.Background())
	if err == nil {
		t.Fatalf("expected a timeout failure")
	}
	// Give the kill a beat, then verify no fake-server process survives.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		out, lookErr := exec.Command("pgrep", "-f", "fake-fathom-discovery").Output()
		if lookErr != nil {
			break // pgrep exit 1: nothing matches — the process is gone.
		}
		if strings.TrimSpace(string(out)) == "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	out, lookErr := exec.Command("pgrep", "-f", "fake-fathom-discovery").Output()
	if lookErr == nil && strings.TrimSpace(string(out)) != "" {
		t.Fatalf("fake server processes survived the session: %s", out)
	}
}
