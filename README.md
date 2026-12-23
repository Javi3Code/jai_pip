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
`docs/versions-policy.md` (local-only scaffolding, ignored by git).

## Seed status

This repository is at **v0.1.0**: a design seed. What exists is the design —
the mascot's visual and interaction contract (`design/pip-mascot.md`) and the
living 3D artboard direction (`design/pip-mascot-3d/01-living-ball.html`).
What does not exist is any implementation: no agent loop, no runtime, nothing
runnable. The roadmap and the rest of the working knowledge are local-only
scaffolding, ignored by git.

## Pointers

- Roadmap of future work units: `odd/tasks/pip-roadmap.md`
- Master skill (load before working in this repo): `.agents/skills/pip/SKILL.md`

Both paths are local-only scaffolding: present in the working tree and
ignored by git.