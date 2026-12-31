# jai_pip — PIP

PIP is a deployable, mascot-first dot agent that lives over any repository on
the `jai_faust` contract. It reads the repo's contract only through faust's
public interfaces, answers prompts with a provider-agnostic agent loop, judges
every command line it is about to run through `jai_faust guard`, and runs the
commands the guard allows inside `jai_sandbox`. It never grants itself
anything, never fakes a success, and reports honestly what was proposed and
what really came out.

Stack: Go 1.27 (the agent loop and the `pip` CLI, standard library only), the
`jai_faust` contract, and a React/Three.js 3D mascot web app (`web/`) that
runs as a desktop pet and talks to the loop through `pip serve`. Local models
are reached through `omlx-client` (jai-inference) or any local
OpenAI-compatible endpoint.

## Quick start

```sh
go build -o pip ./cmd/pip
./pip -prompt "what does this repo declare?" -repo <path>
```

- **What the repo needs.** With the default `-resolver faust` the target repo
  needs a `jai_faust.yml` contract, read through a `jai_faust` binary
  (`-faust-bin` / `PIP_FAUST_BIN`, then PATH). `pip config -repo <path>`
  inspects the repo, proposes a `jai_faust.yml` when absent, validates it in a
  bounded loop, and proposes the grants (propose-only — PIP never grants). The
  deterministic `-resolver stub` reads a `TASK.md` in the repo instead, for
  transport-free smoke runs (`-provider stub` or `echo`).
- **Default provider.** `jai_inference` needs `omlx-client` on PATH; without
  it the run fails honestly with exit 2 naming the missing transport.
  `-provider openai_compat -openai-url http://127.0.0.1:8010/v1` talks to a
  local OpenAI-compatible endpoint instead.
- **The turn.** The model answers in plain text; it proposes a command only
  through the documented form — a line starting exactly with `PROPOSE CMD:`
  followed by one bare command line. Only that form reaches the executor
  (guard gate, then sandbox); the observation goes back to the model and the
  loop is bounded (8 proposal steps). Conversational text is never executed.
- **Isolation by default.** Every guard-allowed command runs through the
  `jai-sandbox exec` CLI; the explicit opt-out is `PIP_EXEC_SANDBOX=0` (or
  `off`).

### Exit codes

`pip`, `pip resume`, `pip config`: `0` ok, `1` usage error (including an
unknown or explicitly empty declared connector or adapter, a missing
`-openai-url` for `openai_compat`, a non-positive timeout, an invalid
`PIP_EXEC_SANDBOX`), `2` loop failure (guard deny, unavailable transport,
trust verification failure, unresolvable sandbox binary, a manifest that does
not validate).

`pip serve`: `0` listening and on a requested shutdown, `1` usage error
(startup validation), `2` server failure. `pip preset`, `pip trust` and
`pip fathom discover`: `0` ok, `1` usage error, `2` the named failure.

The `jai_faust` contract PIP consumes has its own stable exit codes, mapped
fail-closed and never extended: `0` ok, `1` usage, `2` invalid config,
`3` not found, `4` external failure, `5` guard deny / capability not granted.

## CLI surface

| Command | Flags | What it does |
| --- | --- | --- |
| `pip -prompt <text> -repo <path>` | `-provider`, `-model`, `-openai-url`, `-openai-timeout`, `-resolver faust\|stub`, `-faust-bin`, `-preset` | One conversational turn on the repo; prints the model's answer to stdout and returns exit 0/1/2. |
| `pip serve -repo <path>` | `-addr`, `-dist`, `-session-dir`, `-stt-url`, `-tts-url`, `-stt-timeout`, `-tts-timeout`, `-provider`, `-model`, `-openai-url`, `-openai-timeout`, `-resolver faust\|stub`, `-faust-bin`, `-preset` | Serves the built web app and the loop's HTTP surface (see below). |
| `pip resume <session-id>` | `-provider`, `-model`, `-openai-url`, `-openai-timeout`, `-resolver faust\|stub`, `-faust-bin`, `-preset` | Rehydrates a persisted session and continues it: steps at or below the last completed index are skipped, and the stored redacted conversation replays. |
| `pip config -repo <path>` | `-faust-bin` | The faust config expertise flow: inspect, propose a `jai_faust.yml` when absent (an existing manifest is never overwritten), validate iteratively (5 iterations, rollback of an unfixed manifest on stderr), then `jai_faust grant --propose` only. Each faust call has a bounded deadline (60 s). |
| `pip preset show [-preset <path>]` | `-preset` | Prints the machine-scoped preset, or the honest `no preset instanced` state. |
| `pip preset init [-preset <path>] [--force]` | `-preset`, `-name`, `-reply-language`, `-address`, `-notes`, `--force` | Instances a preset from explicit owner flags only; refuses to clobber an existing preset without `--force`. |
| `pip preset clear [-preset <path>] --force` | `-preset`, `--force` | Removes the instanced preset; `--force` is required. |
| `pip trust record --out <manifest> [-repo <path>]` | `-repo` | Runs the trust adapter's sbom surface (`python3 -m istari.saruman sbom <dir> --out <manifest>`, `PYTHONPATH` from `PIP_ISTARI_ROOT`) and prints the manifest document. |
| `pip trust verify --manifest <manifest> [-repo <path>]` | `-repo` | Verifies a directory against a manifest; a mismatch is a trust failure (exit 2), never a pass. |
| `pip fathom discover [-fathom-bin <path>] [-timeout <dur>]` | `-fathom-bin`, `-timeout` (default `30s`) | One bounded discovery session against jai_fathom's `fathom-mcp-discovery` stdio server; prints its own `tools/list`, never a fabricated list. Read-only: no grants, no writes. |

`-repo` on `pip trust` defaults to the current directory. `pip preset` and
`pip trust` never fabricate state: an absent preset, a failed verify or an
unknown declared adapter is a named error.

## Server surface (`pip serve`)

`pip serve -repo <path>` binds loopback by default (`127.0.0.1:8798`), serves
the built web assets from `-dist` (default `web/dist`) and bridges the browser
and the desktop pet to the loop with the same wiring as `pip -prompt`.

| Route | What it does | Answers |
| --- | --- | --- |
| `GET /` + static assets | the built web app from `-dist` | 200; 503 when the build is missing (naming it); 404 for anything else |
| `POST /api/prompt` | One conversational turn. JSON body `{"prompt":"…","session":"…"}` — the prompt is passed verbatim and continues the session's conversation. Response: `{ok, response, session, exitCode}` plus additive optional `messages` (this turn's entries, `user`/`assistant`/`observation`) and `cards` (this turn's honest turn cards; absent, never null, when nothing was proposed). | 200; 400 malformed/oversized body, empty prompt, invalid session id or busy session; 502 loop failure (including an empty model reply) |
| `GET /api/models` | The live chat-capable model catalogue of the active connector, projected to `{id, type, maxModelLen, ownedBy}` | 200 `{ok, active, models}` — `active` is the effective model id, or `""` when the server default decides; 502 unreadable catalogue |
| `POST /api/model` | `{"model":"<id>"}` — switches the active model, validated against the live catalogue, then persisted atomically in `<session-dir>/model-selection.json` (`{"model":"<id>"}`, a reserved file never listed or loaded as a session record) | 200 `{ok, active}`; 400 empty, unknown or non-chat-capable id; 502 unreadable catalogue |
| `GET /api/transcript?session=<id>` | The session's persisted conversation (`messages` of role `user`/`assistant`/`observation`) plus the additive optional `cards` of the whole session | 200 (a session with no record yet returns `messages: []`); 400 malformed session id |
| `POST /api/stt` | Bridges the STT gadget: a multipart wav capture (field `file`) to the upstream (`-stt-url`, default `http://127.0.0.1:8082`) at `/v1/audio/transcriptions` with model `parakeet-tdt-0.6b-v3` | 200 `{ok, text, exitCode}`; 400 missing or non-wav capture; 502 upstream failure/timeout |
| `POST /api/tts` | Bridges the TTS gadget: `{"text":"…"}` to the upstream (`-tts-url`) at `/v1/audio/speech` with model `Qwen3-TTS-12Hz-0.6B-Base-8bit` | 200 `audio/wav` bytes; 400 empty/missing text; 502 upstream failure, timeout or empty body |
| `GET /api/gadgets` | The repo's faust-declared gadget connectors with honest grant status: an ungranted connector reports `not-granted` and never runs anything; a bare manifest reports none declared (empty list) | 200; 502 when the faust read fails |
| `GET /api/sessions` | Lists the durable session records with additive optional `steps` (`[{"index","command","state"}]`) derived from the persisted cards | 200; 500 when the store cannot be read |
| `POST /api/cancel` | `{"session":"<id>"}` — cancels a running task; the loop stops at the next step boundary or kills the current child | 200; 400 malformed/unknown; 404 unknown session; 409 session already finished |
| `POST /api/sessions/discard` | Deletes a session's record (cancel it first). The live-run check and the delete are one atomic registry section, so a live run's record is never deleted under it | 200; 400; 404; 409 `session still running`; 500 |

- **Request body cap.** Every JSON body on the four mutating routes
  (`/api/prompt`, `/api/cancel`, `/api/sessions/discard`, `/api/model`) is
  capped at 1 MiB (1048576 bytes) with `http.MaxBytesReader`; an oversized
  body answers 400 with `exitCode 1` and changes nothing.
- **Startup validation.** `pip serve` validates its wiring before listening
  and turns any failure into a usage error (exit 1, nothing on stdout): the
  declared provider must answer a conversational turn (`-provider stub` is
  rejected at startup instead of booting and failing every prompt with 502),
  and `PIP_EXEC_SANDBOX` must be valid (unset, `1`, `0` or `off`). A preset
  declaration is validated at startup too (a corrupt or unreadable one exits
  2); its location is re-read at each request boundary, so a preset instanced
  after startup takes effect on the next request.
- **Graceful shutdown.** `SIGINT`/`SIGTERM` request a graceful shutdown bounded
  by a 5 s timeout: in-flight requests get that long, the shared event sink
  closes, the broken-sink report is written to stderr, and the process exits 0.
- **Events.** `PIP_EVENT_LOG=<file>` appends the structured JSON event stream
  (`0600`); `PIP_EVENTS=1` also emits it on stderr. Events carry the run's
  session id and share one emitter with a monotonic sequence across requests.
- **Run registry.** A bounded FIFO window of 64 finished sessions is kept for
  the honest 409 answers; older entries become unknown (404).

## Models and connectors

The provider connector is declared, never baked in: `-provider` (env
`PIP_PROVIDER`) over the default `jai_inference`. An unknown or explicitly
empty declared connector is a usage error.

| Connector | What it is |
| --- | --- |
| `jai_inference` (default) | jai-inference's `omlx-client` CLI: `chat --system <system> --envelope <prompt>` (`--model` when a model is selected), `models --json` for the catalogue. Requires `omlx-client` on PATH. |
| `openai_compat` | Any local OpenAI-compatible HTTP endpoint, stdlib only, no cloud, no credentials, no auth header. `-openai-url` (env `PIP_OPENAI_URL`) is required — resolving the connector without a URL is a usage error (exit 1). The base is accepted with or without a trailing `/v1`: the catalogue is `GET <base>/models` when the base ends in `/v1`, else `GET <base>/v1/models`; chat is always `POST <base>/v1/chat/completions` with body `{"model": …, "messages": […]}` and the reply from `choices[0].message.content`. |
| `stub`, `echo` | Deterministic connectors for tests and transport-free smoke runs. |
| `commands` | The faust wiring's command provider. |

The default local OpenAI-compatible endpoint is the resident Neutrino-2 server
(`-provider openai_compat -openai-url http://127.0.0.1:8010/v1 -model
neutrino-2`).

**Model selection.** The effective model resolves by precedence: `-model` flag
> the persisted `<session-dir>/model-selection.json` > the server default
(empty — nothing is passed, the endpoint decides). The selected id is sent to
the transport as `--model <ID>` on `jai_inference`, or as the chat body's
`model` on `openai_compat`; connectors without a model seam stay inert. A
missing selection file stays silent; a file that exists but cannot be read or
parsed warns on stderr by name (`pip: warning: …`, `pip serve: warning: …`)
and falls back to the default — never to an invented selection.

**Catalogue rules.** Both connectors' catalogues go through the same
chat-capable rule: the explicitly non-chat `model_type` values `embedding`,
`reranker`, `audio_tts` and `audio_stt` are dropped. The read is fail-closed —
an unavailable binary, non-zero exit, empty output, unreachable endpoint,
non-2xx status or malformed document is a named error (502 on the wire, exit 2
on the CLI), never a silent default list.

**Honest empty reply.** An empty model reply is the named failure
`agent.ErrEmptyModelReply` (`chat: model reply was empty: provider "<name>"
returned an empty reply`; on `openai_compat`, `openai_compat: chat: endpoint
returned no content: model reply was empty`) before any assistant turn is
appended: the turn persists as failed with no empty assistant message, the
session stays usable, and the wire answers 502. Persisted history skips
unusable turns (empty role or empty text) when a continued run replays.

## Declared adapter set

Beyond inference, the default wiring declares the
jai_org family and every adapter is replaceable by declaration alone (a
declared name, never a code change in the loop): memory over Rhizoma's public
`rhiz` CLI (`PIP_MEMORY_ADAPTER`, default `rhizoma`) — its retrieved context
(best-effort, `MEMORY_RETRIEVED` reported honestly) is folded into the prompt
before the first model call — and trust/provenance over jai_istari's public
CLI (`PIP_TRUST_ADAPTER`, default `jai_istari`). With the trust adapter
resolved and `PIP_TRUST_MANIFEST` naming a manifest, a run verifies the
working repo before executing any command — fail-closed, with `TRUST_VERIFIED`
reporting ok/error/skipped honestly. A declaration naming an unknown adapter
fails naming that name (exit 1).

## The interface

The web surface is one dark instrument band (gadget rack, state chip, `local`
dot) over a full-width monospace ledger chat, with the whole 3D orb docked as
focal point: a glossy white sphere with a cyan-rimmed visor, glowing eyes and
headphones that breathes, blinks and follows the pointer. The rack carries
STT, TTS mode, the model chip (a panel of the chat-capable models the endpoint
really serves) and any faust-declared connectors.

The ledger is a chat log: user rows, assistant replies with markdown
(headings, emphasis, code, fenced blocks with copy, lists, links) and turn
cards reporting what was proposed and what really came out — `proposed`,
`executed` (exit code, output bounded at 4096 bytes with a visible truncation
marker), `denied` (naming the guard rule) or `failed`. `verified` is true only
when the guard allowed, the command really ran and exited 0 — never for a
proposal, a denial, a failure or an unknown outcome. PIP stays autonomous: no
confirmation gate. A verdict that cannot be judged safely becomes a question
addressed to the owner (never executed, never verified), and a redaction ends
with exactly one honest trailing marker `… [N secret(s) redacted]` whose count
matches the `[REDACTED]` placeholders present, shown as a `N secret(s) redacted`
badge. The typed step ledger types each step
`pending` | `running` | `verified` | `denied` | `failed` — an unexecuted or
unverified step is `pending`, never a pass. The ledger head carries the
presence snapshot (mascot state, provider, active model, current step, with
honest fallbacks). On a send the pet performs the zampa effect: the window
shrinks in ten visible steps to 0.48 scale while the mouth opens wide and the
prompt is swallowed, then restores its exact bounds (reduced motion shows an
honest notice instead).

The design contract is [`design/pip-mascot.md`](design/pip-mascot.md) and the
living 3D direction is
[`design/pip-mascot-3d/01-living-ball.html`](design/pip-mascot-3d/01-living-ball.html).
The gadget rack is a versioned public SDK
([`web/src/rack/SDK.md`](web/src/rack/SDK.md), 1.0.0).

## Configuration

| Flag | Environment variable | Default | Meaning |
| --- | --- | --- | --- |
| `-prompt` | — | — | The prompt for `pip`. |
| `-repo` | — | — | The working repo the loop runs against. |
| `-provider` | `PIP_PROVIDER` | `jai_inference` | The declared provider connector; flag > env > default. |
| `-model` | — | server default (empty) | The model id (`--model` on `jai_inference`, the chat body's `model` on `openai_compat`); precedence: flag > `<session-dir>/model-selection.json` > default. |
| `-openai-url` | `PIP_OPENAI_URL` | — | Base URL of the local OpenAI-compatible endpoint; required for `openai_compat`. |
| `-openai-timeout` | — | `5m0s` | Bounds one `openai_compat` call; must be positive. |
| `-resolver` | — | `faust` | Contract resolver: `faust` (production) or `stub` (reads `TASK.md`). |
| `-faust-bin` | `PIP_FAUST_BIN` | PATH `jai_faust` | The `jai_faust` binary. |
| `-preset` | `PIP_PRESET_FILE` | `tmp/pip-preset.json` (cwd-relative, gitignored) | The machine-scoped preset file; flag > env > default. |
| `-session-dir` (serve only) | `PIP_SESSION_DIR` | serve: `tmp/pip-sessions` (gitignored); run/resume: unset (store off) | The durable session state directory. `pip serve` persists by default (`-session-dir` > env > default); `pip -prompt` and `pip resume` write records only when `PIP_SESSION_DIR` is declared. |
| `-addr` | — | `127.0.0.1:8798` | `pip serve` listen address (loopback only). |
| `-dist` | — | `web/dist` | The built web assets `pip serve` serves. |
| `-stt-url` | — | `http://127.0.0.1:8082` | The host's omlx STT upstream for `POST /api/stt`. |
| `-tts-url` | — | `http://127.0.0.1:8082` | The host's omlx TTS upstream for `POST /api/tts`. |
| `-stt-timeout` | — | `3m0s` | Bounds one STT upstream call (covers cold local model loads); must be positive. |
| `-tts-timeout` | — | `5m0s` | Bounds one TTS upstream call (covers cold local model loads/swaps); must be positive. |
| `-fathom-bin` | `PIP_FATHOM_BIN` | PATH `fathom-mcp-discovery` | The jai_fathom discovery binary. |
| `-timeout` | — | `30s` | The `pip fathom discover` session bound (spawn, handshake, `tools/list`); must be positive. |
| `-out` / `--manifest` / `-name` / `-reply-language` / `-address` / `-notes` / `--force` | — | — | `pip trust` and `pip preset` subcommand flags (see CLI surface). |
| — | `PIP_MEMORY_ADAPTER` | `rhizoma` | The declared memory adapter. |
| — | `PIP_TRUST_ADAPTER` | `jai_istari` | The declared trust adapter. |
| — | `PIP_TRUST_MANIFEST` | unset | The manifest the loop verifies the working repo against before executing any command; unset is an honest skipped `TRUST_VERIFIED`. |
| — | `PIP_ISTARI_ROOT` | — | The jai_istari repo root (`PYTHONPATH` for `python3 -m istari.saruman`). |
| — | `PIP_EXEC_SANDBOX` | unset (sandbox on) | `1`/unset: the `jai-sandbox exec` boundary; `0`/`off`: explicit opt-out to the local shell; any other value is a named configuration error (exit 1). |
| — | `PIP_SANDBOX_BIN` | PATH `jai-sandbox` | The `jai-sandbox` binary (resolution: bin option > env > PATH; the retired MCP names are not resolved). |
| — | `JAI_SANDBOX_MOUNT_ROOTS` | unset | The owner's root allowlist for the read-only repo mount (`--mount <repo>:/work:ro`); a denied or unset mount names the variable. |
| — | `PIP_SANDBOX_IMAGE` | unset (guest default alpine) | Owner-declared sandbox image, validated and never fabricated (e.g. `golang:1.27` provides go/gofmt/git in the guest; unset keeps alpine, whose toolchain commands fail honestly 127). |
| — | `PIP_EVENT_LOG` | unset | Appends the structured JSON event stream to a file (created `0600`); every line is redacted before it is marshalled. |
| — | `PIP_EVENTS` | unset | `1` also emits the event stream on stderr. |
| — | `PIP_SERVE_URL` | `http://127.0.0.1:8798` | The serve base URL the desktop pet's prompt, transcript and model bridges call; an unusable value falls back to the default. |
| — | `FAUST_STATE_DIR` | — | Consumed by `jai_faust` itself, never by PIP. |

## Local installation and packaging

Nothing is ever published by these scripts: they build from the tree into a
path you name.

```sh
scripts/package.sh <output-path> [--force]   # single static CLI artifact (CGO_ENABLED=0, -trimpath, -s -w)
scripts/package-pet.sh [--force]             # packaged desktop pet at web/release/pip-pet/ (gitignored)
<output-path> serve -repo <path>             # start the server the pet talks to
<pet-dir>/pip-pet                            # launch the packaged pet (needs pip serve listening)
```

`scripts/package.sh` builds `./cmd/pip` and prints the artifact's sha256; it
needs only the Go toolchain and a sha256 utility (`shasum`, `sha256sum` or
`openssl`). Both scripts refuse to overwrite an existing output unless
`--force` is given.

`scripts/package-pet.sh` (or `cd web && npm run electron:package`) requires
node + npm, the Go toolchain, a sha256 utility and an Electron distribution
already installed in `web/node_modules` — it never installs, downloads or
needs the network, and a missing prerequisite fails honestly naming it. It
stages its output atomically (a failed build leaves any previous output intact
and no partial output in place) and serializes the final move with an atomic
lock, so two concurrent invocations cannot both succeed. The packaged tree is:

| Path | Contents |
| --- | --- |
| `app/` | The packaged Electron app: `main.cjs`, `preload.cjs` and a `package.json` with `main`. |
| `dist/` | The built web app (`npm run build`), sibling of `app/`; every root-relative asset reference in the entry HTML and dist CSS is rewritten to relative so it loads over `file://`. |
| `electron/` | The Electron runtime copied from the already-installed `web/node_modules/electron`. |
| `bin/pip` | The static CLI (same shape as `scripts/package.sh`). |
| `pip-pet` | The launcher: runs the bundled Electron runtime against `app/`. |

Copy the packaged tree anywhere and run its `pip-pet`; the renderer cannot POST
over `file://`, so the Electron main process routes the pet's prompt to
`PIP_SERVE_URL` (default `http://127.0.0.1:8798`) and reports an honest
offline error naming the URL and that `pip serve` is not running when nothing
listens. The pet rests on transparent pixels; pause on its body for 180 ms to
reveal the controls, or click the visor to write.

Local install is a local, environment-side step: refresh an existing artifact
with `--force` and nothing is published.

## Tests

```sh
go test ./...
go test -race ./...
cd web && npm test
npm run typecheck
npm run build
npm run test:pet     # offline Electron pixel/geometry probe on an isolated profile
```

Opt-in live probes skip by default: `PIP_AUDIO_LIVE=1` runs a real STT/TTS
round-trip through the voice bridge against the local omlx upstream,
`PIP_PROVIDER_LIVE=1` proves an instanced preset reaches the real transport
prompt, and `PIP_RHIZ_BIN` pins the installed `rhiz` binary for the memory
adapter's live envelope probe.

The real agentic loop's validated result artifacts are committed under
[`e2e-results/`](e2e-results/README.md) — run status, a guard verdict
preceding every executed command, the answering model identity captured from
the provider reply envelope, and the post-run working-tree snapshots. The
harness that generates them is local-only scaffolding and never enters the
repo.

## Isolation and license

**Isolation statement.** The CLI artifact installs nothing into the host and
keeps no hidden host state — not necessarily installed, it runs from anywhere
over any repo's faust contract. Its complete configuration surface is the
configuration table above. The only writes are the proposed `jai_faust.yml`
manifest in the target repo (the `config` subcommand, only when absent), grant
proposals made through `jai_faust grant --propose` (propose-only; PIP never
grants), and the declared state files (session records, event log, model
selection, preset) under the paths you declare. A hermetic test proves it: the
packaged binary runs from an arbitrary directory against a fixture repo with an
empty PATH and only `-faust-bin`, exits 0, and writes nothing outside the
fixture repo. The packaged pet carries the same static CLI at `bin/pip` and
keeps the same statement.

**Audit trail and redaction.** What PIP records never carries credentials, and
a redaction is visible, never silent. A deterministic pass rewrites
`Bearer <token>`, `sk-…`/`sk_live_…` keys, `ghp_`/`gho_`/`github_pat_`
tokens, `AKIA…` AWS keys, `KEY=`/`PASSWORD=`/`TOKEN=`/`SECRET=`/`API_KEY=`
assignments (the key kept) and PEM private-key blocks to `[REDACTED]`, ending
a redacted string with `… [N secret(s) redacted]`; non-secret text stays
byte-identical. It applies to the event-log lines, the whole persisted session
record (repo, prompt, provider, status, plan, results, every stored message
copy and every card string — the session id excepted because it names the
record file) and every wire surface; the live model history keeps its text,
and resume replays the stored redacted copy.

**Trust boundary.** faust decides (PDP): `guard --stage pre-tool` serves one
deterministic verdict per command line and a deny blocks execution — a
decision gate, not a sandbox. `jai_sandbox` executes the isolated command:
every allowed command line runs as one isolated exec through the
`jai-sandbox exec` CLI, deny-by-default egress, never through the local shell
and never with `--allow`. PIP orchestrates (PEP) and enforces the decision. An
unresolvable sandbox binary with the sandbox on fails with a named error
before any command runs; with the sandbox on, point PIP only at trusted
repositories, because the guard's allow verdict is the owner's trust statement
about what may run.

**License.** Apache 2.0-NC — see [`LICENSE.md`](LICENSE.md)
(`SPDX-License-Identifier: LicenseRef-Apache-2.0-NC`, Copyright (c) 2026
Javi3Code).

## Built on

PIP is built on pinned base versions; the pins live in code as the
`FaustVersion`, `RhizomaVersion`, `IstariVersion`, `SandboxVersion` and
`InferenceVersion` constants in `internal/version/version.go`, guarded by a
test that fails on drift, and the single source of truth for the pins and
their upgrade policy is [`docs/versions-policy.md`](docs/versions-policy.md).

| Base | Pinned version | How PIP consumes it |
| --- | --- | --- |
| jai_faust | `v2.1.5` | A separate binary: contract reads through the public interfaces (`faust/v1` envelopes, exit codes 0-5, `guard --stage pre-tool` verdicts). PIP never modifies, patches or forks faust. |
| Rhizoma | `v2.5.0` | The memory adapter consumes only its public `rhiz` CLI (`rhiz search`, `rhiz context`), never internal modules. |
| jai_istari | `v1.4.0` | A stdlib-only Python package with no binary: the trust adapter consumes only its public CLI (`python3 -m istari.saruman sbom` / `verify`). |
| jai_sandbox | commit `a723904` | Pre-tag (no remote); only the `jai-sandbox` CLI remains (`exec`, one JSON result on stdout, exit 0/1/2, deny-by-default egress). |
| jai-inference (`omlx-client`) | `v0.4.0` | The default provider adapter consumes only its public `omlx-client` CLI (`chat --envelope`, `models --json`); the STT/TTS/chat loopback forwarder default `127.0.0.1:8082` is `omlx-client serve`'s default port. |
