# jai_pip — PIP

PIP is a deployable mascot mini-agent that lives over any repository on the
`jai_faust` contract. Internally it is an agent whose harness is faust-based,
with expertise in configuring faust itself: it reads a repository's contract
through `jai_faust`'s public interfaces, judges every command line it is about
to run through `jai_faust guard`, and helps owners configure that contract.

## The mascot

A white smooth ball, "rumba"-like, with one eye — clean, smooth, alive. It
lives in 3D with physics: it breathes, bounces and rolls, and carries inertia.
Pressing the eye opens a square robot mouth that doubles as the prompt shell.
A gadget rack mounts gadgets on the ball: an STT gadget (press to capture
speech into text), a TTS mode (speak responses), and extensible slots for
gadgets to come. The full visual and interaction contract is
[`design/pip-mascot.md`](design/pip-mascot.md).

## Connection to jai_faust

PIP is a **consumer**. `jai_faust` is a separate repository and binary; PIP
reads its contract only through the public interfaces (`show`/`session`/`plan`
with `--json`, `show --task`, `guard --stage pre-tool`, `grant --propose`) and
never modifies, patches or forks faust. Per `jai_faust` SPEC §13.2, faust
ships no model-calling runtime: a consumer that wants model execution brings
its own harness and provider — that is PIP.

## Seed status

Nothing is implemented yet. This repository opens with its knowledge: the
bootstrap spec (`odd/tasks/pip-bootstrap.md`), the master skill
(`.agents/skills/pip/SKILL.md`), the mascot design (`design/pip-mascot.md`),
the architecture (`docs/architecture.md`) and the roadmap
(`odd/tasks/pip-roadmap.md`).

## Pointers

- Roadmap of future work units: `odd/tasks/pip-roadmap.md`
- Master skill (load before working in this repo): `.agents/skills/pip/SKILL.md`

Both paths are local-only scaffolding: present in the working tree and
ignored by git.