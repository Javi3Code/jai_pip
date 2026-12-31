# Changelog

All notable changes to `jai_pip` (PIP) are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows the repository's own release history: every entry
cites the real commit(s) it documents. Dates are the commit dates on `main`.

## [Unreleased]

## [v0.5.1] — 2026-12-31 (`428e4a4`)

The patch that keeps the audit trail's redaction marker honest under
composition and restores the README's declared adapter set heading.

### Fixed

- **One accurate credential redaction marker** (`428e4a4`): redaction is
  idempotent under composition — an already canonical redacted string
  re-redacted inside a fresh one (an uncertain question built from an
  already-redacted command) keeps exactly one trailing
  `… [N secret(s) redacted]` marker whose count matches the `[REDACTED]`
  placeholders actually present, never the number quoted by an existing
  marker; a badge-format literal in ordinary prose stays byte-identical.

### Changed

- **Restored the declared adapter set heading** (`e6907f1`): the README's
  "Declared adapter set" section is back under its real heading.

## [v0.5.0] — 2026-12-30 (`4c96701`)

The release that turns PIP into a conversational dot agent with a product
surface: the model answers in plain text and proposes commands through the
guard and the sandbox, the chat and the model selector are driven by the live
catalogue, the audit trail redacts credentials and asks instead of guessing,
and the desktop pet gets a visual system and the zampa effect. Covers the
work of 2026-12-26..30.

### Added

- **Conversational agent turn behind the harness** (`3b4b016`, `08bb2a1`,
  `a535df8`, `0275cd8`, `a30dc83`): the response is the model's plain-text
  answer; a command is proposed only through the documented `PROPOSE CMD:`
  form and reaches the executor through the unchanged guard + sandbox seam,
  with the observation fed back and the loop bounded at 8 proposal steps.
  The session record gains the additive conversation (`messages`) and
  continues across turns verbatim; the plan/act turn stays byte-identical.
- **Chat log and model selector gadget** (`acb0177`, `d320ae2`, `6b59133`):
  the `-model` flag, the live catalogue (`GET /api/models`), validated and
  persisted model switches (`POST /api/model`,
  `<session-dir>/model-selection.json`), `GET /api/transcript` and the
  additive `messages` field on `POST /api/prompt`; the web chat log renders
  markdown replies, structured log rows and inline errors, and the rack's
  model gadget lists the chat-capable models and switches the active one.
- **Local OpenAI-compatible connector `openai_compat`** (`63cf670`,
  `ac801fe`): a declared connector for any local OpenAI-compatible endpoint
  (stdlib only, no auth header) with URL normalization, the shared
  chat-capable catalogue rule, `-openai-url` / `PIP_OPENAI_URL` and
  `-openai-timeout` (default `5m0s`); an empty reply is a named failure,
  never a silent empty success.
- **Visual system of the pet window and browser stage** (`e6f5935`,
  `b43bf65`, `f761bc7`): the 02 + 03 visual fusion — instrument band and
  gadget rack over a full-width monospace ledger chat, the whole orb as focal
  point with the radial model panel — with pure docking geometry and
  docked-ball hit testing, then the surface type system, inset-only
  elevation, unified stroke icons and the studio lighting, clearcoat and
  eye-bloom material polish.
- **The zampa eating effect** (`f761bc7`, `b3dc909`): on a send the pet
  window shrinks in 10 visible monotonic steps to 0.48 scale while the mouth
  opens wide and the prompt ledger is swallowed, then restores its exact
  pre-effect bounds through the validated Electron resize channel; the ball
  stays whole and unclipped at every step, and reduced motion gets an honest
  notice instead.
- **Honest turn cards, plan step ledger and presence snapshot** (`a116078`,
  `75e1444`): additive `cards` on `POST /api/prompt` and `GET /api/transcript`
  derived from the real steps — `proposed` | `executed` | `denied` | `failed`
  with `verified` true only for a guard-allowed run that exited 0, output
  bounded at 4096 bytes with a visible marker and persisted across resume and
  restart; additive `steps` on `GET /api/sessions` typed `pending` | `running`
  | `verified` | `denied` | `failed`; the ledger head carries the state-bound
  presence snapshot. Autonomy stays: no confirmation gate.
- **Audit trail, credential redaction and ask-don't-guess cards** (`256ec53`,
  `69d8ebe`, `a084446`, `ba9fce3`, `4c96701`): the pure deterministic
  redaction pass (Bearer, `sk-`, `ghp_`, `AKIA`, assignment and PEM shapes
  rewritten to `[REDACTED]` with the visible `… [N secret(s) redacted]`
  marker) applied to the `0600` event log, the whole persisted session record
  and every wire surface while the live model history keeps its text; additive
  `uncertain`/`question` card fields for fail-closed and unclassifiable
  verdicts (never executed, never verified) rendered as a question card, plus
  the redaction badge.
- **Mascot states, gaze, voice and packaging** (`d33d4ec`, `2764af8`,
  `ef9c9b2`, `a889d56`, `e6e8b29`, `e0aaa2e`, `0333a5a`, `9cbfb1b`,
  `9080f85`, `0bea0ca`, `8e27291`, `921abc2`, `67fc84f`, `c4aff73`): idle
  gaze and pointer-following attention, six named states with poses and
  preview overrides, speech-window articulation, live listening level,
  responsive camera framing and keyboard access; cold-load voice timeouts
  (`-stt-timeout` 3m, `-tts-timeout` 5m) and an `audio/wav` requirement on
  the TTS client; a pure-digital-silence capture is rejected honestly; the
  desktop pet packaged installable and pointed at `pip serve` through
  `PIP_SERVE_URL`, with a quit control.
- **Earlier waves of the range**: the web mascot product slices A–E
  (`1e6481e`, `6ee8138`, `ec4966e`, `9fabdf5`, `5299b4a`, `2e36933`,
  `3641463`, `b4feab0`, `a04f5a6`, `7c388a2`); the public gadget SDK and
  faust-declared gadget connectors (`3708774`, `6921167`, `884d4f8`,
  `7fc2353`); PIP's personality in the system prompt (`0fc8be0`); the machine
  preset CLI and delivery (`ae817f7`, `ef79845`, `447dcd4`, `ea0e4b4`,
  `eaaea65`, `2516e98`, `6aab141`, `37060ec`, `5328f40`); the declared
  jai_fathom discovery seam and `pip fathom discover` (`585452f`); and the
  real-loop e2e artifacts under `e2e-results/` (`d53c17c`, `c7fe38a`,
  `542184c`, `ddfaa1d`).

### Changed

- **Version pins refreshed with surface re-checks** (`6d789fd`, `6157e0e`):
  jai_faust `v2.1.5`, Rhizoma `v2.5.0`, jai_istari `v1.4.0`, jai_sandbox
  commit `a723904`, jai-inference `v0.4.0`, each recorded in
  `docs/versions-policy.md`.
- **Isolated-exec seam adapted to the jai-sandbox CLI** (`8156374`): the
  retired MCP stdio surface is no longer resolved; every guard-allowed command
  runs through `jai-sandbox exec` with fail-closed exit mapping, no `--allow`,
  and a named `BinaryError` when the binary is absent. Declared cwd/env are
  honored across the boundary (`63f8704`, `dc7d8f0`) and an owner-declared
  `PIP_SANDBOX_IMAGE` closes the guest toolchain gap (`60c4ebd`).
- **Preset and config-flow hardening** (`c5b88ca`, `c938bc8`, `2516e98`,
  `37060ec`): bounded preset reads, a serve path that re-reads the preset per
  request instead of going silently inert, the preset wired into `pip resume`,
  bounded faust call deadlines with retryable-only grant proposals, and
  rollback of an unfixed manifest.
- **Honesty and provenance in the loop** (`db9c520`, `37b44b3`, `ea73219`,
  `cb8dd56`, `4c8f397`): the memory context travels per call (no shared
  provider race), failures carry the provider and only an observed model, and
  the internal audit findings F1–F14 are closed — named empty-reply failure,
  per-run event session id with one shared serve emitter, resume model
  selection, corrupt-selection warnings, startup provider and sandbox
  validation, audio upstream 502s, visible sink failure counts, per-run
  observed model, a bounded run registry, 1 MiB JSON body caps, atomic
  session discard and graceful SIGINT/SIGTERM shutdown.
- **Packaging** (`a9f33b2`, `e02a5a1`, `5328f40`, `6b59133`): atomic staged
  pet packaging with the sha256 utility as a named prerequisite, a serialized
  finalize lock, and the local installation documented with the packaging
  commands.

### Fixed

- A gadget read failure is omitted honestly instead of faking an empty list
  (`7fc2353`); preset null values are rejected and validation is deterministic
  (`ea0e4b4`).
- The `version-policy` faust route budget fits its real injected content and
  `max_writes_bytes` was relaxed to 50 MiB (`d6b6586`).
- Recorded e2e artifacts carry portable fields only — no machine-local paths
  (`ddfaa1d`); the voice live artifact records the observed local STT/TTS
  round-trip (`515e394`, `507c9e3`).
- A resumed run carries the observed model, never a guessed one (`0ee6985`).

## [v0.4.0] — 2026-12-25 (`65d37c4`)

The review-driven wave: external review P0/P1 absorbed as units, plus the
session-lifecycle review follow-up.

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

The adapter wave: PIP-11/PIP-12 delivered.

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
  `0fc8be0`, see 0.5.0).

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

The roadmap core wave: **PIP-01..PIP-10 complete** (specs S1–S7):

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

The design seed: the specs (S1–S7), the master skill, the design and the
architecture. **Nothing is implemented yet** — the seed is documents only.