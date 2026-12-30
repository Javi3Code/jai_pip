// Package serve implements the `pip serve` subcommand's HTTP bridge: it
// serves the built web prompt shell (the -dist directory, web/dist by
// default) and exposes POST /api/prompt, through which the browser prompt
// shell reaches the existing provider-agnostic mini loop — the same wiring
// as `pip -prompt`: the declared connector plus the faust resolver with the
// guard gate (or the deterministic stub wiring for tests).
//
// The environment declarations the CLI honors apply here too: isolated
// execution is the DEFAULT — the gated wiring's inner executor is the
// jai_sandbox CLI boundary (the `jai-sandbox exec` CLI; the MCP stdio
// surface was retired by the sibling) unless the owner opts out explicitly
// with env PIP_EXEC_SANDBOX=0 (or "off"); any other PIP_EXEC_SANDBOX value
// fails the run with the named configuration error, never a silent
// local-shell fallback (the guard verdict still precedes every command; any
// sandbox failure fails closed), env PIP_EVENT_LOG=<file> / PIP_EVENTS=1
// emit the
// structured session event stream — silent by default, and a broken sink is
// counted and ignored: emission never fails a run — and the durable
// session state record (the S3 store) is written under the run's session
// id, the client's cancel handle, so `pip resume <session>` can continue a
// serve run. The state directory is declared by precedence: the
// -session-dir flag, over env PIP_SESSION_DIR, over the gitignored local
// default (DefaultSessionDir, under the repo's gitignored tmp/) —
// sessions persist by default (always-save, S10: local state never enters
// the repo). With the trust role resolved
// and env PIP_TRUST_MANIFEST=<manifest> naming a manifest file, every
// prompt run verifies the working repo against the manifest before
// executing any command — fail-closed: a mismatch (trust.TrustMismatchError)
// or any adapter failure stops the run before the first command and
// surfaces the named error through the frozen honest error path; unset
// means no manifest was declared — an honest skip (TRUST_VERIFIED outcome
// skipped), never a silent verification claim. The persistence integration
// is additive: the frozen response shapes stay exact (the additive
// "session" field is omitempty), a broken state sink is counted and
// ignored — persistence never fails a run.
//
// Every JSON request body on the mutating routes (/api/prompt, /api/cancel,
// /api/sessions/discard and /api/model) is size-capped with
// http.MaxBytesReader at maxJSONBodyBytes (1048576 bytes / 1 MiB): an
// oversized body answers HTTP 400 with an honest error naming the cap and
// exitCode 1, and changes nothing — never an unbounded ingestion.
//
// The API contract (frozen — do not diverge):
//
//	POST /api/prompt, Content-Type application/json, body {"prompt": "<text>"}
//	  success: {"ok": true, "response": "<text>", "session": "<id>",
//	           "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message>", "exitCode": <n>}
//	  empty/missing prompt or malformed JSON → exitCode 1, HTTP 400
//	  invalid client-supplied session id → exitCode 1, HTTP 400 (the
//	  boundary guard, before the run registers — never a silent persistence
//	  no-op)
//	  loop failure → the mini loop's honest error, with the exitCode field
//	  mirroring the mini loop's exit code (2 = loop/transport failure
//	  naming the component), served as HTTP 502 — the loop is the upstream
//	  component behind this endpoint. Never a silent fallback, never a fake
//	  success.
//
// The success shape's "session" field is additive (omitempty): the run's
// session id — the client's cancel/continue/discard handle — so the
// client can adopt a server-minted id. The frozen
// {ok, response|error, exitCode} family stays exact: the failure shape
// carries no "session" key.
//
//	GET / and static assets serve the -dist directory; when the dist
//	directory or its index.html is absent, GET / returns HTTP 503 with an
//	honest message naming the missing build — no silent empty page, no
//	fallback HTML.
//
// The STT bridge adds one more route:
//
//	POST /api/stt, multipart form field "file" (wav bytes). The handler
//	forwards the capture to the configured STT upstream (the host's omlx
//	forwarder, -stt-url, default http://127.0.0.1:8082) at
//	/v1/audio/transcriptions with model parakeet-tdt-0.6b-v3:
//
//	  success: {"ok": true, "text": "<transcript>", "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message naming the component>",
//	           "exitCode": <n>}
//
//	missing/empty file field or a non-wav body → exitCode 1, HTTP 400
//	upstream non-2xx, unreachable, timeout, or a body without a string
//	"text" → exitCode 2, HTTP 502. An empty transcript is a success with
//	"text": "" — the bridge stays honest: never a silent fallback, never
//	fake text.
//
// The TTS bridge adds one more route:
//
//	POST /api/tts, Content-Type application/json, body {"text": "<string>"}.
//	The handler forwards the text to the configured TTS upstream (the host's
//	omlx forwarder, -tts-url, default http://127.0.0.1:8082) at
//	/v1/audio/speech with model Qwen3-TTS-12Hz-0.6B-Base-8bit:
//
//	  success: HTTP 200, Content-Type audio/wav, the upstream wav bytes as
//	  the body (bounded to maxTTSBodyBytes; beyond it, an honest failure).
//	  failure: {"ok": false, "error": "<message naming the component>",
//	           "exitCode": <n>} JSON
//
//	empty/missing text or malformed JSON → exitCode 1, HTTP 400
//	upstream non-2xx, unreachable, timeout, empty body, or a body beyond the
//	cap → exitCode 2, HTTP 502. Never a silent fallback, never fake audio.
//
// The cancellation surface adds one more route (additive — the frozen
// response shapes above stay exact):
//
//	POST /api/cancel, Content-Type application/json, body {"session": "<id>"}
//	  success: {"ok": true, "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message>", "exitCode": <n>}
//
//	malformed JSON, missing/empty session → exitCode 1, HTTP 400
//	unknown session → exitCode 1, HTTP 404 (named error, never a fake success)
//	finished session → exitCode 1, HTTP 409 (named error, never a fake success)
//	running session → the run's context is cancelled: the loop stops at the
//	  next step boundary or kills the current step's child process through
//	  ctx, and the run answers through /api/prompt's existing honest error
//	  path (502, exitCode 2, the named cancellation detail) — never a fake
//	  success.
//
// A /api/prompt run registers itself under its session id in a per-request
// run registry: the client's optional "session" field in the request body
// ({"prompt": "...", "session": "..."}) is the run's cancel handle; when
// absent the server declares a fresh session id and returns it in the
// additive "session" field of the success response. The client-supplied
// id is validated at the boundary (session.IsValid — the store's
// path-traversal guard) BEFORE the run registers: an invalid id is
// rejected with an honest 400 / exitCode 1, never a silent persistence
// no-op. A second concurrent run declaring a session id that
// already has a running run is refused honestly (400, exitCode 1) — the
// registry never silently loses a run's cancel handle.
//
// Continuing a session: a prompt whose session id already has a durable
// record carrying a persisted conversation continues that session's
// conversation — the record's conversation messages (the prior user
// prompts, assistant replies and observations) ride into the run as the
// conversation history before the new user turn, so the model continues
// the conversation instead of receiving a folded text report (the new
// prompt drives the new run; the report never claims a resume that did
// not happen). A record without a persisted conversation (a fresh
// session, a plan/act record, or a record from before the conversation
// field) continues nothing: the run is fresh — no context is invented.
// A record that cannot be read or parsed is a broken-sink condition: S3
// neutrality holds — the run proceeds fresh under the same id
// (persistence never fails a run).
//
// The session management surface adds two more routes (additive — the
// frozen response shapes above stay exact):
//
//	GET /api/sessions — lists the durable session records in the
//	declared session state directory (-session-dir > PIP_SESSION_DIR >
//	the gitignored local default; S6: the active-sessions selector).
//
//	  success: {"ok": true, "sessions": [{"id", "status", "prompt",
//	           "lastCompleted", "repo", "provider", "plan", "results"}
//	           ...], "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message>", "exitCode": <n>}
//
//	most recently active first (the record's last write time, descending);
//	"sessions" is always present on success — an empty array when no state
//	directory is declared (the honest empty signal, never
//	a crash) or holds no records. Optional entry fields are omitted when
//	empty.
//
//	POST /api/sessions/discard, Content-Type application/json, body
//	{"session": "<id>"} — deletes the session's record file, its residues
//	(S7: discard a session).
//
//	  success: {"ok": true, "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message>", "exitCode": <n>}
//
//	malformed JSON, missing/empty session, invalid id (path traversal) →
//	  exitCode 1, HTTP 400
//	unknown session → exitCode 1, HTTP 404 (named error, never a fake
//	success); store disabled → the same honest 404 naming the disabled
//	store
//	session with a run in flight → exitCode 1, HTTP 409: the live run's
//	  record is never deleted under it — cancel it first (POST /api/cancel),
//	  then discard. A record whose status is "running" with no run in the
//	  registry is a stale record (crashed run): discard proceeds — that is
//	  exactly the residue cleanup.
//
// The honest turn cards and step ledger are additive (wave 6, S1/S2 — the
// frozen envelopes stay exact):
//
//   - POST /api/prompt success bodies and GET /api/transcript carry an
//     optional "cards" array: [{"command", "phase", "verified",
//     "exitCode", "output", "reason"} ...] — one card per proposed
//     command, derived by the agent from its real steps (the guard verdict
//     and the shell/sandbox observation), never parsed from the prose of
//     the messages. phase is proposed (not executed) | executed (guard
//     allowed and the command really ran) | denied (the guard denied; the
//     reason names the rule) | failed (ran and exited non-zero, or the
//     sandbox failed; exitCode is set when known). verified is true ONLY
//     when the guard allowed, the command really ran and exited 0 — never
//     for a proposal, a denial, a failure or an unknown outcome. output is
//     bounded and truncated honestly with a visible marker when long. On
//     /api/prompt the cards are this turn's; on /api/transcript they are
//     the whole session's, served from the session record's persisted
//     cards (they survive a restart). The field is pointer-omitempty: it
//     never appears as null and stays absent when there is nothing to
//     report, keeping the frozen envelopes byte-identical.
//
//   - GET /api/sessions entries gain an optional "steps" array:
//     [{"index": 1, "command": "...", "state":
//     "pending|running|verified|denied|failed"} ...] derived from the
//     record's persisted cards — the same honesty rule: a step that did not
//     run (or whose outcome is not verified) is pending, never verified.
//     pointer-omitempty: absent (never null) for a record without cards.
//
// The gadget connector surface adds one more route (additive — the frozen
// response shapes above stay exact):
//
//	GET /api/gadgets — lists the repo's faust-declared gadget connectors
//	(the declared surfaces mirrored from faust's own gadget dock: one
//	connector per declared service, plus hook/procedure/budget), resolved
//	exclusively through the faust public reads (`show --json`,
//	`session --json`; reads never execute).
//
//	success: {"ok": true, "gadgets": [{"id", "kind", "name", "status",
//	         ...additive declared facts}...], "exitCode": 0}  (HTTP 200)
//	failure: {"ok": false, "error": "<message>", "exitCode": <n>}
//
//	"gadgets" is always present on success — an array, empty when the
//	manifest declares none ("none declared", never an error) — and absent on
//	a failure (omitempty): a failure never emits gadgets:null. Each
//	connector carries the honest grant status derived from the store-
//	computed capability status in `session --json` (granted|not_granted|
//	expired); an ungranted connector reports not_granted and never runs or
//	spawns anything — PIP never grants here (no grant call of any kind; the
//	owner disposes). faust read errors surface honestly: 502 with exitCode
//	2 and the typed error naming the failing read; the additive omitempty
//	"faustExitCode" field preserves the faust exit-code mapping (1-5) on a
//	typed faust failure and is absent on local conditions (a missing binary
//	never masquerades as a faust exit code). Only GET is exposed.
//
// Only these routes are exposed; everything else is 404.
package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/events"
	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/gadgets"
	"github.com/Javi3Code/jai_pip/internal/memory"
	"github.com/Javi3Code/jai_pip/internal/session"
	"github.com/Javi3Code/jai_pip/internal/trust"
)

// Named cancellation outcomes of the run registry and the /api/cancel
// route: honest, named errors — never a fake success.
var (
	// ErrUnknownSession names the cancel of a session id the registry has
	// never seen.
	ErrUnknownSession = errors.New("unknown session")
	// ErrSessionFinished names the cancel of a session whose run already
	// finished: there is nothing left to cancel.
	ErrSessionFinished = errors.New("session already finished")
	// ErrSessionBusy names the refusal of a second concurrent run declaring
	// a session id that already has a running run: the registry never
	// silently loses a run's cancel handle.
	ErrSessionBusy = errors.New("session already running")
	// ErrSessionRunning names the refusal of a discard while the session
	// has a run in flight: the live run's record is never deleted under it
	// — cancel the run first (POST /api/cancel), then discard.
	ErrSessionRunning = errors.New("session still running")
)

// runStatus is the lifecycle status of a registered run.
type runStatus int

const (
	runRunning runStatus = iota
	runFinished
)

// runEntry is one registered run: the cancellable context the loop runs
// under and its lifecycle status.
type runEntry struct {
	cancel context.CancelFunc
	status runStatus
}

// runRegistry tracks the runs in flight, keyed by session id: the
// cancellation surface of the serve bridge. Registration is per request;
// a run marks itself finished when it answers, and /api/cancel cancels the
// running run under a session id — unknown and finished sessions answer
// honestly with named errors, never a fake success.
// maxFinishedRuns bounds how many finished-session entries the run registry
// keeps for the honest 409 "session already finished" cancellation answer
// (F12): older finished entries are evicted, so the registry cannot grow
// without bound across a long-lived server. Running entries are never
// evicted; the finished window is FIFO by finish time.
const maxFinishedRuns = 64

// runRegistry tracks the runs in flight, keyed by session id: the
// cancellation surface of the serve bridge. Registration is per request;
// a run marks itself finished when it answers, and /api/cancel cancels the
// running run under a session id — unknown and finished sessions answer
// honestly with named errors, never a fake success. Finished entries are
// kept only for a bounded recent window (maxFinishedRuns) and evicted in
// finish order (F12).
type runRegistry struct {
	mu   sync.Mutex
	runs map[string]*runEntry
	// finished holds the session ids whose runs finished, oldest first,
	// bounded by maxFinishedRuns after each eviction (F12).
	finished []string
}

func newRunRegistry() *runRegistry {
	return &runRegistry{runs: make(map[string]*runEntry)}
}

// register adds a running run under session. It refuses with ErrSessionBusy
// when the session already has a running run; a finished entry is replaced
// (a session id may be reused once its run has answered).
func (r *runRegistry) register(session string, cancel context.CancelFunc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.runs[session]; ok && e.status == runRunning {
		return fmt.Errorf("prompt request: %w %q", ErrSessionBusy, session)
	}
	if e, ok := r.runs[session]; ok && e.status == runFinished {
		r.removeFinishedLocked(session)
	}
	r.runs[session] = &runEntry{cancel: cancel, status: runRunning}
	return nil
}

// removeFinishedLocked drops session from the finished queue (its entry is
// being replaced by a new running run).
func (r *runRegistry) removeFinishedLocked(session string) {
	for i, id := range r.finished {
		if id == session {
			r.finished = append(r.finished[:i], r.finished[i+1:]...)
			return
		}
	}
}

// finish marks the session's run finished: the entry stays for the bounded
// recent window (a finished session answers honestly to a later cancel) but
// is no longer cancellable; older finished entries are evicted (F12).
func (r *runRegistry) finish(session string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.runs[session]; ok {
		if e.status != runFinished {
			e.status = runFinished
			r.finished = append(r.finished, session)
		}
		r.evictFinishedLocked()
	}
}

// evictFinishedLocked removes the oldest finished entries until at most
// maxFinishedRuns remain. Running entries are never evicted.
func (r *runRegistry) evictFinishedLocked() {
	for len(r.finished) > maxFinishedRuns {
		id := r.finished[0]
		r.finished = r.finished[1:]
		if e, ok := r.runs[id]; ok && e.status == runFinished {
			delete(r.runs, id)
		}
	}
}

// cancel cancels the running run under session. An unknown session fails
// with ErrUnknownSession and a finished session with ErrSessionFinished —
// honest named errors, never a fake success.
func (r *runRegistry) cancel(session string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.runs[session]
	if !ok {
		return fmt.Errorf("cancel: %w %q", ErrUnknownSession, session)
	}
	if e.status != runRunning {
		return fmt.Errorf("cancel: %w %q", ErrSessionFinished, session)
	}
	e.cancel()
	return nil
}

// running reports whether the session has a run in flight: the registry is
// the source of truth for live runs, so the discard surface consults it
// before deleting a session's record (a live run's record is never deleted
// under it; a stale "running" record of a crashed run is not in the
// registry and discards cleanly).
func (r *runRegistry) running(session string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.runs[session]
	return ok && e.status == runRunning
}

// discard runs fn (the session's record delete) under the registry lock when
// session has no run in flight (F14): the running-check and the delete are
// atomic with respect to run registration — a new run for the session cannot
// register between the check and the delete, and a session with a live run
// is refused with ErrSessionRunning without invoking fn.
func (r *runRegistry) discard(session string, fn func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if e, ok := r.runs[session]; ok && e.status == runRunning {
		return fmt.Errorf("discard: %w %q: cancel it first (POST /api/cancel), then discard",
			ErrSessionRunning, session)
	}
	return fn()
}

// DefaultAddr is the default listen address: loopback only.
const DefaultAddr = "127.0.0.1:8798"

// DefaultSessionDir is the durable session state directory `pip serve`
// falls back to when neither -session-dir nor env PIP_SESSION_DIR
// declares one: a gitignored local folder (the repo's .gitignore ignores
// tmp/), so sessions persist by default (always-save, S10: local state
// never enters the repo).
var DefaultSessionDir = filepath.Join("tmp", "pip-sessions")

// ResolveSessionDir applies the session state directory precedence: the
// declared flag value wins over env PIP_SESSION_DIR, which wins over the
// gitignored local default — sessions persist by default (always-save,
// S10), and the env declaration keeps its meaning (an explicit location).
func ResolveSessionDir(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv("PIP_SESSION_DIR"); env != "" {
		return env
	}
	return DefaultSessionDir
}

// DefaultSTTURL is the default STT upstream: the host's omlx audio runtime
// loopback forwarder (stock local-audio-runtime).
const DefaultSTTURL = "http://127.0.0.1:8082"

// DefaultSTTTimeout bounds the upstream STT call so a hung STT server
// cannot pin the request. The default is a generous documented bound
// covering cold local model loads/swaps: observed warm STT through the
// bridge is ~31s (direct warm ~12s) and the frozen parakeet-tdt-0.6b-v3
// cold load can exceed a minute, so 3 minutes covers the warm call with
// ~6x headroom and cold swaps with generous margin. Operators override
// it with `pip serve -stt-timeout`.
const DefaultSTTTimeout = 3 * time.Minute

// DefaultTTSURL is the default TTS upstream: the host's omlx audio runtime
// loopback forwarder (stock local-audio-runtime).
const DefaultTTSURL = "http://127.0.0.1:8082"

// DefaultTTSTimeout bounds the upstream TTS call so a hung TTS server
// cannot pin the request. The default is a generous documented bound
// covering cold local model loads/swaps: observed warm TTS is ~11.3s and
// the first call after a cold local TTS load failed at the previous 60s
// bound (the load window ran past 60s and the retry succeeded ~11s
// later), so 5 minutes covers the warm call with ~26x headroom and the
// observed cold-load window many times over. Operators override it with
// `pip serve -tts-timeout`.
const DefaultTTSTimeout = 5 * time.Minute

// sttModel is the frozen transcription model of the host's omlx runtime:
// parakeet-tdt-0.6b-v3, model_type audio_stt.
const sttModel = "parakeet-tdt-0.6b-v3"

// ttsModel is the frozen synthesis model of the host's omlx runtime:
// Qwen3-TTS-12Hz-0.6B-Base-8bit, model_type audio_tts.
const ttsModel = "Qwen3-TTS-12Hz-0.6B-Base-8bit"

// maxTTSBodyBytes bounds the upstream wav body the bridge relays: a
// spoken response is a few MB at most; beyond the cap the bridge fails
// honestly instead of serving a truncated wav as success.
const maxTTSBodyBytes = 32 << 20

// maxSTTUploadBytes bounds the accepted wav capture (and the forwarded
// multipart body): a browser capture is a few MB at most.
const maxSTTUploadBytes = 64 << 20

// maxJSONBodyBytes bounds the JSON request bodies of /api/prompt,
// /api/cancel, /api/sessions/discard and /api/model (1 MiB = 1048576
// bytes): the declared payloads are small JSON objects; a body beyond the
// cap is rejected honestly with HTTP 400 and exitCode 1 (F13) instead of
// being ingested without bound.
const maxJSONBodyBytes = 1 << 20

// Options configures the serve handler.
type Options struct {
	// Dist is the built web assets directory (web/dist by default).
	Dist string
	// Repo is the working repo the mini loop runs against.
	Repo string
	// SessionDir is the declared durable session state directory: the CLI
	// resolves it by precedence (-session-dir flag > env PIP_SESSION_DIR >
	// DefaultSessionDir, the gitignored local default — sessions persist by
	// default). Empty keeps the store's env opt-in semantics (the
	// programmatic/test wiring): the store is declared by env
	// PIP_SESSION_DIR alone, and disabled when that is unset.
	SessionDir string
	// Provider is the resolved declared provider connector the loop speaks
	// (the CLI resolves it through the provider registry before wiring).
	Provider agent.Provider
	// Memory is the resolved declared memory adapter the loop retrieves
	// memory context through (S3; the CLI resolves it through the declared
	// adapter set before wiring). Nil keeps memory retrieval off —
	// MEMORY_RETRIEVED reports the honest skipped outcome.
	Memory memory.Adapter
	// Trust is the resolved declared trust/provenance adapter the loop
	// verifies the working repo against (S4; the CLI resolves it through
	// the declared adapter set before wiring). With env PIP_TRUST_MANIFEST
	// naming a manifest file, every served prompt run verifies the repo
	// against the manifest before executing any command — fail-closed: a
	// mismatch or any adapter failure fails the run through the frozen
	// honest error path. Nil keeps trust verification off — TRUST_VERIFIED
	// reports the honest skipped outcome.
	Trust trust.Adapter
	// Resolver selects the contract resolver: "faust" (production wiring,
	// the default) or "stub" (tests/determinism).
	Resolver string
	// FaustBin is the jai_faust binary path for the faust resolver.
	FaustBin string
	// STTURL is the STT upstream base URL the /api/stt bridge forwards to
	// (the host's omlx forwarder; default http://127.0.0.1:8082).
	STTURL string
	// STTTimeout bounds the upstream STT call (default 3m — a generous
	// bound covering cold local model loads; CLI: -stt-timeout).
	STTTimeout time.Duration
	// TTSURL is the TTS upstream base URL the /api/tts bridge forwards to
	// (the host's omlx forwarder; default http://127.0.0.1:8082).
	TTSURL string
	// TTSTimeout bounds the upstream TTS call (default 5m — a generous
	// bound covering cold local model loads/swaps; CLI: -tts-timeout).
	TTSTimeout time.Duration
	// Model is the -model flag model selection passed to the omlx-client
	// transport as `--model <ID>` (S2). Precedence: this flag > the persisted
	// <session-dir>/model-selection.json > "" (the server default decides).
	Model string
	// ModelBin is the omlx-client binary path used to list the live model
	// catalogue (`omlx-client models --json`). Empty falls back to the
	// JaiInferenceProvider binary path, then omlx-client from PATH.
	ModelBin string
	// Stderr is the writer startup warnings are printed to (a corrupt
	// model-selection file warns by name and falls back to the default).
	// Nil falls back to os.Stderr.
	Stderr io.Writer
}

// Server is the pip serve HTTP handler.
type Server struct {
	opts  Options
	files http.Handler
	runs  *runRegistry

	// modelMu guards activeModel: the effective model id (S2), read/written
	// under the mutex because POST /api/model switches it from request
	// handlers while requests read it.
	modelMu     sync.RWMutex
	activeModel string

	// events is the process event emitter built once at construction (F3):
	// every run scopes it with the run's session id (F2) while sharing the
	// one opened sink and sequence counter, and Close closes the sink at
	// shutdown.
	events *events.Emitter

	// storeMu guards storeFailures: the session state sink failures counted
	// across the per-request stores (F10), surfaced on stderr at Close.
	storeMu       sync.Mutex
	storeFailures int64
	// reportOnce makes Close report the sink failures exactly once (Close is
	// idempotent).
	reportOnce sync.Once
}

// New builds the serve handler. It validates the wiring at construction
// time (the CLI turns a failure here into a usage error) instead of at
// request time.
func New(opts Options) (http.Handler, error) {
	if opts.Dist == "" {
		return nil, errors.New("serve: dist directory is required")
	}
	if opts.Repo == "" {
		return nil, errors.New("serve: repo is required")
	}
	if opts.Provider == nil {
		return nil, errors.New("serve: provider is required")
	}
	// F6: the conversational turn requires the ConversationProvider seam.
	// A provider that cannot answer a conversational turn is rejected here
	// (the CLI turns this into a usage error) instead of booting and failing
	// every prompt with 502.
	if _, ok := opts.Provider.(agent.ConversationProvider); !ok {
		return nil, fmt.Errorf("serve: provider %q does not implement the ConversationProvider seam (cannot answer a conversational turn)", opts.Provider.Name())
	}
	// F7: an invalid PIP_EXEC_SANDBOX is a configuration error at startup
	// (usage error), never a per-request 502.
	if _, err := agent.SandboxExecEnabled(); err != nil {
		return nil, fmt.Errorf("serve: %w", err)
	}
	switch opts.Resolver {
	case "":
		opts.Resolver = "faust"
	case "faust", "stub":
	default:
		return nil, fmt.Errorf("serve: resolver must be faust or stub, got %q", opts.Resolver)
	}
	if opts.STTURL == "" {
		opts.STTURL = DefaultSTTURL
	}
	if opts.STTTimeout <= 0 {
		opts.STTTimeout = DefaultSTTTimeout
	}
	if opts.TTSURL == "" {
		opts.TTSURL = DefaultTTSURL
	}
	if opts.TTSTimeout <= 0 {
		opts.TTSTimeout = DefaultTTSTimeout
	}
	s := &Server{opts: opts, files: http.FileServer(http.Dir(opts.Dist)), runs: newRunRegistry()}
	// Effective model selection (S2): -model flag > persisted
	// <session-dir>/model-selection.json > "" (server default). A selection
	// file that exists but cannot be read or parsed is surfaced as a named
	// stderr warning and falls back to the default (F5); an absent file stays
	// silent.
	dir := opts.SessionDir
	if dir == "" {
		dir = os.Getenv("PIP_SESSION_DIR")
	}
	active := strings.TrimSpace(opts.Model)
	if active == "" && dir != "" {
		persisted, err := session.LoadModelSelection(dir)
		if err != nil {
			warn := opts.Stderr
			if warn == nil {
				warn = os.Stderr
			}
			fmt.Fprintf(warn, "pip serve: warning: %v; falling back to the default model\n", err)
		} else {
			active = persisted
		}
	}
	s.activeModel = active
	applyProviderModel(opts.Provider, active)
	// F3: the event emitter is built once here and shared by every request
	// (each run scopes it with its own session id via WithSession, F2); the
	// opened sink is closed by Close at shutdown instead of leaking one file
	// descriptor per request.
	s.events = events.FromEnv("")
	return s, nil
}

// Close releases the resources the server holds: the shared event emitter's
// opened sink (F3). It is safe to call more than once. At shutdown it also
// surfaces the counted broken-sink failures on stderr (F10): one honest line
// per sink with its failure count, only when > 0.
func (s *Server) Close() error {
	err := s.events.Close()
	s.reportOnce.Do(s.reportSinkFailures)
	return err
}

// failureWord pluralizes the sink failure count honestly.
func failureWord(n int64) string {
	if n == 1 {
		return "failure"
	}
	return "failures"
}

// reportSinkFailures writes the F10 shutdown summary to the configured
// stderr: one honest line per sink whose failure count is > 0, naming the
// count and the sink. Healthy sinks stay silent.
func (s *Server) reportSinkFailures() {
	w := s.opts.Stderr
	if w == nil {
		w = os.Stderr
	}
	if n := s.events.Failures(); n > 0 {
		fmt.Fprintf(w, "pip serve: warning: event sink recorded %d %s — emission never fails a run\n", n, failureWord(n))
	}
	s.storeMu.Lock()
	n := s.storeFailures
	s.storeMu.Unlock()
	if n > 0 {
		fmt.Fprintf(w, "pip serve: warning: session state sink recorded %d %s — persistence never fails a run\n", n, failureWord(n))
	}
}

// noteStoreFailures accumulates the failure count of one request's session
// state store for the shutdown report (F10).
func (s *Server) noteStoreFailures(n int64) {
	if n <= 0 {
		return
	}
	s.storeMu.Lock()
	s.storeFailures += n
	s.storeMu.Unlock()
}

// decodeJSONBody caps r.Body with http.MaxBytesReader at maxJSONBodyBytes
// (F13) and decodes one JSON value into dst. tooLarge is true when the body
// exceeded the cap; the caller answers 400 with the honest error and
// exitCode 1. Reading the whole capped body first guarantees any oversized
// body — even one wrapping a valid JSON prefix — is rejected.
func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) (tooLarge bool, err error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return true, err
		}
		return false, err
	}
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(dst); err != nil {
		return false, err
	}
	return false, nil
}

// ServeHTTP routes the exposed surfaces: POST /api/prompt runs the mini
// loop once, POST /api/cancel cancels a running run by session id,
// GET /api/sessions lists the durable session records, POST
// /api/sessions/discard deletes a session's record file, POST /api/stt
// bridges a wav capture to the STT upstream, POST /api/tts bridges
// response text to the TTS upstream, GET /api/gadgets lists the repo's
// faust-declared gadget connectors, GET /api/models lists the live
// chat-capable model catalogue, POST /api/model validates and persists a
// model switch, GET /api/transcript renders a session's conversation, and
// GET / and static assets serve the dist directory. Everything else is 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/prompt":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handlePrompt(w, r)
	case r.URL.Path == "/api/cancel":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handleCancel(w, r)
	case r.URL.Path == "/api/sessions":
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		s.handleSessionsList(w, r)
	case r.URL.Path == "/api/sessions/discard":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handleSessionDiscard(w, r)
	case r.URL.Path == "/api/stt":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handleSTT(w, r)
	case r.URL.Path == "/api/tts":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handleTTS(w, r)
	case r.URL.Path == "/api/gadgets":
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		s.handleGadgets(w, r)
	case r.URL.Path == "/api/models":
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		s.handleModels(w, r)
	case r.URL.Path == "/api/model":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handleModel(w, r)
	case r.URL.Path == "/api/transcript":
		if r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		s.handleTranscript(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/"):
		http.NotFound(w, r)
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		http.NotFound(w, r)
	case r.URL.Path == "/" && !s.distReady():
		s.writeMissingBuild(w)
	default:
		s.files.ServeHTTP(w, r)
	}
}

// distReady reports whether the built web assets are present: the dist
// directory must contain index.html.
func (s *Server) distReady() bool {
	info, err := os.Stat(filepath.Join(s.opts.Dist, "index.html"))
	return err == nil && info.Mode().IsRegular()
}

// writeMissingBuild answers GET / with HTTP 503 and an honest message
// naming the missing build — no silent empty page, no fallback HTML.
func (s *Server) writeMissingBuild(w http.ResponseWriter) {
	missing := filepath.Join(s.opts.Dist, "index.html")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprintf(w, "pip serve: web assets are not built: %s not found — build the web app first (web/dist)\n", missing)
}

// promptRequest is the request body: {"prompt": "<text>"} plus the
// optional "session" field — the client's declaration of the run's session
// id, its cancel handle for POST /api/cancel. A non-empty client id is
// validated at the boundary (session.IsValid) before the run registers;
// when absent the server declares a fresh session id and returns it in the
// additive "session" field of the success response.
type promptRequest struct {
	Prompt  string `json:"prompt"`
	Session string `json:"session"`
}

// promptResponse is the frozen response shape: success
// {"ok": true, "response": "<text>", "session": "<id>", "exitCode": 0},
// failure {"ok": false, "error": "<message>", "exitCode": <n>}. The
// "session" field is additive (omitempty): the run's session id — the
// client's cancel/continue/discard handle — returned on every success so
// the client can adopt a server-minted id. The frozen
// {ok, response|error, exitCode} family stays exact: a success carries no
// "error" key, a failure carries no "response" or "session" key.
type promptResponse struct {
	OK       bool                 `json:"ok"`
	Response string               `json:"response,omitempty"`
	Session  string               `json:"session,omitempty"`
	Messages *[]transcriptMessage `json:"messages,omitempty"`
	// Cards is the additive optional array of honest turn cards of this
	// turn (wave 6, S1/S2): pointer-omitempty so it never appears as null
	// and stays absent when the turn proposed nothing — the frozen envelope
	// is byte-identical without it.
	Cards    *[]turnCard `json:"cards,omitempty"`
	Error    string      `json:"error,omitempty"`
	ExitCode int         `json:"exitCode"`
}

func writeJSON(w http.ResponseWriter, status int, body promptResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// sttResponse is the frozen STT response shape: success
// {"ok": true, "text": "<transcript>", "exitCode": 0}, failure
// {"ok": false, "error": "<message>", "exitCode": <n>}. The pointer Text
// keeps each shape exact: a success always carries "text" (even when the
// transcript is empty — an empty transcript is a success), a failure carries
// no "text" key; the omitempty tags keep the failure shape free of "text".
type sttResponse struct {
	OK       bool    `json:"ok"`
	Text     *string `json:"text,omitempty"`
	Error    string  `json:"error,omitempty"`
	ExitCode int     `json:"exitCode"`
}

func writeSTT(w http.ResponseWriter, status int, body sttResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeSTTFailure answers with the frozen failure shape: an honest error
// naming the failing component and the exit code (1 = bad request, 2 = STT
// upstream failure). Never a silent fallback, never fake text.
func writeSTTFailure(w http.ResponseWriter, status, exitCode int, msg string) {
	writeSTT(w, status, sttResponse{Error: msg, ExitCode: exitCode})
}

// handleSTT bridges one wav capture to the STT upstream: it validates the
// multipart request (a non-empty "file" field carrying a RIFF/WAVE wav),
// forwards the capture to <stt-url>/v1/audio/transcriptions with model
// parakeet-tdt-0.6b-v3, and answers with the frozen JSON contract. The
// upstream call is bounded by the configured timeout so a hung STT server
// cannot pin the request.
func (s *Server) handleSTT(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxSTTUploadBytes); err != nil {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: malformed multipart form: "+err.Error())
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 || files[0].Size <= 0 {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: missing or empty file field (expected a wav capture)")
		return
	}
	fh, err := files[0].Open()
	if err != nil {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: cannot read the file field: "+err.Error())
		return
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, maxSTTUploadBytes+1))
	if err != nil {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: cannot read the file field: "+err.Error())
		return
	}
	if len(data) > maxSTTUploadBytes {
		writeSTTFailure(w, http.StatusBadRequest, 1, fmt.Sprintf("stt request: capture exceeds the %d byte limit", maxSTTUploadBytes))
		return
	}
	if !isWav(data) {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: body is not a wav capture (RIFF/WAVE header missing)")
		return
	}

	// Forward the capture to the STT upstream as multipart: field "file"
	// (the wav bytes) and field "model" (the frozen transcription model).
	var fwd bytes.Buffer
	mw := multipart.NewWriter(&fwd)
	part, err := mw.CreateFormFile("file", "capture.wav")
	if err != nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}
	if _, err := part.Write(data); err != nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}
	if err := mw.WriteField("model", sttModel); err != nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}
	if err := mw.Close(); err != nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.opts.STTTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.opts.STTURL+"/v1/audio/transcriptions", &fwd)
	if err != nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx): %v", s.opts.STTURL, err))
		return
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// Unreachable or timed out: name the component (the STT upstream
		// URL / omlx) honestly. Never a silent fallback, never fake text.
		if errors.Is(err, context.DeadlineExceeded) {
			writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) timed out after %s", s.opts.STTURL, s.opts.STTTimeout))
			return
		}
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) unreachable: %v", s.opts.STTURL, err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) returned HTTP %d", s.opts.STTURL, resp.StatusCode))
		return
	}
	var up struct {
		Text *string `json:"text"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil || up.Text == nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) returned a response without a string text field", s.opts.STTURL))
		return
	}
	writeSTT(w, http.StatusOK, sttResponse{OK: true, Text: up.Text, ExitCode: 0})
}

// ttsRequest is the frozen request body: {"text": "<string>"}.
type ttsRequest struct {
	Text string `json:"text"`
}

// ttsResponse is the frozen TTS failure shape: {"ok": false, "error":
// "<message>", "exitCode": <n>}. Success is not JSON: it is HTTP 200 with
// Content-Type audio/wav and the wav bytes as the body.
type ttsResponse struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exitCode"`
}

// writeTTSFailure answers with the frozen failure shape: an honest error
// naming the failing component and the exit code (1 = bad request, 2 = TTS
// upstream failure). Never a silent fallback, never fake audio.
func writeTTSFailure(w http.ResponseWriter, status, exitCode int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(ttsResponse{Error: msg, ExitCode: exitCode})
}

// handleTTS bridges one response text to the TTS upstream: it validates the
// JSON request (a non-empty "text"), forwards the text to
// <tts-url>/v1/audio/speech with model Qwen3-TTS-12Hz-0.6B-Base-8bit and
// voice "default", and answers with the upstream wav bytes (HTTP 200,
// Content-Type audio/wav) or the frozen JSON failure contract. The upstream
// call is bounded by the configured timeout and the body by maxTTSBodyBytes
// so a hung or runaway TTS server cannot pin the request or serve a
// truncated wav as success.
func (s *Server) handleTTS(w http.ResponseWriter, r *http.Request) {
	var req ttsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeTTSFailure(w, http.StatusBadRequest, 1, "tts request: malformed JSON body: "+err.Error())
		return
	}
	if req.Text == "" {
		writeTTSFailure(w, http.StatusBadRequest, 1, "tts request: text is empty")
		return
	}

	fwd, err := json.Marshal(map[string]string{
		"model": ttsModel,
		"input": req.Text,
		"voice": "default",
	})
	if err != nil {
		writeTTSFailure(w, http.StatusBadGateway, 2, "tts: cannot build the upstream request: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.opts.TTSTimeout)
	defer cancel()
	upReq, err := http.NewRequestWithContext(ctx, http.MethodPost, s.opts.TTSURL+"/v1/audio/speech", bytes.NewReader(fwd))
	if err != nil {
		writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx): %v", s.opts.TTSURL, err))
		return
	}
	upReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(upReq)
	if err != nil {
		// Unreachable or timed out: name the component (the TTS upstream
		// URL / omlx) honestly. Never a silent fallback, never fake audio.
		if errors.Is(err, context.DeadlineExceeded) {
			writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx) timed out after %s", s.opts.TTSURL, s.opts.TTSTimeout))
			return
		}
		writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx) unreachable: %v", s.opts.TTSURL, err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx) returned HTTP %d", s.opts.TTSURL, resp.StatusCode))
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxTTSBodyBytes+1))
	if err != nil {
		writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx): cannot read the response body: %v", s.opts.TTSURL, err))
		return
	}
	if len(data) > maxTTSBodyBytes {
		writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx) returned a body exceeding the %d byte limit", s.opts.TTSURL, maxTTSBodyBytes))
		return
	}
	if len(data) == 0 {
		writeTTSFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("tts: upstream %s (omlx) returned an empty body", s.opts.TTSURL))
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// isWav reports whether data carries the RIFF/WAVE magic: "RIFF" at offset
// 0 and "WAVE" at offset 8. The host has no ffmpeg/sox, so the
// capture must be a wav the browser encoded itself.
func isWav(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

// handlePrompt runs the mini loop once for the posted prompt and answers
// with the frozen JSON contract.
func (s *Server) handlePrompt(w http.ResponseWriter, r *http.Request) {
	var req promptRequest
	if tooLarge, err := decodeJSONBody(w, r, &req); err != nil {
		msg := "prompt request: malformed JSON body: " + err.Error()
		if tooLarge {
			msg = fmt.Sprintf("prompt request: request body exceeds the %d byte limit", maxJSONBodyBytes)
		}
		writeJSON(w, http.StatusBadRequest, promptResponse{
			Error:    msg,
			ExitCode: 1,
		})
		return
	}
	if req.Prompt == "" {
		writeJSON(w, http.StatusBadRequest, promptResponse{
			Error:    "prompt request: prompt is empty",
			ExitCode: 1,
		})
		return
	}
	// The client-supplied session id goes through the store's
	// path-traversal guard at the boundary (session.IsValid): an invalid
	// id is rejected honestly (400, exitCode 1) BEFORE the run registers —
	// it never "succeeds" with a silent persistence no-op.
	if req.Session != "" && !session.IsValid(req.Session) {
		writeJSON(w, http.StatusBadRequest, promptResponse{
			Error:    fmt.Errorf("prompt request: %w %q", session.ErrInvalidSessionID, req.Session).Error(),
			ExitCode: 1,
		})
		return
	}
	// The run's session id: the client's declaration when present (its
	// cancel handle for POST /api/cancel), a fresh one otherwise. The run
	// registers under it so /api/cancel can cancel it; a second concurrent
	// run declaring a busy session is refused honestly before the loop runs.
	sessionID := req.Session
	if sessionID == "" {
		sessionID = events.NewSessionID()
	}
	runCtx, cancelRun := context.WithCancel(r.Context())
	if err := s.runs.register(sessionID, cancelRun); err != nil {
		cancelRun()
		writeJSON(w, http.StatusBadRequest, promptResponse{
			Error:    err.Error(),
			ExitCode: 1,
		})
		return
	}
	defer func() {
		s.runs.finish(sessionID)
		cancelRun()
	}()

	// The durable session state store (S3): the declared session state
	// directory (Options.SessionDir — the CLI resolves -session-dir >
	// PIP_SESSION_DIR > the gitignored local default, so sessions persist
	// by default), else the env declaration. The run's session id — the
	// client's cancel handle — ties the state record to the cancel flow,
	// so `pip resume <session>` continues a serve run. A broken sink is
	// counted and ignored — persistence never fails a run and the frozen
	// response shapes stay exact.
	st := s.store()
	// F10: accumulate this request store's sink failures for the shutdown
	// report; persistence stays behavior-neutral (a broken sink never fails
	// the request).
	defer func() { s.noteStoreFailures(st.Failures()) }()

	// Continuing a session (T2, S4): the conversation continuation lives
	// in the session record's persisted messages — the conversational turn
	// loads them under the run's session id and carries them as history
	// before the new user turn, so a follow-up prompt continues the
	// conversation instead of folding a text report. The handler passes
	// the prompt verbatim: an unknown session, a record without a
	// conversation, or an unreadable record is a fresh run — no context
	// is invented, and persistence never fails a run (S3 neutrality).
	rep, err := s.runLoop(runCtx, req.Prompt, sessionID, st)
	if err != nil {
		// Loop failure: serve the mini loop's honest error — it names the
		// failing component (faust, the guard, the transport, the repo) —
		// with the exitCode field mirroring the mini loop's exit code (2 =
		// loop/transport failure). HTTP 502 because the loop is the upstream
		// component behind this endpoint. Never a silent fallback, never a
		// fake success.
		writeJSON(w, http.StatusBadGateway, promptResponse{
			Error:    err.Error(),
			ExitCode: 2,
		})
		return
	}
	// The response string is the model's answer (T1c, S1): the conversational
	// turn ends on the reply without a proposal, and that answer is what the
	// user reads — never the deterministic report. The frozen envelope shape
	// and its status codes stay exactly as they are.
	// Audit redaction (wave 7, S2): the wire response's answer and additive
	// "messages" entries are redacted with the visible marker so this wire
	// surface matches the persisted/transcript view — every wire surface
	// carries no credentials, and non-secret text stays byte-identical. The
	// live in-memory conversation and the model call keep their text as
	// today.
	// Additive optional "messages": the turns this turn added (user,
	// assistant, observation) in the transcript entry shape.
	messages := make([]transcriptMessage, 0, len(rep.Messages))
	for _, m := range rep.Messages {
		messages = append(messages, transcriptMessage{Role: m.Role, Text: redactedString(m.Text)})
	}
	writeJSON(w, http.StatusOK, promptResponse{
		OK:       true,
		Response: redactedString(rep.Answer),
		Session:  sessionID,
		Messages: &messages,
		Cards:    turnCardsFromAgent(rep.Cards),
		ExitCode: 0,
	})
}

// store resolves the durable session state store for a request: the
// declared SessionDir option (what the CLI resolves from -session-dir >
// PIP_SESSION_DIR > the gitignored local default, so sessions persist by
// default) wins over the env declaration; with neither, the store keeps
// its env opt-in semantics (disabled — the programmatic/test wiring).
func (s *Server) store() *session.Store {
	if s.opts.SessionDir != "" {
		return session.NewStore(s.opts.SessionDir)
	}
	return session.FromEnv()
}

// cancelRequest is the /api/cancel request body: {"session": "<id>"}.
type cancelRequest struct {
	Session string `json:"session"`
}

// cancelResponse is the /api/cancel response envelope: success
// {"ok": true, "exitCode": 0}, failure {"ok": false, "error": "<message>",
// "exitCode": <n>} — the same honest envelope family as the frozen routes,
// with no "response" or "text" keys.
type cancelResponse struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exitCode"`
}

func writeCancel(w http.ResponseWriter, status int, body cancelResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// handleCancel cancels the running run under the posted session id: the
// run's context is cancelled, the loop stops at the next step boundary or
// kills the current step's child process through ctx, and the run answers
// through /api/prompt's existing honest error path (502, exitCode 2, the
// named cancellation detail). Unknown and finished sessions answer
// honestly with named errors — never a fake success.
func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var req cancelRequest
	if tooLarge, err := decodeJSONBody(w, r, &req); err != nil {
		msg := "cancel request: malformed JSON body: " + err.Error()
		if tooLarge {
			msg = fmt.Sprintf("cancel request: request body exceeds the %d byte limit", maxJSONBodyBytes)
		}
		writeCancel(w, http.StatusBadRequest, cancelResponse{
			Error:    msg,
			ExitCode: 1,
		})
		return
	}
	if req.Session == "" {
		writeCancel(w, http.StatusBadRequest, cancelResponse{
			Error:    "cancel request: session is empty",
			ExitCode: 1,
		})
		return
	}
	if err := s.runs.cancel(req.Session); err != nil {
		// Honest named outcome: unknown (404) or finished (409) — never a
		// fake success.
		status := http.StatusNotFound
		if errors.Is(err, ErrSessionFinished) {
			status = http.StatusConflict
		}
		writeCancel(w, status, cancelResponse{Error: err.Error(), ExitCode: 1})
		return
	}
	writeCancel(w, http.StatusOK, cancelResponse{OK: true, ExitCode: 0})
}

// sessionSummary is one entry of the GET /api/sessions list: the selector
// fields of a durable session record (S6). Optional fields are omitted when
// empty; lastCompleted is always present (0 and -1 are meaningful states).
type sessionSummary struct {
	ID            string   `json:"id"`
	Status        string   `json:"status"`
	Prompt        string   `json:"prompt,omitempty"`
	LastCompleted int      `json:"lastCompleted"`
	Repo          string   `json:"repo,omitempty"`
	Provider      string   `json:"provider,omitempty"`
	Plan          []string `json:"plan,omitempty"`
	Results       []string `json:"results,omitempty"`
	// Steps is the additive optional plan-ledger array (wave 6, S2), derived
	// from the record's persisted cards: pointer-omitempty so it never
	// appears as null and stays absent when the record has no cards — the
	// existing entry shape is byte-identical without it.
	Steps *[]sessionStep `json:"steps,omitempty"`
}

// sessionsResponse is the additive list envelope: success
// {"ok": true, "sessions": [...], "exitCode": 0} — "sessions" is always
// present on success (an empty array when the store is disabled or holds no
// records) — failure {"ok": false, "error": "<message>", "exitCode": <n>}.
// The frozen {ok, response|error, exitCode} family stays exact: no
// "response" key on either shape.
type sessionsResponse struct {
	OK       bool             `json:"ok"`
	Sessions []sessionSummary `json:"sessions"`
	Error    string           `json:"error,omitempty"`
	ExitCode int              `json:"exitCode"`
}

func writeSessions(w http.ResponseWriter, status int, body sessionsResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// handleSessionsList lists the durable session records in the declared
// state directory (S6), most recently active first. The no-state-directory
// case (neither the SessionDir option nor PIP_SESSION_DIR declared) is
// the honest empty signal — ok:true with an
// empty session list, never a crash and never invented records. A record
// that cannot be read or parsed fails honestly (500, exitCode 2 — the state
// store is the upstream component behind this endpoint).
func (s *Server) handleSessionsList(w http.ResponseWriter, r *http.Request) {
	st := s.store()
	recs, err := st.List()
	if err != nil {
		if errors.Is(err, session.ErrStoreDisabled) {
			writeSessions(w, http.StatusOK, sessionsResponse{
				OK:       true,
				Sessions: []sessionSummary{},
				ExitCode: 0,
			})
			return
		}
		writeSessions(w, http.StatusInternalServerError, sessionsResponse{
			Error:    err.Error(),
			ExitCode: 2,
		})
		return
	}
	summaries := make([]sessionSummary, 0, len(recs))
	for _, rec := range recs {
		summaries = append(summaries, sessionSummary{
			ID:            rec.SessionID,
			Status:        rec.Status,
			Prompt:        rec.Prompt,
			LastCompleted: rec.LastCompleted,
			Repo:          rec.Repo,
			Provider:      rec.Provider,
			Plan:          rec.Plan,
			Results:       rec.Results,
			Steps:         sessionStepsFromCards(rec.Cards),
		})
	}
	writeSessions(w, http.StatusOK, sessionsResponse{OK: true, Sessions: summaries, ExitCode: 0})
}

// discardRequest is the /api/sessions/discard request body: {"session":
// "<id>"} — the same POST+JSON style as the cancel route.
type discardRequest struct {
	Session string `json:"session"`
}

// discardResponse is the discard envelope: success
// {"ok": true, "exitCode": 0}, failure {"ok": false, "error": "<message>",
// "exitCode": <n>} — the same honest envelope family as POST /api/cancel.
type discardResponse struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exitCode"`
}

func writeDiscard(w http.ResponseWriter, status int, body discardResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// handleSessionDiscard deletes the posted session's record file — its
// residues (S7). The session id goes through the store's path-traversal
// guard (validSessionID) before anything is deleted. A session with a run
// in flight is refused (409, the named running error): the live run's
// record is never deleted under it — cancel it first, then discard. A
// record whose status is "running" with no run in the registry is a stale
// record (crashed run): discard proceeds. Unknown sessions (404), invalid
// ids (400) and the disabled store (404, naming it) answer honestly —
// never a fake success.
func (s *Server) handleSessionDiscard(w http.ResponseWriter, r *http.Request) {
	var req discardRequest
	if tooLarge, err := decodeJSONBody(w, r, &req); err != nil {
		msg := "discard request: malformed JSON body: " + err.Error()
		if tooLarge {
			msg = fmt.Sprintf("discard request: request body exceeds the %d byte limit", maxJSONBodyBytes)
		}
		writeDiscard(w, http.StatusBadRequest, discardResponse{
			Error:    msg,
			ExitCode: 1,
		})
		return
	}
	if req.Session == "" {
		writeDiscard(w, http.StatusBadRequest, discardResponse{
			Error:    "discard request: session is empty",
			ExitCode: 1,
		})
		return
	}
	// F14: the running-check and the record delete are one atomic registry
	// section — a live run's record is never deleted under it and a new run
	// cannot register between the check and the delete.
	st := s.store()
	if err := s.runs.discard(req.Session, func() error {
		return st.Discard(req.Session)
	}); err != nil {
		// Honest named outcomes: running (409), invalid id (400), unknown
		// session or disabled store (404, the message names the real
		// condition) — never a fake success.
		switch {
		case errors.Is(err, ErrSessionRunning):
			writeDiscard(w, http.StatusConflict, discardResponse{Error: err.Error(), ExitCode: 1})
		case errors.Is(err, session.ErrInvalidSessionID):
			writeDiscard(w, http.StatusBadRequest, discardResponse{Error: err.Error(), ExitCode: 1})
		case errors.Is(err, session.ErrUnknownSession), errors.Is(err, session.ErrStoreDisabled):
			writeDiscard(w, http.StatusNotFound, discardResponse{Error: err.Error(), ExitCode: 1})
		default:
			writeDiscard(w, http.StatusInternalServerError, discardResponse{Error: err.Error(), ExitCode: 2})
		}
		return
	}
	writeDiscard(w, http.StatusOK, discardResponse{OK: true, ExitCode: 0})
}

// gadgetsResponse is the additive gadget list envelope: success
// {"ok": true, "gadgets": [...], "exitCode": 0} — "gadgets" is always
// present on success (an array: empty when the manifest declares none,
// "none declared", never an error) — failure {"ok": false, "error":
// "<message>", "exitCode": 2}, on which "gadgets" is absent (omitempty):
// a failure never emits gadgets:null (R3-002). The additive "faustExitCode"
// field (omitempty) preserves the faust exit-code mapping (1-5) on a typed
// faust failure and rides on no other condition — a local condition (a missing
// binary, a malformed document) never masquerades as a faust exit code. The
// frozen {ok, response|error, exitCode} family stays exact: no "response" key
// on either shape.
type gadgetsResponse struct {
	OK bool `json:"ok"`
	// Gadgets is the declared connector list on success — always an array
	// (empty when none are declared); the pointer keeps the failure envelope
	// free of the key (nil omitempty), never gadgets:null.
	Gadgets       *[]gadgets.Connector `json:"gadgets,omitempty"`
	Error         string               `json:"error,omitempty"`
	FaustExitCode *int                 `json:"faustExitCode,omitempty"`
	ExitCode      int                  `json:"exitCode"`
}

func writeGadgets(w http.ResponseWriter, status int, body gadgetsResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// handleGadgets lists the repo's faust-declared gadget connectors: the
// declared surfaces (services, hooks, procedures, budgets — faust's own
// gadget dock families) resolved through the faust public reads, each with
// the honest grant status derived from the store-computed capability status
// in `session --json`. The route is a read surface: it invokes nothing but
// the two reads — no guard, no grant (PIP never grants), nothing spawned —
// and an ungranted connector reports not_granted, never running anything.
//
// A bare manifest is the honest empty signal (ok:true with an empty gadget
// list, never an error). A faust read failure surfaces honestly — 502 with
// exitCode 2 and the typed error naming the failing read, the additive
// faustExitCode preserving the faust exit-code mapping — never a fake empty
// success.
func (s *Server) handleGadgets(w http.ResponseWriter, r *http.Request) {
	client := &faust.Client{Bin: s.opts.FaustBin}
	connectors, err := gadgets.Resolver{Client: client}.Resolve(r.Context(), s.opts.Repo)
	if err != nil {
		resp := gadgetsResponse{Error: err.Error(), ExitCode: 2}
		// The faust exit-code mapping rides the additive field only on a
		// typed faust failure (exit codes 1-5); a local condition (missing
		// binary, malformed document) carries no faust exit code and never
		// masquerades as one.
		var fe faust.FaustError
		if errors.As(err, &fe) {
			code := fe.ExitCode()
			resp.FaustExitCode = &code
		}
		writeGadgets(w, http.StatusBadGateway, resp)
		return
	}
	writeGadgets(w, http.StatusOK, gadgetsResponse{OK: true, Gadgets: &connectors, ExitCode: 0})
}

// runLoop runs the conversational turn once with the prompt, through the
// same code path as `pip -prompt` (T1c, S1): the declared connector fills
// the Provider seam and is driven as a normal agent — the loop calls the
// model through the ConversationProvider seam per step, only an explicitly
// proposed command reaches the harness seam, and the reply without a
// proposal is the answer (Report.Answer, the response the user reads).
// The faust wiring resolves the contract through jai_faust and gates every
// proposed command through the guard gate; the stub wiring keeps the
// deterministic stub resolver for tests.
//
// The inner executor of the gated wiring is the jai_sandbox CLI boundary
// (`jai-sandbox exec`; the MCP stdio surface was retired by the sibling) by
// DEFAULT (isolated execution is on unless the owner opts out explicitly
// with PIP_EXEC_SANDBOX=0/off): the guard verdict precedes every command.
// An invalid PIP_EXEC_SANDBOX value is the named configuration error,
// surfaced honestly to the caller here — never a silent fallback to the
// local shell. The session event stream comes from the shared emitter built
// once in serve.New from the environment declarations (silent by default, a
// file sink with PIP_EVENT_LOG=<file>, a stderr sink with PIP_EVENTS=1),
// scoped per run with the run's session id (F2/F3). The durable
// session state store (s.store()) is the declared state directory — the
// SessionDir option (the CLI resolves -session-dir > PIP_SESSION_DIR >
// the gitignored local default, so sessions persist by default), else the
// env declaration:
// the record is written under the run's session id (the cancel handle) at
// step boundaries. Each run is one session; emission and persistence are
// behavior-neutral — a broken sink is counted and ignored, never a run
// failure.
//
// The loop retrieves the memory context bundle for the prompt through the
// declared memory adapter (s.opts.Memory, S3) before the first model call:
// best-effort — a failed retrieval is reported honestly in the event stream
// (MEMORY_RETRIEVED outcome error) and never fails the run; a nil adapter
// (memory not resolved) reports the honest skipped outcome.
//
// The loop verifies the working repo through the declared trust adapter
// (s.opts.Trust, S4) before executing any command when env
// PIP_TRUST_MANIFEST names a manifest file: fail-closed — a mismatch
// (trust.TrustMismatchError) or any adapter failure stops the run before
// the first command and surfaces the named error through the frozen honest
// error path; an unresolved trust role or no declared manifest is an
// honest skip (TRUST_VERIFIED outcome skipped).
func (s *Server) runLoop(ctx context.Context, prompt, sessionID string, st *session.Store) (agent.Report, error) {
	// The shared emitter built once in New, scoped to this run's session id
	// (F2/F3): events carry the run's session id, seq continues across
	// requests (never restarts at 1), and no file descriptor is opened per
	// request.
	em := s.events.WithSession(sessionID)
	// The trust verification declaration (S4): the resolved trust adapter
	// plus the manifest declared by env PIP_TRUST_MANIFEST (trust.
	// ManifestEnvVar) — read at run time like the other environment
	// declarations. Unset means no manifest: an honest skip.
	tv := agent.TrustVerify{Adapter: s.opts.Trust, Manifest: os.Getenv(trust.ManifestEnvVar)}
	switch s.opts.Resolver {
	case "stub":
		return agent.RunConversationalEventsPersisted(ctx, prompt, s.opts.Repo, s.opts.Provider, agent.StubResolver{}, em, st, sessionID, s.opts.Memory, tv)
	default: // "faust": production wiring
		client := &faust.Client{Bin: s.opts.FaustBin}
		// The inner executor is the jai_sandbox CLI boundary
		// (`jai-sandbox exec`; the MCP stdio surface was retired by the
		// sibling) by DEFAULT
		// (explicit opt-out: PIP_EXEC_SANDBOX=0/off); an invalid value is
		// the named configuration error — served honestly, never a silent
		// local-shell fallback.
		inner, err := agent.GatedInnerExecutor(s.opts.Repo)
		if err != nil {
			// Failure provenance: no provider call was made — the report
			// carries the configured provider identity and no model. The
			// frozen error path (error text, exitCode 2, HTTP 502) is
			// unchanged: the handler surfaces err, never this report.
			return agent.Report{Provider: s.opts.Provider.Name()}, err
		}
		guarded := agent.GatedExecutor{
			Guard:  agent.FaustGuard{Client: client, Dir: s.opts.Repo},
			Inner:  inner,
			Events: em,
		}
		return agent.RunGatedConversationalEventsPersisted(ctx, prompt, s.opts.Repo, s.opts.Provider, agent.FaustResolver{Client: client}, guarded, em, st, sessionID, s.opts.Memory, tv)
	}
}
