// Command pip is PIP's CLI entry point. It runs the provider-agnostic mini
// loop on a repo and prints the model's answer to stdout, and carries the faust
// config expertise flow as the `config` subcommand.
//
// Usage: pip -prompt <text> -repo <path> [-provider <connector>] [-model <id>] [-resolver faust|stub] [-faust-bin <path>] [-preset <path>]
//
//	pip config -repo <path> [-faust-bin <path>]
//	pip resume [flags] <session-id>
//	pip preset show [-preset <path>]
//	pip preset init [-preset <path>] [-name <text>] [-reply-language <text>] [-address <text>] [-notes <text>] [--force]
//	pip preset clear [-preset <path>] --force
//	pip trust record --out <manifest> [-repo <path>]
//	pip trust verify --manifest <manifest> [-repo <path>]
//	pip fathom discover [-fathom-bin <path>] [-timeout <dur>]
//	pip serve [-addr <host:port>] [-dist <dir>] [-session-dir <dir>] [-stt-url <url>] [-tts-url <url>] [-stt-timeout <dur>] [-tts-timeout <dur>] -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>] [-preset <path>]
//
// The `fathom` subcommand family is the declared jai_fathom discovery seam
// (internal/fathom): `pip fathom discover` spawns the `fathom-mcp-discovery`
// stdio MCP server, completes the handshake and lists the discovery surface's
// own tools from the server's tools/list answer — never a fabricated tool
// list. The binary resolves -fathom-bin > env PIP_FATHOM_BIN > PATH
// fathom-mcp-discovery; a missing binary, malformed answer, timeout or any
// transport failure is a named error (exit 2). Nothing is granted and nothing
// is auto-enabled.
//
// The `serve` subcommand bridges the browser prompt shell
// to the loop: it serves the built web/dist assets and exposes
// POST /api/prompt, which runs the mini loop once per prompt with the same
// wiring as `pip -prompt` (declared connector + resolver), answering with
// the frozen JSON contract {"ok": true, "response": ..., "exitCode": 0} on
// success or {"ok": false, "error": ..., "exitCode": n} on failure — the
// loop's honest error, never a silent fallback. It binds loopback by
// default (127.0.0.1:8798) and exposes only these routes: POST /api/prompt,
// POST /api/stt, POST /api/tts, GET /api/gadgets, GET /api/sessions,
// POST /api/cancel and POST /api/sessions/discard, GET /api/models,
// POST /api/model and GET /api/transcript.
//
// The session management surface adds GET /api/sessions — lists the durable
// session records in the declared session state directory, most recently
// active first, with an honest empty list when the directory is not
// declared or holds no records; POST /api/cancel — cancels a running run by
// session id (the loop stops at the next step boundary or kills the current
// step's child process, and the run answers through /api/prompt's existing
// honest error path; an unknown or finished session is a named error, never
// a fake success); and POST /api/sessions/discard — deletes a session's
// record file, refusing a session with a run in flight (cancel it first —
// a live run's record is never deleted under it). A prompt whose session id
// already has a durable record continues that session's conversation; an
// unknown session is a fresh run and no context is invented.
//
// GET /api/gadgets additionally lists the repo's faust-declared gadget
// connectors (one per declared service, plus hook/procedure/budget) resolved
// through the faust public reads with honest grant status — an ungranted
// connector reports not-granted and never runs or spawns anything, a bare
// manifest reports none declared (empty list, never an error), and PIP never
// grants (no grant call of any kind on this read surface).
//
// The STT bridge adds POST /api/stt: a multipart wav
// capture is forwarded to the host's omlx STT upstream (-stt-url, default
// http://127.0.0.1:8082) at /v1/audio/transcriptions with model
// parakeet-tdt-0.6b-v3, answering {"ok": true, "text": ..., "exitCode": 0}
// on success or {"ok": false, "error": ..., "exitCode": n} on failure —
// honest 400s for a missing or non-wav capture, honest 502s when the STT
// upstream fails, is unreachable or times out (the call is bounded by
// -stt-timeout, default 3m0s — a generous bound covering cold local model
// loads); never a silent fallback, never fake text.
//
// The TTS bridge adds POST /api/tts: JSON {"text": ...}
// is forwarded to the host's omlx TTS upstream (-tts-url, default
// http://127.0.0.1:8082) at /v1/audio/speech with model
// Qwen3-TTS-12Hz-0.6B-Base-8bit, answering HTTP 200 audio/wav bytes on
// success or {"ok": false, "error": ..., "exitCode": n} on failure —
// honest 400s for empty/missing text, honest 502s when the TTS upstream
// fails, is unreachable, times out (the call is bounded by -tts-timeout,
// default 5m0s — a generous bound covering cold local model loads/swaps)
// or returns an empty body; never a silent fallback, never fake audio.
//
// The provider connector is declared, the provider is not baked in:
// -provider names a registered connector (stub, echo, commands, or the
// default jai_inference), over env PIP_PROVIDER, over the default
// "jai_inference". The default connector resolves to jai-inference's
// omlx-client transport (`chat --envelope`); when omlx-client is
// unavailable the run fails honestly with exit 2 naming the missing
// transport — never a silent fallback, never a fake success. An explicitly
// declared unknown or empty connector is a usage error.
//
// The declared adapter set declares the jai_org family — inference over
// jai_inference, memory over Rhizoma, trust/provenance over jai_istari —
// replaceable by declaration alone (env PIP_MEMORY_ADAPTER / PIP_TRUST_ADAPTER
// over the jai_org defaults), with no change to the agent loop. The memory
// role carries the real transport: the declared adapter "rhizoma" resolves
// to the Rhizoma transport over the public `rhiz` CLI, and a
// different memory backend plugs in by declaration alone; a failed memory
// call fails honestly naming the backend and the missing binary — never a
// silent fallback, never a partial or invented answer. The memory role
// feeds the loop (S3): before the first model call the loop retrieves a
// memory context bundle for the prompt through the declared adapter (`rhiz
// context --query <the request> --max-tokens <agent.MemoryMaxTokens>`) and
// folds it into the provider prompt as a clearly delimited section;
// MEMORY_RETRIEVED reports the real outcome — ok with the retrieved size,
// error with the failure detail, skipped only when memory is not resolved.
// Retrieval is best-effort: a failed retrieval is reported honestly in the
// event stream and never fails the run — an adapter error is never reported
// as an empty ok. The trust role carries
// its transport too: the declared adapter "jai_istari" resolves to the
// IstariAdapter transport over jai_istari's public CLI (`python3 -m
// istari.saruman sbom/verify`, PYTHONPATH from env PIP_ISTARI_ROOT),
// fail-closed — a verify mismatch is a trust failure, never a pass, and an
// unavailable CLI fails honestly naming the backend and the missing binary.
// A declaration naming an unknown adapter is a usage error naming that name.
//
// The trust role feeds the loop too (S4): with the trust adapter resolved
// and env PIP_TRUST_MANIFEST naming a manifest file, a run calls the
// adapter's Verify(ctx, workspaceDir, manifestPath) before executing any
// command — a mismatch (*TrustMismatchError) or any adapter failure stops
// the run before the first command and surfaces the named error; without
// the declaration the run emits TRUST_VERIFIED outcome skipped and
// continues (never a silent verification claim). The `trust` subcommand
// exposes the resolved adapter's Record/Verify (`pip trust record --out
// <manifest>`, `pip trust verify --manifest <manifest>`), surfacing its
// errors unchanged — PIP never fabricates or grants a manifest.
//
// The production wiring (-resolver faust, the default) resolves the repo's
// contract through the jai_faust binary and executes every command line
// through the guard gate: each command passes `jai_faust guard --stage
// pre-tool` first, in one deterministic verdict; a deny blocks execution.
// The faust binary path is configurable: -faust-bin, then env PIP_FAUST_BIN,
// then resolved from PATH. Isolated execution is the DEFAULT: every command
// line the guard allows runs through the jai_sandbox CLI boundary
// (internal/sandboxmcp — the `jai-sandbox exec` CLI; the jai_sandbox MCP
// stdio surface was retired by the sibling) instead of the local shell — the
// guard verdict still precedes every command, and any sandbox failure
// (invocation error, missing binary, timeout, malformed result) fails with a
// named error, never a
// silent fallback to the local shell. The owner opts out explicitly with env
// PIP_EXEC_SANDBOX=0 (or "off"): the local shell executor after the guard.
// Any other PIP_EXEC_SANDBOX value is a named configuration error surfaced
// as a usage error (exit 1) — PIP never guesses and never falls back
// silently. PIP never executes a command unsandboxed as a fallback: with
// the sandbox on and no resolvable jai-sandbox CLI binary, the first
// command fails with the named error.
// -resolver stub keeps the deterministic stub
// wiring for tests. The provider connector is orthogonal to the resolver.
//
// The run context carries the process signal handling: SIGINT/SIGTERM
// cancel a running loop — the loop stops at the next step boundary or kills
// the current step's child process through ctx, and the run exits through
// the exit-2 failure path with the named cancellation error (agent.
// ErrCancelled); completed steps are preserved per the loop's existing
// semantics, and a cancelled run never reports success.
//
// The machine-scoped preset (PIP-13, S2) is a single JSON file at
// installation level reflecting the user, resolved by precedence — the
// -preset flag, over env PIP_PRESET_FILE, over the gitignored local default
// (preset.DefaultPath, under the repo's gitignored tmp/ — resolved relative
// to the process working directory at runtime, like the session dir
// convention). `pip preset show`
// prints the instanced preset or the honest none/error state; `pip preset
// init` instances one from explicit owner flags (missing flags stay absent —
// PIP never guesses user data) and never clobbers: an existing destination
// is the named refusal without --force; `pip preset clear` removes it only
// with explicit --force. The schema is
// strict (unknown fields rejected, string caps, version must be 1) and the
// honest states are named: absent never fabricates a default,
// corrupt/unsupported/unreadable surface named errors. The preset is data,
// never authority: it grants nothing and enables nothing (S3).
//
// The durable session state store is opt-in by env PIP_SESSION_DIR=<dir>
// for `pip -prompt` and `pip resume` (the PIP_EVENT_LOG precedent): with
// the declaration on, every run writes
// a session record — session id, repo, prompt, plan steps, per-step
// results, last completed index and status — at step boundaries, so a
// cancelled or crashed run leaves a resumable record. `pip resume
// <session-id>` rehydrates the record, skips the completed steps and
// re-runs the remaining steps through the faust guard gate — a resumed run
// never caches or skips a guard verdict and never reports an old result as
// new. Default off keeps behavior byte-identical; a broken state sink is
// counted and ignored and never fails a run.
//
// `pip serve` is the exception: sessions persist by default (always-save,
// S10). Its state directory is declared by precedence — the -session-dir
// flag, over env PIP_SESSION_DIR, over the gitignored local default
// (serve.DefaultSessionDir, under the repo's gitignored tmp/) — so every
// served prompt run persists its record without any declaration, and the
// success response returns the run's session id (the additive "session"
// field) so the client can cancel, continue or discard it. Continuing a
// session whose record exists preserves the prior conversation: the
// record's real prompt, plan and results are folded into the continued
// run as a delimited context section — never a fake resume, never a
// silently dropped conversation.
//
// Exit codes:
//
//	0  ok — the loop completed and the report was printed
//	1  usage error — missing or invalid flags, a declared connector
//	   or adapter that is not registered, or a resume reference failure
//	   (the state store disabled, an unknown session, a session that
//	   already completed, or a record with no plan — nothing to resume)
//	2  loop failure — contract resolution, the guard gate (a deny blocks
//	   execution), an unavailable transport (e.g. omlx-client missing for
//	   the default jai_inference connector), a trust verification failure
//	   (a mismatch or any adapter failure stops the run before the first
//	   command), the loop itself failed, or the run was cancelled
//	   (SIGINT/SIGTERM). A failed memory retrieval never fails the run
//	   (best-effort, S3): it is reported honestly in the event stream as
//	   MEMORY_RETRIEVED outcome error.
//
// The `config` subcommand runs the faust config expertise flow: inspect the
// repo, propose a jai_faust.yml iteratively until it validates, and walk the
// owner through the grant boundary propose-only. It exits 0 on success, 1 on
// usage error, 2 on loop failure (a manifest that does not validate, a grant
// proposal that fails) — the same exit-code contract.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/config"
	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/fathom"
	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/preset"
	"github.com/Javi3Code/jai_pip/internal/provider"
	"github.com/Javi3Code/jai_pip/internal/serve"
	"github.com/Javi3Code/jai_pip/internal/session"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "config" {
		return runConfig(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "serve" {
		return runServe(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "resume" {
		return runResume(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "trust" {
		return runTrust(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "preset" {
		return runPreset(args[1:], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "fathom" {
		return runFathom(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("pip", flag.ContinueOnError)
	fs.SetOutput(stderr)
	prompt := fs.String("prompt", "", "prompt for the loop")
	repo := fs.String("repo", "", "path to the working repo")
	resolver := fs.String("resolver", "faust", "contract resolver: faust (production) or stub (tests/determinism)")
	providerFlag := fs.String("provider", provider.DefaultName, "declared provider connector (default: jai_inference; env PIP_PROVIDER)")
	modelFlag := fs.String("model", "", "model id passed to the omlx-client transport as --model (precedence: this flag > persisted model-selection.json > server default)")
	openaiURL, openaiTimeout := openAICompatFlags(fs)
	faustBin := fs.String("faust-bin", os.Getenv("PIP_FAUST_BIN"), "jai_faust binary path (default: env PIP_FAUST_BIN, then PATH)")
	declaredPreset := presetFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip -prompt <text> -repo <path> [-provider <connector>] [-model <id>] [-openai-url <url>] [-openai-timeout <dur>] [-resolver faust|stub] [-faust-bin <path>] [-preset <path>]")
		fmt.Fprintln(stderr, "       pip config -repo <path> [-faust-bin <path>]")
		fmt.Fprintln(stderr, "       pip resume [flags] <session-id>")
		fmt.Fprintln(stderr, "       pip preset show [-preset <path>]")
		fmt.Fprintln(stderr, "       pip preset init [-preset <path>] [-name <text>] [-reply-language <text>] [-address <text>] [-notes <text>] [--force]")
		fmt.Fprintln(stderr, "       pip preset clear [-preset <path>] --force")
		fmt.Fprintln(stderr, "       pip trust record --out <manifest> [-repo <path>]")
		fmt.Fprintln(stderr, "       pip trust verify --manifest <manifest> [-repo <path>]")
		fmt.Fprintln(stderr, "       pip fathom discover [-fathom-bin <path>] [-timeout <dur>]")
		fmt.Fprintln(stderr, "       pip serve [-addr <host:port>] [-dist <dir>] [-session-dir <dir>] [-stt-url <url>] [-tts-url <url>] [-stt-timeout <dur>] [-tts-timeout <dur>] [-model <id>] [-openai-url <url>] [-openai-timeout <dur>] -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>] [-preset <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Runs the provider-agnostic mini loop and prints the model's answer to")
		fmt.Fprintln(stderr, "stdout: the prompt turn is a normal conversational agent turn — the model")
		fmt.Fprintln(stderr, "answers in plain text when no command is needed, and proposes a command")
		fmt.Fprintln(stderr, "only through the documented form (a line starting exactly with")
		fmt.Fprintln(stderr, "`PROPOSE CMD:` followed by one bare command line). Only that form reaches")
		fmt.Fprintln(stderr, "the executor: the proposed command passes the guard gate and runs in the")
		fmt.Fprintln(stderr, "sandbox, its observation goes back to the model, and the loop is bounded —")
		fmt.Fprintln(stderr, "conversational text is never executed as a command line.")
		fmt.Fprintln(stderr, "The provider connector is declared (-provider, env PIP_PROVIDER, default")
		fmt.Fprintln(stderr, "jai_inference); the loop speaks only the provider interface. The default")
		fmt.Fprintln(stderr, "connector resolves to jai-inference's omlx-client transport; when")
		fmt.Fprintln(stderr, "omlx-client is unavailable the run fails honestly with exit 2.")
		fmt.Fprintln(stderr, "The openai_compat connector speaks a local OpenAI-compatible endpoint:")
		fmt.Fprintln(stderr, "-openai-url (env PIP_OPENAI_URL) is required for it — resolving")
		fmt.Fprintln(stderr, "openai_compat without a URL is a usage error (exit 1); -openai-timeout")
		fmt.Fprintln(stderr, "(default 5m0s) bounds each call and must be positive. Its catalogue is")
		fmt.Fprintln(stderr, "GET <base>/models (the base may end in /v1 or not) and chat is POST")
		fmt.Fprintln(stderr, "<base>/v1/chat/completions, with no auth header and no cloud.")
		fmt.Fprintln(stderr, "The declared adapter set declares the jai_org family: memory over Rhizoma's")
		fmt.Fprintln(stderr, "public `rhiz` CLI (env PIP_MEMORY_ADAPTER, default rhizoma) and trust over")
		fmt.Fprintln(stderr, "jai_istari (env PIP_TRUST_ADAPTER), replaceable by declaration alone; an")
		fmt.Fprintln(stderr, "unknown declared adapter name is a usage error.")
		fmt.Fprintln(stderr, "The loop retrieves memory context (best-effort) before the first model call")
		fmt.Fprintln(stderr, "and folds it into the provider prompt; a failed retrieval is reported honestly")
		fmt.Fprintln(stderr, "in the event stream (MEMORY_RETRIEVED) and never fails the run.")
		fmt.Fprintln(stderr, "With the trust adapter resolved and env PIP_TRUST_MANIFEST naming a manifest")
		fmt.Fprintln(stderr, "file, a run verifies the working repo through the adapter before executing any")
		fmt.Fprintln(stderr, "command — a mismatch (exit 5) or any adapter failure stops the run (exit 2) and")
		fmt.Fprintln(stderr, "surfaces the named error; unset means no manifest was declared: an honest")
		fmt.Fprintln(stderr, "skipped TRUST_VERIFIED, never a silent verification claim.")
		fmt.Fprintln(stderr, "`pip trust record --out <manifest>` builds the provenance manifest and")
		fmt.Fprintln(stderr, "`pip trust verify --manifest <manifest>` checks a directory against it through")
		fmt.Fprintln(stderr, "the resolved adapter; adapter errors surface unchanged — PIP never fabricates")
		fmt.Fprintln(stderr, "or grants a manifest.")
		fmt.Fprintln(stderr, "`pip fathom discover` lists the jai_fathom discovery surface's tools over its")
		fmt.Fprintln(stderr, "stdio MCP transport (internal/fathom — the declared seam): the binary resolves")
		fmt.Fprintln(stderr, "-fathom-bin > env PIP_FATHOM_BIN > PATH fathom-mcp-discovery; a missing binary,")
		fmt.Fprintln(stderr, "malformed answer, timeout or transport failure is a named error (exit 2) — never")
		fmt.Fprintln(stderr, "a fabricated tool list. Nothing is granted and nothing is auto-enabled.")
		fmt.Fprintln(stderr, "The faust wiring resolves the contract through jai_faust and gates every")
		fmt.Fprintln(stderr, "command line through `jai_faust guard --stage pre-tool`; a deny blocks execution.")
		fmt.Fprintln(stderr, "Isolated execution is the DEFAULT: every command line the guard allows runs")
		fmt.Fprintln(stderr, "through the jai_sandbox CLI boundary (the `jai-sandbox exec` CLI) instead")
		fmt.Fprintln(stderr, "of the local shell (the guard")
		fmt.Fprintln(stderr, "verdict still precedes every command; any sandbox failure is a named error,")
		fmt.Fprintln(stderr, "never a silent fallback). Opt out explicitly with PIP_EXEC_SANDBOX=0 (or")
		fmt.Fprintln(stderr, "'off'): local shell executor after the guard. Any other PIP_EXEC_SANDBOX")
		fmt.Fprintln(stderr, "value is a named configuration error (usage error, exit 1).")
		fmt.Fprintln(stderr, "The session event stream is silent by default: set PIP_EVENT_LOG=<file> to")
		fmt.Fprintln(stderr, "append the structured JSON event stream to a file, or PIP_EVENTS=1 to also")
		fmt.Fprintln(stderr, "emit it to stderr. A broken sink is counted and ignored — emission never")
		fmt.Fprintln(stderr, "changes loop decisions or fails a run.")
		fmt.Fprintln(stderr, "SIGINT/SIGTERM cancel a running loop: it stops at the next step boundary (or")
		fmt.Fprintln(stderr, "kills the current command through ctx) and exits 2 with the named cancellation")
		fmt.Fprintln(stderr, "error — completed steps are preserved, never a silent success.")
		fmt.Fprintln(stderr, "The durable session state store is opt-in: set PIP_SESSION_DIR=<dir> to write a")
		fmt.Fprintln(stderr, "resumable session record (one JSON file per session, written at step boundaries).")
		fmt.Fprintln(stderr, "`pip resume <session-id>` rehydrates it, skips the completed steps and re-runs the")
		fmt.Fprintln(stderr, "rest through the faust guard — no guard verdict is ever cached or skipped. Default")
		fmt.Fprintln(stderr, "off: no state is written and behavior is unchanged; a broken state sink is counted")
		fmt.Fprintln(stderr, "and ignored — persistence never fails a run. `pip serve` persists by default")
		fmt.Fprintln(stderr, "(-session-dir > PIP_SESSION_DIR > the gitignored local default tmp/pip-sessions).")
		fmt.Fprintln(stderr, "The machine-scoped preset (PIP-13) reflects the user at installation level:")
		fmt.Fprintln(stderr, "`pip preset show` prints the instanced preset or the honest none/error state;")
		fmt.Fprintln(stderr, "`pip preset init` instances one from explicit owner flags (-name, -reply-language,")
		fmt.Fprintln(stderr, "-address, -notes; missing flags stay absent — PIP never guesses user data) and")
		fmt.Fprintln(stderr, "never clobbers: an existing preset is the named refusal without --force;")
		fmt.Fprintln(stderr, "`pip preset clear` removes it only with")
		fmt.Fprintln(stderr, "--force. The file resolves by precedence: -preset > env PIP_PRESET_FILE > the")
		fmt.Fprintln(stderr, "gitignored local default tmp/pip-preset.json (relative to the working directory")
		fmt.Fprintln(stderr, "at runtime). The schema is strict (unknown")
		fmt.Fprintln(stderr, "fields rejected, string caps, reserved reflection markers, version must be 1); absent never fabricates a")
		fmt.Fprintln(stderr, "default and corrupt/unsupported/unreadable surface named errors. The preset is")
		fmt.Fprintln(stderr, "data, never authority — it grants nothing and enables nothing. The run,")
		fmt.Fprintln(stderr, "serve and resume paths resolve the same declaration (-preset > env")
		fmt.Fprintln(stderr, "PIP_PRESET_FILE > the default): an instanced preset rides into the")
		fmt.Fprintln(stderr, "prompts of the connectors that consume it — today the jai_inference")
		fmt.Fprintln(stderr, "provider, the default — as the delimited reflection data block; other")
		fmt.Fprintln(stderr, "declared connectors stay inert; no preset instanced keeps the prompts")
		fmt.Fprintln(stderr, "byte-identical; a corrupt, unsupported or unreadable preset fails the")
		fmt.Fprintln(stderr, "run (or the server start, or the resumed run) honestly with the store's")
		fmt.Fprintln(stderr, "named error — never a silent skip.")
		fmt.Fprintln(stderr, "The config subcommand inspects a repo, proposes a jai_faust.yml iteratively")
		fmt.Fprintln(stderr, "until it validates, and walks the owner through the grant boundary propose-only")
		fmt.Fprintln(stderr, "(PIP never runs `grant --allow`).")
		fmt.Fprintln(stderr, "The serve subcommand bridges the browser prompt shell to the loop: it serves")
		fmt.Fprintln(stderr, "the built web/dist assets and POST /api/prompt runs the mini loop once per")
		fmt.Fprintln(stderr, "prompt, answering with the frozen JSON contract (see `pip serve -h`).")
		fmt.Fprintln(stderr, "POST /api/stt bridges a wav capture to the host's omlx STT upstream")
		fmt.Fprintln(stderr, "(-stt-url, default http://127.0.0.1:8082; see `pip serve -h`).")
		fmt.Fprintln(stderr, "POST /api/tts bridges response text to the host's omlx TTS upstream")
		fmt.Fprintln(stderr, "(-tts-url, default http://127.0.0.1:8082; see `pip serve -h`).")
		fmt.Fprintln(stderr, "JSON request bodies on the serve routes /api/prompt, /api/cancel,")
		fmt.Fprintln(stderr, "/api/sessions/discard and /api/model are size-capped at 1048576 bytes")
		fmt.Fprintln(stderr, "(1 MiB) with http.MaxBytesReader: an oversized body answers 400 with an")
		fmt.Fprintln(stderr, "honest error and exitCode 1, never an unbounded ingestion.")
		fmt.Fprintln(stderr, "The model selector surface: GET /api/models lists the chat-capable models")
		fmt.Fprintln(stderr, "the local endpoint really serves (omlx-client models --json, fail-closed);")
		fmt.Fprintln(stderr, "POST /api/model validates a switch against that live catalogue and persists")
		fmt.Fprintln(stderr, "it in <session-dir>/model-selection.json; GET /api/transcript?session=<id>")
		fmt.Fprintln(stderr, "renders the session's persisted conversation. The effective model resolves by")
		fmt.Fprintln(stderr, "precedence: -model flag > persisted file > server default, and is passed to")
		fmt.Fprintln(stderr, "the transport as --model <ID>.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error (including an unknown or empty declared connector or adapter,")
		fmt.Fprintln(stderr, "     or an invalid PIP_EXEC_SANDBOX value)")
		fmt.Fprintln(stderr, "  2  loop failure (including a guard deny, an unavailable transport, a trust")
		fmt.Fprintln(stderr, "     verification failure, a cancelled run, or a corrupt/unsupported declared")
		fmt.Fprintln(stderr, "     preset)")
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
	if *openaiTimeout <= 0 {
		fmt.Fprintf(stderr, "pip: -openai-timeout must be a positive duration, got %s\n", *openaiTimeout)
		fs.Usage()
		return 1
	}

	// Declare the adapter set: the -provider flag wins over env
	// PIP_PROVIDER, which wins over the default name; the memory and trust
	// roles are declared by env PIP_MEMORY_ADAPTER / PIP_TRUST_ADAPTER over
	// the jai_org defaults. "Flag was set" is the declaration signal, even
	// when the value is empty: a declared name that is not registered —
	// including a declared-but-empty one — is a usage error (exit 1), and a
	// declaration naming an unknown adapter fails naming that name. The
	// undeclared defaults are always declared, so a resolve failure here
	// always means an explicit or env declaration. Never a silent fallback,
	// never a fake success.
	explicitProvider := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "provider" {
			explicitProvider = true
		}
	})
	set := provider.DeclaredAdapterSet(explicitProvider, *providerFlag)
	resolved, serr := provider.Default().ResolveSet(set)
	if serr != nil {
		fmt.Fprintf(stderr, "pip: %v\n", serr)
		fs.Usage()
		return 1
	}
	p := resolved.Provider
	if err := configureOpenAICompat(p, *openaiURL, *openaiTimeout); err != nil {
		fmt.Fprintf(stderr, "pip: %v\n", err)
		fs.Usage()
		return 1
	}

	// The machine-scoped preset (PIP-13, S2): the same declaration as the
	// `pip preset` family — the -preset flag, over env PIP_PRESET_FILE, over
	// the gitignored local default. No preset instanced is the empty path
	// (prompts byte-identical); a corrupt, unsupported or unreadable preset
	// fails the run honestly with the store's named error — never a silent
	// skip.
	declaredPresetPath, perr := resolveRunPresetPath(*declaredPreset)
	if perr != nil {
		fmt.Fprintf(stderr, "pip: %v\n", perr)
		return 2
	}
	applyRunPreset(p, declaredPresetPath)

	// Model selection (S2): -model flag > persisted model-selection.json in
	// the session state directory > "" (the server default decides). The
	// selection rides into the jai_inference transport as `--model <ID>`. A
	// corrupt or unreadable selection file warns by name and falls back to
	// the default (F5).
	applyRunModel(p, resolveEffectiveModel(*modelFlag, serve.ResolveSessionDir(""), stderr))

	// The trust verification declaration (S4): the resolved trust adapter
	// plus the manifest declared by env PIP_TRUST_MANIFEST — read at run
	// time, like the other environment declarations. With the declaration
	// on, the loop verifies the working repo against the manifest before
	// executing any command (fail-closed); unset means no manifest was
	// declared — an honest skip, never a silent verification claim.
	tv := agent.TrustVerify{Adapter: resolved.Trust, Manifest: os.Getenv(trust.ManifestEnvVar)}

	// The run context carries the process signal handling: SIGINT/SIGTERM
	// cancel the run — the loop stops at the next step boundary or kills the
	// current step's child process through ctx, and the run exits through
	// the exit-2 failure path with the named cancellation error (agent.
	// ErrCancelled), never a silent success.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	// The CLI mints one session id for both the durable record and the event
	// stream (F2), so the stream is named with the session the record is
	// written under. The session event stream is silent by default;
	// PIP_EVENT_LOG=<file> appends it to a file and PIP_EVENTS=1 also emits
	// it to stderr. A broken sink is counted and ignored — emission never
	// fails a run.
	sessionID := events.NewSessionID()
	em := events.FromEnv(sessionID)
	defer em.Close()
	// The durable session state store (S3): opt-in by env PIP_SESSION_DIR,
	// like PIP_EVENT_LOG. Default off keeps behavior byte-identical; a
	// broken sink is counted and ignored — persistence never fails a run.
	// The session id is the handle `pip resume` takes.
	st := session.FromEnv()
	// F10: a broken event or session sink is counted and ignored during the
	// run; at process exit the failure count is surfaced on stderr — one
	// honest line per sink, only when > 0.
	defer func() {
		reportSinkFailures(stderr, "pip", em.Failures(), st.Failures())
	}()
	if st.Enabled() {
		fmt.Fprintf(stderr, "pip: session %s (state: %s)\n", sessionID, st.Dir())
	}
	var rep agent.Report
	var err error
	switch *resolver {
	case "stub":
		// Stub wiring: the contract is resolved from the repo's TASK.md
		// without invoking jai_faust, and no command line passes the guard
		// gate. It is NOT hermetic: the declared
		// connector still runs — with the default jai_inference connector
		// the run shells out to omlx-client (failing honestly with exit 2
		// when it is unavailable), and other connectors bring their own
		// execution behavior. Kept for tests that need a faust-free contract
		// source. The conversational turn (T1c, S1): the connector is driven
		// as a normal agent through the ConversationProvider seam and the
		// answer is the response.
		rep, err = agent.RunConversationalEventsPersisted(ctx, *prompt, *repo, p, agent.StubResolver{}, em, st, sessionID, resolved.Memory, tv)
	case "faust":
		// Production wiring: faust-backed contract resolver, and every
		// command line the loop executes passes the guard gate first. The
		// guard is a decision gate, not a sandbox: allow passes through.
		// The declared connector fills the Provider seam; the guard-gated
		// executor seam is unchanged. The inner executor is the jai_sandbox
		// CLI boundary (`jai-sandbox exec`; the MCP stdio surface was
		// retired by the sibling) by DEFAULT (isolated execution is on
		// unless the owner
		// opts out with PIP_EXEC_SANDBOX=0/off); an invalid PIP_EXEC_SANDBOX
		// value is a named configuration error — a usage error, never a
		// silent fallback. The guard verdict precedes both.
		var inner agent.Executor
		inner, err = agent.GatedInnerExecutor(*repo)
		if err != nil {
			fmt.Fprintf(stderr, "pip: %v\n", err)
			return 1
		}
		client := &faust.Client{Bin: *faustBin}
		guarded := agent.GatedExecutor{
			Guard:  agent.FaustGuard{Client: client, Dir: *repo},
			Inner:  inner,
			Events: em,
		}
		rep, err = agent.RunGatedConversationalEventsPersisted(ctx, *prompt, *repo, p, agent.FaustResolver{Client: client}, guarded, em, st, sessionID, resolved.Memory, tv)
	}
	if err != nil {
		fmt.Fprintf(stderr, "pip: %v\n", err)
		return 2
	}
	// The response the user reads is the model's answer (T1c, S1): the
	// conversational turn ends on the reply without a proposal, and that
	// answer is printed — never the deterministic report. The exit codes
	// stay exactly as they are (0 ok, 1 usage, 2 loop failure).
	writeAnswer(stdout, rep.Answer)
	return 0
}

// failureWord pluralizes a sink failure count honestly.
func failureWord(n int64) string {
	if n == 1 {
		return "failure"
	}
	return "failures"
}

// reportSinkFailures surfaces the F10 broken-sink failure counts on stderr
// at process exit: one honest line per sink whose count is > 0, naming the
// count and the sink. Healthy sinks stay silent.
func reportSinkFailures(w io.Writer, tag string, eventFailures, sessionFailures int64) {
	if w == nil {
		return
	}
	if eventFailures > 0 {
		fmt.Fprintf(w, "%s: warning: event sink recorded %d %s — emission never fails a run\n", tag, eventFailures, failureWord(eventFailures))
	}
	if sessionFailures > 0 {
		fmt.Fprintf(w, "%s: warning: session state sink recorded %d %s — persistence never fails a run\n", tag, sessionFailures, failureWord(sessionFailures))
	}
}

// writeAnswer writes the model's answer to the given writer with exactly
// one trailing newline (an empty answer writes nothing — the honest none
// state of a reply that carried no text).
func writeAnswer(w io.Writer, answer string) {
	if answer == "" {
		return
	}
	if !strings.HasSuffix(answer, "\n") {
		answer += "\n"
	}
	fmt.Fprint(w, answer)
}

// runServe runs the `pip serve` subcommand: the browser prompt shell bridge.
// It serves the built web/dist assets, exposes POST /api/prompt (the mini
// loop once per prompt, same wiring as `pip -prompt`), POST /api/stt (the
// STT gadget bridge: a multipart wav capture forwarded to the host's omlx
// STT upstream), POST /api/tts (the TTS bridge: response text forwarded to
// the host's omlx TTS upstream, wav bytes out), GET /api/gadgets (the
// faust-declared gadget connector list: a read-only surface resolved through
// the faust public reads with honest grant status — PIP never grants there),
// GET /api/models (the live chat-capable model catalogue), POST /api/model
// (a live-validated, persisted model switch) and GET /api/transcript (the
// session's persisted conversation).
// SIGINT/SIGTERM request a graceful shutdown (bounded timeout): the server
// stops accepting requests, waits for in-flight requests, closes its shared
// emitter and runs the F10 sink-failure report on stderr, then exits 0 — a
// requested shutdown is never a default signal kill. Exit 0 while the server
// runs and on a requested shutdown, 1 on usage error (including an
// unregistered declared connector and an invalid PIP_EXEC_SANDBOX), 2 when
// the server cannot start or dies.
func runServe(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", serve.DefaultAddr, "listen address (default: 127.0.0.1:8798 — loopback only)")
	dist := fs.String("dist", "web/dist", "built web assets directory to serve (default: web/dist)")
	sttURL := fs.String("stt-url", serve.DefaultSTTURL, "STT upstream base URL the /api/stt bridge forwards to (default: http://127.0.0.1:8082 — the host's omlx forwarder)")
	ttsURL := fs.String("tts-url", serve.DefaultTTSURL, "TTS upstream base URL the /api/tts bridge forwards to (default: http://127.0.0.1:8082 — the host's omlx forwarder)")
	sttTimeout := fs.Duration("stt-timeout", serve.DefaultSTTTimeout, "STT upstream call timeout — a generous bound covering cold local model loads (precedence: this flag > the default; must be positive)")
	ttsTimeout := fs.Duration("tts-timeout", serve.DefaultTTSTimeout, "TTS upstream call timeout — a generous bound covering cold local model loads/swaps (precedence: this flag > the default; must be positive)")
	sessionDir := fs.String("session-dir", "", "durable session state directory (precedence: this flag > env PIP_SESSION_DIR > the gitignored local default tmp/pip-sessions — sessions persist by default)")
	repo := fs.String("repo", "", "path to the working repo the prompt loop runs against")
	resolver := fs.String("resolver", "faust", "contract resolver: faust (production) or stub (tests/determinism)")
	providerFlag := fs.String("provider", provider.DefaultName, "declared provider connector (default: jai_inference; env PIP_PROVIDER)")
	modelFlag := fs.String("model", "", "model id passed to the omlx-client transport as --model (precedence: this flag > persisted model-selection.json > server default)")
	openaiURL, openaiTimeout := openAICompatFlags(fs)
	faustBin := fs.String("faust-bin", os.Getenv("PIP_FAUST_BIN"), "jai_faust binary path (default: env PIP_FAUST_BIN, then PATH)")
	declaredPreset := presetFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip serve [-addr <host:port>] [-dist <dir>] [-session-dir <dir>] [-stt-url <url>] [-tts-url <url>] [-stt-timeout <dur>] [-tts-timeout <dur>] [-model <id>] [-openai-url <url>] [-openai-timeout <dur>] -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>] [-preset <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Serves the built web prompt shell (the -dist directory) and bridges the")
		fmt.Fprintln(stderr, "browser to the agent loop: POST /api/prompt with body {\"prompt\": \"<text>\"}")
		fmt.Fprintln(stderr, "runs the mini loop once (declared connector + resolver, same wiring as")
		fmt.Fprintln(stderr, "`pip -prompt`) and answers {\"ok\": true, \"response\": ..., \"exitCode\": 0} on")
		fmt.Fprintln(stderr, "success or {\"ok\": false, \"error\": ..., \"exitCode\": n} on failure — the")
		fmt.Fprintln(stderr, "loop's honest error (exit 2 naming the failing component), never a silent")
		fmt.Fprintln(stderr, "fallback.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The JSON request bodies of POST /api/prompt, /api/cancel, /api/sessions/discard")
		fmt.Fprintln(stderr, "and /api/model are size-capped at 1048576 bytes (1 MiB) with http.MaxBytesReader:")
		fmt.Fprintln(stderr, "an oversized body answers 400 with an honest error and exitCode 1, never an")
		fmt.Fprintln(stderr, "unbounded ingestion.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Isolated execution is the DEFAULT with the faust resolver: every command")
		fmt.Fprintln(stderr, "the guard allows runs through the jai_sandbox CLI boundary (the")
		fmt.Fprintln(stderr, "`jai-sandbox exec` CLI). Opt out")
		fmt.Fprintln(stderr, "explicitly with PIP_EXEC_SANDBOX=0 (or 'off'); an invalid PIP_EXEC_SANDBOX")
		fmt.Fprintln(stderr, "value is rejected at startup with the named configuration error (usage error,")
		fmt.Fprintln(stderr, "exit 1) — never a per-request 502 and never a silent fallback.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "With the trust adapter resolved and env PIP_TRUST_MANIFEST naming a manifest,")
		fmt.Fprintln(stderr, "each prompt run verifies the working repo against it before executing any")
		fmt.Fprintln(stderr, "command — a mismatch or any adapter failure fails the run with the named")
		fmt.Fprintln(stderr, "error (502, exitCode 2); unset means no manifest was declared: an honest")
		fmt.Fprintln(stderr, "skipped TRUST_VERIFIED, never a silent verification claim.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "POST /api/stt bridges the STT gadget: a multipart wav capture")
		fmt.Fprintln(stderr, "(field \"file\") is forwarded to the STT upstream (-stt-url, default")
		fmt.Fprintln(stderr, "http://127.0.0.1:8082 — the host's omlx forwarder) at")
		fmt.Fprintln(stderr, "/v1/audio/transcriptions with model parakeet-tdt-0.6b-v3, answering")
		fmt.Fprintln(stderr, "{\"ok\": true, \"text\": ..., \"exitCode\": 0} on success (an empty transcript")
		fmt.Fprintln(stderr, "is a success with \"text\": \"\") or {\"ok\": false, \"error\": ..., \"exitCode\": n}")
		fmt.Fprintln(stderr, "on failure: 400 exitCode 1 for a missing or non-wav capture, 502 exitCode")
		fmt.Fprintln(stderr, "2 when the STT upstream fails, is unreachable or times out — the error")
		fmt.Fprintln(stderr, "names the failing component and the configured duration, never a silent")
		fmt.Fprintln(stderr, "fallback, never fake text. The upstream call is bounded by -stt-timeout")
		fmt.Fprintln(stderr, "(default 3m0s — a generous bound covering cold local model loads; the")
		fmt.Fprintln(stderr, "observed warm call is ~31s); a non-positive value is a usage error.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "POST /api/tts bridges the TTS gadget: JSON body {\"text\": \"<text>\"}")
		fmt.Fprintln(stderr, "is forwarded to the TTS upstream (-tts-url, default")
		fmt.Fprintln(stderr, "http://127.0.0.1:8082 — the host's omlx forwarder) at")
		fmt.Fprintln(stderr, "/v1/audio/speech with model Qwen3-TTS-12Hz-0.6B-Base-8bit, answering")
		fmt.Fprintln(stderr, "HTTP 200 with Content-Type audio/wav and the wav bytes as the body on")
		fmt.Fprintln(stderr, "success, or {\"ok\": false, \"error\": ..., \"exitCode\": n} on failure: 400")
		fmt.Fprintln(stderr, "exitCode 1 for empty/missing text, 502 exitCode 2 when the TTS upstream")
		fmt.Fprintln(stderr, "fails, is unreachable, times out or returns an empty body — the error")
		fmt.Fprintln(stderr, "names the failing component and the configured duration, never a silent")
		fmt.Fprintln(stderr, "fallback, never fake audio. The upstream call is bounded by -tts-timeout")
		fmt.Fprintln(stderr, "(default 5m0s — a generous bound covering cold local model loads/swaps;")
		fmt.Fprintln(stderr, "the observed warm call is ~11s and a cold load exceeded the previous")
		fmt.Fprintln(stderr, "60s bound); a non-positive value is a usage error.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "GET /api/gadgets lists the repo's faust-declared gadget connectors")
		fmt.Fprintln(stderr, "(one per declared service, plus hook/procedure/budget), resolved")
		fmt.Fprintln(stderr, "through the faust public reads with honest grant status: an ungranted")
		fmt.Fprintln(stderr, "connector reports not-granted and never runs or spawns anything, a")
		fmt.Fprintln(stderr, "bare manifest reports none declared (empty list, never an error), and")
		fmt.Fprintln(stderr, "PIP never grants on this read surface (no grant call of any kind).")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "GET / and static assets serve -dist; when the build is absent,")
		fmt.Fprintln(stderr, "GET / fails with 503 naming the missing build. Only these routes are")
		fmt.Fprintln(stderr, "exposed; everything else is 404. Binds loopback by default.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Sessions persist by default (always-save, S10): the durable session state")
		fmt.Fprintln(stderr, "directory is declared by precedence — -session-dir, over env PIP_SESSION_DIR,")
		fmt.Fprintln(stderr, "over the gitignored local default tmp/pip-sessions. Every prompt run writes its")
		fmt.Fprintln(stderr, "record at step boundaries and the success response returns the run's session id")
		fmt.Fprintln(stderr, "(additive \"session\" field) — the client's cancel/continue/discard handle.")
		fmt.Fprintln(stderr, "Continuing a session whose record exists continues its prior conversation:")
		fmt.Fprintln(stderr, "the record carries the conversation additively (\"messages\") and the follow-up")
		fmt.Fprintln(stderr, "prompt continues it — never a fake resume, never a silently dropped")
		fmt.Fprintln(stderr, "conversation. A client-supplied session id is validated at the boundary: an")
		fmt.Fprintln(stderr, "invalid id is rejected with an honest 400 before the run registers.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The openai_compat connector serves a local OpenAI-compatible endpoint with")
		fmt.Fprintln(stderr, "-openai-url (env PIP_OPENAI_URL; required for openai_compat — resolving")
		fmt.Fprintln(stderr, "it without a URL is a usage error) and -openai-timeout (default 5m0s,")
		fmt.Fprintln(stderr, "must be positive); its catalogue is GET <base>/models and its chat is")
		fmt.Fprintln(stderr, "POST <base>/v1/chat/completions, no auth header and no cloud.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The model selector surface: GET /api/models lists the chat-capable models")
		fmt.Fprintln(stderr, "the local endpoint really serves (omlx-client models --json for")
		fmt.Fprintln(stderr, "jai_inference, or GET <base>/models for the openai_compat connector; the catalogue is")
		fmt.Fprintln(stderr, "fail-closed — an unreadable/unparseable catalogue answers 502 exitCode 2,")
		fmt.Fprintln(stderr, "never a silent default list), and POST /api/model validates a switch against")
		fmt.Fprintln(stderr, "that live catalogue (400 exitCode 1 for an empty, unknown or non-chat id;")
		fmt.Fprintln(stderr, "502 exitCode 2 when the catalogue cannot be read) and persists it in")
		fmt.Fprintln(stderr, "<session-dir>/model-selection.json. The effective model resolves by")
		fmt.Fprintln(stderr, "precedence: -model flag > persisted file > server default (empty), and is")
		fmt.Fprintln(stderr, "passed to the transport as --model <ID>. GET /api/transcript?session=<id>")
		fmt.Fprintln(stderr, "renders the session's persisted conversation (200 with messages: [] for a")
		fmt.Fprintln(stderr, "session with no record yet; 400 exitCode 1 for a malformed session id); the")
		fmt.Fprintln(stderr, "POST /api/prompt success body carries the additive optional \"messages\" field")
		fmt.Fprintln(stderr, "with the messages this turn added.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The machine-scoped preset resolves by declaration (-preset > env")
		fmt.Fprintln(stderr, "PIP_PRESET_FILE > the gitignored local default): an instanced preset rides")
		fmt.Fprintln(stderr, "into every prompt run's prompts for the connectors that consume it — today")
		fmt.Fprintln(stderr, "the jai_inference provider, the default — as the delimited reflection data")
		fmt.Fprintln(stderr, "block; other declared connectors stay inert; no preset instanced keeps the")
		fmt.Fprintln(stderr, "prompts byte-identical; a corrupt, unsupported or unreadable preset fails")
		fmt.Fprintln(stderr, "the server start honestly (exit 2) — never a silent skip.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The declared location is re-read at every request boundary: a preset")
		fmt.Fprintln(stderr, "instanced after the server started takes effect on the next request —")
		fmt.Fprintln(stderr, "no restart needed; an explicit declaration is never silently inert.")
		fmt.Fprintln(stderr, "Absent stays the honest none state; a preset that turns corrupt or")
		fmt.Fprintln(stderr, "unreadable after start fails the affected request with the store's")
		fmt.Fprintln(stderr, "named error — never a fake success.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "SIGINT/SIGTERM request a graceful shutdown bounded by a 5s timeout: the")
		fmt.Fprintln(stderr, "server stops accepting requests, waits for in-flight requests, closes its")
		fmt.Fprintln(stderr, "shared event sink and reports broken-sink failures on stderr — a requested")
		fmt.Fprintln(stderr, "shutdown exits 0, never a default signal kill.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok — the server ran and shut down cleanly (including a requested")
		fmt.Fprintln(stderr, "     SIGINT/SIGTERM shutdown)")
		fmt.Fprintln(stderr, "  1  usage error (including an unknown or empty declared connector or adapter,")
		fmt.Fprintln(stderr, "     an invalid PIP_EXEC_SANDBOX value, or a non-positive/unparseable")
		fmt.Fprintln(stderr, "     -stt-timeout / -tts-timeout)")
		fmt.Fprintln(stderr, "  2  server failure (the listener could not start or died)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *repo == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip serve: -repo <path> is required and no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	switch *resolver {
	case "faust", "stub":
	default:
		fmt.Fprintf(stderr, "pip serve: -resolver must be faust or stub, got %q\n", *resolver)
		fs.Usage()
		return 1
	}
	// The voice timeout flags are operator declarations with the same
	// honesty as the rest: an unparseable value already fails the flag
	// parse above (exit 1); a non-positive one is a named usage error here —
	// never a silent fallback to the default and never a request-time
	// surprise.
	if *sttTimeout <= 0 {
		fmt.Fprintf(stderr, "pip serve: -stt-timeout must be a positive duration, got %s\n", *sttTimeout)
		fs.Usage()
		return 1
	}
	if *ttsTimeout <= 0 {
		fmt.Fprintf(stderr, "pip serve: -tts-timeout must be a positive duration, got %s\n", *ttsTimeout)
		fs.Usage()
		return 1
	}
	if *openaiTimeout <= 0 {
		fmt.Fprintf(stderr, "pip serve: -openai-timeout must be a positive duration, got %s\n", *openaiTimeout)
		fs.Usage()
		return 1
	}

	// Declare the adapter set with the same precedence as the mini loop:
	// the -provider flag wins over env PIP_PROVIDER, which wins over the
	// default name; the memory and trust roles are declared by env
	// PIP_MEMORY_ADAPTER / PIP_TRUST_ADAPTER. An explicitly declared unknown
	// (or empty) connector — or an unknown declared adapter — is a usage
	// error naming it: never a silent fallback.
	explicitProvider := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "provider" {
			explicitProvider = true
		}
	})
	set := provider.DeclaredAdapterSet(explicitProvider, *providerFlag)
	resolved, serr := provider.Default().ResolveSet(set)
	if serr != nil {
		fmt.Fprintf(stderr, "pip serve: %v\n", serr)
		fs.Usage()
		return 1
	}
	p := resolved.Provider
	if err := configureOpenAICompat(p, *openaiURL, *openaiTimeout); err != nil {
		fmt.Fprintf(stderr, "pip serve: %v\n", err)
		fs.Usage()
		return 1
	}

	// The machine-scoped preset (PIP-13, S2; liveness R4-002/S4): the same
	// declaration as `pip -prompt` (-preset > env PIP_PRESET_FILE > the
	// gitignored local default) and the same startup honesty — a corrupt,
	// unsupported or unreadable instanced preset fails the server start
	// honestly with the store's named error — never a silent skip. Unlike
	// the run path, the declared location rides into the provider even when
	// no preset is instanced there yet: the provider re-reads the declared
	// location at every request boundary, so a preset instanced after serve
	// started takes effect on the next request without a restart — the
	// explicit declaration is never silently inert. Absent is the honest none
	// state (no reflection block, prompts byte-identical); a preset that
	// turns corrupt or unreadable after start fails the affected request with
	// the store's named error — never a fake success.
	declaredPresetPath, perr := resolveServePresetPath(*declaredPreset)
	if perr != nil {
		fmt.Fprintf(stderr, "pip serve: %v\n", perr)
		return 2
	}
	applyRunPreset(p, declaredPresetPath)

	opts := serve.Options{
		Dist:       *dist,
		Repo:       *repo,
		SessionDir: serve.ResolveSessionDir(*sessionDir),
		Provider:   p,
		Memory:     resolved.Memory,
		Trust:      resolved.Trust,
		Resolver:   *resolver,
		FaustBin:   *faustBin,
		STTURL:     *sttURL,
		TTSURL:     *ttsURL,
		STTTimeout: *sttTimeout,
		TTSTimeout: *ttsTimeout,
		Model:      *modelFlag,
		Stderr:     stderr,
	}
	handler, err := serve.New(opts)
	if err != nil {
		fmt.Fprintf(stderr, "pip serve: %v\n", err)
		return 1
	}
	// F3: the server owns the one shared event emitter built in serve.New;
	// close its opened sink at shutdown (no file descriptor leak per request).
	if closer, ok := handler.(io.Closer); ok {
		defer func() { _ = closer.Close() }()
	}
	fmt.Fprintf(stdout, "pip serve: listening on http://%s (dist: %s, repo: %s, session-dir: %s, resolver: %s, provider: %s, stt-url: %s, tts-url: %s, stt-timeout: %s, tts-timeout: %s)\n",
		*addr, *dist, *repo, opts.SessionDir, *resolver, set.Inference, opts.STTURL, opts.TTSURL, opts.STTTimeout, opts.TTSTimeout)
	srv := &http.Server{Addr: *addr, Handler: handler}
	// The serve subcommand carries the process signal handling: SIGINT/SIGTERM
	// request a graceful shutdown (bounded by serveShutdownTimeout) instead of
	// default-killing the process — so the deferred closer.Close runs, the F10
	// sink-failure report is reachable in the real binary, and a requested
	// shutdown exits 0.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	select {
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(stderr, "pip serve: %v\n", err)
			return 2
		}
		return 0
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), serveShutdownTimeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			fmt.Fprintf(stderr, "pip serve: shutdown: %v\n", err)
			_ = srv.Close()
		}
		return 0
	}
}

// serveShutdownTimeout bounds the graceful shutdown of the serve listener on
// a requested SIGINT/SIGTERM stop: in-flight requests get this long to
// finish, then the listener is closed abruptly.
const serveShutdownTimeout = 5 * time.Second

// runResume runs the `pip resume` subcommand (S4): rehydrate a persisted
// session record and continue it — steps at or below the last completed
// index are skipped (their observations preserved, never re-run), and the
// remaining steps re-run through the faust guard gate: every re-executed
// command line passes the guard again, no verdict is ever cached or
// skipped. The repo, prompt and plan come from the record; the wiring
// (resolver, connector, faust binary, preset) is declared like `pip
// -prompt`.
//
// Exit codes:
//
//	0  ok — the resumed run completed
//	1  usage error, or an honest reference failure: the session state store
//	   is disabled (PIP_SESSION_DIR unset), the session is unknown, the
//	   session already completed, or the record has no plan (nothing to
//	   resume — a named error, never a silent success that pretends work was
//	   done)
//	2  loop failure — the resumed run failed (contract resolution, the
//	   guard gate, a step, cancellation, or a corrupt/unsupported/
//	   unreadable declared preset)
func runResume(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip resume", flag.ContinueOnError)
	fs.SetOutput(stderr)
	resolver := fs.String("resolver", "faust", "contract resolver: faust (production) or stub (tests/determinism)")
	providerFlag := fs.String("provider", provider.DefaultName, "declared provider connector (default: jai_inference; env PIP_PROVIDER)")
	modelFlag := fs.String("model", "", "model id passed to the omlx-client transport as --model (precedence: this flag > persisted model-selection.json > server default)")
	openaiURL, openaiTimeout := openAICompatFlags(fs)
	faustBin := fs.String("faust-bin", os.Getenv("PIP_FAUST_BIN"), "jai_faust binary path (default: env PIP_FAUST_BIN, then PATH)")
	declaredPreset := presetFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip resume [-model <id>] [-openai-url <url>] [-openai-timeout <dur>] [flags] <session-id>")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Rehydrates a persisted session record (env PIP_SESSION_DIR) and continues it:")
		fmt.Fprintln(stderr, "steps at or below the last completed index are skipped (their observations")
		fmt.Fprintln(stderr, "preserved, never re-run), and the remaining steps re-run through the faust guard")
		fmt.Fprintln(stderr, "gate — every re-executed command line passes the guard again; no verdict is")
		fmt.Fprintln(stderr, "ever cached or skipped. Flags precede the session id.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The machine-scoped preset resolves exactly as in `pip -prompt` (-preset >")
		fmt.Fprintln(stderr, "env PIP_PRESET_FILE > the gitignored local default): an instanced preset")
		fmt.Fprintln(stderr, "rides into the resumed run's prompts for the connectors that consume it —")
		fmt.Fprintln(stderr, "today the jai_inference provider, the default — as the delimited")
		fmt.Fprintln(stderr, "reflection data block; other declared connectors stay inert; no preset")
		fmt.Fprintln(stderr, "instanced keeps the prompts byte-identical; a corrupt, unsupported or")
		fmt.Fprintln(stderr, "unreadable preset fails the resumed run honestly (exit 2) — never a")
		fmt.Fprintln(stderr, "silent skip.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The model selection resolves exactly as in `pip -prompt` (-model flag >")
		fmt.Fprintln(stderr, "persisted <session-dir>/model-selection.json > server default); a corrupt or")
		fmt.Fprintln(stderr, "unreadable selection file warns on stderr and falls back to the default.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "The openai_compat connector resolves its local endpoint from -openai-url")
		fmt.Fprintln(stderr, "(env PIP_OPENAI_URL; required for openai_compat — resolving it without a")
		fmt.Fprintln(stderr, "URL is a usage error) and bounds each call with -openai-timeout (default")
		fmt.Fprintln(stderr, "5m0s, must be positive).")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Resuming a record with no plan (a conversational session record) is an honest")
		fmt.Fprintln(stderr, "named error (exit 1): there are no plan steps to re-run, so the refusal never")
		fmt.Fprintln(stderr, "claims success and never mutates the record.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok — the resumed run completed")
		fmt.Fprintln(stderr, "  1  usage error, or an honest reference failure: the session state store is")
		fmt.Fprintln(stderr, "     disabled (PIP_SESSION_DIR unset), the session is unknown, the session")
		fmt.Fprintln(stderr, "     already completed, or the record has no plan (nothing to resume)")
		fmt.Fprintln(stderr, "  2  loop failure — the resumed run failed (contract resolution, the guard")
		fmt.Fprintln(stderr, "     gate, a step, cancellation, or a corrupt/unsupported/unreadable")
		fmt.Fprintln(stderr, "     declared preset)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "pip resume: exactly one session id is required (flags precede it)")
		fs.Usage()
		return 1
	}
	sessionID := fs.Arg(0)
	switch *resolver {
	case "faust", "stub":
	default:
		fmt.Fprintf(stderr, "pip resume: -resolver must be faust or stub, got %q\n", *resolver)
		fs.Usage()
		return 1
	}
	if *openaiTimeout <= 0 {
		fmt.Fprintf(stderr, "pip resume: -openai-timeout must be a positive duration, got %s\n", *openaiTimeout)
		fs.Usage()
		return 1
	}

	// Declare the adapter set with the same precedence as the mini loop:
	// the -provider flag wins over env PIP_PROVIDER, which wins over the
	// default name. An explicitly declared unknown (or empty) connector is
	// a usage error naming it: never a silent fallback.
	explicitProvider := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "provider" {
			explicitProvider = true
		}
	})
	set := provider.DeclaredAdapterSet(explicitProvider, *providerFlag)
	resolved, serr := provider.Default().ResolveSet(set)
	if serr != nil {
		fmt.Fprintf(stderr, "pip resume: %v\n", serr)
		fs.Usage()
		return 1
	}
	p := resolved.Provider
	if err := configureOpenAICompat(p, *openaiURL, *openaiTimeout); err != nil {
		fmt.Fprintf(stderr, "pip resume: %v\n", err)
		fs.Usage()
		return 1
	}

	// The machine-scoped preset (PIP-13, S2): the same declaration and the
	// same honesty as `pip -prompt` and `pip serve` — the -preset flag, over
	// env PIP_PRESET_FILE, over the gitignored local default. No preset
	// instanced is the empty path (prompts byte-identical); a corrupt,
	// unsupported or unreadable preset fails the resumed run honestly with
	// the store's named error — never a silent skip that loses the
	// delimited reflection block the run and serve paths deliver.
	declaredPresetPath, perr := resolveRunPresetPath(*declaredPreset)
	if perr != nil {
		fmt.Fprintf(stderr, "pip resume: %v\n", perr)
		return 2
	}
	applyRunPreset(p, declaredPresetPath)

	// Model selection (F4): the resume path honours the model selection with
	// the same precedence as `pip -prompt` — -model flag > persisted
	// <session-dir>/model-selection.json > "" (server default) — and the same
	// F5 warning for a corrupt/unreadable selection file.
	applyRunModel(p, resolveEffectiveModel(*modelFlag, serve.ResolveSessionDir(""), stderr))

	// The trust verification declaration (S4), exactly as in `pip
	// -prompt`: the resolved trust adapter plus the manifest declared by
	// env PIP_TRUST_MANIFEST. A resumed run verifies the working repo
	// against the manifest before re-running any step (fail-closed); unset
	// means no manifest was declared — an honest skip.
	tv := agent.TrustVerify{Adapter: resolved.Trust, Manifest: os.Getenv(trust.ManifestEnvVar)}

	// The durable session state store (S3): resume reads the record the run
	// wrote — the declaration is required, and every reference failure is
	// an honest named error (exit 1), never an invented session.
	st := session.FromEnv()
	if !st.Enabled() {
		fmt.Fprintf(stderr, "pip resume: %v\n", session.ErrStoreDisabled)
		return 1
	}
	rec, err := st.Load(sessionID)
	if err != nil {
		fmt.Fprintf(stderr, "pip resume: %v\n", err)
		if errors.Is(err, session.ErrUnknownSession) || errors.Is(err, session.ErrInvalidSessionID) {
			return 1
		}
		return 2
	}
	if rec.Status == session.StatusCompleted {
		// Documented choice: resuming a completed session is a named error,
		// not a silent no-op — there is nothing left to resume, and a
		// silent success would pretend work was done.
		fmt.Fprintf(stderr, "pip resume: %v %q: nothing to resume (%d of %d step(s) completed)\n",
			session.ErrSessionCompleted, sessionID, rec.LastCompleted+1, len(rec.Plan))
		return 1
	}
	if len(rec.Plan) == 0 {
		// A2: a conversational record carries no plan steps to re-run.
		// Resuming it would answer "0 of 0 step(s)" and mark the record
		// completed while doing nothing — a misleading success. Fail
		// honestly with the named no-plan error before any call or
		// mutation: no transport call, no record write, exit 1.
		fmt.Fprintf(stderr, "pip resume: %v %q: nothing to resume (the record has no plan — a conversational session is not resumable)\n",
			session.ErrSessionNoPlan, sessionID)
		return 1
	}

	// The run context carries the process signal handling, as in `pip
	// -prompt`: SIGINT/SIGTERM cancel the resumed run through the exit-2
	// failure path with the named cancellation error.
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	// The resumed run's events carry the resumed record's session id (F2).
	em := events.FromEnv(rec.SessionID)
	defer em.Close()
	// F10: surface broken-sink failure counts on stderr at process exit,
	// only when > 0.
	defer func() {
		reportSinkFailures(stderr, "pip", em.Failures(), st.Failures())
	}()
	var rep agent.Report
	switch *resolver {
	case "stub":
		rep, err = agent.Resume(ctx, rec, p, agent.StubResolver{}, em, st, resolved.Memory, tv)
	case "faust":
		// Production wiring: the record's repo anchors the guard and the
		// executor; every re-executed command line passes the guard gate
		// again — a resumed run never caches or skips a verdict. The inner
		// executor is the jai_sandbox CLI boundary (`jai-sandbox exec`; the
		// MCP stdio surface was retired by the sibling) by DEFAULT (explicit
		// opt-out: PIP_EXEC_SANDBOX=0/off); an invalid value is a named
		// configuration error — a usage error, never a silent fallback.
		var inner agent.Executor
		inner, err = agent.GatedInnerExecutor(rec.Repo)
		if err != nil {
			fmt.Fprintf(stderr, "pip: %v\n", err)
			return 1
		}
		client := &faust.Client{Bin: *faustBin}
		guarded := agent.GatedExecutor{
			Guard:  agent.FaustGuard{Client: client, Dir: rec.Repo},
			Inner:  inner,
			Events: em,
		}
		rep, err = agent.ResumeGated(ctx, rec, agent.FaustResolver{Client: client}, guarded, em, st, resolved.Memory, tv)
	}
	if err != nil {
		fmt.Fprintf(stderr, "pip resume: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, rep.Render())
	return 0
}

// runPreset runs the `pip preset` subcommand family (PIP-13, S2): the
// machine-scoped preset store at installation level — `pip preset show`,
// `pip preset init` and `pip preset clear`. The preset file resolves by
// precedence: the -preset flag, over env PIP_PRESET_FILE, over the
// gitignored local default (preset.DefaultPath — resolved relative to the
// process working directory at runtime, like the session dir convention).
// PIP never guesses user
// data (missing owner flags stay absent), the honest states are named
// (absent is never a fabricated default; corrupt/unsupported/unreadable
// are named errors), init never clobbers (an existing destination is the
// named refusal without --force), and the destructive operation (clear)
// requires the explicit --force.
//
// Exit codes:
//
//	0  ok — the preset was shown, instanced or cleared
//	1  usage error — missing/invalid flags, positional arguments, an
//	   existing preset without --force (init), a missing --force (clear),
//	   or an absent preset (clear: the honest named none state)
//	2  preset failure — the store failed to read or write (corrupt file,
//	   unsupported version, unreadable location, unwritable target)
func runPreset(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "pip preset: a subcommand is required: show, init or clear")
		presetUsage(stderr)
		return 1
	}
	switch args[0] {
	case "show":
		return runPresetShow(args[1:], stdout, stderr)
	case "init":
		return runPresetInit(args[1:], stdout, stderr)
	case "clear":
		return runPresetClear(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "pip preset: unknown subcommand %q (want show, init or clear)\n", args[0])
		presetUsage(stderr)
		return 1
	}
}

// presetUsage prints the `pip preset` usage text.
func presetUsage(stderr io.Writer) {
	fmt.Fprintln(stderr, "Usage: pip preset show [-preset <path>]")
	fmt.Fprintln(stderr, "       pip preset init [-preset <path>] [-name <text>] [-reply-language <text>] [-address <text>] [-notes <text>] [--force]")
	fmt.Fprintln(stderr, "       pip preset clear [-preset <path>] --force")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "Manages the machine-scoped preset (PIP-13): a JSON file at installation level")
	fmt.Fprintln(stderr, "reflecting the user. The file resolves by precedence: the -preset flag, over env")
	fmt.Fprintln(stderr, "PIP_PRESET_FILE, over the gitignored local default tmp/pip-preset.json — resolved")
	fmt.Fprintln(stderr, "relative to the process working directory at runtime (like the session dir")
	fmt.Fprintln(stderr, "convention).")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "`pip preset show` prints the instanced preset or the honest none/error state")
	fmt.Fprintln(stderr, "(absent is never a fabricated default). `pip preset init` instances a preset")
	fmt.Fprintln(stderr, "from explicit owner flags — missing flags stay absent, PIP never guesses user")
	fmt.Fprintln(stderr, "data — and never clobbers: an existing preset is the named refusal without")
	fmt.Fprintln(stderr, "--force. `pip preset clear` removes the preset only with explicit --force")
	fmt.Fprintln(stderr, "(destructive).")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "The schema is strict: unknown fields are rejected, string lengths are capped")
	fmt.Fprintf(stderr, "(short fields %d characters, notes %d), the reserved reflection markers are\n", preset.MaxShortFieldLen, preset.MaxNotesLen)
	fmt.Fprintln(stderr, "rejected, and version must be 1. A corrupt file,")
	fmt.Fprintln(stderr, "an unsupported version or an unreadable location are named errors — never a")
	fmt.Fprintln(stderr, "silent fresh preset. The preset is data, never authority: it grants nothing and")
	fmt.Fprintln(stderr, "enables nothing.")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "Exit codes:")
	fmt.Fprintln(stderr, "  0  ok")
	fmt.Fprintln(stderr, "  1  usage error (including an existing preset without --force on init, a")
	fmt.Fprintln(stderr, "     missing --force on clear, or an absent preset on clear)")
	fmt.Fprintln(stderr, "  2  preset failure (corrupt file, unsupported version, unreadable location,")
	fmt.Fprintln(stderr, "     unwritable target)")
}

// presetFlag registers the shared -preset flag: the declared preset file
// location (precedence: this flag > env PIP_PRESET_FILE > the gitignored
// local default tmp/pip-preset.json — resolved relative to the process
// working directory at runtime).
func presetFlag(fs *flag.FlagSet) *string {
	return fs.String("preset", "", "preset file path (precedence: this flag > env PIP_PRESET_FILE > the gitignored local default tmp/pip-preset.json — cwd-relative at runtime)")
}

// resolveRunPresetPath resolves the preset declaration for the run and serve
// paths, in parity with the session flags: the -preset flag, over env
// PIP_PRESET_FILE, over the gitignored local default (preset.ResolvePath).
// No preset instanced at the resolved location is the empty path — the
// provider prompts stay byte-identical to a run without a preset. An
// instanced preset is validated here: a corrupt, unsupported-version or
// unreadable preset fails honestly with the store's named error — never a
// silent skip that pretends there is no preset.
func resolveRunPresetPath(flagValue string) (string, error) {
	store := preset.NewStore(preset.ResolvePath(flagValue))
	exists, err := store.Exists()
	if err != nil {
		return "", fmt.Errorf("preset: %w", err)
	}
	if !exists {
		return "", nil
	}
	if _, err := store.Load(); err != nil {
		return "", fmt.Errorf("preset: %w", err)
	}
	return store.Path(), nil
}

// resolveServePresetPath resolves the preset declaration for the serve path
// with the same precedence and the same startup honesty as the run path —
// an instanced preset must load (a corrupt, unsupported-version or
// unreadable preset fails the server start honestly with the store's named
// error) — but, unlike the run path, it hands the provider the declared
// location even when no preset is instanced there yet (R4-002/S4): the
// provider re-reads the declared location at every request boundary, so a
// preset instanced after serve started takes effect on the next request
// without a restart — the explicit declaration is never silently inert.
//
// This is race-free on the shared provider: the location resolves once at
// startup and is written into the provider exactly once, before serve.New
// builds the handler and before any request goroutine exists, and is
// read-only thereafter — no shared provider field is mutated from a request
// handler. The per-request reads go through the stateless preset store,
// whose writes are atomic (temp file + rename), so a reader never observes
// a half-written preset. The honest states at a request boundary are the
// store's: absent is ErrNoPreset (no reflection block, prompts
// byte-identical — never a fabricated default); a corrupt, unsupported,
// over-cap or unreadable preset fails the affected request with the store's
// named error — never a fake success.
func resolveServePresetPath(flagValue string) (string, error) {
	store := preset.NewStore(preset.ResolvePath(flagValue))
	exists, err := store.Exists()
	if err != nil {
		return "", fmt.Errorf("preset: %w", err)
	}
	if exists {
		// Validate the declared preset at startup, like the run path: an
		// instanced-but-corrupt preset fails the server start honestly.
		if _, err := store.Load(); err != nil {
			return "", fmt.Errorf("preset: %w", err)
		}
	}
	// The declared location rides into the provider even when absent: the
	// provider re-reads it at every request boundary, so instancing the
	// preset later takes effect without a restart.
	return store.Path(), nil
}

// applyRunPreset wires the resolved preset declaration into the provider's
// injectable seam: the jai_inference adapter carries PresetPath; any other
// declared connector has no preset seam and the declaration stays inert —
// never a silent substitution.
func applyRunPreset(p agent.Provider, presetPath string) {
	if jp, ok := p.(*provider.JaiInferenceProvider); ok {
		jp.PresetPath = presetPath
	}
}

// resolveEffectiveModel applies the model selection precedence (S2): the
// -model flag beats the persisted <session-dir>/model-selection.json, which
// beats "" (the server default decides). An absent selection file is the
// honest silent none state; a file that exists but cannot be read or parsed
// emits a named stderr warning (F5) and falls back to the default — never a
// silent swallow and never an invented selection.
func resolveEffectiveModel(flagValue, sessionDir string, stderr io.Writer) string {
	if m := strings.TrimSpace(flagValue); m != "" {
		return m
	}
	persisted, err := session.LoadModelSelection(sessionDir)
	if err != nil {
		if stderr != nil {
			fmt.Fprintf(stderr, "pip: warning: %v; falling back to the default model\n", err)
		}
		return ""
	}
	return persisted
}

// applyRunModel wires the effective model selection into the provider's
// injectable SetModel seam (`--model <ID>` on the omlx-client transport, or
// the chat body's "model" on the openai_compat connector); connectors
// without a model seam stay inert.
func applyRunModel(p agent.Provider, model string) {
	if ms, ok := p.(interface{ SetModel(string) }); ok {
		ms.SetModel(model)
	}
}

// openAICompatFlags registers the shared openai_compat connector flags on a
// command's FlagSet: -openai-url (env PIP_OPENAI_URL; required when the
// resolved connector is openai_compat) and -openai-timeout (default 5m0s,
// must be positive).
func openAICompatFlags(fs *flag.FlagSet) (*string, *time.Duration) {
	url := fs.String("openai-url", os.Getenv(provider.OpenAICompatEnvVar), "base URL of the local OpenAI-compatible endpoint for the openai_compat connector (env PIP_OPENAI_URL; required for openai_compat)")
	timeout := fs.Duration("openai-timeout", provider.DefaultOpenAICompatTimeout, "call timeout for the openai_compat endpoint — a generous bound covering cold local model loads (default 5m0s; must be positive)")
	return url, timeout
}

// configureOpenAICompat wires the declared endpoint URL and timeout into the
// openai_compat connector's seam; other declared connectors have no such seam
// and the flags stay inert. A missing URL fails closed with the connector's
// named error (a CLI usage error).
func configureOpenAICompat(p agent.Provider, rawURL string, timeout time.Duration) error {
	oc, ok := p.(*provider.OpenAICompatProvider)
	if !ok {
		return nil
	}
	return oc.Configure(rawURL, timeout)
}

// runPresetShow runs `pip preset show [-preset <path>]`: prints the
// instanced preset as JSON on stdout, or the honest none state when no
// preset is instanced (exit 0). A corrupt file, an unsupported version or
// an unreadable location is a named error (exit 2) — never a silent fresh
// preset, never a fabricated default.
func runPresetShow(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip preset show", flag.ContinueOnError)
	fs.SetOutput(stderr)
	presetPath := presetFlag(fs)
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip preset show [-preset <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Prints the instanced machine-scoped preset as JSON, or the honest none state")
		fmt.Fprintln(stderr, "when no preset is instanced (absent is never a fabricated default). A corrupt")
		fmt.Fprintln(stderr, "file, an unsupported version or an unreadable location are named errors (exit")
		fmt.Fprintln(stderr, "2) — never a silent fresh preset.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok (the preset was printed, or the honest none state)")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  preset failure (corrupt file, unsupported version, unreadable location)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip preset show: no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	store := preset.NewStore(preset.ResolvePath(*presetPath))
	p, err := store.Load()
	if err != nil {
		if errors.Is(err, preset.ErrNoPreset) {
			// The honest none state: no preset instanced, exit 0 — never a
			// fabricated default.
			fmt.Fprintf(stdout, "no preset instanced at %s\n", store.Path())
			return 0
		}
		fmt.Fprintf(stderr, "pip preset show: %v\n", err)
		return 2
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "pip preset show: %v\n", err)
		return 2
	}
	fmt.Fprintln(stdout, string(data))
	return 0
}

// runPresetInit runs `pip preset init [-preset <path>] [-name <text>]
// [-reply-language <text>] [-address <text>] [-notes <text>] [--force]`:
// instances a preset from the explicit owner flags — missing flags stay
// absent (PIP never guesses user data) — and never clobbers: the no-clobber
// save refuses an existing destination (exit 1, the named "refusing to
// overwrite" message, the stored preset untouched) unless --force, which
// replaces atomically (temp file + rename). The owner flags are validated
// through the store's single-source validation (preset.Validate — the caps
// never drift between the CLI and internal/preset); the instanced preset is
// printed on stdout.
func runPresetInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip preset init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	presetPath := presetFlag(fs)
	name := fs.String("name", "", fmt.Sprintf("the user's name (optional; ≤ %d characters)", preset.MaxShortFieldLen))
	replyLanguage := fs.String("reply-language", "", fmt.Sprintf("the reply language the user declares (optional; ≤ %d characters)", preset.MaxShortFieldLen))
	address := fs.String("address", "", fmt.Sprintf("how the user wants to be addressed (optional; ≤ %d characters)", preset.MaxShortFieldLen))
	notes := fs.String("notes", "", fmt.Sprintf("free-form notes about the user (optional; ≤ %d characters)", preset.MaxNotesLen))
	force := fs.Bool("force", false, "overwrite an existing preset (destructive; replaces atomically)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip preset init [-preset <path>] [-name <text>] [-reply-language <text>] [-address <text>] [-notes <text>] [--force]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Instances the machine-scoped preset from explicit owner flags. Missing flags")
		fmt.Fprintln(stderr, "stay absent — PIP never guesses user data. The save never clobbers: an")
		fmt.Fprintln(stderr, "existing destination is the named refusal (exit 1, the stored preset")
		fmt.Fprintln(stderr, "untouched) unless --force, which replaces atomically. The file")
		fmt.Fprintln(stderr, "resolves by precedence: the -preset flag, over env PIP_PRESET_FILE, over the")
		fmt.Fprintln(stderr, "gitignored local default tmp/pip-preset.json (resolved relative to the")
		fmt.Fprintln(stderr, "process working directory at runtime). The write is atomic and the")
		fmt.Fprintln(stderr, "instanced preset is printed on stdout.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok (the preset was instanced)")
		fmt.Fprintln(stderr, "  1  usage error (an over-cap flag value, or an existing preset without")
		fmt.Fprintln(stderr, "     --force)")
		fmt.Fprintln(stderr, "  2  preset failure (the write failed)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip preset init: no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	// Validate the owner flags through the store's single-source validation
	// (R2-004): an over-cap value is a usage error — nothing is written, and
	// the caps never drift between the CLI and internal/preset.
	p := preset.Preset{
		Version: preset.Version,
		User: preset.User{
			Name:          *name,
			ReplyLanguage: *replyLanguage,
			Address:       *address,
			Notes:         *notes,
		},
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := preset.Validate(p); err != nil {
		if errors.Is(err, preset.ErrFieldTooLong) || errors.Is(err, preset.ErrReservedMarker) {
			fmt.Fprintf(stderr, "pip preset init: %v\n", err)
			fs.Usage()
			return 1
		}
		fmt.Fprintf(stderr, "pip preset init: %v\n", err)
		return 2
	}
	store := preset.NewStore(preset.ResolvePath(*presetPath))
	var err error
	if *force {
		// The explicit overwrite: the atomic save replaces the instanced
		// preset (temp file + rename in the same directory).
		err = store.Save(p)
	} else {
		// The no-clobber guard (R1-002): the save itself refuses an existing
		// destination — a concurrent init can never clobber the winner.
		err = store.SaveNew(p)
	}
	if err != nil {
		if errors.Is(err, preset.ErrPresetExists) {
			// The destructive guard: overwriting an instanced preset requires
			// the explicit --force — the stored preset stays untouched.
			fmt.Fprintf(stderr, "pip preset init: refusing to overwrite the preset already instanced at %s (use --force to overwrite)\n", store.Path())
			return 1
		}
		fmt.Fprintf(stderr, "pip preset init: %v\n", err)
		return 2
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "pip preset init: %v\n", err)
		return 2
	}
	fmt.Fprintf(stderr, "pip preset init: instanced at %s\n", store.Path())
	fmt.Fprintln(stdout, string(data))
	return 0
}

// runPresetClear runs `pip preset clear [-preset <path>] --force`: removes
// the instanced preset, but only with the explicit --force (destructive) —
// without it a usage error (exit 1). An absent preset is the honest named
// error (exit 1), never a silent success.
func runPresetClear(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip preset clear", flag.ContinueOnError)
	fs.SetOutput(stderr)
	presetPath := presetFlag(fs)
	force := fs.Bool("force", false, "remove the instanced preset (destructive; required)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip preset clear [-preset <path>] --force")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Removes the instanced machine-scoped preset — but only with the explicit")
		fmt.Fprintln(stderr, "--force (destructive); without it a usage error. An absent preset is the")
		fmt.Fprintln(stderr, "honest named error, never a silent success. The file resolves by precedence:")
		fmt.Fprintln(stderr, "the -preset flag, over env PIP_PRESET_FILE, over the gitignored local default")
		fmt.Fprintln(stderr, "tmp/pip-preset.json (cwd-relative at runtime).")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok (the preset was removed)")
		fmt.Fprintln(stderr, "  1  usage error (a missing --force, or an absent preset: the honest named")
		fmt.Fprintln(stderr, "     none state)")
		fmt.Fprintln(stderr, "  2  preset failure (the removal failed)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip preset clear: no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	if !*force {
		// The destructive guard: removal requires the explicit --force.
		fmt.Fprintln(stderr, "pip preset clear: --force is required to remove the preset")
		fs.Usage()
		return 1
	}
	store := preset.NewStore(preset.ResolvePath(*presetPath))
	if err := store.Clear(); err != nil {
		if errors.Is(err, preset.ErrNoPreset) {
			// The honest none state: nothing to remove — a named error,
			// never a silent success.
			fmt.Fprintf(stderr, "pip preset clear: %v\n", err)
			return 1
		}
		fmt.Fprintf(stderr, "pip preset clear: %v\n", err)
		return 2
	}
	fmt.Fprintf(stderr, "pip preset clear: removed %s\n", store.Path())
	return 0
}

// runFathom runs the `pip fathom` subcommand family: the declared jai_fathom
// discovery seam (internal/fathom). `pip fathom discover` lists the discovery
// surface's own tools from the server's honest tools/list answer.
//
// Exit codes:
//
//	0  ok — the result envelope was printed to stdout
//	1  usage error — missing/unknown subcommand, positional arguments, an
//	   unparseable or non-positive -timeout
//	2  honest failure — a missing or unrunnable binary (the named
//	   *BinaryError: env PIP_FATHOM_BIN, PATH, the owner action), a
//	   malformed answer, a JSON-RPC error, a timeout, an isError tool
//	   answer or any other transport failure — never a fabricated list
func runFathom(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "pip fathom: a subcommand is required: discover")
		fathomUsage(stderr)
		return 1
	}
	switch args[0] {
	case "discover":
		return runFathomDiscover(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "pip fathom: unknown subcommand %q (want discover)\n", args[0])
		fathomUsage(stderr)
		return 1
	}
}

// fathomUsage prints the `pip fathom` usage text.
func fathomUsage(stderr io.Writer) {
	fmt.Fprintln(stderr, "Usage: pip fathom discover [-fathom-bin <path>] [-timeout <dur>]")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "Lists the jai_fathom discovery surface's own tools over its stdio MCP transport")
	fmt.Fprintln(stderr, "(internal/fathom — the declared seam): one bounded session spawns the")
	fmt.Fprintln(stderr, "fathom-mcp-discovery binary, completes the MCP handshake and parses the server's")
	fmt.Fprintln(stderr, "tools/list answer honestly — never a hardcoded tool list. The binary resolves")
	fmt.Fprintln(stderr, "-fathom-bin > env PIP_FATHOM_BIN > PATH fathom-mcp-discovery; a missing binary is")
	fmt.Fprintln(stderr, "the named *BinaryError (the resolution surface + the owner action: build jai_fathom's")
	fmt.Fprintln(stderr, "discovery bin), never a silent fallback. Malformed answers, JSON-RPC errors,")
	fmt.Fprintln(stderr, "timeouts and transport failures are named errors (exit 2). Nothing is granted and")
	fmt.Fprintln(stderr, "nothing is auto-enabled.")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "Exit codes:")
	fmt.Fprintln(stderr, "  0  ok (the result envelope was printed)")
	fmt.Fprintln(stderr, "  1  usage error")
	fmt.Fprintln(stderr, "  2  honest failure (missing/unrunnable binary, malformed answer, JSON-RPC error,")
	fmt.Fprintln(stderr, "     timeout, transport failure)")
}

// runFathomDiscover runs `pip fathom discover [-fathom-bin <path>] [-timeout
// <dur>]`: one bounded discovery session against the jai_fathom discovery
// MCP server, printing the honest result envelope (the server identity, the
// negotiated protocol version and the server's tools/list answer) as JSON on
// stdout. Exit 0 on success, 1 on usage error, 2 on any named failure.
func runFathomDiscover(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip fathom discover", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fathomBin := fs.String("fathom-bin", os.Getenv(fathom.BinEnvVar), "jai_fathom discovery binary path (default: env PIP_FATHOM_BIN, then PATH fathom-mcp-discovery)")
	timeout := fs.Duration("timeout", fathom.DefaultTimeout, "discovery session timeout — spawn, handshake and the tools/list call (default: 30s; must be positive)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip fathom discover [-fathom-bin <path>] [-timeout <dur>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Runs one bounded discovery session against the jai_fathom discovery MCP server")
		fmt.Fprintln(stderr, "(the fathom-mcp-discovery stdio binary) and prints the honest result envelope:")
		fmt.Fprintln(stderr, "the server identity, the negotiated protocol version and the server's own")
		fmt.Fprintln(stderr, "tools/list answer — never a fabricated tool list. The binary resolves")
		fmt.Fprintln(stderr, "-fathom-bin > env PIP_FATHOM_BIN > PATH fathom-mcp-discovery; a missing binary")
		fmt.Fprintln(stderr, "is the named *BinaryError (the resolution surface + the owner action), never a")
		fmt.Fprintln(stderr, "silent fallback. Malformed answers, JSON-RPC errors, timeouts and transport")
		fmt.Fprintln(stderr, "failures are named errors (exit 2). Nothing is granted, nothing auto-enabled.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok (the result envelope was printed)")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  honest failure (missing/unrunnable binary, malformed answer, JSON-RPC error,")
		fmt.Fprintln(stderr, "     timeout, transport failure)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip fathom discover: no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	// The timeout is an operator declaration with the same honesty as the
	// rest: an unparseable value already fails the flag parse above (exit 1);
	// a non-positive one is a named usage error here — never a silent
	// fallback to the default.
	if *timeout <= 0 {
		fmt.Fprintf(stderr, "pip fathom discover: -timeout must be a positive duration, got %s\n", *timeout)
		fs.Usage()
		return 1
	}
	client := &fathom.Client{Bin: *fathomBin, Timeout: *timeout}
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	disc, err := client.Discover(ctx)
	if err != nil {
		// The seam's named error surfaces unchanged — it names the failing
		// component and the honest action; never a fabricated tool list.
		fmt.Fprintf(stderr, "pip fathom discover: %v\n", err)
		return 2
	}
	data, err := json.MarshalIndent(disc, "", "  ")
	if err != nil {
		fmt.Fprintf(stderr, "pip fathom discover: %v\n", err)
		return 2
	}
	fmt.Fprintln(stdout, string(data))
	return 0
}

// runTrust runs the `pip trust` subcommand family: the trust/provenance
// surface of the declared adapter set (S4). `pip trust record --out
// <manifest>` builds the provenance record through the resolved adapter's
// Record; `pip trust verify --manifest <manifest>` checks a directory
// against a manifest through the resolved adapter's Verify. Both surface
// the adapter's errors unchanged — PIP never fabricates or grants a
// manifest (the manifest artifact is written by the trust backend), and a
// verify mismatch is a trust failure (exit 2), never a pass.
//
// Exit codes:
//
//	0  ok — the backend's document was printed to stdout
//	1  usage error — missing subcommand/flag, or an unregistered declared
//	   adapter (named, never a silent default substitution)
//	2  trust failure — the adapter or backend failed, including a verify
//	   mismatch (the named error surfaces unchanged)
func runTrust(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "pip trust: a subcommand is required: record or verify")
		trustUsage(stderr)
		return 1
	}
	switch args[0] {
	case "record":
		return runTrustRecord(args[1:], stdout, stderr)
	case "verify":
		return runTrustVerify(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "pip trust: unknown subcommand %q (want record or verify)\n", args[0])
		trustUsage(stderr)
		return 1
	}
}

// trustUsage prints the `pip trust` usage text.
func trustUsage(stderr io.Writer) {
	fmt.Fprintln(stderr, "Usage: pip trust record --out <manifest> [-repo <path>]")
	fmt.Fprintln(stderr, "       pip trust verify --manifest <manifest> [-repo <path>]")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "Exposes the declared trust adapter (env PIP_TRUST_ADAPTER, default jai_istari)")
	fmt.Fprintln(stderr, "through its public CLI surface: record builds the provenance manifest, verify")
	fmt.Fprintln(stderr, "checks a directory against it. Adapter errors surface unchanged — a verify")
	fmt.Fprintln(stderr, "mismatch is a trust failure (exit 2), never a pass. PIP never fabricates or")
	fmt.Fprintln(stderr, "grants a manifest.")
	fmt.Fprintln(stderr, "")
	fmt.Fprintln(stderr, "Exit codes:")
	fmt.Fprintln(stderr, "  0  ok")
	fmt.Fprintln(stderr, "  1  usage error")
	fmt.Fprintln(stderr, "  2  trust failure (the adapter or backend failed, including a mismatch)")
}

// resolveTrustAdapter resolves the declared adapter set and returns the
// trust role's adapter — the same declaration surface the loop uses (env
// PIP_TRUST_ADAPTER over the jai_org default). An unregistered declared
// adapter is a usage error naming it: never a silent default substitution.
func resolveTrustAdapter(stderr io.Writer) (trust.Adapter, error) {
	set := provider.DeclaredAdapterSet(false, provider.DefaultName)
	resolved, err := provider.Default().ResolveSet(set)
	if err != nil {
		fmt.Fprintf(stderr, "pip trust: %v\n", err)
		return nil, err
	}
	return resolved.Trust, nil
}

// runTrustRecord runs `pip trust record --out <manifest> [-repo <path>]`:
// the resolved adapter's Record over the declared directory. The trust
// backend writes the manifest artifact; PIP prints the backend's document
// and never fabricates or grants one. Adapter errors surface unchanged
// (exit 2).
func runTrustRecord(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip trust record", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "manifest path the trust backend writes (required)")
	repo := fs.String("repo", ".", "directory to record provenance of (default: the current directory)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip trust record --out <manifest> [-repo <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Builds the provenance record through the declared trust adapter's Record")
		fmt.Fprintln(stderr, "(the jai_istari backend runs `python3 -m istari.saruman sbom <dir> --out")
		fmt.Fprintln(stderr, "<manifest>`, PYTHONPATH from env PIP_ISTARI_ROOT) and prints the backend's")
		fmt.Fprintln(stderr, "manifest document. The backend writes the manifest artifact; PIP never")
		fmt.Fprintln(stderr, "fabricates or grants one. Adapter errors surface unchanged (exit 2).")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  trust failure (the adapter or backend failed)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip trust record: no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	if *out == "" {
		fmt.Fprintln(stderr, "pip trust record: -out <manifest> is required")
		fs.Usage()
		return 1
	}
	adapter, err := resolveTrustAdapter(stderr)
	if err != nil {
		return 1
	}
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	doc, err := adapter.Record(ctx, *repo, *out)
	if err != nil {
		// The adapter's error surfaces unchanged — it names the backend and
		// the failure; never a silent fallback, never a fabricated manifest.
		fmt.Fprintf(stderr, "pip trust record: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, doc)
	return 0
}

// runTrustVerify runs `pip trust verify --manifest <manifest> [-repo
// <path>]`: the resolved adapter's Verify over the declared directory.
// Exit 0 is a pass and the backend's public document comes back on stdout;
// a mismatch (exit 5) is a trust failure (exit 2) surfacing the named
// error — never a pass, never a fabricated manifest.
func runTrustVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip trust verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	manifest := fs.String("manifest", "", "manifest file to verify against (required)")
	repo := fs.String("repo", ".", "directory to verify (default: the current directory)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip trust verify --manifest <manifest> [-repo <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Verifies a directory against a manifest through the declared trust adapter's")
		fmt.Fprintln(stderr, "Verify (the jai_istari backend runs `python3 -m istari.saruman verify <dir>")
		fmt.Fprintln(stderr, "--manifest <manifest>`, PYTHONPATH from env PIP_ISTARI_ROOT) and prints the")
		fmt.Fprintln(stderr, "backend's public result document. Fail-closed: a mismatch (exit 5) is a")
		fmt.Fprintln(stderr, "trust failure (exit 2) surfacing the named error — never a pass. Adapter")
		fmt.Fprintln(stderr, "errors surface unchanged.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  trust failure (the adapter or backend failed, including a mismatch)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip trust verify: no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	if *manifest == "" {
		fmt.Fprintln(stderr, "pip trust verify: -manifest <manifest> is required")
		fs.Usage()
		return 1
	}
	adapter, err := resolveTrustAdapter(stderr)
	if err != nil {
		return 1
	}
	ctx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	doc, err := adapter.Verify(ctx, *repo, *manifest)
	if err != nil {
		// The adapter's error surfaces unchanged — a mismatch is the named
		// *trust.TrustMismatchError, never a pass; never a silent fallback.
		fmt.Fprintf(stderr, "pip trust verify: %v\n", err)
		return 2
	}
	fmt.Fprint(stdout, doc)
	return 0
}

// runConfig runs the `pip config` subcommand: the faust config expertise
// flow. Exit 0 on success, 1 usage error, 2 loop failure — consistent with
// the loop's exit-code contract.
func runConfig(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pip config", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", "", "path to the target repo")
	faustBin := fs.String("faust-bin", os.Getenv("PIP_FAUST_BIN"), "jai_faust binary path (default: env PIP_FAUST_BIN, then PATH)")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: pip config -repo <path> [-faust-bin <path>]")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Inspects the repo through jai_faust (validate/show/plan), proposes a")
		fmt.Fprintln(stderr, "jai_faust.yml iteratively until it validates (never overwriting an existing")
		fmt.Fprintln(stderr, "manifest), and walks the owner through the grant boundary propose-only:")
		fmt.Fprintln(stderr, "PIP runs `grant --propose` for the declared capabilities and prints the")
		fmt.Fprintln(stderr, "owner command — it never runs `grant --allow`.")
		fmt.Fprintln(stderr, "")
		fmt.Fprintln(stderr, "Exit codes:")
		fmt.Fprintln(stderr, "  0  ok")
		fmt.Fprintln(stderr, "  1  usage error")
		fmt.Fprintln(stderr, "  2  loop failure (a manifest that does not validate, a failed proposal, a timed-out jai_faust call)")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 1
	}
	if *repo == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "pip config: -repo <path> is required and no positional arguments are accepted")
		fs.Usage()
		return 1
	}
	client := &faust.Client{Bin: *faustBin}
	if _, err := config.Run(context.Background(), config.Options{
		Repo:   *repo,
		Client: client,
		Stdout: stdout,
		Stderr: stderr,
	}); err != nil {
		fmt.Fprintf(stderr, "pip config: %v\n", err)
		return 2
	}
	return 0
}
