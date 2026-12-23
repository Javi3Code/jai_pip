# jai_pip — PIP

PIP is a deployable mascot mini-agent that lives over any repository on the
`jai_faust` contract. Internally it is an agent whose harness is faust-based,
with expertise in configuring faust itself: it reads a repository's contract
through `jai_faust`'s public interfaces, judges every command line it is about
to run through `jai_faust guard`, and helps owners configure that contract.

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
| jai_faust | `v1.6.1` | a separate binary; PIP reads its contract only through the public interfaces |
| Rhizoma | `v0.6.7` | through an adapter |

The pins live in code as the `FaustVersion` and `RhizomaVersion` constants in
`internal/version`, guarded by a test that fails on drift. A pin is a
deliberate request: it is updated only by a future wave that re-checks the
consumption surfaces (faust/v1 envelope, exit codes 0-5,
`guard --stage pre-tool` verdict shape, ACP/connector surface, Rhizoma
adapter) — never silently. The upgrade/readaptation policy is documented in
[`docs/versions-policy.md`](docs/versions-policy.md) — tracked in the repo,
the single source of truth for the pins.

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
`echo`) with `-resolver stub`. Exit codes: `0` ok, `1` usage error (including
an unknown or explicitly empty declared connector), `2` loop failure
(including a guard deny or an unavailable `omlx-client` transport). The faust
wiring resolves the contract through `jai_faust` and gates every command line
through `guard --stage pre-tool`.

## Pointers

- Roadmap of future work units: `odd/tasks/pip-roadmap.md`
- Master skill (load before working in this repo): `.agents/skills/pip/SKILL.md`

Both paths are local-only scaffolding: present in the working tree and
ignored by git.