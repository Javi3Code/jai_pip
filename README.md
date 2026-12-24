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
the visor opens the mouth wide — a dark cavity with a cyan rim — while a
floating glassy prompt bar (sparkle icon, "Escribe tu prompt..." placeholder,
send arrow) takes the text. The gadget rack still mounts an STT gadget (its
affordance is a HUD callout pill with a waveform and a leader line), a TTS mode
(speak responses) and extensible slots for gadgets to come. Its surface is only
the mascot and its gadgets — no window chrome, no panels around it; the whole
UI is the ball and its own elements. The full visual and interaction contract
is [`design/pip-mascot.md`](design/pip-mascot.md) and the living 3D design
direction is [`design/pip-mascot-3d/01-living-ball.html`](design/pip-mascot-3d/01-living-ball.html).

## Connection to jai_faust

PIP is a **consumer**. `jai_faust` is a separate repository and binary; PIP
reads its contract only through the public interfaces (`show`/`session`/`plan`
with `--json`, `show --task`, `guard --stage pre-tool`, `grant --propose`) and
never modifies, patches or forks faust. Per `jai_faust` SPEC §13.2, faust
ships no model-calling runtime: a consumer that wants model execution brings
its own harness and provider — that is PIP.

## Trust boundary

The faust guard is a **decision gate, not a sandbox**: `guard --stage
pre-tool` serves one deterministic verdict per command line and a deny blocks
execution, but an allow verdict does not cage what runs — PIP is the PEP,
faust is the PDP. PIP must therefore only be pointed at **trusted
repositories**: repos whose contract and declared commands you trust, since
an allow verdict means the command runs with PIP's own privileges. Pointing
PIP at an untrusted repo is an owner decision the gate cannot undo.

## Built on

PIP is built on pinned base versions:

| Base | Pinned version | How PIP consumes it |
| --- | --- | --- |
| jai_faust | `v1.9.0` | a separate binary; PIP reads its contract only through the public interfaces |
| Rhizoma | `v0.8.0` | a separate CLI (`rhiz`); the default memory adapter consumes only its public CLI surface (`rhiz search`, `rhiz context`), never its Python modules — the pin is the version that surface was verified against |

The pins live in code as the `FaustVersion` and `RhizomaVersion` constants in
`internal/version`, guarded by a test that fails on drift. A pin is a
deliberate request: it is updated only by a future wave that re-checks the
consumption surfaces (faust/v1 envelope, exit codes 0-5,
`guard --stage pre-tool` verdict shape, ACP/connector surface, Rhizoma
adapter) — never silently. The upgrade/readaptation policy is documented in
[`docs/versions-policy.md`](docs/versions-policy.md) — tracked in the repo,
the single source of truth for the pins.

## Declared adapter set

PIP's default wiring declares the public jai_org family as its default
adapter set (roadmap PIP-12, feature `pip-adapter-set` T1):

| Role | Declared adapter | Backend | Declaration |
| --- | --- | --- | --- |
| inference | `jai_inference` | jai-inference's `omlx-client` CLI | `-provider` / env `PIP_PROVIDER` |
| memory | `rhizoma` | Rhizoma's public `rhiz` CLI (`v0.8.0`, pinned in `internal/version`) | env `PIP_MEMORY_ADAPTER` |
| trust / provenance | `jai_istari` | jai_istari's trust gate | env `PIP_TRUST_ADAPTER` |

Every adapter is replaceable by declaration alone — a declared name, never
a code change in the agent loop, which keeps speaking only its interfaces.
A declaration naming an unknown adapter fails naming that name (exit 1, a
usage error). The memory role carries the real transport since roadmap
PIP-11: the declared adapter `rhizoma` consumes Rhizoma only through its
public `rhiz` CLI (`rhiz search` / `rhiz context`), never its Python
modules; a failed memory call fails honestly naming the backend and the
missing binary — never a silent fallback to another adapter, never a partial
or invented answer — and follows the existing exit-2 contract when it
surfaces through a run. A different memory backend plugs in by declaration
alone (`PIP_MEMORY_ADAPTER` over a registered adapter), with no change to
the agent loop. The trust seam stays declared-only until its transport
lands: a declared trust seam fails honestly naming the adapter and the
missing backend — never a silent fallback to another adapter, never a fake
success. The inference adapter keeps its existing behavior: an unavailable
`omlx-client` fails the run with exit 2.

## Implementation status

The core is implemented on `main` (commits through the hardening units):

- **Mini loop + `pip` CLI** (PIP-01, commit `3d1fe57`): the
  provider-agnostic loop — receive a prompt, resolve the repo's contract,
  plan, act, report — with a deterministic stub provider.
- **Version pins** (commit `8427b6e`): jai_faust `v1.6.1` and Rhizoma
  `v0.6.7`, pinned in `internal/version` with the upgrade/readaptation policy
  in `docs/versions-policy.md`.
- **Faust harness + guard gate** (PIP-03, commit `bb268ee`): contract reads
  (`show --json`, `session --json`, `plan --json`, `show --task`) consuming
  the faust/v1 envelope and honoring exit codes 0-5, and every command line
  judged through `jai_faust guard --stage pre-tool` before execution; a deny
  blocks execution.
- **Declared provider connector seam** (PIP-02, commit `762ad27`): the loop
  speaks only the provider interface; the connector is declared, the provider
  is not baked in.
- **`jai_inference` transport adapter** (feature `pip-jai-inference` T1): the
  default declared connector `jai_inference` resolves to jai-inference's
  `omlx-client` transport (`chat --envelope`, the documented public CLI
  surface); when `omlx-client` is unavailable the run fails honestly with
  exit 2 naming the missing transport — never a silent fallback, never a
  fake success.
- **Config flow** (feature `pip-config-flow` T1, PIP-04): `pip config -repo
  <path>` — inspect, propose a `jai_faust.yml` iteratively until it
  validates, and walk the owner through the grant boundary propose-only
  (see [Config flow](#config-flow)).
- **Declared adapter set** (roadmap PIP-12, feature `pip-adapter-set` T1):
  the default wiring declares the jai_org family — inference over
  `jai_inference`, memory over Rhizoma (`rhizoma`), trust/provenance over
  `jai_istari` (see [Declared adapter set](#declared-adapter-set)); every
  adapter is replaceable by declaration alone with no change to the agent
  loop, an unknown declared adapter name fails naming that name, and the
  declared trust seam fails honestly naming the adapter and the missing
  backend until its transport lands (the memory transport landed with
  PIP-11).
- **Memory adapter** (roadmap PIP-11, feature `pip-memory-adapter` T1):
  memory access through the declared memory adapter — Rhizoma as the
  default backend, consumed only through its public `rhiz` CLI (`rhiz
  search` / `rhiz context`), never its Python modules; a missing `rhiz`
  fails honestly naming the backend and the missing binary, a failed call
  never returns a partial or invented answer, and a different backend
  plugs in by declaration alone (`PIP_MEMORY_ADAPTER`) with no change to
  the agent loop.

What is still open: the PIP-04..PIP-10 roadmap (faust-config expertise
flows, deployable isolated packaging, the 3D mascot, the eye → mouth prompt
shell, STT gadget, TTS mode, gadget extensibility). The advisory follow-ups
from the core review are closed (hardening units T1+T2 of
`odd/tasks/pip-hardening-faust.md`). Nothing is published or installed;
delivery remains the user's decision. The roadmap and the rest of the
working knowledge are local-only scaffolding, ignored by git.

### Build and run

```sh
go build -o pip ./cmd/pip   # Go 1.27 module, stdlib only; emits ./pip in the current directory
./pip -prompt "<text>" -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>]
```

Declared connectors: `jai_inference` (default — jai-inference's
`omlx-client` transport), `stub`, `echo`, `commands`. The default connector
requires `omlx-client` on PATH (jai-inference's public CLI); without it the
run fails honestly with exit 2 naming the missing transport — never a silent
fallback. For a transport-free smoke run, declare `-provider stub` (or
`echo`) with `-resolver stub`. The full declared adapter set (inference,
memory, trust) is documented under [Declared adapter
set](#declared-adapter-set); the memory and trust roles are declared by env
`PIP_MEMORY_ADAPTER` / `PIP_TRUST_ADAPTER`. Exit codes: `0` ok, `1` usage
error (including an unknown or explicitly empty declared connector or
adapter), `2` loop failure (including a guard deny or an unavailable
`omlx-client` transport). The faust wiring resolves the contract through
`jai_faust` and gates every command line through `guard --stage pre-tool`.

## Packaging

PIP ships as a **single static artifact** that runs from anywhere over any
repo's faust contract — isolated, and not necessarily installed (roadmap
PIP-05):

```sh
scripts/package.sh <output-path> [--force]   # POSIX sh; needs only the Go toolchain
```

The script builds `./cmd/pip` with `CGO_ENABLED=0`, `-trimpath` and stripped
ldflags (`-s -w`), prints the artifact's sha256, and refuses to overwrite an
existing artifact unless `--force` is given.

Run it from any directory, against any repo:

```sh
/path/to/pip -prompt "<text>" -repo <path> [-provider <connector>] [-resolver faust|stub] [-faust-bin <path>]
/path/to/pip config -repo <path> [-faust-bin <path>]
```

Flags and environment (the complete configuration surface): `-prompt`,
`-repo`, `-resolver faust|stub`, `-provider` (env `PIP_PROVIDER`),
`-faust-bin` (env `PIP_FAUST_BIN`, then PATH), and the declared adapter
set's role declarations `PIP_MEMORY_ADAPTER` / `PIP_TRUST_ADAPTER` (see
[Declared adapter set](#declared-adapter-set)). Exit codes: `0` ok, `1` usage
error, `2` loop failure (including a guard deny or an unavailable transport).

**Isolation statement.** The artifact installs nothing into the host and
keeps no hidden host state. The only configuration surface is `-provider` /
`PIP_PROVIDER`, `-faust-bin` / `PIP_FAUST_BIN`, the declared adapter set's
role declarations `PIP_MEMORY_ADAPTER` / `PIP_TRUST_ADAPTER`, and jai_faust's
own `FAUST_STATE_DIR` (consumed by jai_faust itself, never by PIP). The only
writes are the proposed `jai_faust.yml` manifest in the target repo (the
`config` subcommand, only when absent) and grant proposals made through
`jai_faust grant --propose` (propose-only; PIP never grants). A hermetic
test (`cmd/pip/hermetic_test.go`) proves it: the packaged binary runs from
an arbitrary directory against a fixture repo with an empty PATH and only
`-faust-bin`, exits 0, and writes nothing outside the fixture repo.

## Config flow

`pip config -repo <path> [-faust-bin <path>]` runs the faust config
expertise flow (roadmap PIP-04, feature `odd/tasks/pip-config-flow.md`):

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
   re-sanitization, missing required fields) in a bounded loop (5
   iterations). Unknown violations or budget exhaustion fail honestly,
   naming the violations — never a fake success.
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
   faking one.

Exit codes: `0` ok, `1` usage error, `2` loop failure (a manifest that does
not validate, a failed grant proposal) — the same contract as the loop.

## Pointers

- Roadmap of future work units: `odd/tasks/pip-roadmap.md`
- Master skill (load before working in this repo): `.agents/skills/pip/SKILL.md`

Both paths are local-only scaffolding: present in the working tree and
ignored by git.