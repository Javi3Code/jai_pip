# Changelog

All notable changes to `jai_pip` (PIP) are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows the repository's own release history: every entry
cites the real commit(s) it documents. Dates are the commit dates on `main`.

## [Unreleased]

Work delivered after `v0.4.0`, on `main`.

### Added — E2E harness wave (2026-12-26)

- Rhizoma pin refreshed `v0.9.0` → `v2.1.0` (installed Rust release; the
  consumption surface was re-verified unchanged) — `6157e0e`.
- E2E harness (gitignored `e2e/`) with committed validated artifacts in
  `e2e-results/`: the real agentic loop over the six declared commands with
  the real omlx transport and the faust guard gate, 6/6 ok — `d53c17c`, with
  summary schema v2 and validator hardening (`b6f4565`), internally
  consistent artifacts (`179fda0`), an explicitly opt-in Rhizoma live probe
  (`e67bf06`) and doc corrections (`4bd0a21`, `60bcaa3`).

### Added — web mascot product, slices A–E (2026-12-26)

The mascot product (`odd/tasks/pip-mascot-product.md`): a living, gamified
companion built in reviewable slices.

- **Slice A — desktop-pet shell:** the Electron transparent, always-on-top
  mascot window — `1e6481e`.
- **Slice B — session management:** session model, "+" new-session icon,
  active-sessions selector, continue/discard (`6ee8138`), the side prompt
  panel and eat-the-prompt animation (`ec4966e`) and the backend session
  list/discard routes (`9fabdf5`).
- **Slice C — persistent progression:** XP/levels, mood, bonding and
  persistent save (`5299b4a`) plus the progression presentation — indicator,
  evolution, juice, mood expression (`2e36933`).
- **Slice D — meta layer:** achievements, daily streaks/quests, skins and
  the `pip-meta` save (`3641463`).
- **Slice E — agent integration:** session-lifecycle honesty in `serve`
  (validate id, return id, always-save dir, continue preserves context) —
  `b4feab0`; the session frontend adopting the server session id, continue
  copy and the voice send command (`a04f5a6`); headphones/STT linked to
  sessions so voice can start one (`7c388a2`).
- Design docs aligned with the settled decisions (`4d47282`, `6060be7`).

### Added — gadget SDK + distribution wave, review P2 (2026-12-27)

External review P2 «gadget API / distribución» (`odd/tasks/pip-gadget-sdk.md`):

- Public, versioned gadget SDK (`web/src/rack/`, v1.0.0, frozen and
  additive-only) with a generic render path — a gadget with no specialized
  branch renders without any change to PIP's core (`3708774`).
- Installable desktop-pet packaging: `scripts/package-pet.sh` produces
  `web/release/pip-pet/` (gitignored) — `921abc2`.
- Faust-declared gadget connector resolution behind honest grant gating,
  exposed additively through `pip serve` (`GET /api/gadgets`) — `6921167`.
- The web rack mounts the faust-declared connectors through the SDK —
  `884d4f8`. Q5 «Es suyo de base, pero el producto ofrecerá conectores con
  faust» materialised as the dock families faust itself declares.

### Added — personality and machine preset (2026-12-27)

- **P3 «personalidad»** (`odd/tasks/pip-personality.md`): PIP's identity and
  voice carried in the agent system prompt (`internal/agent/prompt.go`,
  prepended to every inference prompt) — `0fc8be0`.
- **PIP-13 machine preset** (`odd/tasks/pip-machine-preset.md`): the
  machine-scoped preset store and the `pip preset show|init|clear` CLI —
  `ae817f7`; the `jai_inference` provider delivering an instanced preset as
  the delimited «User reflection» data block (reference data only — never
  instructions, never capabilities, never grants) — `ef79845`; the preset
  wired into the run and serve paths with the reserved reflection markers
  (`<<<USER_REFLECTION` / `USER_REFLECTION>>>`) defended at write, read and
  delivery — `447dcd4`.

### Fixed / hardened (2026-12-27)

- Gadgets: faust data presence validated and the gadgets omitted on failure
  (`omitempty` failure envelope) — `7fc2353`.
- Desktop-pet packaging: atomic staging (no partial output ever in place),
  the sha256 utility as a named prerequisite and the durable
  `scripts/package-pet_test.sh` probes — `a9f33b2`.
- Preset advisories: null values rejected, deterministic validation and
  atomic no-clobber — `ea0e4b4`.
- Review correction findings closed across the wave — `eaaea65`.

### Added / fixed — machine preset review follow-ups (2026-12-28) — `2516e98`

- **`pip resume` preset wiring:** a resumed run now resolves the
  machine-scoped preset with the same declaration as run/serve (`-preset`
  > env `PIP_PRESET_FILE` > the gitignored local default) and delivers the
  delimited «User reflection» data block — a resumed run never silently
  loses it; a corrupt, unsupported or unreadable preset fails the resumed
  run honestly (exit 2, the store's named error) before the session
  reference (`odd/tasks/pip-machine-preset.md` L8 follow-up; resume wiring
  and the honest-error and end-to-end reflection-delivery tests in
  `cmd/pip/main.go`, `cmd/pip/resume_test.go`).
- **Honest preset help:** the run and serve help no longer claim
  unconditionally that an instanced preset rides into the prompts — it
  rides into the prompts of the connectors that consume it (today the
  `jai_inference` provider, the default) as the delimited reflection data
  block; other declared connectors stay inert — consistent with the
  README's Delivery section (backlog R2-002; the new resume help carries
  the same honest wording).
- **Corrupt-preset no-transport assertion fixed:** the provider delivery
  test (`TestCorruptPresetFailsHonestly`) checked the fake client's calls
  log in the preset file's directory — a file that can never exist there
  regardless of whether the transport ran, so the boundary was never
  actually verified; the assertion now checks the fake client's own log
  directory (`$FAKE_OMLX_DIR/calls.log`), where the transport would
  actually write, so a corrupt preset that still invoked the transport
  fails it (backlog R3-004; `internal/provider/preset_prompt_test.go`).
- **Packaging follow-ups:** the durable packaging test gated on the
  sha256-utility prerequisite chain with a hermetic no-hash failure probe,
  and the staging wording corrected — the npm build runs in `web/` writing
  `web/dist` outside staging — in `scripts/package-pet_test.sh`,
  `scripts/package-pet.sh` and the README — `e02a5a1`.

### Fixed — machine preset review follow-ups, second wave (2026-12-28) — `6aab141`, `37060ec`, `5328f40`

Follow-up wave after the machine-preset / gadget-sdk review
(`odd/tasks/pip-preset-followups.md`):

- **Bounded preset file reads:** the preset store and loader never permit an
  unbounded read — `Exists` rejects non-regular locations (named
  `ErrNotRegularFile`) and `Load` reads bounded (pre-open stat, fstat
  re-check, a 64 KiB `LimitReader`); oversized files fail with the named
  `ErrFileTooLarge`; symlinks to regular files within the cap still load
  (risk R1-002).
- **Serve preset liveness:** an explicit preset declaration is never
  silently inert — `resolveServePresetPath` validates an instanced preset at
  startup (corrupt, unsupported or unreadable still fail with exit 2) but
  hands the provider the declared location even when absent; the provider
  re-reads it per request, so a preset instanced after serve started takes
  effect on the next request without a restart; run and resume still resolve
  at startup (resilience R4-002).
- **Packaging finalize serialized:** two concurrent non-force invocations can
  no longer both succeed — an atomic `mkdir` lock wraps the recheck and move;
  exactly one winner reports the checksum of the created output, the loser
  refuses with the existing overwrite message and never nests its staged tree
  inside the output; the leftover staging probes now match the dot-separated
  stage name the script creates (`.pip-pet-stage.*`) and a hermetic
  concurrency probe pins the rule (risk R1-001/R4-001, reliability R3-001).

### Added / fixed — E2E audit wave: model identity and harness follow-ups (2026-12-28)

Audit of the real e2e harness against the running local omlx Qwen 4 and the
recorded harness follow-ups (`odd/tasks/pip-e2e-audit.md`, T1–T5):

- **Model identity (`c7fe38a`):** every run now records the model that
  actually served it — `jai_inference` captures the envelope `model` field
  (mutex-guarded; an absent model is recorded honestly as empty, never
  guessed), `agent.Report`/`Render` expose it additively (a `model:` line
  appears only when observed; no-model output stays byte-identical), the e2e
  harness records `Wiring.Model` from the report line, and
  `pip-e2e-validate` checks it is present and non-empty per task artifact
  plus a run-level consistency annotation — so an audit can prove which
  model answered.
- **Durable provider regression pins (`3bc9690`):** the observed model
  identity never goes stale across reused provider requests (including the
  whitespace reset) and concurrent `Act` writers with `Model` readers are
  race-free — pinned with `-race` green.
- **Harness follow-ups (`95e0040`):** the refreshed rhiz fixtures now have
  an envelope-drift detector with a mutation-table test (R3, fixture shape
  pinned without adapter behavior change), and the versions-policy evidence
  cites commit `6e40037` instead of machine-local paths and gitignored
  `odd/` notes — repo-checkable (R2).
- **Qwen 4 audit artifacts (`ce5ee65`):** the audit run against the running
  Qwen 4 (stamp 20261228T092501Z: 6 tasks ok, 14.10s wall, validate 7
  passed 0 failed) is committed under `e2e-results/` — `wiring.model=qwen4`
  on every task artifact and the post-run git snapshot on the two git tasks
  (R2-002, capture branch).

### Fixed — memory-context race on the shared provider (2026-12-28) — `db9c520`

Closes the pre-existing concurrency advisory recorded in
`odd/tasks/pip-preset-followups.md` L4 (risk item 4): `pip serve` keeps one
provider instance across concurrent request handlers, and the loop set the
retrieved memory context on the shared provider per run — concurrent runs
could race on it and fold one request's memory context into another
request's prompts.

- **Per-call memory context:** the run's retrieved memory context is now
delivered through the per-call context (`agent.WithMemoryContext` /
`agent.MemoryContext(ctx)`) into `Plan` and every `Act`, including the
resumed run's re-run steps — no shared provider state is mutated per run;
the `jai_inference` provider's memory field and setter and the
`agent.MemorySink` capability are removed, and prompts stay byte-identical
with and without memory context (`internal/agent`, `internal/provider`).
- **Durable concurrency probes:** 8 concurrent fresh runs on one shared
provider and a concurrent resume + fresh run, each asserting it observes
only its own retrieved document — clean under `go test -race`
(`internal/agent/verifier_concurrency_probe_test.go`); the docs
(`internal/agent/README.md`, the `internal/agent/faust.go` comment) describe
the per-call seam.

### Added — README: `pip serve` and end-to-end results documentation (2026-12-28) — `d2fe666`

- The README gains a **Serve** subsection documenting the shipped
  `pip serve` command — loopback default `127.0.0.1:8798`, the exposed
  routes and session persistence — and an **End-to-end results** section
  pointing at `e2e-results/README.md`: the local-only harness, the
  committed validated artifacts, the regenerate runbook and the
  validator's checks (including the answering model identity and the
  post-run git snapshots). The Implementation status is refreshed to
  describe the current `main` honestly. Docs-only — no code or output
  change.

### Fixed — honest provider and model provenance on failure reports (2026-12-28) — `37b44b3`

- The loop's resolve/trust/`Plan` failure returns no longer discard the
  provider identity: they carry the declared `Provider`, and the observed
  `Model` only on the `Plan` failure path where a reply envelope was
  actually observed — never guessed, never read from shared provider state
  on pre-call paths. `pip resume` mirrors the same provenance (Provider
  falls back to the session's recorded provider; no model observed in the
  resumed run) and `pip serve`'s usage-error path carries the provider
  name. Error texts, exit codes, event emission, session records and serve
  envelopes are unchanged — the enrichment is in-memory and additive.

### Fixed / hardened — config-flow follow-up wave (2026-12-28) — `c5b88ca`, `c938bc8`

External review advisories of the faust config expertise flow
(`odd/tasks/pip-config-flow.md` Log, lineage `review-7a56083bcdc5631d`),
tracked in `odd/tasks/pip-config-flow-followups.md`:

- **Hardening slice** (`c5b88ca`): every jai_faust subprocess call of the
  config flow runs under a bounded per-call deadline (60s default,
  injectable; `WaitDelay` bounds orphaned pipe holders) failing with an
  honest timeout error naming the bound; `grant --propose` retries at most
  three attempts only on failures the envelope marks `retryable`, with no
  sleep and an honest exhaustion error naming the owner's direct propose
  command; the manifest is written once per validate iteration
  (`ManifestWrites`); the misleading `omitempty` comment corrected; the
  read-surface `not_found` tolerance tested; durable regression probes
  added. PIP still never grants: propose-only, no `--allow` on any path.
- **Semantics slice** (`c938bc8`): a failed validate iteration rolls back
  the manifest the run wrote — only bytes this run wrote are removed, the
  rollback is reported on stderr, violations stay named and the exit code
  unchanged (loop failure = 2); a `grant --propose` failure after the
  manifest validated keeps the validated manifest (repair, not rollback)
  and names the owner's direct propose command, never faking a proposal;
  `invalid_purpose` truncates an out-of-range purpose or stops at
  iteration 1 naming the real violation instead of burning the iteration
  budget on a no-op fix and reporting exhaustion.

### Added / fixed — sibling-synergy refresh wave (2026-12-28) — `6d789fd`, `8156374`, `9607886`

Local-install re-adaptation to the sibling products in `jai_org_tools`,
tracked in `odd/tasks/pip-synergy-refresh.md` (S2–S5; the local work-unit
record):

- **Version pins refreshed with surface re-checks** (`6d789fd`): the pins
  now match the locally installed sibling releases — jai_faust `v2.1.5`,
  Rhizoma `v2.5.0`, jai_istari `v1.4.0`, jai_sandbox `a723904`, jai-inference
  `v0.4.0` — and every consumption surface was re-verified (live or at tag)
  with repo-checkable evidence per `docs/versions-policy.md`; `internal/version`,
  the drift-guard test, the README "Built on" table and the policy stay in
  sync; no pin moved without a real surface re-check.
- **Isolated-exec seam adapted to the jai-sandbox CLI** (`8156374`): jai_sandbox
  retired its MCP stdio surface, so the seam consumed a dead surface; the
  adapter now invokes the current CLI contract — `jai-sandbox exec
  [--timeout-ms N] -- <argv...>`, one JSON result document on stdout, fail-closed
  exit 0/1/2 mapping (a non-zero guest exit is data; a deny is a verdict, not a
  transport error), never `--allow` or any egress policy (deny-by-default),
  binary resolution Bin → `PIP_SANDBOX_BIN` → PATH `jai-sandbox`, the retired
  MCP names deliberately not resolved, an absent binary a named `BinaryError`
  stating the retired seam and the owner action, process-group kill on timeout
  and bounded capture; the guard verdict still precedes every executed command
  and the `PIP_EXEC_SANDBOX=0/off` opt-out is unchanged; a durable orphan probe
  pins the timeout path.
- **Linked sibling family documented + portable faust context route**
  (`9607886`): the README gains the **Linked products** section mapping the
  `jai_org_tools` family verified against the siblings' own docs — faust as the
  guard/harness PDP, Rhizoma as the memory backend, jai_istari for trust,
  jai_sandbox for isolated execution, jai-inference as the provider, plus
  jai_fathom as the intelligent thinking canvas (proposal-with-human-approval
  discipline mirroring the guard gate; frozen 41-tool MCP + 7-tool discovery
  surface; optional Rhizoma memory tools reusing the same `rhiz` store) linked
  by documentation/context only — a code seam is a future candidate, not
  claimed as wired — and jai_community_manager as a future publish-procedure
  candidate, not a wiring; the stale sandbox MCP sentences were corrected to
  the CLI boundary (`PIP_SANDBOX_BIN`, retired names not resolved). The repo
  contract keeps the linkage portable: `jai_faust.yml` adds the
  `linked-products` task route and records why no machine-local links are kept
  (the faust link schema accepts only http(s):// or file:// URLs; absolute
  file paths are not portable); `validate --json` stays ok:true.

### Fixed — faust route budget fits its real injected content (2026-12-28) — `d6b6586`

The `version-policy` task route truncated because its 300-token budget was
far below the ~7176 tokens the route actually injects (the context section
lists the docs and the `version-policy` procedure injects the full
`docs/versions-policy.md`; the procedure's triggers cover every trigger of
the route, so nothing was duplicated and no doc content was dropped). The
route budget now fits the measured injection with honest headroom (300 →
8000), and `max_writes_bytes` was relaxed 10 MiB → 50 MiB because 10 MiB
blocked legitimate bulk writes (web build output, e2e artifacts) while still
bounding a runaway loop; the real protections (always-blocked tier shapes,
`deny_paths`, `protected_paths`) and `tooling` are unchanged. Verified with
the real binary: `validate --json` ok:true, and `show --task` untruncated
(`over_budget`/`truncated` false) on all 28 declared trigger words.

### Added — mascot idle gaze and pointer-following attention (2026-12-28) — `d33d4ec`

The mascot's eyes were fixed at the origin; the gaze module gives them
attention: seeded idle drift with micro-saccades, pointer-following through
a spring-damped inertia bounded to the visor, a hold while the prompt is
open, and a rest state under `prefers-reduced-motion`. Pure logic in
`web/src/mascot/gaze.ts` with additive `GAZE` constants in the mascot
contract (`web/src/mascot/contract.ts`) and wiring in `Mascot.tsx`
(pointer position normalized +y up, leave/blur returns to idle, live
reduced-motion initialized synchronously, eyes aim at the head world
position each frame via `stepGaze`) — 12 new node tests, `web` npm test
397/397 with typecheck and build green; specified in `design/pip-mascot.md`
(local-only design doc, not committed). Pure logic + wiring only — not
browser-verified visually.

### Added — mascot named states, poses and visual validation (2026-12-28) — `2764af8`, `ef9c9b2`, `5af329a`, `a889d56`, `e6e8b29`, `675b6ab`

The "perfect mascot" producer pass, slices 1–2: the mascot gained a named
state machine and the states were wired to real poses and affordances.

- **Named-state machine** (`2764af8`): six contract states — idle,
  focused, prompt-open, listening, speaking, error — with derivation
  precedence error > listening > speaking > focused > prompt-open > idle and
  a pose table (`web/src/mascot/state.ts`); deterministic preview overrides
  `?pip-state` and `?pip-reduced-motion` with `data-mascot-state` on the
  stage root (`web/src/mascot/preview.ts`).
- **State wire-up** (`ef9c9b2`): poses per state — listening alert eyes +
  wide mouth + boosted mic material, focused hidden ticks + breath + lean,
  error amber via the shared accent; the open-mouth cavity (dark cavity,
  cyan rim, blue inner glow, smile hidden while open); reduced-motion
  covering all six animated affordances with a `data-pip-reduced-motion`
  mirror.
- **State gaps** (`a889d56`): per-state sr-only announcements
  (`announcementForState`), the concerned mouth curve for the error pose
  (`mouthCurve -1`), `PALETTE.warningAmber` as the single source in
  `contract.ts`, preview `?pip-skin` and `?pip-evolution` validated against
  the real tables, `hasPreviewOverrides`.
- **App wiring** (`e6e8b29`): an sr-only `role=status` aria-live region on
  state transitions, a current running session resolving to focused,
  preview speaking/listening presenting the TTS/STT affordances with
  `aria-pressed`, eat-orb materials tinted from the shared accent (skin
  accent, amber in error), and the error frown via
  `min(expr.curve, pose.mouthCurve)`.
- **Design spec** (`5af329a`, `675b6ab`): `design/pip-mascot.md` carries the
  "State wire-up (built)" section, the reduced-motion note, the announcement
  and error-frown rules, the warning-amber single source and the four
  preview overrides.

`web` npm test 411/411 with typecheck and build exit 0 (the pre-existing
chunk warning). Visual validation evidence, honestly framed: the states
were rendered and captured — Electron offscreen captures of all six states,
reduced-motion, and the skin + evolution preview — with the pure logic under
test; no claim of manual browser interaction.

### Added — mascot top-professional polish: speech rhythm, listening level, responsive framing (2026-12-28) — `e0aaa2e`, `0333a5a`, `13a4a15`

The top-professional polish pass, slices 3–4: the mascot's speech, listening
and framing became real and coherent.

- **Pure modules** (`e0aaa2e`): `speak.ts` real TTS speech-window mouth
  articulation (window edges closed before reduced motion; the preview
  simulation marked), `listen.ts` smoothed real mic RMS with attack/release
  plus a marked preview pulse, `layout.ts` true look-at-origin projection and
  a responsive camera distance solve keeping the whole envelope (body, crown,
  orbiters, ticks, headband, ears, mouth, feet, max scale + breathing
  margin) inside NDC 0.9 across aspect 0.5–2.5 (5.869 at 1280x800,
  1024x768 and 520x480; 11.3 at 400x800; the old D=4.6 regression pinned),
  `expression.mouthLayers` cavity⇔smile exclusive, and `mic.ts` real capture
  RMS — 26 new tests including `framing.probe.test.ts`.
- **Wiring** (`0333a5a`): mouth layers per frame (no pink smile under an open
  cavity in prompt-open/listening/eat/speaking/reduced motion), the live
  listen level only while listening and not under reduced motion, orbiters
  steady under reduced motion, App viewport tracking + `ResponsiveCamera` on
  resize, and a keyboard-accessible visor control (Enter/Space,
  `aria-expanded`/`aria-controls`/label, textarea focused on open, Escape
  closes and restores focus).
- **Design spec** (`13a4a15`): `design/pip-mascot.md` carries the responsive
  framing, mouth layering and speech-edge honesty rules with the probe
  reference (corrected 400x800 = 11.3).

`web` npm test 437/437 with typecheck and build exit 0 (the pre-existing
chunk warning). Visual validation evidence, honestly framed: Electron
captures at 1280x800 of speaking frames (articulation visibly varies), the
error amber frowning mouth, and the zenith fully inside frame at 1280x800
and in a 520x480 pet window; DOM assertions for focus/aria/Escape passed;
the independent verifier MET. Pure logic under test, states rendered and
captured — no claim of manual browser interaction.

### Fixed — voice bridge: cold-load timeouts, live audio proof, TTS content-type honesty (2026-12-28) — `9cbfb1b`, `507c9e3`, `9080f85`

The real local STT/TTS validation wave: the voice bridge was proven against
the real local models, honestly.

- **Timeouts cover cold local model loads and are operator-set**
  (`9cbfb1b`): `DefaultSTTTimeout` 60s → 3m and `DefaultTTSTimeout` 60s →
  5m — observed warm STT ~31s / TTS ~11s, while a cold TTS load exceeded the
  old 60s default and failed with an honest 502; `pip serve` gains
  `-stt-timeout` / `-tts-timeout` (positive durations, validated, wired into
  `Options`, reported on the startup line); the frozen contracts and the
  honest 502 envelope naming the URL + configured duration are unchanged and
  test-pinned, and the help text documents the flags + the cold-load
  caveat.
- **Opt-in live STT/TTS round-trip** (`507c9e3`): `TestLiveAudioRoundTrip`
  skips unless `PIP_AUDIO_LIVE=1`; a real serve instance with generous
  timeouts posts synthesized audio to `/api/tts` (200 `audio/wav`, RIFF/WAVE
  magic) and multipart-posts it to `/api/stt` for a real transcript
  (`{"ok":true,"text":…}`), with the frozen model names
  `parakeet-tdt-0.6b-v3` (STT) and `Qwen3-TTS-12Hz-0.6B-Base-8bit` (TTS);
  observed live run PASS 82.45s — TTS 52.1s cold-ish, STT 30.3s, transcript
  «Hola, soy Pipe.».
- **Web TTS client requires `audio/wav`** (`9080f85`): a 200 response must
  carry `audio/wav` (or `audio/x-wav`, params allowed); JSON/HTML/untyped
  bodies are rejected with a named honest error, and the non-200 envelope
  path is unchanged — web suite 441/441 with typecheck and build green.

Real-model simulation evidence, recorded honestly: through `pip serve` with
the stub loop backend, an Electron-driven prompt submission spoke the
response via the real Qwen3-TTS model — state focused 0.5s → prompt-open
14.6s → speaking 48.7s with the TTS pill speaking and real mouth
articulation across captured frames (Electron offscreen captures + DOM
assertions; no manual browser interaction claim). STT capture with an
Electron fake media stream entered the real listening state (captured
listening pose + STT pill active) and stopped back to prompt-open cleanly,
but the fake-device capture produced no transcript — honest gap: UI STT
transcription under fake media is not demonstrated; the real STT model path
is proven by the live bridge round-trip. The local installation preset was
instanced at the gitignored `tmp/pip-preset.json` with local model notes —
never committed.

### Added — refreshed Qwen 4 e2e audit artifacts (2026-12-28) — `542184c`

The committed e2e run was refreshed against the live local omlx Qwen 4 with
the pinned jai_faust v2.1.5 (stamp `20261228T155449Z`): 6 tasks all ok,
89.27s total wall (build 16.28s, lint 13.66s, test 23.53s, x-git-diff
14.32s, x-git-status 11.49s, x-gofmt 9.98s), validate 7 passed 0 failed,
`wiring.model=qwen4` recorded on every artifact, post-run git snapshots.
Verification on the same pass, honestly framed: the full suites are green
(root gofmt 0 files, `go vet ./...` OK, `go test -count=1 ./...` all
packages ok; web npm test 441/441 + typecheck + build, the pre-existing
chunk warning; e2e module `go test ./...` ok) and the warm live-audio
rerun (`PIP_AUDIO_LIVE=1`) PASSed in 1.10s (TTS 798ms, 96044 wav bytes,
STT 301ms, transcript «Hola. soy Peipe.») alongside the earlier cold-ish
82.45s record — the two runs bracket the cache/model-warmth range.

### Added / fixed — pending-refinements wave (2026-12-28) — `515e394`, `0ee6985`, `c385b21`, `0bea0ca`, `8e27291`, `585452f`

- **Sandbox policy row corrected + voice live artifact** (`515e394`): the
  jai_sandbox row and the re-check checklist bullet in
  `docs/versions-policy.md` now state the current CLI seam truth —
  `jai-sandbox exec`, JSON stdout, fail-closed 0/1/2, never `--allow`,
  `PIP_SANDBOX_BIN` resolution, retired MCP names not resolved, named
  `BinaryError`, `PIP_EXEC_SANDBOX` opt-out (`8156374`); the new tracked
  artifact `e2e-results/voice-live.json` (schema `pip-voice-live/v1`)
  records the observed real local-model round-trip — cold 82.45s (TTS 52.1s,
  65324 wav bytes / STT 30.3s «Hola, soy Pipe.») and warm 1.10s (TTS 798ms,
  96044 bytes / STT 301ms «Hola. soy Peipe.»), models
  `parakeet-tdt-0.6b-v3` + `Qwen3-TTS-12Hz-0.6B-Base-8bit`, no audio bytes —
  with its `e2e-results/README.md` section.
- **Resume model provenance** (`0ee6985`): a resumed run's success carries
  the observed Model — re-read after each completed re-run step, never
  guessed, never the previous run's; the model line is additive and only
  when observed, and a no-model run renders byte-identical (5 tests).
- **Live preset-delivery proof** (`c385b21`): the opt-in
  `PIP_PROVIDER_LIVE=1` live test proves the local machine preset's
  «User reflection» block reaches the real transport prompt — an
  `omlx-client` PATH shim captures argv and forwards to the real binary;
  observed model qwen4, 3.61s, the block present with the marker notes; a
  no-preset run carries none; it skips by default.
- **Mic pure-silence guard + honest close-path cleanup** (`0bea0ca`,
  `8e27291`): the fake-media STT gap was diagnosed — a sandboxed Electron
  cannot read the fake-device wav (Chromium `simple_sources` error) and
  emits silence, which was delivered as a valid empty transcript success;
  `MicSession.stop` now rejects honestly when zero audio callbacks or every
  sample is exactly zero (7 tests; web suite 448/448), and `App
  handleClose` catches the close-path mic stop rejection (honest cleanup;
  `mic.ts` untouched).
- **Declared fathom discovery seam + CLI** (`585452f`): `internal/fathom` —
  a stdio JSON-RPC 2.0 client over jai_fathom's `fathom-mcp-discovery`:
  handshake validation, bounded timeout/line cap/fail-closed stderr cap,
  process-group kill, named `BinaryError`/`ProtocolError`/`RPCError`/timeout/
  `ToolError`, and `Discover` parses the server's own `tools/list`, never
  hardcoded; a stderr cap breach now fails the session; 20 client tests +
  7 CLI tests. The CLI `pip fathom discover [-fathom-bin <path>] [-timeout
  <dur>]` resolves the binary flag > `PIP_FATHOM_BIN` > PATH, exits 0/1/2,
  makes no grants or writes and is stdlib only. A live check via a node shim
  returned the 7 real tools (`fathom_discover`, `fathom_tools`,
  `fathom_invoke`, `fathom_element`, `fathom_index_scene`,
  `fathom_semantic_search`, `fathom_suggest_relations`); an absent binary
  exits 2 with a named `BinaryError` naming `PIP_FATHOM_BIN` and the owner
  action. The independent verifier MET, including mutation non-vacuity.

Verification after the wave, honestly framed: the full suites are green
(root `go test` all packages ok; web npm test 448/448 + typecheck + build;
e2e module `go test ./...` ok). The real jai-sandbox CLI built from the
local sibling and installed at `~/.local/bin/jai-sandbox` makes
`TestRealBoundaryCLIExec` PASS (0.37s) instead of skipping — that local
install is environment, not committed code; the live preset/audio evidence
above is observed, not simulated. Pending by design: the local preset owner
fields (name/address/reply_language) remain unset (PIP never guesses owner
data), and PIP-14 is blocked (no `research/` corpus).

### Fixed — sandbox boundary honors declared cwd and env (2026-12-28) — `63f8704`, `dc7d8f0`

- **Declared cwd/env honored across the jai-sandbox boundary**
  (`63f8704`): the executor no longer blanket-rejects declared attrs — the
  cwd is resolved inside the repo root with the same containment as the
  shell executor (`ErrCwdEscapesRepo` before any spawn, symlink parity) and
  mapped into the guest under `/work`; the repo root is mounted read-only via
  `--mount <repo>:/work:ro` (requires the owner's `JAI_SANDBOX_MOUNT_ROOTS`
  allowlist; denied mounts surface the CLI denial naming the variable);
  declared env vars are exported inside the guest shell with POSIX
  single-quote escaping and validated keys (`^[A-Za-z_][A-Za-z0-9_]*$`);
  commands without attributes keep the previous argv byte-identically; never
  `--allow` (deny-by-default egress), the guard verdict still precedes
  execution, the `PIP_EXEC_SANDBOX` opt-out is unchanged, and there is no
  host-shell fallback; guest non-zero exits carry guest stderr detail (e.g.
  `127 sh: gofmt: not found`). `sandboxmcp` gained Mount/ExecOptions/
  ExecWithOptions rendering `--mount src:dst[:ro]` with fail-closed
  validation (`ErrMountInvalid` before spawn), a byte-identical zero-options
  Exec, and exit-2 usage denials showing the CLI denied text.
- **Relative repo root resolved absolute** (`dc7d8f0`): `pip -repo .`
  (relative repo path) previously failed closed at the mount (`source "." is
  not absolute`); the executor now resolves Dir to an absolute
  symlink-resolved path (Abs anchored to process cwd + resolveExistingPath,
  same footing as the shell executor) before guest-cwd/mount; missing or
  unresolvable roots still `ErrSandboxRepoDirMissing`; tests pin argv for
  Dir `"."` and relative temp dirs, and all pins are green.

Verification after the wave, honestly framed: the independent verifier MET,
including mutation non-vacuity M1–M5 and real-boundary probes (the mounted
read-only repo visible via `cat go.mod`, a write to `/work` denied Read-only
file system, the env injection value passed literally, gofmt an honest 127
with stderr, the `JAI_SANDBOX_MOUNT_ROOTS`-unset denial naming the variable;
a durable real-boundary env-literal probe was added). Parent real smoke
(local env, not committed code): with `JAI_SANDBOX_MOUNT_ROOTS` set, the
default-sandbox smoke with `-repo .` now honors the mount and runs the
declared gofmt in the guest → honest `sandbox exec exited with code 127
(stderr: sh: line 0: gofmt: not found)` — the alpine guest has no Go/Git
toolchain (a jai_sandbox domain item, never faked); with
`PIP_EXEC_SANDBOX=0` the same prompt succeeds (provider `jai_inference`,
model `qwen4`, contract `jai_pip (5 task(s))`, `gofmt -l . => ""`,
`status: ok`). The locally installed `pip` was reinstalled from the updated
tree (environment, not committed).

### Added — operator-declared sandbox image closes the guest toolchain gap (2026-12-28) — `60c4ebd`

- **`sandboxmcp` image rendering** (`60c4ebd`): `ExecOptions.Image` is
  validated fail-closed pre-spawn (`ErrImageInvalid`: whitespace/control
  chars/leading `-`) and rendered as `--image <IMG>` after `--timeout-ms`
  and before the mount pairs and the `--` terminator — exactly one; the
  zero-options Exec argv stays byte-identical; never `--allow`; exit
  contracts unchanged.
- **Owner-declared `PIP_SANDBOX_IMAGE`** (`60c4ebd`): read at exec time and
  passed on both the plain and declared-attrs paths; an invalid declaration
  fails closed pre-spawn (`ErrSandboxImageInvalid` wrapping `ErrImageInvalid`)
  with no spawn; unset keeps the previous argv (the default CLI alpine →
  toolchain commands fail honestly 127); mounts and image combine; the
  read-only repo mount, guard-before-execution, deny-by-default egress and
  `PIP_EXEC_SANDBOX` opt-out are unchanged.
- **Tests** (`60c4ebd`): hermetic argv/validation/env pass-through pins plus
  opt-in real-boundary probes (with `PIP_SANDBOX_IMAGE=golang:1.27` and
  `JAI_SANDBOX_MOUNT_ROOTS=<parent>`: the declared gofmt succeeds exit 0
  inside the guest over the read-only mounted repo; guest writes denied;
  egress deny-by-default holds with the image (getent deny); an invalid
  declaration fails closed pre-spawn; the missing-toolchain honest 127 is
  preserved with the image env pinned unset (premise pin); the mount-roots
  denial wording skips honestly). Live facts: the `golang:1.27` guest has
  go 1.27.5, gofmt and git 2.47.3 — `go build ./...`, `git status --short`
  and `gofmt -l .` all rc0 over the mounted repo; `golang:1.27-alpine` has
  go/gofmt only (no git). The independent verifier MET (mutation
  non-vacuity; real probes A–D; the advisory follow-up is closed).

Verification after the wave, honestly framed: the parent real smoke (local
env, not committed code — the installed `pip` reinstalled from the tree,
sha256 `2ea6e2e2…`) with `PIP_SANDBOX_IMAGE=golang:1.27` and
`JAI_SANDBOX_MOUNT_ROOTS` set ran the default-sandbox smoke with `-repo .`
(declared gofmt prompt, real qwen4 + faust resolver) to a full success
report in 2.1s — provider `jai_inference`, model `qwen4`, contract
`jai_pip (5 task(s))`, plan/action `gofmt -l . => ""`, `status: ok`; the
same run without the image env reports the honest 127 `sh: line 0: gofmt:
not found`. No code was pushed into jai_faust, jai_istari or jai_sandbox —
they remain untouched (the adapter lives in PIP: `internal/faust`,
`internal/trust`, `internal/sandboxmcp`); jai_sandbox image/toolchain
provisioning stays an owner-side choice there, and a local task record
(`odd/tasks/pip-sandbox-image.md`, gitignored) notes the context.

### Test — portable recorded paths in the e2e audit artifacts (2026-12-28) — `ddfaa1d`

The local gitignored harness now records portable fields — `events_file`
repo-relative (`e2e/runs/<stamp>-<task>.jsonl`), `faust_bin` a binary
identifier (`jai_faust`, never an absolute machine path) and `summary.repo`
`.` — pinned by harness tests (the no-`/Users/`//`/tmp` rule). Fresh real
audit against the local omlx Qwen 4 with the pinned jai_faust v2.1.5
(stamp `20261228T175808Z`): 6 tasks all ok, 15.84s total (build 1.72s,
lint 0.988s, test 10.62s, x-git-diff 840ms, x-git-status 836ms, x-gofmt
845ms), validate 7 passed 0 failed, `wiring.model=qwen4`, post-run git
snapshots; zero absolute machine paths remain in the tracked
`e2e-results` JSON (checked over all 8 files). The harness stays
local-only/gitignored and nothing local is committed — the tracked
artifacts now carry no machine-local paths.

### Added / fixed — conversational agent turn behind the harness (2026-12-30) — `3b4b016`, `08bb2a1`, `a535df8`, `0275cd8`, `a30dc83`

The agent-turn wave (`odd/tasks/pip-agent-turn.md`, S1–S4; branch
`feat/agent-turn`, from `feat/pet-refine`): the prompt turn became a
normal conversational agent turn behind the unchanged harness — the
model's plain-text answer is the response the user reads, not a
deterministic report.

- **Provider conversation call + the proposal form** (`3b4b016`): an
  additive `Chat` over `omlx-client chat --system <system> --envelope
  <prompt>` (system omitted when empty; the `Plan`/`Act` argv stays
  byte-identical, pinned), and the documented proposal form — a line
  starting exactly with the case-sensitive marker `PROPOSE CMD:`
  followed by one bare command line — parsed by a pure `ParseProposal`;
  conversational text («Hola. Soy PIP.» and prose) stays an answer and is
  never a command (the observed defect: prompt «hola» answered
  conversationally failed `act` with `sh: Hola.: not found`, exit 2).
- **Conversational turn** (`08bb2a1`): the loop carries the conversation
  per step — a proposed command runs through the unchanged harness seam
  (`jai_faust guard --stage pre-tool` + the sandbox executor) and its
  observation (a named rule or the exit code on deny/failure) goes back
  to the model; the response is the model's answer; the loop is bounded
  by `MaxProposalSteps` = 8; the plan/act turn is preserved byte-identical
  and the non-editable cmd tests pin it.
- **Serve and CLI answer with the model reply** (`a535df8`): the response
  string is the answer in `pip serve` and `pip -prompt`, the frozen
  `{ok, response, exitCode}` envelope and the event/session shapes are
  untouched; guard-deny and failing proposals exit 0 with the observation
  fed back; the act-cancel path still emits the terminal event.
- **Conversation persisted and continued across turns** (`a30dc83`, with
  the record boundary frozen at the first failed proposal `0275cd8`):
  the session record gains an additive `messages` field (legacy records
  valid, JSON shape unchanged); the conversation is seeded from the
  record and snapshotted at every persist site; serve passes the prompt
  verbatim — the text-report fold (`internal/serve/continue.go`) is
  removed, so a follow-up prompt continues the conversation.
- **Desktop-pet refinements** (branch `feat/pet-refine`: `67fc84f`,
  `c4aff73`, `e5e2c2f`): the ball rests at half its browser on-screen size
  with a quit control on it (`pipPet.quit` → `app.quit`); the pet prompt
  is routed through the Electron main process to the serve base URL (env
  `PIP_SERVE_URL`, default `http://127.0.0.1:8798`) with an honest
  offline message when nothing listens; the gadget rack stays off the
  prompt panel.

Docs, help text and the `docs/system-prompt.md` mirror refreshed for the
conversational turn (task T3; the mirror is a local-only convenience —
`/docs/*` is gitignored, so only the constant is enforceable).

### Added — chat interface + model selector gadget, wave 1 (2026-12-30) — `odd/tasks/pip-chat-ui.md`

First wave of the owner's «Todo, en olas separadas» (S1–S3): the chat
interface and the model selector gadget, additive over the frozen serve
envelope. The wave's commit ids land with its own `feat(serve):` (T1–T2) and
`feat(web):` (T3–T4) commits; this entry is the wave's docs unit (T5).

- **Model selection surface (S2):** `pip serve` and `pip` gain the `-model
  <id>` flag; the effective model resolves `-model` flag > persisted
  `<session-dir>/model-selection.json` > the server default (empty), and is
  passed to the transport as `omlx-client … chat --model <ID>` (connectors
  without a model seam stay inert). `GET /api/models` lists the chat-capable
  models the local endpoint really serves through `omlx-client models --json`
  (projected to `{id, type, maxModelLen, ownedBy}`; the non-chat
  `model_type` values `embedding`, `reranker`, `audio_tts`, `audio_stt` are
  dropped; an unreadable catalogue answers 502 `exitCode 2`, never a silent
  default list). `POST /api/model` validates the selection against that live
  catalogue, fail-closed (400 `exitCode 1` for an empty, unknown or
  non-chat-capable id; 502 `exitCode 2` when the catalogue cannot be read),
  and only then persists it atomically in `<session-dir>/model-selection.json`
  (`{"model":"<id>"}`) — a reserved file in the session state directory,
  never listed or loaded as a session record.
- **Transcript (S1):** `GET /api/transcript?session=<id>` renders the
  session's persisted conversation (`{"ok":true,"session":"<id>",
  "messages":[{"role":"user|assistant|observation","text":"…"}]}`, 200 with
  `messages: []` for a session with no record yet, 400 `exitCode 1` for a
  malformed session id); `POST /api/prompt` gains an additive optional
  `messages` field with the messages this turn added, same shape.
- **Chat log (S1, web):** the prompt shell renders the whole conversation as
  a chat log — user rows, assistant replies through a plain-TypeScript
  markdown renderer (headings, emphasis, inline code, fenced code blocks with
  their language label and an honest copy control, lists, links, no new npm
  dependency), tool proposals / guard verdicts / sandbox observations as
  structured log rows and inline errors — replacing the plain
  `.prompt-response` blob; the log scrolls on its own and follows the newest
  message; the desktop pet reads the transcript through the Electron
  main-process bridge.
- **Model selector gadget (S2, web):** a rack gadget pill labelled with the
  active model id (or `default` when the server default decides); pressing it
  opens a panel listing the chat-capable catalogue, marks the active one and
  switches through `POST /api/model`.
- **Docs and help text (S3/T5):** README serve/CLI sections document the
  `-model` flag, the new routes and the additive `messages` field; the
  mascot/UI section describes the chat log and the model selector gadget;
  `docs/architecture.md` gains the serve-surface section (precedence,
  persistence file, transcript endpoint); the README's **Local installation**
  section documents the real packaging commands (`scripts/package.sh
  ~/.local/bin/pip --force` to build and refresh the owner's local CLI,
  `scripts/package-pet.sh --force` for the packaged pet app), with publishing
  remaining the user's decision.

### Added — visual fusion of the pet window and browser stage, wave 2 (2026-12-30) — `odd/tasks/pip-visual-fusion.md`

The owner's chosen direction «Fusiona 02 + 03» (S1–S3), applied to the web
surface; the code landed in the wave's commits and this entry documents it.

- **02 + 03 composition (`e6f5935`):** restyled the 520×480 desktop pet window
  and browser stage to a dark instrument band on top (arc gadget rack and model
  chip), the whole 3D orb as the focal point circled by a dashed orbit ring,
  the model panel opening as a radial spoke from the orb and a full-width
  monospace ledger chat below (prompt row at the bottom of the ledger).
- **Pure geometry module (`web/src/surface/layout.ts`):** `surfaceLayout` /
  `mascotFormBox` (no DOM, React or three.js) dock the band, ledger and model
  panel so the orb's clear box never intersects them; pet mode docks the orb
  top-left below the band, the panel right and the ledger bottom; wide browser
  rails put band + panel left and ledger right with the centred orb between;
  narrow browser stacks them.
- **Docked-ball hit testing (`b43bf65`):** new pure pointer helper
  `web/src/mascot/pointer.ts` (`pointerNdc`) maps client coordinates through
  the canvas bounding rect (which carries the docked CSS translate), fixing
  hit testing and pointer-following on the shifted canvas; the Electron
  presence probe (`web/electron/presence.test.cjs`) is updated to assert the
  wave-2 composition and docked-ball hit testing.
- **Headless capture/metrics probe (`web/electron/capture-pet.cjs`, `e6f5935`):**
  renders the built pet page offscreen at 520×480 and the browser stage at
  1280×800, writes `design/pip-chat-surface/.screenshots/wave2-pet.png` and
  `wave2-browser.png`, and asserts the geometric invariant on the rendered DOM
  rects (the orb clear box never intersects band, ledger or model panel).

### Fixed — internal audit defects, wave 3 (2026-12-30) — `odd/tasks/pip-internals.md`

Every audit finding F1–F14 closed with honest, fail-closed behaviour;
commits `ea73219` (T1) and `cb8dd56` (T2), this entry documents the wave.

- **Empty model reply (F1, `ea73219`):** an empty reply is a named failure
  (`agent.ErrEmptyModelReply`: `model reply was empty`, wrapped `chat: model
  reply was empty: provider %q returned an empty reply`) before appending; the
  turn persists as failed with no empty assistant message and the session
  stays usable; persisted history skips unusable turns (empty role or text).
- **Event identity and shared emitter (F2/F3, `ea73219`):** `PIP_EVENT_LOG`
  events carry the run's session id (CLI run mints one id for record and
  events; resume uses the record id; serve scopes the shared emitter per run
  with `events.WithSession`); `pip serve` builds one emitter in `serve.New`
  shared across requests (seq never restarts at 1) and closes the opened sink
  at shutdown, removing the per-request file-descriptor leak.
- **Resume model selection (F4, `ea73219`):** `pip resume` gained `-model`
  with the run path's precedence (`-model` > persisted
  `<session-dir>/model-selection.json` > server default).
- **Corrupt model selection (F5, `ea73219`):** an existing unreadable or
  malformed `model-selection.json` warns on stderr by name and falls back to
  the default model; absent stays silent.
- **Serve startup validation (F6/F7, `ea73219`):** `serve.New` rejects a
  provider that does not implement the `ConversationProvider` seam and
  validates `PIP_EXEC_SANDBOX` via `agent.SandboxExecEnabled()`; `pip serve`
  turns either failure into a usage error (exit 1) at startup instead of
  booting and failing every prompt with 502.
- **Audio bridge honesty (F8, `ea73219`):** STT/TTS upstream-request
  construction failures answer 502 `exitCode 2` like every other upstream
  failure, never 500.
- **Dead models seam removed (F9, `ea73219`):** the unreachable `bin = jp.Bin`
  branch in `/api/models` is removed.
- **Visible sink failures (F10, `cb8dd56`):** broken event and session sinks
  report their failure count on stderr at process exit (`pip`, `pip resume`)
  and at serve shutdown (`Server.Close`), one line per sink only when non-zero;
  healthy sinks stay silent.
- **Per-run observed model identity (F11, `cb8dd56`):** the observed model
  travels through a per-call context seam (`agent.WithModelObservation` /
  `agent.ObserveModel`), so concurrent runs on a shared provider never read
  another run's model.
- **Bounded run registry (F12, `cb8dd56`):** the registry keeps a bounded FIFO
  window of `maxFinishedRuns = 64` finished-session entries (409 preserved for
  recent finished sessions, older evicted to unknown 404) so it cannot grow
  without bound.
- **JSON request body caps (F13, `cb8dd56`):** `/api/prompt`, `/api/cancel`,
  `/api/sessions/discard` and `/api/model` cap JSON bodies at 1 MiB (1048576
  bytes) with `http.MaxBytesReader` (`maxJSONBodyBytes = 1 << 20`); an
  oversized body answers 400 with `exitCode 1` and changes nothing; documented
  in the `pip` and `pip serve` help text.
- **Atomic discard (F14, `cb8dd56`):** the live-run check and the session
  record delete run under one registry lock section (`runRegistry.discard`),
  refusing a live run (409 `ErrSessionRunning`) without deleting its record
  and preventing a new run from registering between check and delete.

### Added — mascot, window and typography polish + the zampa eating effect, wave 4 (2026-12-30) — `odd/tasks/pip-mascot-polish.md`

The owner's «sigue mejorando la mascota y las ventanas y los efectos …
también en la fuente de la letra» and «la pantalla se redimensiona poco a
poco … se la come el front» (S1–S3): the code landed in commits `f761bc7`
(T1–T2) and `b3dc909` (S2 framing fix), this entry documents the wave.

- **Type contract (`f761bc7`):** `web/src/surface/typography.ts` — a pure
  module (no DOM, no React, no side effects) and the single source of truth
  for the surface's fonts: the six-step scale `TYPE_SCALE` (micro 9.5,
  label 10.5, body 12, emphasis 13, title 15, display 19 px), the six named
  roles `TYPE_ROLES` (display, body, label, mono, meta, code — scale token,
  family, weight, leading, tracking) and `TYPOGRAPHY` (system display cut,
  system UI sans, true monospace); `cssTokenValues()` derives the
  `--pip-font-*`, `--pip-leading-*` and `--pip-tracking-*` custom properties
  `web/src/index.css` `:root` declares, and
  `web/src/surface/typography.test.ts` pins the CSS tokens against the module
  verbatim (no ad-hoc `font-size` sizes left).
- **Refined surfaces and icons (`f761bc7`):** the instrument band, pills,
  model panel and ledger restyled on the type/radius/spacing tokens with
  **inset-only elevation** (`--pip-shadow-panel`, `--pip-shadow-glow`,
  `--pip-shadow-pill`, `--pip-shadow-pill-hover`,
  `--pip-shadow-inset-ring` — inner strokes and highlights only; no outer
  glow/shadow may bleed over the mascot's pixels) and the line icons unified
  to one stroke weight (1.8, `stroke="currentColor"`, round caps,
  `fill="none"`).
- **Mascot material and lighting polish (`f761bc7`):** `MATERIALS` in
  `web/src/mascot/contract.ts` — a soft studio environment (three's
  `RoomEnvironment` image-based lighting in `Stage.tsx`, scaled by
  `environmentIntensity`), a clearcoat shell on the body and visor, and a
  soft additive eye bloom limited to the two eyes (a sprite inside each eye
  group, no halo on any other part).
- **Agent-state chip (`f761bc7`):** the ledger head (`.prompt-head-state`)
  states what the dot is doing — the same named `data-mascot-state` the
  mascot announces — beside the `local` live dot.
- **The zampa effect — pure state machine (`f761bc7`, `b3dc909`):**
  `web/src/mascot/zampa.ts` (`createZampaState`, `startZampa`, `stepZampa`,
  `zampaPose`; phases `idle` | `shrink` | `swallow` | `restore` | `notice` |
  `done`; tunables in `ZAMPA`: 10 steps, 0.7 s shrink, 0.32 s swallow,
  0.34 s / 6 steps restore, `minScale` 0.48, `mouthOpenWide` 3.6,
  `reducedNoticeSeconds` 0.9). The shrink moves in small visible monotonic
  steps anchored on the ball while the mouth opens exaggeratedly, the front
  end (the prompt ledger) is drawn into the mouth and swallowed, then the
  window restores to its normal size. Reduced motion enters `notice`
  instead: no resize, no scale motion, the honest `.zampa-notice` («Zampa —
  el prompt se traga sin animación»). `App.tsx` steps the machine every
  animation frame and drives the DOM imperatively (`data-zampa-phase/step/
  swallow/front/active/motion`, `--zampa-front`/`--zampa-dx`/`--zampa-dy`/
  `--zampa-swallow`); the browser stage uses a CSS `scale()` anchored on the
  ball centre.
- **Validated Electron resize channel (`f761bc7`):**
  `web/electron/petResize.cjs` (`validateResizePayload`,
  `createResizeController`, `boundsFor`) — payloads are validated
  (`{phase:'begin', anchor?}`, `{phase:'step', scale}` in [0.2, 1],
  `{phase:'end'}`; anything else is an honest rejection, never a mutated
  window), one effect at a time, the window shrinks/grows around the anchor,
  the end restores the exact pre-effect bounds and never fights a user move
  or resize (adopted as the new base). `main.cjs` wires it to the
  `pet:resize` IPC handler and `preload.cjs` exposes `pipPet.resize`; unit
  tests in `web/src/surface/petResize.test.ts`.
- **Ball-whole framing fix (`b3dc909`):** the shrink is anchored on the ball
  rather than the mouth, the pinned stage drifts toward the window centre
  (`zampaBallShift`, monotonic, full centring at the final size), the final
  scale was raised to 0.48 so the mascot clear box always fits, and the
  whole prompt ledger collapses into the mouth;
  `web/src/surface/zampaFraming.test.ts` proves the clear box stays inside
  the window at every shrink, swallow and restore step with a breathing
  margin and the exact base restored.
- **Capture proof (`f761bc7`, `b3dc909`):** `web/electron/capture-pet.cjs`
  wires the real resize controller over its `pet:resize` handler, writes
  `design/pip-chat-surface/.screenshots/wave4-zampa-{1,2,3}.png`, samples
  every shrink/swallow/restore step and asserts the per-step containment
  invariant (clear box inside the window bounds at every sampled step, a real
  margin, every resize step size sampled), the rendered ball whole and
  unclipped on the captured pixels, the swallowed front end and the exact
  restored bounds, plus the reduced-motion path (zero resize calls, the
  notice).

### Added — local OpenAI-compatible connector (`openai_compat`), wave 5 (2026-12-30) — `odd/tasks/pip-openai-compat.md`

«Tampoco ví selector de model» (S1) and «Trabaja con instalación local» (S2):
the model selector's single-endpoint gap is closed by a declared local
endpoint connector — no cloud, no credentials.

- **Connector (T1):** `openai_compat` registered in the provider registry
  (`internal/provider/openai_compat.go`): local OpenAI-compatible HTTP
  endpoint (stdlib only, no auth header), URL normalization (base with or
  without a trailing `/v1`; catalogue `GET <base>/models` when the base ends
  in `/v1`, else `GET <base>/v1/models`; chat `POST <base>/v1/chat/completions`),
  the OpenAI-style catalogue parsed fail-closed and filtered with the shared
  chat-capable rule, non-streaming chat body `{"model", "messages"}` with the
  reply text from `choices[0].message.content`, an empty content (e.g. a
  reasoning-only truncation) as an honest `agent.ErrEmptyModelReply` failure
  naming that the endpoint returned no content, and the wave-3 per-call model
  observation seam (`ObservesModelPerCall`).
- **Wiring (T2):** `-openai-url` (env `PIP_OPENAI_URL`) and `-openai-timeout`
  (default `5m0s`, must be positive) on `pip`, `pip serve` and `pip resume`;
  a missing URL fails closed as a usage error (exit 1), endpoint failures map
  to exit 2. Help text documents every flag and the connector name; with the
  connector active, `GET /api/models` lists its catalogue and `POST /api/model`
  validates and persists a switch that is sent as the chat body's `model`.
- **Docs (T3):** README section for the connector with the concrete local
  Neutrino-2 example (`http://127.0.0.1:8010/v1`, model `neutrino-2`), flag
  lists updated, the "Local model endpoints (Neutrino-2 synergy)" note now
  references the connector, and the local architecture note records the seams
  and normalization rules.

### Added — honest turn cards, plan step ledger and presence snapshot, wave 6 (2026-12-30) — `odd/tasks/pip-flow-cards.md`

«aparte de visualmente todo tiene que estar bien bien adecuado a lo que es un
agente un dot» (S1) with the owner's decision «Seguir autónomo, con tarjeta
informativa» (L2 — no confirmation gate): the chat shows as structured cards
what was proposed and what really came out, the plan ledger types the real
states, and the ledger head states what PIP is doing right now. Code in
commits `a116078` (T1) and `75e1444` (T2).

- **Turn cards (T1, `a116078`):** `internal/agent/observation.go` records the
guard verdict and the shell/sandbox observation per step through a per-step
context sink and derives the card from the real steps, never parsed from
prose. The additive optional `cards` array rides on `POST /api/prompt` (this
turn's cards) and `GET /api/transcript` (the whole session's cards) with
`{"command","phase","verified","exitCode","output","reason"}`; `phase` is
`proposed` | `executed` | `denied` | `failed`; `verified` is true ONLY when
the guard allowed, the command really ran and exited 0 — never for a
proposal, a denial, a failure or an unknown outcome; `reason` names the guard
rule on a denial; `output` is bounded at `MaxCardOutputBytes` = 4096 bytes
and truncated honestly with a visible marker naming the real total; `exitCode`
is present when known and absent (never null) when unknown.
- **Plan step ledger (T1, `a116078`):** `GET /api/sessions` entries gain an
additive optional `steps` array `[{"index","command","state"}]` (`index`
1-based) derived from the record's persisted cards with the honest states
`pending` | `running` | `verified` | `denied` | `failed`: only an
executed-and-verified card is `verified`, a denial is `denied`, a failure
`failed`, and an unexecuted or unverified step is `pending`, never a pass.
- **Persistence across resume/restart (T1, `a116078`):** the session record
carries the additive omitempty `cards` array (`session.Card`); the
conversational loop collects the whole session's cards across turns, writes
them at every step boundary, and `pip resume` carries them forward, so
`GET /api/transcript` serves them again after a restart.
- **Web rendering and presence (T2, `75e1444`):** the chat renders the cards
(proposal, executed with exit code and bounded output, denied with the guard
reason, failed) in `web/src/chat/ChatLog.tsx` through the pure parser in
`web/src/chat/cards.ts` (which enforces the honesty rule on the client);
`web/src/chat/StepLedger.tsx` renders the typed step ledger from
`web/src/session/steps.ts` with its real states; the ledger head carries the
state-bound presence snapshot from `web/src/surface/presence.ts` — mascot
state, real provider, active model and the current step, with honest
fallbacks (`unknown` provider, `default` model, `no steps`).
- **Autonomy (L2):** there is no confirmation gate; the guard and the
sandbox keep judging every command line and the card reports honestly what
was proposed and what came out.

### Added — audit trail with credential redaction and ask-don't-guess cards, wave 7 (2026-12-30) — `odd/tasks/pip-audit-ask.md`

S1/S2/S3 «podemos absorber las ideas de de ellos y funcionalidades y tenerlo
en PIP»: the two remaining research ideas (a local audit trail with
credential filtering, and handling uncertain calls) are absorbed. Code in
commits `256ec53` (T1), `69d8ebe` (T2) and the record-wide and wire
redaction fixes `a084446` and `ba9fce3`.

- **Redaction pass (T1, `256ec53`):** `internal/redact` (pure, deterministic,
  no network, disk or process state): `Redact` rewrites the pinned
  credential shapes to `[REDACTED]` — `Bearer <token>` (scheme kept),
  `sk-…`/`sk_live_…` keys, `ghp_`/`gho_`/`github_pat_` tokens, `AKIA…` AWS
  keys, `KEY=`/`PASSWORD=`/`TOKEN=`/`SECRET=`/`API_KEY=` assignments (key
  kept, value redacted) and PEM private-key blocks — and returns the count.
  Non-secret text is byte-identical with no marker; when something was
  redacted the result ends with the visible marker
  `… [N secret(s) redacted]`, never silent.
- **Redaction scope (T1 `256ec53`; record-wide `a084446`; wire `ba9fce3`):**
  applied to every persisted/emitted string and every wire surface — the
  event-log lines of `PIP_EVENT_LOG` (file created `0600`; the session id
  and every data string recursively, in `internal/events`); the card strings
  `command`, `output`, `reason` and `question` when the card is built
  (`internal/agent/observation.go`, `buildTurnCard`); and the whole
  persisted session record (`Save` → `redactRecord` in
  `internal/session/session.go`, commit `a084446`): `repo`, `prompt`,
  `provider`, `status`, every `plan` and `results` entry, every stored
  `messages` copy of every role (`toSessionMessages` in
  `internal/agent/conversation.go` redacts user, assistant and observation
  turns alike) and every card string (`command`, `phase`, `output`,
  `reason`, `question`), with `SessionID` left verbatim because it names the
  record file. On the wire (commit `ba9fce3`): the `POST /api/prompt`
  `response` answer, its additive `messages` entries and its cards are
  redacted (`handlePrompt`, `turnCardsFromAgent`); `GET /api/transcript`
  serves the stored redacted messages and re-redacts cards
  (`turnCardsFromRecord`); `GET /api/sessions` serves stored redacted
  entries and redacted step commands (`sessionStepsFromCards`). What stays
  live is the in-memory conversation and the model calls: they keep their
  real text (the model needs the real observation) and are never rewritten;
  on resume/continuation the stored redacted, marked copy is what replays.
- **Ask, don't guess (T1, `256ec53`):** `cards` entries gain the additive
  optional fields `uncertain` (bool) and `question` (string, only when
  uncertain), pointer-omitempty on the wire (`internal/serve/cards.go`,
  `internal/session/session.go`) so plain cards and the frozen wave-6
  envelopes stay byte-identical. A proposal whose verdict is a fail-closed /
  unjudgeable rule (`unjudgeable_*`, `fail_closed`) or that the pipeline
  could not classify (a deny with no named rule, or a decision neither allow
  nor deny) is `phase:"denied"`, `verified:false`, `uncertain:true` with a
  `question` naming what the owner can do (reformulate the command or run it
  themselves); it is never executed and never verified. A plain named-rule
  denial stays `uncertain:false` with no `question`.
- **Web (T2, `69d8ebe`):** an uncertain card renders as a question card
  addressed to the owner (`cardLabel` `question for owner · not executed`,
  `data-card-uncertain="true"`, `data-role="question"`, the client parser
  never lets an uncertain card verify), and the redaction marker renders as
  a badge (`parseRedactionMarker` / `redactionBadgeText`: `N secret(s)
  redacted`, `data-role="redaction-badge"`) on cards and observation rows;
  the stored text is never rewritten client-side and existing cards keep
  their look.
- **Autonomy:** there is still no confirmation gate — a question card asks
  the owner, it does not block or execute; the guard and the sandbox keep
  judging every command line.
- **Docs (T3):** README audit trail and redaction clause with the question
  card, and the wave-7 architecture note.

## [v0.4.0] — 2026-12-25 (`65d37c4`)

The review-driven wave: external review P0/P1 absorbed as units, plus the
session-lifecycle review follow-up (`odd/tasks/pip-roadmap.md`).

### Added

- **Real isolation (P0):** the `jai_sandbox` MCP client for isolated exec —
  `3b814b3` — wired into the gated exec path (`7471579`) and enforced by
  default behind the faust guard (`de86bcd`), with the server binary name
  resolved from jai_sandbox (`f99170c`). Owner opt-out only via
  `PIP_EXEC_SANDBOX=0`/`off`.
- **Trust/provenance (P0):** the trust transport over jai_istari's public CLI
  (`python3 -m istari.saruman sbom` / `verify`) — `6bed72a` — with
  `pip trust record` / `pip trust verify` and workspace verification against
  the istari manifest (`65d37c4`), fail-closed before any command.
- **Observability (P1):** the structured session event stream over the agent
  loop — `ab0b4c2`.
- **Session lifecycle (review P1):** cancel a running task — CLI signal
  handling and `POST /api/cancel` (`9928d9c`); durable session state
  (`PIP_SESSION_DIR`) and `pip resume` with guard re-gating (`8130034`).
- Rhizoma retrieved context injected into the loop prompt before the first
  model call (`0ade770`), best-effort and honestly reported
  (`MEMORY_RETRIEVED`).
- Serve parity with the CLI — sandbox exec declaration and event stream
  (`9603305`).

### Fixed / chore

- Trust advisories A8–A12 closed (`fb413a4`); sandbox advisories closed
  (`7f32b4e`, `30b8e68`, `0433d22`, `189b4cf`); sandboxmcp comment identity
  fix (`9380f66`).
- Version pins synced (`6e40037`), jai_istari pinned `v1.3.0` (`b26b5f7`).

## [v0.3.0] — 2026-12-24 (`2821218`)

The adapter wave: PIP-11/PIP-12 delivered (`odd/tasks/pip-roadmap.md`).

### Added

- **PIP-11 — memory adapter:** memory access through the declared memory
  adapter with Rhizoma as the default backend, consumed only through its
  public `rhiz` CLI (`rhiz search` / `rhiz context`), never its internal
  modules — `9d6ebd4` (with the live consumption surface documented and two
  memory regressions pinned, `5b6929a`).
- **PIP-12 — default adapter set:** the default wiring declares the public
  jai_org family — inference over `jai_inference`, memory over Rhizoma,
  trust/provenance over `jai_istari` — every adapter replaceable by
  declaration alone — `47165d9`.
- **PIP's own contract:** `jai_pip`'s own `jai_faust.yml` request manifest —
  `4a76fdb`.
- **PIP's system prompt:** adapted from the j.Ai personality to PIP's
  identity — `0ae0648` (later carried into the inference prompts by
  `0fc8be0`, see Unreleased).

### Fixed / chore

- Declared-cwd boundary hardening: repo-root resolution (`84f5a93`),
  fail-closed rejection of escapes (`57a57c2`), symlink/case-fold/relative
  root/sentinel advisories (`dab22ce`, `b724338`), physical-cwd anchoring
  (`7355343`), fail-closed stat classification (`3de94b7`).
- Pin bumps: jai_faust `v1.8.0` + Rhizoma `v0.8.0` with re-check
  verification (`4a65258`, `acfc7f5`, `1487bf8`), jai_faust `v1.9.0` LTS
  consolidation (`7610e2e`).
- Fresh-clone manifest resolution (`be611e8`), SEO meta head / web manifest
  / robots (`ddefd9b`), README stack sync (`da065e0`), Blender `__pycache__`
  ignored (`2821218`).

## [v0.2.0] — 2026-12-23 (`f32b37a`)

The roadmap core wave: **PIP-01..PIP-10 complete**
(`odd/tasks/pip-roadmap.md`, `odd/tasks/pip-bootstrap.md` specs S1–S7):

- **PIP-01/PIP-02** — the provider-agnostic agent loop (receive a prompt,
  resolve the repo's contract, plan, act, report) and the declared provider
  connector seam (the connector is declared, the provider is not baked in).
- **PIP-03** — the faust harness wiring: contract reads through the public
  interfaces (`show --json`, `session --json`, `plan --json`, `show --task`,
  faust/v1 envelopes, exit codes 0-5) and every command line judged through
  `jai_faust guard --stage pre-tool` before execution; a deny blocks
  execution.
- **PIP-04** — the faust config expertise flows (`pip config`): inspect,
  propose a `jai_faust.yml` iteratively, grant propose-only — PIP never
  grants.
- **PIP-05** — deployable isolated packaging (`scripts/package.sh`): a
  single static artifact runs from anywhere without installing anything.
- **PIP-06..PIP-10** — the mascot surfaces: the 3D ball with physics, the
  eye → mouth prompt shell, the STT gadget, the TTS mode and the rack's
  extensible slot contract (the last commit of the wave, `f32b37a`, being
  PIP-10 T1).

Release note (roadmap): the release range was assessed high-risk and its
single-candidate review was blocked at preflight with
`lens_context_budget_exceeded`; every commit in the range carries its own
approved + acknowledged native review against its committed range.

## [v0.1.0] — 2026-12-22 (`c7d2911`)

The design seed: the specs (`odd/tasks/pip-bootstrap.md`, S1–S7), the master
skill, the design and the architecture. **Nothing is implemented yet** — the
seed is documents only; the roadmap that orders the build lives in
`odd/tasks/pip-roadmap.md`.