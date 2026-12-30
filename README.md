# jai_pip — PIP

PIP is a deployable mascot mini-agent that lives over any repository on the
`jai_faust` contract. Internally it is an agent whose harness is faust-based,
with expertise in configuring faust itself: it reads a repository's contract
through `jai_faust`'s public interfaces, judges every command line it is about
to run through `jai_faust guard`, and helps owners configure that contract.

Stack: Go (the agent loop and the `pip` CLI), the `jai_faust` contract, a
React/Three.js 3D mascot web app (`web/`), and a Blender promo film
(`design/pip-promo/`).

## The mascot

A glossy white sphere with a dark glossy visor/faceplate rimmed in thin cyan,
two glowing cyan pill eyes (no pupils) and a small soft pink smile at rest —
clean, smooth, alive. It wears headphones: a dark headband with a cyan light
strip, ear cups with a glowing cyan ring, a boom-mic arm ending in a glyph
capsule with a cyan bar, and two small dark feet. It lives in 3D with physics:
it breathes, blinks, sways and rolls with inertia and a damped settle. Pressing
the visor opens the mouth wide — a dark cavity with a cyan rim — while the
prompt row in the ledger chat (sparkle icon, "Escribe tu prompt..."
placeholder, send arrow) takes the text, and the conversation is rendered as
a chat log — user rows, assistant replies with markdown (headings, emphasis,
inline code, fenced code blocks with language and a copy control, lists,
links), tool proposals, guard verdicts and sandbox observations as structured
log rows, honest turn cards, the typed step ledger and the ledger-head
presence snapshot, and inline errors; the log scrolls on its own and follows
the newest message.

Since wave 2 (commits `e6f5935`, `b43bf65`; `odd/tasks/pip-visual-fusion.md`)
the web surface is the 02 + 03 visual fusion: a dark instrument band on top
(the whole 3D orb docked as the focal point, with the gadget rack and the
model chip) and a full-width monospace ledger chat below;
the orb is circled by a dashed orbit ring and the model panel opens as a
radial spoke from the orb. In the 520×480 desktop pet the orb is docked
top-left below the band, the model panel docks right of it and the ledger
docks full-width at the bottom; in a wide browser viewport the band and model
panel sit in the left rail, the ledger in the right rail and the orb is
centred between them (a narrow browser viewport stacks them). The pure
geometry module `web/src/surface/layout.ts` (`surfaceLayout` / `mascotFormBox`)
docks band, panel and ledger so the orb's clear box never intersects them,
and the pure pointer helper `web/src/mascot/pointer.ts` (`pointerNdc`) maps
pointer coordinates through the canvas bounding rect so the docked ball's
hit-testing and pointer-following stay accurate. The gadget rack still mounts
an STT gadget (its affordance is a HUD callout pill with a waveform and a
leader line), a TTS mode (speak responses), the model selector gadget (a rack
pill labelled with the active model id — or `default` when the server default
decides — that opens a panel listing the chat-capable models the local
endpoint really serves, marks the active one and lets the owner switch it;
the choice is validated against the live catalogue, persisted in
`<session-dir>/model-selection.json` and passed to the transport as `--model
<ID>`) and extensible slots for gadgets to come. Its surface is only PIP's
own elements — the mascot, the instrument band with its gadget rack, the
ledger chat and the radial model panel; no browser chrome, no title bar, no
external page. The full visual and interaction contract is
[`design/pip-mascot.md`](design/pip-mascot.md), the wave-2 direction comes
from [`design/pip-chat-surface/`](design/pip-chat-surface/) and the living 3D
design direction is
[`design/pip-mascot-3d/01-living-ball.html`](design/pip-mascot-3d/01-living-ball.html).

Since wave 4 (commits `f761bc7`, `b3dc909`; `odd/tasks/pip-mascot-polish.md`)
the surface carries a real type system pinned to a pure contract.
`web/src/surface/typography.ts` (no DOM, no React, no side effects) is the
single source of truth: a six-step size scale `TYPE_SCALE` (micro 9.5 px,
label 10.5, body 12, emphasis 13, title 15, display 19), six named roles
`TYPE_ROLES` (display, body, label, mono, meta, code — each with its scale
token, family, weight, leading and tracking) and the three font stacks
`TYPOGRAPHY` (system display cut, system UI sans, true monospace), exposed
as the `--pip-font-*`, `--pip-leading-*` and `--pip-tracking-*` CSS custom
properties in `web/src/index.css` through `cssTokenValues()`. The unit test
`web/src/surface/typography.test.ts` pins the `:root` tokens against the
module verbatim so the surface cannot drift back to ad-hoc sizes. The
instrument band, pills, model panel and ledger are refined with the radius
and spacing tokens and inset-only elevation — `--pip-shadow-panel`,
`--pip-shadow-glow`, `--pip-shadow-pill`, `--pip-shadow-pill-hover` and
`--pip-shadow-inset-ring` are inner strokes and highlights only, with no
outer glow or shadow that could bleed over the mascot's pixels — and the
line iconography is unified to one stroke weight (1.8,
`stroke="currentColor"`, round caps, `fill="none"`).
The mascot gained material and lighting polish tuned from `MATERIALS` in
`web/src/mascot/contract.ts`: a soft studio environment (`RoomEnvironment`
image-based lighting in `web/src/mascot/Stage.tsx`, muted by
`environmentIntensity`), a clearcoat shell for the body and visor, and a
soft additive eye bloom limited to the two eyes (a sprite inside each eye
group, never a halo on another part). The ledger head states what the agent
is doing: the `.prompt-head-state` chip carries the same named
`data-mascot-state` the mascot announces, beside the `local` live dot.

**The zampa effect (wave 4, S2).** When PIP sends a prompt the pet window
itself shrinks in 10 small visible monotonic steps (`ZAMPA.steps`, 0.7 s) to
a 0.48 scale (`ZAMPA.minScale`) anchored on the ball, while the mouth opens
exaggeratedly wide (`ZAMPA.mouthOpenWide` = 3.6) and the prompt ledger is
drawn into the mouth and swallowed; the window then restores to its exact
pre-effect bounds. The pure state machine is `web/src/mascot/zampa.ts`
(`createZampaState`, `startZampa`, `stepZampa`, `zampaPose`; phases `idle` |
`shrink` | `swallow` | `restore` | `notice` | `done`), with the pure
position helpers `zampaBallCentre`, `zampaBallShift`, `zampaMouthPoint` and
`zampaAnchor`; `web/src/App.tsx` steps it every animation frame and drives
the DOM imperatively (`data-zampa-*` markers and the `--zampa-front`,
`--zampa-dx`, `--zampa-dy`, `--zampa-swallow` custom properties) so the
60 fps pose never re-renders the canvas. In the desktop pet window the
shrink goes through the validated Electron resize channel:
`web/electron/petResize.cjs` (`validateResizePayload`,
`createResizeController`, `boundsFor`) accepts only `{phase:'begin'}`,
`{phase:'step', scale}` and `{phase:'end', anchor?}` payloads, refuses a
second effect while one is active, keeps the anchor fixed on the desktop
and adopts any user move or resize mid-effect as the new restore target;
`main.cjs` wires it to the `pet:resize` IPC handler and `preload.cjs`
exposes it to the page as `pipPet.resize`. The window shrinks about its own
centre while the stage, pinned to the base viewport, drifts the ball toward
the window centre (`zampaBallShift`, monotonic, full centring at the small
final size) so the whole mascot clear box stays inside the window at every
step and is never clipped by an edge. The browser stage has no bridge and
runs the same effect as a CSS `scale()` transform anchored on the ball
centre. With `prefers-reduced-motion` there is no resize and no scale
motion: the machine enters `notice` for `ZAMPA.reducedNoticeSeconds` and the
surface shows the brief honest `.zampa-notice` («Zampa — el prompt se traga
sin animación»).

**Honest turn cards, plan step ledger and presence snapshot (wave 6, commits
`a116078`, `75e1444`; `odd/tasks/pip-flow-cards.md`).** The chat shows, as
structured cards, what was proposed and what really came out: the command,
the guard verdict, the sandbox observation, the exit code and the output.
**PIP stays autonomous — no confirmation gate** (owner decision «Seguir
autónomo, con tarjeta informativa»): the guard and the sandbox keep judging
every command line, and the card merely reports honestly what was proposed
and what came out. Cards are derived from the agent's real steps, never
parsed from the prose of the messages. Each card has a `phase` of `proposed`
(proposed, not executed), `executed` (the guard allowed and the command
really ran), `denied` (the guard denied; `reason` names the rule) or `failed`
(ran and exited non-zero, or the sandbox failed; `exitCode` is set when
known); `verified` is true ONLY when the guard allowed, the command really
ran and exited 0 — never for a proposal, a denial, a failure or an unknown
outcome. `output` is bounded at 4096 bytes (`MaxCardOutputBytes`): a longer
output is cut with a visible marker naming the real total
(`… [output truncated: N bytes total]`), never silently. The typed plan
ledger renders the active session's steps with their honest states
`pending` | `running` | `verified` | `denied` | `failed` — an unexecuted or
unverified step is `pending`, never shown as a pass. The ledger head carries
the state-bound presence snapshot (`web/src/surface/presence.ts`): the
mascot state, the active provider, the active model and the current real
step from the active session's steps, with honest fallbacks (`unknown`
provider, `default` model, `no steps`) when the state is missing.

**Audit trail and redaction; ask, don't guess (wave 7, commits `256ec53`,
`69d8ebe`; record-wide and wire redaction fixes `a084446`, `ba9fce3`;
`odd/tasks/pip-audit-ask.md`).** What PIP records about what it did never
carries credentials, and a redaction is visible, never silent.
The pure, deterministic pass `internal/redact` (`Redact`) rewrites these
credential shapes to `[REDACTED]`: `Bearer <token>` (the scheme word is
kept), `sk-…`/`sk_live_…` style keys, `ghp_`/`gho_`/`github_pat_` tokens,
`AKIA…` AWS access keys, `KEY=value` / `PASSWORD=value` / `TOKEN=value` /
`SECRET=value` / `API_KEY=value` assignments (the key is kept, only the
value is redacted) and PEM private-key blocks (`-----BEGIN … PRIVATE KEY-----`
… `-----END … PRIVATE KEY-----`, the whole block as one secret). Non-secret
text is returned byte-identical — no rewrite, no marker; when at least one
secret was redacted the redacted text ends with the visible marker
`… [N secret(s) redacted]` naming the honest count. It is applied to every
persisted, emitted and wire surface that renders a string:

- the event-log lines of `PIP_EVENT_LOG` (whose file is created `0600`);
- the whole persisted session record on disk (`redactRecord` in
  `internal/session/session.go`, applied on `Save`): `repo`, `prompt`,
  `provider`, `status`, every `plan` and `results` entry, every stored
  `messages` copy of every role (`user`, `assistant`, `observation`) and
  every card string (`command`, `phase`, `output`, `reason`, `question`) —
  `SessionID` stays verbatim because it names the record file;
- the card strings (`command`, `output`, `reason`, `question`) when the card
  is built (`buildTurnCard`), so both the live report card and the stored
  card carry the redaction;
- every wire surface: the `POST /api/prompt` `response` answer, its additive
  `messages` entries and its cards; the `GET /api/transcript` messages (the
  stored redacted record copy) and cards; and the `GET /api/sessions` entries
  and step commands.

What stays live is the in-memory conversation used as model history: the
model calls keep the real text — the model needs the real observation — and
are never rewritten. On resume/continuation the stored, redacted and marked
copy is what replays.

**Ask, don't guess.** When a proposed command's guard verdict cannot be
judged safely — a fail-closed / unjudgeable rule (`unjudgeable_*`,
`fail_closed`) or a verdict the pipeline could not classify (a deny with no
named rule, or a decision that is neither allow nor deny) — the card is
`phase:"denied"`, `verified:false` with the additive optional
`uncertain:true` and a `question` naming what the owner can do (reformulate
the command or run it themselves). An uncertain proposal is never executed
and never verified. A plain named-rule denial stays `uncertain:false` with
no `question`. The web renders an uncertain card as a question card
addressed to the owner (`question for owner · not executed`,
`data-card-uncertain="true"`, `data-role="question"`) and renders the
server's redaction marker as a badge (`data-role="redaction-badge"`, text
`N secret(s) redacted`); the text itself is never rewritten client-side.
Existing cards keep their look. **PIP stays autonomous — no confirmation
gate**: a question card asks the owner, it does not block a run or execute
anything; the guard and the sandbox keep judging every command line.

## Connection to jai_faust

PIP is a **consumer**. `jai_faust` is a separate repository and binary; PIP
reads its contract only through the public interfaces (`show`/`session`/`plan`
with `--json`, `show --task`, `guard --stage pre-tool`, `grant --propose`) and
never modifies, patches or forks faust. Per `jai_faust` SPEC §13.2, faust
ships no model-calling runtime: a consumer that wants model execution brings
its own harness and provider — that is PIP.

## Trust boundary

The execution path is split across three components, and each role is
strictly its own:

- **faust decides (PDP).** `guard --stage pre-tool` serves one deterministic
  verdict per command line and a deny blocks execution. The guard is a
  decision gate, **not a sandbox**: it judges what may run; it does not cage
  what runs.
- **jai_sandbox executes the isolated command.** Isolated execution is the
  **default**: every command line the guard allows runs as one isolated exec
  through the jai_sandbox CLI boundary (`jai-sandbox exec [--timeout-ms N]
  -- <argv...>`, one JSON result document on stdout: exit 0 carries the
  `{exitCode, signal, stdout, stderr}` result — a non-zero guest exit is
  data; exit 1 is a named denial `{isError, denied}`; exit 2 usage) — never
  through the local shell. Egress is deny-by-default: PIP never passes
  `--allow` or any egress policy. The CLI binary resolves Bin →
  `PIP_SANDBOX_BIN` → PATH `jai-sandbox`; the retired MCP stdio surface's
  names are deliberately not resolved. With the sandbox on and no
  resolvable binary, PIP fails with a named error (stating the retired seam
  and the owner action) before any command runs — it never executes a
  command unsandboxed as a fallback.
- **PIP orchestrates (PEP).** The mini loop resolves the contract, passes
  every command line through the guard gate first, dispatches the allowed
  command to the sandbox executor, and reports the outcome honestly. PIP
  enforces the decision; it never substitutes for the guard and never
  bypasses the sandbox.

Declared attributes are honored across the boundary (commits `63f8704`,
`dc7d8f0`): a declared cwd is resolved inside the repo root with the same
containment as the shell executor (`ErrCwdEscapesRepo` before any spawn,
symlink parity) and mapped into the guest under `/work`, and declared env
vars are exported inside the guest shell with POSIX single-quote escaping
and validated keys. The repo root is mounted read-only via
`--mount <repo>:/work:ro`, which requires the owner's `JAI_SANDBOX_MOUNT_ROOTS`
allowlist — an unset or denied mount surfaces the CLI denial naming that
variable; `--env` and `--workdir` cannot combine with the mount. Commands
without attributes keep the previous argv byte-identically, and a relative
repo path (`pip -repo .`) is resolved to its absolute real path before the
mount. The guest defaults to alpine and carries no Go/Git toolchain, so
with no image declared, toolchain commands fail honestly with exit 127 and
guest stderr (e.g. `sh: gofmt: not found`). The owner can close that gap by
declaring a sandbox image: env `PIP_SANDBOX_IMAGE` (commit `60c4ebd`) is
validated, never fabricated, and passed to the guest on both the plain and
declared-attrs paths — e.g. `golang:1.27` provides go/gofmt/git inside the
guest (`golang:1.27-alpine` has go/gofmt but no git); an invalid
declaration fails closed pre-spawn with no spawn, the first image pull may
take time, and an unknown image fails at the CLI. The fix stays in PIP's
adapters (`internal/faust`, `internal/trust`, `internal/sandboxmcp`) —
nothing was pushed into jai_faust, jai_istari or jai_sandbox, whose
image/toolchain provisioning remains an owner-side choice there. Never
`--allow`; the read-only mount, guard-before-execution and
`PIP_EXEC_SANDBOX` opt-out are unchanged.

The owner opts out of the default sandbox **explicitly**: `PIP_EXEC_SANDBOX=0`
(or `off`) runs the guarded command through the local shell after the guard;
unset or `1` keeps the sandbox on. Any other value is a named configuration
error (usage error, exit 1) — PIP never guesses and never falls back
silently.

Even with the sandbox on, PIP must therefore only be pointed at **trusted
repositories**: repos whose contract and declared commands you trust — the
sandbox isolates execution, but the guard's allow verdict remains the owner's
trust statement about what may run, and the declared commands are what the
sandbox executes. Pointing PIP at an untrusted repo is an owner decision the
gate cannot undo.

## Built on

PIP is built on pinned base versions:

| Base | Pinned version | How PIP consumes it |
| --- | --- | --- |
| jai_faust | `v2.1.5` | a separate binary; PIP reads its contract only through the public interfaces (`faust/v1` envelopes, exit codes 0-5, `guard --stage pre-tool` verdicts) — the v2.1.3–v2.1.5 delta on those surfaces is additive or faust-side only (profiles faces PIP does not invoke; the /v2 module path move and `faust.lock` are faust-side) |
| Rhizoma | `v2.5.0` | a separate CLI (`rhiz`, built from the Rust workspace `rhizoma-cli` since v2.x); the default memory adapter consumes only its public CLI surface (`rhiz search`, `rhiz context`), never its internal modules — the pin is the version that surface was verified against; the exit-code contract (0/1/2) and the search/context flags and envelopes are unchanged since `v2.1.0` |
| jai_istari | `v1.4.0` | a stdlib-only Python package with no binary; the default trust adapter consumes only its public CLI surface (`python3 -m istari.saruman sbom` / `verify`), never its Python modules — the pin is the version that surface was verified against (the latest tag equals the pin; the `sbom`/`verify` commands and the `istari.saruman.sbom/v1` manifest schema are unchanged since `v1.3.0`, the v1.4.0 delta on `istari.saruman` being the additive `resolved-sbom` subcommand) |
| jai_sandbox | commit `a723904` | pre-tag (no remote); at this commit jai_sandbox retired its MCP stdio surface by user decision — only the `jai-sandbox` CLI remains (`cmd/jai-sandbox`) — and PIP's isolated-exec seam is adapted to that CLI surface (`jai-sandbox exec`, commit `8156374`): deny-by-default egress, the retired MCP names are not resolved, and an absent binary fails honestly with a named error stating the retired seam and the owner action — never a fake success; the pin records the locally installed/checked-out state |
| jai-inference (`omlx-client`) | `v0.4.0` | a separate CLI (`omlx-client`); the default provider adapter consumes only its public CLI surface (`chat --envelope`), and the STT/TTS/chat loopback forwarder default `127.0.0.1:8082` is `omlx-client serve`'s default port — the pin is the version that surface was verified against; `v0.4.0` is the latest release tag (the local checkout carries untagged commits past it; the pin stays the tag) |

The pins live in code as the `FaustVersion`, `RhizomaVersion`,
`IstariVersion`, `SandboxVersion` and `InferenceVersion` constants in
`internal/version`, guarded by a test that fails
on drift. A pin is a deliberate request: it is updated only by a future wave
that re-checks the consumption surfaces (faust/v1 envelope, exit codes 0-5,
`guard --stage pre-tool` verdict shape, ACP/connector surface, Rhizoma
adapter, jai_istari CLI surface, jai-inference CLI surface, jai_sandbox CLI
surface) — never silently. The upgrade/readaptation
policy is documented in
[`docs/versions-policy.md`](docs/versions-policy.md) — tracked in the repo,
the single source of truth for the pins.

## Linked products

PIP lives in the `jai_org_tools` family of sibling products; the
[Built on](#built-on) table above pins the versions PIP consumes. This
section maps the family and the synergy, verified against each sibling's
own docs (READMEs/skills). Every entry below is a consumption through the
sibling's public surface only — PIP never modifies, patches or forks any of
them.

| Product | What it is | How PIP links it |
| --- | --- | --- |
| jai_faust | the guard/harness PDP: `guard --stage pre-tool` precedes every executed command; `faust/v1` envelopes on every read; stable exit codes 0-5 | a separate binary; PIP reads its contract only through the public interfaces (pin `v2.1.5`) |
| Rhizoma | local-first memory and retrieval for agents | the default memory backend through the public `rhiz` CLI (`rhiz search` / `rhiz context`), never its internal modules (pin `v2.5.0`) |
| jai_istari | zero-trust defensive-security agent system, stdlib-only Python | consumed via `python3 -m istari.saruman sbom` / `verify` — the trust/provenance adapter (pin `v1.4.0`) |
| jai_sandbox | thin isolated-execution boundary with deny-by-default egress | the `jai-sandbox` CLI `exec` seam runs every guard-allowed command isolated; its MCP stdio surface was retired — the retired names are not resolved and an absent binary is a named error (pin `a723904`) |
| jai-inference | the JAI inference control layer (`omlx-client`) | the declared inference provider via `omlx-client chat --envelope` (pin `v0.4.0`) |
| jai_fathom | the intelligent thinking space: a visual canvas where humans and agents build knowledge together | documentary/contextual linkage plus a declared discovery seam (`pip fathom discover`) — see below |
| jai_community_manager | agentic publishing framework: contract-validated content, published only through a pull request | recorded as a future publish-procedure candidate — not a wiring |

**Fathom linkage (honest status).** jai_fathom is a canvas where an idea
starts messy, develops through conversation with agents and ends as a
designed system; its discipline mirrors PIP's guard gate: agent actions are
proposals with preview and human approval, never silent writes. Its core
ships a frozen 41-tool MCP surface plus a 7-tool discovery surface built
for context-constrained agents, and optional Rhizoma memory tools reusing
the same `rhiz` store PIP already consumes (Node >= 22, pnpm;
Apache-2.0-NC). PIP's linkage to fathom is documentary/contextual
(this section carries it; the repo contract's `linked-products` task route
surfaces the repo context slice on fathom/synergy task phrases) plus one
declared code seam (commit `585452f`): `pip fathom discover` consumes
jai_fathom's discovery MCP surface (`fathom-mcp-discovery`, stdio
JSON-RPC 2.0) through `internal/fathom` — the server's own `tools/list` is
parsed, never hardcoded; binary resolution `-fathom-bin` > `PIP_FATHOM_BIN`
> PATH; an absent binary fails exit 2 with a named `BinaryError` naming the
env var and the owner action. A live check returned the 7 real discovery
tools. The canvas and invoke flows are still not wired into the loop — the
discovery seam is a read-only client role, not a product wiring.

**Community manager.** jai_community_manager gates publication behind a
pull request — agents draft and validate content, but merging the PR is the
publish event, never a direct write. PIP records it as a future
publish-procedure candidate (a `procedures` route for a publish flow), not
a wiring: nothing in this wave publishes anything.

The family is also carried in the repo contract, portably:
`jai_faust.yml`'s `context` section lists this README as a context doc and
declares a `linked-products` task route, so `jai_faust show --task` on a
sibling/fathom/synergy phrase injects the repo's context slice. The faust
link schema accepts only `http(s)://` or `file://` URLs, so the tracked
manifest carries no machine-local links — this section is the canonical,
repo-relative family map. The pins and their re-check policy are above and
in [`docs/versions-policy.md`](docs/versions-policy.md).

## Declared adapter set

PIP's default wiring declares the public jai_org family as its default
adapter set:

| Role | Declared adapter | Backend | Declaration |
| --- | --- | --- | --- |
| inference | `jai_inference` | jai-inference's `omlx-client` CLI | `-provider` / env `PIP_PROVIDER` |
| memory | `rhizoma` | Rhizoma's public `rhiz` CLI (`v2.5.0`, pinned in `internal/version`) | env `PIP_MEMORY_ADAPTER` |
| trust / provenance | `jai_istari` | jai_istari's public CLI (`python3 -m istari.saruman sbom` / `verify`) | env `PIP_TRUST_ADAPTER` |

Every adapter is replaceable by declaration alone — a declared name, never
a code change in the agent loop, which keeps speaking only its interfaces.
A declaration naming an unknown adapter fails naming that name (exit 1, a
usage error). The memory role carries a real transport and feeds the loop:
the declared adapter `rhizoma` consumes Rhizoma only through its
public `rhiz` CLI (`rhiz search` / `rhiz context`), never its internal
modules. Before the first model call the loop retrieves a memory context
bundle for the prompt (`rhiz context --query <the request> --max-tokens
2048`, the documented `agent.MemoryMaxTokens` budget) and folds it into the
provider prompt as a clearly delimited section; `MEMORY_RETRIEVED` reports
the real outcome — ok with the retrieved size, error with the failure
detail, skipped only when memory is not resolved. Retrieval is
best-effort: a failed memory call fails honestly naming the backend and the
missing binary — never a silent fallback to another adapter, never a partial
or invented answer — is reported in the event stream and never fails the
run (an adapter error is never reported as an empty ok). A different memory
backend plugs in by declaration
alone (`PIP_MEMORY_ADAPTER` over a registered adapter), with no change to
the agent loop. The trust role carries the real transport: the declared
adapter `jai_istari` consumes jai_istari only through its public CLI
(`python3 -m istari.saruman sbom` / `verify`, PYTHONPATH from
`PIP_ISTARI_ROOT`), never its Python modules; fail-closed — a verify
mismatch (exit 5) is a trust failure, never a pass, and a missing
`PIP_ISTARI_ROOT`, a missing `python3` or a malformed artifact fails
honestly naming the backend — never a silent fallback, never a fake
success. The trust role feeds the loop too (S4): with the trust adapter
resolved and env `PIP_TRUST_MANIFEST` naming a manifest file, a run calls
the adapter's `Verify(ctx, workspaceDir, manifestPath)` over the working
repo **before executing any command** — fail-closed: a verify mismatch
(`trust.TrustMismatchError`) or any adapter failure stops the run before
the first command and surfaces the named error. `TRUST_VERIFIED` reports
the real outcome — `ok`, `error` with the failure detail, or `skipped`
only when the trust role is not resolved or no manifest is declared, never
a silent verification claim. The inference adapter keeps its existing
behavior: an unavailable `omlx-client` fails the run with exit 2.

### Trust commands

`pip trust` exposes the resolved declared trust adapter through its public
CLI surface:

```sh
pip trust record --out <manifest> [-repo <path>]      # build the provenance manifest
pip trust verify --manifest <manifest> [-repo <path>] # verify a directory against a manifest
```

`record` runs the backend's sbom surface (`python3 -m istari.saruman sbom
<dir> --out <manifest>`, PYTHONPATH from `PIP_ISTARI_ROOT`) — the backend
writes the manifest artifact — and prints the backend's manifest document;
`verify` runs the backend's verify surface and prints its public result
document. `-repo` defaults to the current directory. Adapter errors
surface unchanged: a verify mismatch is a trust failure (exit 2), never a
pass. **PIP never fabricates or grants a manifest.** Exit codes: `0` ok,
`1` usage error (including an unregistered declared adapter), `2` trust
failure (the named adapter error).

### Local model endpoints (Neutrino-2 synergy)

PIP's `jai_inference` provider connector is not tied to omlx: it can point at
another local endpoint behind the same jai-inference boundary, such as the
resident Neutrino-2 endpoint on `127.0.0.1:8010` (`http://127.0.0.1:8010/v1`,
model id `neutrino-2`, OpenAI-compatible). That slot now also has its own
declared connector — `-provider openai_compat` with `-openai-url
http://127.0.0.1:8010/v1` (see [OpenAI-compatible local connector
(`openai_compat`)](#openai-compatible-local-connector-openai_compat)). That
model slot is **substitutable**
behind the same OpenAI-compatible boundary (no code or agent-loop change), and
nothing about the faust guard/sandbox boundaries or the single-OMLX rule
changes: `sh.brew.omlx` on `:8000` and the forwarder `:8082` stay untouched.
Observed host facts (2026-12-29): Neutrino-2 on the Fermion runtime via launchd
agent `sh.jai.fermion-neutrino2` (launcher
`jai_labs/local_llm/scripts/neutrino2/neutrino2-serve.sh`), `--ctx 32k` with
speculative decoding on, tool calling verified, resident RSS ~5.12 GiB. These
host model facts live only in the `jai_labs` registry
(`jai_labs/local_llm/docs/models/registry.md`, row `FermionResearch/Neutrino-2`,
~L87); the routing/coexistence rule is in
`jai_labs/local_llm/.agents/skills/local-models/SKILL.md` — cited here, never
re-invented in this repo.

### OpenAI-compatible local connector (`openai_compat`)

The declared connector `openai_compat` speaks a local OpenAI-compatible HTTP
endpoint directly (`odd/tasks/pip-openai-compat.md`, S1–S2): no cloud, no
credentials, no auth header — Go standard library only.
It is the local endpoint in the model selector.

Flags (accepted by `pip`, `pip serve` and `pip resume`, and documented in
each command's help text):

- `-openai-url <url>` (env `PIP_OPENAI_URL`) — base URL of the local endpoint.
  Required for the connector: resolving `openai_compat` without a URL fails
  closed as a usage error (exit 1) naming the connector and
  `-openai-url` / `PIP_OPENAI_URL`.
- `-openai-timeout <dur>` — bounds one call (default `5m0s`, a generous bound
  covering cold local model loads); must be positive, a non-positive value is
  a usage error (exit 1).

Behavior:

- **URL normalization.** The base is accepted with or without a trailing
  `/v1`. The catalogue is `GET <base>/models` when the base ends in `/v1`,
  else `GET <base>/v1/models`; chat is always `POST
  <base>/v1/chat/completions`.
- **Catalogue.** The OpenAI-style `{"data":[{"id":…}]}` document is
  projected to `{id, type, maxModelLen, ownedBy}` and filtered with the same
  chat-capable rule the `jai_inference` catalogue uses — the explicitly
  non-chat `model_type` values `embedding`, `reranker`, `audio_tts` and
  `audio_stt` are dropped. Fail-closed: an unreachable/non-2xx endpoint,
  empty output or a malformed document is a named error, never a silent
  default list.
- **Chat.** One non-streaming request with body `{"model": <selected or
  default>, "messages": […]}`; the reply text is `choices[0].message.content`.
  An empty content (for example a reasoning-only truncation) is an honest
  failure naming that the endpoint returned no content
  (`openai_compat: chat: endpoint returned no content: model reply was
  empty`), never a silent empty success.
- **Serve.** With `openai_compat` as the active connector, `GET /api/models`
  lists this connector's chat-capable catalogue and `POST /api/model`
  validates a switch against it and persists it; the selected id is sent as
  `model` in the chat body. The connector reports its reply model per call
  (`ObservesModelPerCall`, the wave-3 no-leak seam).
- **Exit codes.** `0` ok, `1` usage error (missing URL, non-positive timeout),
  `2` loop failure (unreachable endpoint, non-2xx status, malformed response,
  empty content).

Concrete local example with the resident Neutrino-2 endpoint:

```sh
./pip -prompt "<text>" -repo <path> -provider openai_compat \
    -openai-url http://127.0.0.1:8010/v1 -model neutrino-2 \
    -resolver faust
# or declare the URL through env: PIP_OPENAI_URL=http://127.0.0.1:8010/v1

./pip serve -repo <path> -provider openai_compat \
    -openai-url http://127.0.0.1:8010/v1 -openai-timeout 5m0s
```

With `openai_compat` active, the model selector reads the catalogue from
`GET http://127.0.0.1:8010/v1/models` (which lists `neutrino-2`) and selecting
it sends it as `model` in the body of `POST
http://127.0.0.1:8010/v1/chat/completions`.

## Implementation status

The core is implemented on `main` (commits through the hardening units):

- **Mini loop + `pip` CLI** (commit `3d1fe57`): the
  provider-agnostic loop — receive a prompt, resolve the repo's contract,
  plan, act, report — with a deterministic stub provider.
- **Version pins** (commit `8427b6e`): base versions pinned in
  `internal/version` with the upgrade/readaptation policy in
  `docs/versions-policy.md`; the current pins are in the [Built on](#built-on)
  table.
- **Faust harness + guard gate** (commit `bb268ee`): contract reads
  (`show --json`, `session --json`, `plan --json`, `show --task`) consuming
  the faust/v1 envelope and honoring exit codes 0-5, and every command line
  judged through `jai_faust guard --stage pre-tool` before execution; a deny
  blocks execution.
- **Declared provider connector seam** (commit `762ad27`): the loop
  speaks only the provider interface; the connector is declared, the provider
  is not baked in.
- **`jai_inference` transport adapter**: the
  default declared connector `jai_inference` resolves to jai-inference's
  `omlx-client` transport (`chat --envelope`, the documented public CLI
  surface); when `omlx-client` is unavailable the run fails honestly with
  exit 2 naming the missing transport — never a silent fallback, never a
  fake success.
- **Config flow**: `pip config -repo
  <path>` — inspect, propose a `jai_faust.yml` iteratively until it
  validates, and walk the owner through the grant boundary propose-only
  (see [Config flow](#config-flow)).
- **Declared adapter set**: the default wiring declares the jai_org family — inference over
  `jai_inference`, memory over Rhizoma (`rhizoma`), trust/provenance over
  `jai_istari` (see [Declared adapter set](#declared-adapter-set)); every
  adapter is replaceable by declaration alone with no change to the agent
  loop, an unknown declared adapter name fails naming that name, and the
  memory and trust transports are wired (the trust transport over
  jai_istari's public CLI, commit `6bed72a`). The trust role feeds the
  loop (S4): with `PIP_TRUST_MANIFEST` naming a manifest, a run verifies
  the working repo before executing any command — fail-closed, with
  `TRUST_VERIFIED` reporting ok/error/skipped honestly — and
  `pip trust record` / `pip trust verify` expose the adapter's
  Record/Verify (never fabricating a manifest).
- **Memory adapter**: memory access through the declared memory adapter — Rhizoma as the
  default backend, consumed only through its public `rhiz` CLI (`rhiz
  search` / `rhiz context`), never its internal modules; a missing `rhiz`
  fails honestly naming the backend and the missing binary, a failed call
  never returns a partial or invented answer, and a different backend
  plugs in by declaration alone (`PIP_MEMORY_ADAPTER`) with no change to
  the agent loop. The loop retrieves context through it before the first
  model call and folds it into the provider prompt — best-effort:
  `MEMORY_RETRIEVED` reports ok/error/skipped honestly and a failed
  retrieval never fails the run.
- **PIP's personality** (commit `0fc8be0`): PIP's identity and voice are
  carried in the agent system prompt (`internal/agent/prompt.go`, the source
  of truth) — the j.Ai personality adapted to PIP: the mascot companion and
  the builder's mirror, answering in the language of the user's message,
  with the loop's disciplines in its own voice (no fake success, no
  auto-grant, never invoking the guard gate itself). It is prepended to
  every inference prompt the `jai_inference` provider builds.
- **Machine preset** (PIP-13, commits `ae817f7`..`eaaea65`): the
  machine-scoped preset at installation level — `pip preset
  show|init|clear`, delivered to the inference prompts as the delimited
  «User reflection» data block, data-only and never authority (see
  [Machine preset (PIP-13)](#machine-preset-pip-13)).
- **Machine preset follow-ups** (commits `2516e98`, `6aab141`..`5328f40`):
  `pip resume` resolves the preset with the same declaration as run/serve,
  the preset store's reads are bounded and the packaging finalize is
  serialized with an atomic lock; the declared preset location is re-read
  at every `pip serve` request boundary (see [Machine preset
  (PIP-13)](#machine-preset-pip-13)).
- **E2E audit wave** (commits `c7fe38a`, `ce5ee65`): the answering model
  identity is captured from the provider reply envelope and recorded in
  every e2e artifact — an absent model is an honest failure, never a
  guessed value — and `pip-e2e-validate` checks it per task artifact plus
  a run-level consistency annotation (see [End-to-end
  results](#end-to-end-results)).
- **Serve memory-context race fix** (commit `db9c520`): the retrieved
  memory context is delivered per call through the request context into
  `Plan` and every `Act` — concurrent `pip serve` runs on one shared
  provider never race on it and never fold one request's context into
  another's prompts; pinned with durable `-race` probes.
- **Config-flow follow-up wave** (commits `c5b88ca`, `c938bc8`): every
  `jai_faust` call in the config flow runs under a bounded per-call
  deadline (60s default, injectable `Options.CallTimeout`); `grant --propose`
  retries at most 3 attempts only on failures the envelope marks retryable
  (no sleep), and the exhaustion error names the owner's direct propose
  command — PIP still never grants; a failed validate iteration rolls back
  the manifest this run wrote (only its own bytes; the rollback is reported
  on stderr, exit 2 unchanged, the violations named), a grant failure after
  the manifest validated keeps the validated manifest and names the owner
  command, and `invalid_purpose` truncates an out-of-range purpose or stops
  honestly naming the real violation instead of burning the iteration
  budget (see [Config flow](#config-flow)).
- **Failure-report provenance** (commit `37b44b3`): failure returns carry
  the provider name and, only where a reply was observed, the model the
  provider actually reported — never guessed, never read from shared
  provider state on pre-call paths; error texts, exit codes, event emission,
  session records and serve envelopes are unchanged.
- **Sibling-synergy refresh wave** (commits `6d789fd`, `8156374`,
  `9607886`): the version pins were re-adapted to the locally installed
  `jai_org_tools` family — jai_faust `v2.1.5`, Rhizoma `v2.5.0`,
  jai_istari `v1.4.0`, jai_sandbox `a723904`, jai-inference `v0.4.0` — with
  every consumption surface re-checked per `docs/versions-policy.md`; the
  sandbox isolated-exec seam was adapted to the current `jai-sandbox` CLI
  (honest fail-closed exit mapping, an absent binary a named `BinaryError`);
  and the linked product family is documented, including the jai_fathom
  context linkage (see [Linked products](#linked-products)).
- **Faust route budget fix** (commit `d6b6586`): the `version-policy` task
  route budgets its real ~7176-token injected docs (300 → 8000) so no
  declared route truncates, and `max_writes_bytes` was raised 10 MiB →
  50 MiB; the real protections and `tooling` are unchanged.
- **Conversational agent turn** (commits `3b4b016`, `08bb2a1`, `a535df8`,
  `0275cd8`, `a30dc83`, branch `feat/agent-turn`): the prompt turn is a
  normal conversational agent turn — the model answers in plain text or
  proposes a command only through the documented form (a line starting
  exactly with `PROPOSE CMD:` followed by one bare command line); only
  that form reaches the executor, through the unchanged harness seam
  (`jai_faust guard --stage pre-tool` + the sandbox executor), and the
  observation goes back to the model until it answers without proposing.
  Conversational text is never executed as a command line, and the loop
  is bounded (`MaxProposalSteps` = 8). The response string is the model's
  answer (the frozen `{ok, response, exitCode}` serve envelope is
  unchanged), the session record carries the conversation additively
  (`messages`) and continues it across turns, and the plan/act turn is
  preserved byte-identical for the paths that use it
  (`odd/tasks/pip-agent-turn.md`, S1–S4).

The current state on `main`: the provider-agnostic mini loop and `pip`
CLI, the declared provider connector, the faust harness and guard gate,
the config flow, deployable isolated packaging, the web mascot product
(slices A–E: the desktop-pet shell, session management, persistent
progression, the meta layer, the agent integration), the mascot's idle
gaze and pointer-following attention (commit `d33d4ec`: pure gaze logic +
wiring, 12 new node tests; not browser-verified visually), the mascot's six
named states with poses and deterministic preview hooks (commits
`2764af8`..`675b6ab`: idle/focused/prompt-open/listening/speaking/error
with per-state poses, open-mouth cavity, error amber + concerned frown,
reduced-motion coverage, sr-only announcements, session-running focused,
eat-orb tint; `?pip-state`/`?pip-reduced-motion`/`?pip-skin`/`?pip-evolution`
preview overrides; node tests 411/411; states rendered and captured via
Electron offscreen screenshots — no claim of manual browser interaction),
the top-professional mascot polish (commits `e0aaa2e`..`13a4a15`: TTS
speech-window mouth articulation, live mic-RMS listening level, responsive
camera framing keeping the whole envelope inside NDC 0.9, exclusive
cavity/smile mouth layering, keyboard-accessible visor with
aria-expanded/aria-controls and Escape focus restore; node tests
437/437; Electron captures at 1280x800 and a 520x480 pet window as visual
evidence),
the wave-2 02 + 03 visual fusion of the pet window and browser stage
(commits `e6f5935`, `b43bf65`: instrument band + ledger-chat composition, whole
orb focal point with orbit ring and radial spoke, pure `surfaceLayout` /
`mascotFormBox` geometry and `pointerNdc` pointer helper, headless
capture/metrics probe), the wave-3 internal audit fixes (commits `ea73219`,
`cb8dd56`: named empty-reply failure and usable persisted history, per-run
event session id and one shared serve emitter closed at shutdown, the `pip
resume -model` flag, corrupt-selection stderr warning, startup
provider/sandbox validation, audio upstream 502s, visible sink failure
counts, per-run observed model, bounded run registry, 1 MiB JSON body caps
and atomic discard), the wave-4 mascot, window and typography polish plus
the zampa eating effect (commits `f761bc7`, `b3dc909`:
`odd/tasks/pip-mascot-polish.md` — the pure `web/src/surface/typography.ts`
contract pinned to the CSS tokens, inset-only elevation and unified stroke
icons, studio-environment / clearcoat / eye-bloom mascot polish, the
agent-state chip in the ledger head, the pure zampa machine
`web/src/mascot/zampa.ts` with the ball-anchored 10-step window shrink to
`0.48` through the validated `pet:resize` channel and its reduced-motion
notice, and the per-step containment capture proof), the wave-6 honest turn
cards, typed plan step ledger and presence snapshot (commits `a116078`,
`75e1444`: additive `cards` on `/api/prompt` and `/api/transcript`, additive
`steps` on `/api/sessions`, honest phases and step states, `verified` only
for a guard-allowed run that exited 0, cards persisted across resume and
restart, and the ledger-head presence snapshot — autonomy stays, no
confirmation gate), the wave-7 audit trail and ask-don't-guess cards
(commits `256ec53`, `69d8ebe`, with record-wide and wire redaction fixes
`a084446`, `ba9fce3`: the pure `internal/redact` pass and its credential
shapes, the visible `… [N secret(s) redacted]` marker, the `0600` event log,
redaction of event lines, the whole persisted session record (repo, prompt,
provider, plan, results, every stored message copy of every role and every
card string, `SessionID` excepted) and the wire response (the `response`
answer, additive `messages` entries and cards) with the live model history
kept and resume replaying the stored redacted copy, the additive
`uncertain`/`question` card fields for fail-closed and unclassifiable
verdicts with plain named-rule denials staying certain, and the web question
card plus redaction badge — autonomy stays, a question card asks the owner,
no confirmation gate), the gadget SDK with
faust-declared connectors, the declared adapter set (inference, memory,
trust) with the trust chain running in the loop and exposed in the CLI
(`pip trust record` / `pip trust verify`), the personality prompt and the
machine preset with its follow-ups, the sibling-family linkage (pins
re-adapted to the locally installed `jai_org_tools` family, the sandbox
seam over the `jai-sandbox` CLI, and the linked-products family with its
declared fathom discovery seam, `pip fathom discover`), the mic capture
honesty guard (commits `0bea0ca`, `8e27291`: a pure-digital-silence capture
is rejected honestly instead of delivered as an empty transcript success;
web suite 448/448), the resume model provenance (commit `0ee6985`: a resumed
run carries the observed model, never guessed) — and the real-loop e2e
harness whose
validated artifacts are committed under `e2e-results/`. The machine
preset, gadget SDK and e2e audit review follow-ups are closed on `main`.
Nothing is published or installed; delivery remains the user's decision.

### Build and run

```sh
go build -o pip ./cmd/pip   # Go 1.27 module, stdlib only; emits ./pip in the current directory
./pip -prompt "<text>" -repo <path> [-provider <connector>] [-model <id>]
    [-openai-url <url>] [-openai-timeout <dur>]
    [-resolver faust|stub] [-faust-bin <path>] [-preset <path>]
./pip resume [-model <id>] [-provider <connector>] [-openai-url <url>]
    [-openai-timeout <dur>] [-resolver faust|stub] [-faust-bin <path>]
    [-preset <path>] <session-id>
```

The prompt turn is a normal conversational agent turn: the model answers
in plain text when no command is needed — the answer is the response the
user reads — and proposes a command only through the documented form: a
line starting exactly with `PROPOSE CMD:` followed by one bare command
line. Only that form reaches the executor: the proposed command runs
through the unchanged harness seam (`jai_faust guard --stage pre-tool` +
the sandbox executor), its observation goes back to the model, and the
loop is bounded (`MaxProposalSteps` = 8) so a model that keeps proposing
cannot spin forever. Conversational text is never executed as a command
line. The plan/act turn is preserved byte-identical for the paths that
use it.

**Empty model reply.** An empty model reply is an honest, named failure
(`agent.ErrEmptyModelReply`: `model reply was empty`, wrapped as `chat: model
reply was empty: provider "<name>" returned an empty reply`) before any
assistant turn is appended: the turn fails, the record is persisted as failed
with no empty assistant message, and the session stays usable for the next
prompt. Persisted history skips unusable turns (empty role or empty text)
when a continued run replays the conversation, so a record written before the
fix does not poison later prompts (`odd/tasks/pip-internals.md` F1).

**Model selection.** `-model <id>` declares the model passed to the
`omlx-client` transport as `--model <ID>` (on `openai_compat` it is the chat
body's `model`). Precedence on `pip`, `pip serve`
and `pip resume`: the `-model` flag > the persisted
`<session-dir>/model-selection.json` > the server default (empty — nothing
is passed, the endpoint decides). A missing selection file stays silent and
degrades to the server default; a file that exists but cannot be read or
parsed warns on stderr by name (`pip: warning: …; falling back to the default
model`, or `pip serve: warning: …`) and falls back to the default — never to
an invented selection; connectors without a model seam stay inert. `pip
resume` accepts the run path's `-resolver`, `-provider`, `-model`, `-faust-bin`
and `-preset` flags (flags precede the session id).

Declared connectors: `jai_inference` (default — jai-inference's
`omlx-client` transport), `openai_compat` (local OpenAI-compatible endpoint:
`-openai-url` / env `PIP_OPENAI_URL`, `-openai-timeout`), `stub`, `echo`,
`commands`. The default connector
requires `omlx-client` on PATH (jai-inference's public CLI); without it the
run fails honestly with exit 2 naming the missing transport — never a silent
fallback. `openai_compat` without a URL is a usage error (exit 1); see
[OpenAI-compatible local connector
(`openai_compat`)](#openai-compatible-local-connector-openai_compat). For a
transport-free smoke run, declare `-provider stub` (or
`echo`) with `-resolver stub`. The full declared adapter set (inference,
memory, trust) is documented under [Declared adapter
set](#declared-adapter-set); the memory and trust roles are declared by env
`PIP_MEMORY_ADAPTER` / `PIP_TRUST_ADAPTER`. Isolated execution is the
default (see [Trust boundary](#trust-boundary)): the owner opts out
explicitly with `PIP_EXEC_SANDBOX=0` (or `off`); an invalid value is a
configuration error. With the trust role resolved and `PIP_TRUST_MANIFEST`
naming a manifest, a run verifies the working repo before executing any
command (fail-closed; see [Declared adapter
set](#declared-adapter-set)). Exit codes: `0` ok, `1` usage error (including an
unknown or explicitly empty declared connector or adapter, or an invalid
`PIP_EXEC_SANDBOX` value), `2` loop failure (including a guard deny, an
unavailable `omlx-client` transport, a trust verification failure, or an
unresolvable jai-sandbox CLI binary with the sandbox on). The faust
wiring resolves the contract through `jai_faust` and gates every command
line through `guard --stage pre-tool`.

**Fathom discovery** (commit `585452f`): the declared discovery seam over
jai_fathom's `fathom-mcp-discovery` MCP surface:

```sh
./pip fathom discover [-fathom-bin <path>] [-timeout <dur>]
```

Binary resolution: `-fathom-bin` > `PIP_FATHOM_BIN` > PATH. Exit codes: `0`
ok (prints the server's own `tools/list`, never hardcoded), `1` usage error,
`2` failure — a named `BinaryError` when the binary is absent, naming
`PIP_FATHOM_BIN` and the owner action, and named protocol/RPC/timeout
errors. No grants, no writes; stdlib only. The canvas and invoke flows are
not wired into the loop (see [Linked products](#linked-products)).

### Serve

`pip serve` is a shipped command, not just a development surface: it
bridges the browser prompt shell to the loop.

```sh
pip serve -repo <path> [-addr <host:port>] [-dist <dir>]
    [-session-dir <dir>] [-stt-url <url>] [-tts-url <url>]
    [-stt-timeout <dur>] [-tts-timeout <dur>] [-model <id>]
    [-openai-url <url>] [-openai-timeout <dur>]
    [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>]
    [-preset <path>]
```

It binds loopback by default (`127.0.0.1:8798`, `-addr`), serves the
built web assets (`-dist`, default `web/dist`; a missing build fails
`GET /` with 503 naming it) and exposes only its routes:

- `POST /api/prompt` — runs the mini loop once per prompt with the same
  wiring as `pip -prompt` (declared connector + resolver) and answers the
  frozen JSON contract `{ok, response, exitCode}` — the response string
  is the model's answer — with the loop's honest error on failure; a
  client-supplied session id is validated at the boundary. The prompt is
  passed verbatim: the session's persisted conversation (its `messages`)
  continues across turns. The success body carries an additive optional
  `messages` field with the messages this turn added (`user`, `assistant`,
  `observation` — the same shape as the transcript entries), and an additive
  optional `cards` field with this turn's honest turn cards
  (`[{"command","phase","verified","exitCode","output","reason"}]`;
  `phase` is `proposed` | `executed` | `denied` | `failed`; `verified` is true
  ONLY when the guard allowed, the command really ran and exited 0; `output`
  is bounded at 4096 bytes with a visible truncation marker and redacted
  before it is stored, ending with the visible `… [N secret(s) redacted]`
  marker when a secret was removed; the `response` answer, additive
  `messages` entries and card strings are redacted the same way on the wire
  (the live model history keeps its text); a card whose guard verdict could not be
  judged safely carries the additive optional `uncertain:true` and
  `question` fields — pointer-omitempty so they are absent (never null) on
  every plain card — and is never executed or verified; `cards` is
  absent — never null — when the turn proposed nothing). An empty model
  reply is the named failure `ErrEmptyModelReply` (`chat: model reply was
  empty: …`), persisted as failed without appending an empty assistant turn
  and answered 502, so the session stays usable; persisted history skips
  unusable turns when a continued conversation is replayed.
- `GET /api/models` — the live chat-capable model catalogue, read through
  `omlx-client models --json` for `jai_inference` or `GET <base>/models`
  (base normalized to end in `/v1`) when `openai_compat` is the active
  connector, and projected to `{id, type, maxModelLen,
  ownedBy}`: the explicitly non-chat `model_type` values `embedding`,
  `reranker`, `audio_tts` and `audio_stt` are dropped. 200
  `{"ok":true,"active":"<id>","models":[…]}` — `active` is the effective
  model id, or `""` when the server default decides. The read is fail-closed:
  an unavailable binary, a non-zero exit, empty output or an unparseable
  document answers 502 `{"ok":false,"error":"…","exitCode":2}` — never a
  silent default list.
- `POST /api/model` `{"model":"<id>"}` — switches the active model,
  validated against the live catalogue and fail-closed: an empty, unknown or
  non-chat-capable id answers 400 `{"ok":false,"error":"…","exitCode":1}`
  and an unreadable catalogue 502 `{"ok":false,"error":"…","exitCode":2}`.
  Only after validation is the choice persisted in
  `<session-dir>/model-selection.json` (`{"model":"<id>"}`, atomic write) and
  wired to the transport; 200 `{"ok":true,"active":"<id>"}`. The effective
  model resolves by precedence: `-model` flag > persisted file > server
  default (empty), and is passed to the transport as
  `omlx-client … chat --model <ID>` (or, with `openai_compat` active, as the
  chat body's `model`). A corrupt or unreadable
  `model-selection.json` warns by name on stderr at serve startup and falls
  back to the default.
- `GET /api/transcript?session=<id>` — renders the session's persisted
  conversation from the durable session record: `{"ok":true,"session":"<id>",
  "messages":[{"role":"user|assistant|observation","text":"…"}]}` on 200. A
  session with no record yet answers 200 with `messages: []`; a malformed
  session id answers 400 `{"ok":false,"error":"…","exitCode":1}`. The
  additive optional `cards` field carries the whole session's honest turn
  cards, persisted in the session record so they survive resume and restart
  (absent — never null — when the session has no cards). The web prompt shell
  renders this transcript (and each turn's additive `messages` and `cards`)
  as the chat log: structured cards for proposals, executions with exit code
  and bounded output, denials naming the guard rule and failures, plus the
  typed step ledger and the ledger-head presence snapshot (mascot state,
  provider, active model, current step). An uncertain card renders as a
  question card addressed to the owner and the server's redaction marker
  renders as a badge; the persisted record is redacted as a whole (repo,
  prompt, provider, plan, results, every stored message copy of every role
  and every card string, `SessionID` excepted) and every wire surface — the
  `POST /api/prompt` response and additive `messages`/cards, the transcript
  messages (the stored redacted copy) and cards, the session entries and
  steps — carries the redacted text, while the live model history keeps its
  text (resume replays the stored redacted copy). PIP stays autonomous — no
  confirmation gate: a question card asks the owner, it does not block or
  execute; the guard and sandbox keep judging.
- `POST /api/stt` / `POST /api/tts` — bridge the STT and TTS gadgets to
  the host's omlx upstream (`-stt-url` / `-tts-url`, default
  `http://127.0.0.1:8082`); honest 400s and 502s, never fake text or
  audio. The voice-bridge timeouts default to 3m STT / 5m TTS
  (`-stt-timeout` / `-tts-timeout`: positive durations, validated, reported
  on the startup line) — generous enough to cover cold local model loads (a
  cold TTS load exceeded the old 60s default and failed with an honest 502);
  the 502 envelope names the URL and the configured duration. STT/TTS
  upstream-request construction failures (multipart/JSON build or
  `http.NewRequestWithContext`) also answer 502 with `exitCode 2`, like every
  other upstream failure, never 500. The web TTS client requires `audio/wav`
  (or `audio/x-wav`, params allowed) on a 200 and rejects JSON/HTML/untyped
  bodies with a named honest error (commits `9cbfb1b`, `9080f85`).
- `GET /api/gadgets` — the faust-declared gadget connectors with honest
  grant status (see [Faust-declared gadget
  connectors](#faust-declared-gadget-connectors)).
- Sessions — `GET /api/sessions` lists the durable session records,
  `POST /api/cancel` cancels a running task by session id and
  `POST /api/sessions/discard` deletes a session's record (cancel it
  first): the live-run check and the delete are atomic under the run-registry
  lock, so a live run's record is never deleted under it and a new run cannot
  register between the check and the delete (a live session answers 409
  naming `session still running`; a stale `running` record with no live run
  discards cleanly). Continuing a session continues its prior conversation —
  the record carries the conversation additively (`messages`), so a follow-up
  prompt continues it instead of folding a text report. Sessions
  persist by default (always-save): the state directory is `-session-dir`,
  over env `PIP_SESSION_DIR`, over the gitignored local default
  `tmp/pip-sessions`; every prompt run writes its record at step
  boundaries and the success response returns the run's session id. Each
  entry gains an additive optional `steps` array
  (`[{"index":1,"command":"…","state":"pending|running|verified|denied|failed"}]`)
  derived from the record's persisted cards: only an executed-and-verified
  card is `verified`, a denial is `denied`, a failure `failed`, and an
  unexecuted or unverified step is `pending` — never a pass (absent — never
  null — when the record has no cards).
  `<session-dir>/model-selection.json` is reserved in the same state
  directory — it is never listed or loaded as a session record. The run
  registry keeps a bounded FIFO window of 64 finished sessions for the honest
  409 `session already finished` cancel answer and evicts older entries (they
  become unknown, 404), so it cannot grow without bound.

**Request body caps.** Every JSON request body on the four mutating routes —
`POST /api/prompt`, `POST /api/cancel`, `POST /api/sessions/discard` and
`POST /api/model` — is size-capped at 1 MiB (1048576 bytes) with
`http.MaxBytesReader`: an oversized body answers 400
`{"ok":false,"error":"…","exitCode":1}` naming the cap and changes
nothing. The cap is documented in the `pip serve` and `pip` help text.

**Startup validation.** `pip serve` constructs the handler with `serve.New`,
which validates the wiring before listening and turns any construction
failure into a usage error (exit 1, nothing on stdout): the declared provider
must implement the `ConversationProvider` seam (`-provider stub` is rejected
at startup instead of booting and failing every prompt with 502), and
`PIP_EXEC_SANDBOX` must be valid (unset/`1`/`0`/`off`; any other value fails
at startup naming `PIP_EXEC_SANDBOX` instead of answering 502 per request).

**Events and broken sinks.** Events written under `PIP_EVENT_LOG=<file>` /
`PIP_EVENTS=1` carry the run's session id — the same id as the durable record
and the `/api/prompt` response `session` field; `pip serve` builds one shared
emitter in `serve.New`, scopes each run to its session id while sharing the
sink and sequence counter (seq never restarts at 1 per request), and closes
the opened sink at shutdown, so there is no per-request file descriptor leak.
A broken event or session sink is counted and ignored during work (it never
fails a run); at process exit (`pip`, `pip resume`) and at serve shutdown,
stderr gets one honest warning per broken sink with its failure count only
when the count is non-zero, and healthy sinks stay silent.

**Audit trail and redaction.** The event log is a local audit trail that
never contains credentials. `PIP_EVENT_LOG=<file>` is created with mode
`0600` (append), and every emitted event line is passed through the pure
redaction pass `internal/redact` before it is marshalled: the session id and
every string value in `data` (recursively, without mutating the caller's
map) have the pinned credential shapes rewritten to `[REDACTED]` — `Bearer
<token>`, `sk-…`/`sk_live_…`, `ghp_`/`gho_`/`github_pat_`, `AKIA…`,
`KEY=`/`PASSWORD=`/`TOKEN=`/`SECRET=`/`API_KEY=` assignments and PEM
private-key blocks — with the visible marker `… [N secret(s) redacted]` on a
redacted string. Non-secret text is byte-identical with no marker. The same
pass redacts the whole persisted session record (`redactRecord` on `Save`:
repo, prompt, provider, status, plan, results, every stored message copy of
every role and every card string, `SessionID` excepted because it names the
record file), the card strings when built (`buildTurnCard`), and every wire
surface — the `POST /api/prompt` `response` answer, additive `messages`
entries and cards, the `GET /api/transcript` messages (the stored redacted
copy) and cards, and the `GET /api/sessions` entries/steps. The live
in-memory conversation and model calls keep their real text; on
resume/continuation the stored redacted, marked copy replays, and nothing is
rewritten client-side.

Opt-in live audio validation: the serve suite's `TestLiveAudioRoundTrip`
runs a real STT/TTS round-trip through the voice bridge against the local
omlx server (`http://127.0.0.1:8082`) with the frozen model names
`parakeet-tdt-0.6b-v3` (STT) and `Qwen3-TTS-12Hz-0.6B-Base-8bit` (TTS):
`POST /api/tts` must answer 200 `audio/wav` (RIFF/WAVE magic), and that
audio is multipart-posted to `/api/stt` for a real transcript. It skips
unless `PIP_AUDIO_LIVE=1` (commit `507c9e3`).

Isolated execution is the default with the faust resolver, and a declared
trust manifest is verified before each prompt run's first command — the
same disciplines as the CLI (see [Trust
boundary](#trust-boundary) and [Build and
run](#build-and-run)). Exit codes: `0` the server is listening, `1` usage
error (including an unknown or empty declared connector or adapter, a
provider that cannot answer a conversational turn, an invalid
`PIP_EXEC_SANDBOX`, or a non-positive/unparseable `-stt-timeout` /
`-tts-timeout`), `2` server failure (the listener could not start or died).

## End-to-end results

The real agentic loop has been run end-to-end over this repository and
its validated result artifacts are committed under
[`e2e-results/`](e2e-results/README.md). The harness itself is local-only
scaffolding — the gitignored `e2e/` Go module — and never enters the
repo; only its results are tracked. The full artifact contract, the
validator's checks and the run history are documented in
[`e2e-results/README.md`](e2e-results/README.md).

Regenerate (prerequisites: the Go toolchain, `omlx-client` on PATH with
the omlx server reachable at `http://127.0.0.1:8082`, and a `jai_faust`
binary resolved through `PIP_FAUST_BIN`):

```sh
cd e2e
PIP_FAUST_BIN=<path to jai_faust> go run ./cmd/pip-e2e-run  # runs the loop, writes the artifacts here
go run ./cmd/pip-e2e-validate | tee ../e2e-results/validation.txt
```

The validator checks each artifact honestly: the run status ok, a guard
verdict preceding every executed command, the expected commands executed
(and nothing outside the expected set), the latency recorded, the
answering model identity present and non-empty in every artifact
(`wiring.model`, captured from the provider reply envelope, never
guessed), and for the gofmt task the recorded `gofmt -l` output empty;
the two git tasks carry the honest post-run working-tree snapshot. The
committed `validation.txt` is its verdict over the committed artifacts:
7 checks passed, 0 failed. The tracked artifacts record portable fields —
the repo-relative events path, the binary identifier (`jai_faust`, never
an absolute machine path) and the repo `.` — and carry no machine-local
absolute paths (commit `ddfaa1d`).

Committed alongside the run artifacts is `e2e-results/voice-live.json`
(schema `pip-voice-live/v1`, commit `515e394`): the observed real
local-model voice round-trip through the voice bridge — cold 82.45s (TTS
52.1s, 65324 wav bytes / STT 30.3s, «Hola, soy Pipe.») and warm 1.10s (TTS
798ms, 96044 bytes / STT 301ms, «Hola. soy Peipe.»), models
`parakeet-tdt-0.6b-v3` and `Qwen3-TTS-12Hz-0.6B-Base-8bit`. No audio bytes
are committed.

## Packaging

PIP ships as a **single static artifact** that runs from anywhere over any
repo's faust contract — isolated, and not necessarily installed:

```sh
scripts/package.sh <output-path> [--force]   # POSIX sh; needs only the Go toolchain
```

The script builds `./cmd/pip` with `CGO_ENABLED=0`, `-trimpath` and stripped
ldflags (`-s -w`), prints the artifact's sha256, and refuses to overwrite an
existing artifact unless `--force` is given.

Run it from any directory, against any repo:

```sh
/path/to/pip -prompt "<text>" -repo <path> [-provider <connector>] [-model <id>] [-openai-url <url>] [-openai-timeout <dur>] [-resolver faust|stub] [-faust-bin <path>]
/path/to/pip config -repo <path> [-faust-bin <path>]
```

Flags and environment (the complete configuration surface): `-prompt`,
`-repo`, `-resolver faust|stub`, `-provider` (env `PIP_PROVIDER`),
`-model` (the model id passed to the `omlx-client` transport as
`--model <ID>` — the chat body's `model` on `openai_compat`; precedence: this flag > the persisted
`<session-dir>/model-selection.json` > the server default),
`-openai-url` (env `PIP_OPENAI_URL`; the local OpenAI-compatible endpoint for
`openai_compat`, required for it) and `-openai-timeout` (default `5m0s`,
positive; bounds one `openai_compat` call),
`-faust-bin` (env `PIP_FAUST_BIN`, then PATH), the machine preset
declaration `-preset` (env `PIP_PRESET_FILE`; see [Machine preset
(PIP-13)](#machine-preset-pip-13)), the declared adapter
set's role declarations `PIP_MEMORY_ADAPTER` / `PIP_TRUST_ADAPTER` (see
[Declared adapter set](#declared-adapter-set)), the trust manifest
declaration `PIP_TRUST_MANIFEST` (the manifest the loop verifies the
working repo against before executing any command; unset means no
manifest — an honest skipped `TRUST_VERIFIED`) and the trust transport's
istari repo root `PIP_ISTARI_ROOT` (see [Trust
commands](#trust-commands)), and the isolated-execution
switch `PIP_EXEC_SANDBOX` (unset or `1`: the jai_sandbox CLI boundary —
the `jai-sandbox exec` seam, the default; `0` or `off`: explicit opt-out to
the local shell; any other value: the named configuration error) with the
sandbox binary resolution env var `PIP_SANDBOX_BIN`, the sandbox mount
allowlist `JAI_SANDBOX_MOUNT_ROOTS` (the owner's root allowlist for the
read-only repo mount; a denied or unset mount names the variable) and the
owner-declared sandbox image `PIP_SANDBOX_IMAGE` (validated, never
fabricated; e.g. `golang:1.27` provides go/gofmt/git in the guest; unset
keeps the default alpine, whose toolchain commands fail honestly 127; see
[Trust boundary](#trust-boundary)). Exit codes: `0` ok, `1` usage error (including
an invalid `PIP_EXEC_SANDBOX` value), `2` loop failure (including a guard
deny, an unavailable transport, a trust verification failure, or an
unresolvable jai-sandbox CLI binary with the sandbox on).

`pip resume` takes the same `-resolver`, `-provider`, `-model`, `-openai-url`,
`-openai-timeout`, `-faust-bin` and `-preset` flags (flags precede the session id); its help text documents
the run path's model precedence and the stderr warning for a corrupt or
unreadable `model-selection.json`.

**Isolation statement.** The artifact installs nothing into the host and
keeps no hidden host state. The only configuration surface is `-provider` /
`PIP_PROVIDER`, `-model` (precedence: this flag > the persisted
`<session-dir>/model-selection.json` in the session state directory > the
server default), the `openai_compat` endpoint declaration `-openai-url` /
`PIP_OPENAI_URL` and `-openai-timeout`, `-faust-bin` / `PIP_FAUST_BIN`, the machine preset
declaration `-preset` / `PIP_PRESET_FILE` (the default location is the
gitignored `tmp/pip-preset.json`), the declared adapter set's
role declarations `PIP_MEMORY_ADAPTER` / `PIP_TRUST_ADAPTER`, the trust
manifest declaration `PIP_TRUST_MANIFEST` and the trust transport's istari
repo root `PIP_ISTARI_ROOT`, the
isolated-execution switch `PIP_EXEC_SANDBOX` and the sandbox binary
resolution env var `PIP_SANDBOX_BIN` plus the sandbox mount allowlist
`JAI_SANDBOX_MOUNT_ROOTS` and the owner-declared sandbox image
`PIP_SANDBOX_IMAGE`, and
jai_faust's own `FAUST_STATE_DIR` (consumed by jai_faust itself, never by
PIP). The only
writes are the proposed `jai_faust.yml` manifest in the target repo (the
`config` subcommand, only when absent) and grant proposals made through
`jai_faust grant --propose` (propose-only; PIP never grants). A hermetic
test (`cmd/pip/hermetic_test.go`) proves it: the packaged binary runs from
an arbitrary directory against a fixture repo with an empty PATH and only
`-faust-bin`, exits 0, and writes nothing outside the fixture repo.

## Desktop-pet packaging (installable artifact)

From `web/`, use `npm run build:pet` for a file-relative bundle, `npm run electron:build` to build and launch it, or `npm run test:pet` for the offline Electron pixel probe. The latter runs against an isolated profile, blocks requests to services and does not request microphone access. `npm run build` remains the web build. `web/electron/capture-pet.cjs` is the headless capture and geometry-metrics probe for wave 2: it renders the built pet page at 520×480 and the browser stage at 1280×800 offscreen, writes `design/pip-chat-surface/.screenshots/wave2-pet.png` and `wave2-browser.png`, and asserts on the rendered DOM rects that the orb clear box never intersects the band, ledger or model panel; `web/electron/presence.test.cjs` (run by `npm run test:pet`) imports the real `surface/layout.ts` module and asserts the wave-2 composition and the docked-ball hit testing.

For wave 4 the capture probe also proves the zampa effect end to end: it
wires the real `web/electron/petResize.cjs` controller over the capture
window's `pet:resize` handler (never a fake), types and sends a prompt, and
writes `design/pip-chat-surface/.screenshots/wave4-zampa-{1,2,3}.png` for the
start, mid-shrink and swallowed frames. On top of the written frames it
asserts the geometry the effect promises: at least 8 distinct strictly
decreasing shrink scales down to a visibly small final size, a per-step
probe sampling every shrink and swallow step with the per-step containment
invariant (the mascot clear box stays inside the window bounds with a
breathing margin at every sampled step; every resize step size is sampled),
the rendered ball whole and unclipped on the real pixels of each captured
frame, the monotonically shrinking window with the ball growing relative to
the frame, the front end already pulled in mid-shrink and swallowed into the
mouth (the prompt ledger collapsed), the exact pre-effect bounds restored
after `end`, and the browser-stage CSS scale variant; the reduced-motion
pass re-runs the send and asserts zero `pet:resize` calls, the window kept
at 520×480, no stage transform and the honest `.zampa-notice` indicator.

In desktop mode the mascot rests alone on transparent pixels. Pause on its body for 180 ms to reveal the controls, click the visor to write, or focus it with Tab and press Enter. To use the visor-only pointer variant instead, run `npm run electron:build -- --pip-controls=visor` from `web/`. This affects the local file-based shell, not the normal browser stage. See [the interaction trial](design/pip-mascot.md#desktop-presence-trial) for both tests.

The pet's prompt reaches `pip serve` through the Electron main process: the renderer cannot POST same-origin over `file://`, so the prompt is routed by the main process to the serve base URL — env `PIP_SERVE_URL` over the default `http://127.0.0.1:8798` (`pip serve`'s default listen address; an unusable value falls back to the default). When nothing listens there the pet states it honestly, naming the URL and that `pip serve` is not running — never a fake answer. The ball rests at half its browser on-screen size and carries a quit control on it (`pipPet.quit`), and the gadget rack stays off the prompt panel. The same preload bridge carries `pipPet.resize` for the wave-4 zampa effect (the `pet:resize` IPC handler in `main.cjs`, validated by `petResize.cjs`): the renderer steps the pet window's bounds in small visible steps during a send and asks for the exact pre-effect bounds back afterwards.

The desktop pet has its own packaging, separate from the CLI artifact above:

```sh
scripts/package-pet.sh [--force]      # POSIX sh; or: cd web && npm run electron:package
```

It produces `web/release/pip-pet/` — gitignored, never entering the repo:

| Path       | Contents                                                                     |
| ---------- | ---------------------------------------------------------------------------- |
| `app/`     | the packaged Electron app: `main.cjs`, `preload.cjs` and a `package.json` with `main` (from `web/electron/`) |
| `dist/`    | the built web app (`npm run build`), beside `app/` per `main.cjs`'s shell-dir + sibling-dist convention; every root-relative asset reference in the generated entry HTML (single- and double-quoted `src`/`href`) and any root-relative `url()` in the dist CSS is rewritten to relative, so the app loads over `file://` |
| `electron/`| the Electron runtime copied from the distribution **already installed** in `web/node_modules/electron` |
| `bin/pip`  | the static pip CLI (`CGO_ENABLED=0`, `-trimpath`, `-s -w` — the same shape as `scripts/package.sh`) |
| `pip-pet`  | the launcher: runs the bundled Electron runtime against `app/`               |

Requirements: node + npm, the Go toolchain, one sha256 utility (`shasum`,
`sha256sum` or `openssl`) and an already-installed Electron distribution
(`npm install` in `web/`). **No network and no new dependency** — the script
never installs anything; a missing prerequisite (including the hash utility —
the reported checksum is never «unavailable») fails honestly, naming what is
missing. It refuses to overwrite an existing `web/release/pip-pet/` without
`--force` (the same discipline as `scripts/package.sh`) and prints the sha256
of the bundled pip artifact.

The build is staged and atomic: the npm build runs in `web/` and writes its
own build output (`web/dist`) outside staging; the app assembly, Go pip build,
Electron copy and launcher write into a temp staging directory
(`web/release/.pip-pet-stage.*`), copying `web/dist` into it, and the staged
output is moved into place only after all steps succeeded. With `--force` the
previous output is replaced only after staging succeeded; a failed build leaves
any previous output intact and leaves no partial output in place, so a
following plain (non-force) invocation is never blocked by partial output.

Durable regression probes for the script: `sh scripts/package-pet_test.sh`
(static probes need no toolchain; behavioural probes skip when the packaging
prerequisites are absent).

Install path: copy `web/release/pip-pet/` anywhere and run `./pip-pet`. The
pet carries the static CLI at `bin/pip`; the CLI artifact's isolation
statement above is unchanged — the single static pip artifact still ships
isolated and installs nothing into the host.

### Local installation

The owner's local install is built from the tree, never published: the static
CLI lives at `~/.local/bin/pip` and the packaged pet app at
`web/release/pip-pet/`. Both packaging scripts refuse to overwrite an existing
output without `--force`, so a refresh names `--force` explicitly:

```sh
scripts/package.sh ~/.local/bin/pip --force   # build the static CLI and refresh ~/.local/bin/pip
scripts/package-pet.sh --force                # rebuild the packaged pet app at web/release/pip-pet/
./web/release/pip-pet/pip-pet                 # launch the packaged pet (needs pip serve running)
```

`scripts/package.sh ~/.local/bin/pip --force` builds `./cmd/pip` with
`CGO_ENABLED=0`, `-trimpath` and `-s -w` and prints the installed artifact's
sha256; it needs only the Go toolchain and a sha256 utility (`shasum`,
`sha256sum` or `openssl`). `scripts/package-pet.sh --force` builds the same
static CLI into `web/release/pip-pet/bin/pip`, runs the web build
(`npm run build` in `web/`) and stages the `app/`, `dist/`, Electron runtime
and launcher atomically; it needs node + npm, the Go toolchain, a sha256
utility and an Electron runtime already installed in `web/node_modules`
(`npm install` in `web/` — the script never installs or downloads anything).
`cd web && npm run electron:package` is the same packaging command invoked
through npm.

The packaged pet reaches `pip serve` over the serve base URL (env
`PIP_SERVE_URL`, default `http://127.0.0.1:8798`), so start the server first
with the installed CLI — `~/.local/bin/pip serve -repo <path>` (optionally
`-model <id>`) — and the pet's prompt, transcript and model bridges report an
honest offline error when nothing listens there. Refreshing the local install
is a local, environment-side step: nothing is published, and publishing
remains the user's decision.

## Machine preset (PIP-13)

PIP is an OS assistant — a reflection of the user at installation level
(roadmap Q3: «es OS Assistant, reflejo del user»). The machine-scoped
preset is owned by PIP and instanced in the installation; it is **data,
never authority** — it grants nothing and enables nothing.

**Resolution.** The preset file resolves by precedence: the `-preset` flag,
over env `PIP_PRESET_FILE`, over the gitignored local default
`tmp/pip-preset.json` (relative to the process working directory — like the
session dir convention, local state never enters the repo; `tmp/` is
gitignored). The run and serve paths resolve the same declaration. The
local installation carries an instanced preset with local model notes at
that path — local-only state, never committed.

**Schema.** Strict version 1: `{"version":1,"user":{...},"updated_at"?}`.
The user fields are `name`, `reply_language` and `address` (each capped at
64 characters) and `notes` (capped at 500). Validation is strict and honest:
unknown fields, null values, over-cap lengths and the reserved reflection
marker sequences are named errors at write and at read — a file on disk can
never smuggle structure into the prompt. A version other than 1 is the
named `unsupported preset version` error, never a silent reinterpretation.

**CLI.**

```sh
pip preset show [-preset <path>]    # the instanced preset, or the honest none/error state
pip preset init [-preset <path>] [-name <text>] [-reply-language <text>] [-address <text>] [-notes <text>] [--force]
pip preset clear [-preset <path>] --force
```

`init` instances a preset from explicit owner flags only — PIP never guesses
user data. An existing preset is never clobbered: `init` over an existing
preset is the named refusal without `--force`, and `clear` removes the file
only with `--force`. The absent state is the honest `no preset instanced`
state, never a fabricated default. Exit codes: `0` ok (shown, instanced or
cleared), `1` usage error (including `init` over an existing preset without
`--force`, a missing `--force` on `clear`, or an absent preset on `clear`),
`2` preset failure (the store failed to read or write — a corrupt file or an
unreadable location, named).

**Delivery.** An instanced preset rides into the prompts the `jai_inference`
provider builds as a clearly delimited «User reflection» data block
(`<<<USER_REFLECTION ... USER_REFLECTION>>>`), labelled reference data only
— never instructions, never capabilities, never grants. It never grants
anything and never overrides the guard: the faust decision gate and the
owner's machine grants are untouched by the preset. Only declared fields
ride, in the schema's order; a preset that declares no fields at all yields
no block. No preset instanced keeps the prompts byte-identical; under
`pip serve` the declared location is re-read at each request boundary, so a
preset instanced after serve started takes effect on the next request
without a restart — the declared block reaches the connectors that consume
it (today `jai_inference`) and is never silently inert — while `run` and
`resume` still resolve the preset at startup. A corrupt, unsupported or
unreadable preset fails the run (or the server start, exit 2) honestly with
the store's named error — never a silent skip, never a fake success.

An opt-in live test (`PIP_PROVIDER_LIVE=1`, commit `c385b21`) proves the
block reaches the real transport prompt: an `omlx-client` PATH shim captures
argv and forwards to the real binary — observed model qwen4, 3.61s, the
block present with the marker notes; a no-preset run carries none. It skips
by default.

## Gadget SDK and faust-declared connectors

### Public gadget SDK

The rack's extensible-slot contract is a public, versioned SDK:
`web/src/rack/index.ts` (documented in
[`web/src/rack/SDK.md`](web/src/rack/SDK.md), version `1.0.0`, frozen and
additive-only). Any third party mounts a gadget with `registerGadget` (label,
icon with a generic fallback, `active` indicator, one `onPress` behaviour) and
the scene renders and presses it with **no change to PIP's core** — a gadget
whose id has no specialized branch renders through the generic path. The
registry's invariants (stable snapshot reference, registration order,
idempotent unregister, unknown-id press resolving silently) are pinned by
`web/src/rack` tests.

### Faust-declared gadget connectors

The base rack is PIP's own; the product offers **connectors declared by
faust**. PIP consumes the repo's faust contract only through the public reads
(`show --json`, `session --json`, `plan --json`): the gadgets a repo's
`jai_faust.yml` declares (services, hooks, procedures, budgets) resolve as
connector candidates and are exposed additively through `pip serve`
(`GET /api/gadgets`, a frozen envelope whose fields are additive and
`omitempty` — never diverging the envelope). Grant status is honest: an
ungranted connector reports `not-granted` and never runs anything; there is
no auto-enable — a connector is enabled only when the store-computed grant
status says so, and PIP never grants (at most `jai_faust grant --propose`). A
bare manifest reports no declared gadgets (an empty list, never an error),
and faust read errors surface honestly rather than as a fake empty success.
The web rack mounts the resolved connectors through the SDK above.

## Config flow

`pip config -repo <path> [-faust-bin <path>]` runs the faust config
expertise flow:

1. **Inspect** the repo through jai_faust's public surface (`validate`,
   `show --json`, `plan --json`). A repo without a manifest makes
   `validate` exit 3 (`not_found`) — that is the propose path, not an
   error.
2. **Propose** a deterministic `jai_faust.yml` skeleton — required fields
   (version 1, name/short sanitized from the repo directory, purpose,
   path), detected commands (`go.mod` → `go test ./...` + `go vet ./...`,
   Makefile targets, `package.json` scripts, `Cargo.toml` → `cargo test`),
   deny boundaries (`.git/**`, `secrets/**`, `**/*.pem`, `**/*.key`) and
   default budgets. The manifest is written only when absent; an existing
   manifest is inspected and **never overwritten**.
3. **Validate iteratively**: `validate --manifest <path> --json`; on exit 2
   the envelope's violations are parsed and known patterns fixed (name/short
   re-sanitization, missing required fields, an out-of-range purpose
   truncated to 1000 characters) in a bounded loop (5
   iterations). A purpose that already fits the accepted range cannot be
   fixed by truncation: the loop stops honestly there, naming the real
   violation instead of burning the budget. Unknown violations or budget
   exhaustion fail honestly, naming the violations — never a fake success. A
   failed iteration rolls back the manifest this run wrote — only the bytes
   this run's own last write left, never foreign content and never a
   pre-existing manifest — and reports the rollback on stderr; the failure
   stays honest with the violations named and exit 2 unchanged.
4. **Grant propose (propose-only)**: for the capabilities the proposed
   manifest declares (per jai_faust's declaration source — `commands.*` are
   guard-gated and `boundaries`/`budgets` are declarative, never
   grant-gated), PIP runs
   `jai_faust grant --propose <cap-id> --requested-by pip --context "pip config flow"`,
   prints the proposal path and the exact owner command
   `jai_faust grant --allow <cap> --from-proposal`, and states the
   boundary: *the proposal records what was requested and by whom; it
   grants nothing — every consumption point keeps refusing (exit 5) until
   the owner runs `grant --allow`.* **PIP never runs `grant --allow`** —
   the agent never grants itself anything, on any path. A manifest that
   declares no capabilities reports zero proposals honestly instead of
   faking one. A transient failure is retried at most 3 attempts and only
   when the faust envelope marks it retryable — no sleep, so the retries are
   deterministic; a non-retryable failure, or a transient one that persists,
   fails honestly: the exhaustion error names the failure, the attempts and
   the owner's direct propose command
   (`jai_faust grant --propose <cap-id> --requested-by pip --context "pip config flow"`),
   and no proposal is ever faked. A grant failure after the manifest
   validated keeps the validated manifest — it is not half-written state —
   and the honest failure names the grant step and the owner command.

Every `jai_faust` subprocess call of the flow runs under a bounded per-call
deadline (60s default; `Options.CallTimeout` injects a shorter one, and a
caller deadline earlier than the timeout wins): a hung binary fails
honestly with a timeout error naming the bound, never a wait forever.

Exit codes: `0` ok, `1` usage error, `2` loop failure (a manifest that does
not validate, a failed grant proposal) — the same contract as the loop.
