package main

// CLI-level tests for the `pip fathom discover` seam: the usage contract,
// the exit codes (0 ok, 1 usage, 2 honest failure) and the honest failure
// surface — a missing binary is the named *BinaryError (env PIP_FATHOM_BIN +
// PATH + the owner action), never a fabricated tool list. The success path
// runs a hermetic fake stdio MCP server (the same fake discipline as
// internal/fathom's tests); the real fathom discovery binary is not assumed
// to exist on this machine.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFathomServerScript is the hermetic fake of the fathom discovery stdio
// MCP surface (mode baked into the script text): a well-formed handshake +
// a three-tool tools/list answer, a hang mode and a malformed-line mode.
const fakeFathomServerScript = `#!/bin/sh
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
ok)
  printf '%s\n' "$INIT"
  read -r line || exit 1
  read -r line || exit 1
  printf '%s\n' '{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"fathom_discover","description":"List the fathom tools."},{"name":"fathom_tools"},{"name":"fathom_invoke","inputSchema":{"type":"object"}}]}}'
  sleep 60
  ;;
*)
  printf 'fake-fathom-discovery: unknown mode %s\n' "$MODE" >&2
  exit 1
  ;;
esac
`

// writeFakeFathomServer writes the fake discovery server under dir with the
// given mode baked in, executable, and returns its path.
func writeFakeFathomServer(t *testing.T, dir, mode string) string {
	t.Helper()
	script := strings.Replace(fakeFathomServerScript, "__MODE__", mode, 1)
	path := filepath.Join(dir, "fake-fathom-discovery")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake fathom server %s: %v", path, err)
	}
	return path
}

func TestCliFathomRequiresSubcommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"fathom"}, &stdout, &stderr); code != 1 {
		t.Fatalf("pip fathom exit = %d, want 1 (a subcommand is required)", code)
	}
	if !strings.Contains(stderr.String(), "discover") {
		t.Fatalf("pip fathom usage does not name the discover subcommand: %s", stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"fathom", "bogus"}, &stdout, &stderr); code != 1 {
		t.Fatalf("pip fathom bogus exit = %d, want 1 (unknown subcommand)", code)
	}
	if !strings.Contains(stderr.String(), "bogus") {
		t.Fatalf("unknown subcommand is not named: %s", stderr.String())
	}
}

func TestCliFathomDiscoverMissingBinaryIsHonestFailure(t *testing.T) {
	// Scrubbed resolution: no -fathom-bin, no PIP_FATHOM_BIN, nothing on
	// PATH — the named *BinaryError with the resolution surface and the
	// owner action, exit 2, and no fabricated tool list on stdout.
	t.Setenv("PIP_FATHOM_BIN", "")
	t.Setenv("PATH", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := run([]string{"fathom", "discover", "-timeout", "5s"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pip fathom discover (missing binary) exit = %d, want 2", code)
	}
	msg := stderr.String()
	for _, want := range []string{"PIP_FATHOM_BIN", "fathom-mcp-discovery", "pnpm build"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("failure does not name %q: %s", want, msg)
		}
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout carries output on a failed discovery: %q", stdout.String())
	}
}

func TestCliFathomDiscoverSuccess(t *testing.T) {
	bin := writeFakeFathomServer(t, t.TempDir(), "ok")
	t.Setenv("PIP_FATHOM_BIN", "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"fathom", "discover", "-fathom-bin", bin, "-timeout", "5s"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("pip fathom discover exit = %d, want 0 (stderr: %s)", code, stderr.String())
	}
	var disc struct {
		ServerName      string `json:"serverName"`
		ServerVersion   string `json:"serverVersion"`
		ProtocolVersion string `json:"protocolVersion"`
		ToolCount       int    `json:"toolCount"`
		Tools           []struct {
			Name string `json:"name"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &disc); err != nil {
		t.Fatalf("stdout is not the result envelope: %v\n%s", err, stdout.String())
	}
	if disc.ToolCount != 3 || len(disc.Tools) != 3 {
		t.Fatalf("toolCount = %d/%d, want 3/3 (the server's honest answer)", disc.ToolCount, len(disc.Tools))
	}
	if disc.Tools[0].Name != "fathom_discover" {
		t.Fatalf("first tool = %q, want fathom_discover", disc.Tools[0].Name)
	}
	if disc.ServerName != "fathom-mcp-discovery" || disc.ProtocolVersion != "2025-03-26" {
		t.Fatalf("envelope does not carry the server identity: %+v", disc)
	}
}

func TestCliFathomDiscoverTimeoutIsHonestFailure(t *testing.T) {
	bin := writeFakeFathomServer(t, t.TempDir(), "hang")
	t.Setenv("PIP_FATHOM_BIN", "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"fathom", "discover", "-fathom-bin", bin, "-timeout", "250ms"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pip fathom discover (timeout) exit = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "timed out") {
		t.Fatalf("failure does not name the timeout: %s", stderr.String())
	}
}

func TestCliFathomDiscoverMalformedIsHonestFailure(t *testing.T) {
	bin := writeFakeFathomServer(t, t.TempDir(), "malformed")
	t.Setenv("PIP_FATHOM_BIN", "")
	var stdout, stderr bytes.Buffer
	code := run([]string{"fathom", "discover", "-fathom-bin", bin, "-timeout", "5s"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("pip fathom discover (malformed) exit = %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), "malformed") {
		t.Fatalf("failure does not name the malformed answer: %s", stderr.String())
	}
}

func TestCliFathomDiscoverUsageErrors(t *testing.T) {
	t.Setenv("PIP_FATHOM_BIN", "")
	cases := [][]string{
		{"fathom", "discover", "-timeout", "0s"},   // non-positive timeout: named usage error
		{"fathom", "discover", "-timeout", "nope"}, // unparseable duration: flag parse failure
		{"fathom", "discover", "extra-positional"}, // positional arguments rejected
		{"fathom", "discover", "-bogus-flag"},      // unknown flag
	}
	for _, args := range cases {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("pip %s exit = %d, want 1 (usage error)", strings.Join(args, " "), code)
		}
		if stdout.Len() != 0 {
			t.Fatalf("usage error for %s wrote to stdout: %q", strings.Join(args, " "), stdout.String())
		}
	}
}

func TestCliFathomDiscoverFlagDefaultFromEnv(t *testing.T) {
	// The -fathom-bin default rides env PIP_FATHOM_BIN (the flag default is
	// read at flag creation, the pip convention): with the env pointing at a
	// hung fake and no flag, the session times out — proof the env was
	// consulted without the flag.
	bin := writeFakeFathomServer(t, t.TempDir(), "hang")
	t.Setenv("PIP_FATHOM_BIN", bin)
	var stdout, stderr bytes.Buffer
	code := run([]string{"fathom", "discover", "-timeout", "250ms"}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit = %d, want 2 (the env-resolved hung server must fail)", code)
	}
	if !strings.Contains(stderr.String(), "timed out") {
		t.Fatalf("failure does not name the timeout: %s", stderr.String())
	}
}
