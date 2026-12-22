# pip-bootstrap — seed the jai_pip repository (PIP, the faust-native mascot agent)

PIP is the deployable mascot mini agent that lives over any repository on the
`jai_faust` contract: a white ball with one eye, alive in 3D and physics,
whose eye opens a square robot mouth as a prompt shell, with a gadget rack
(STT, TTS and more to come). Internally it is an agent whose harness is
faust-based, with expertise in configuring faust itself. This document holds
the specs and the bootstrap tasks; the master skill, architecture, design and
roadmap are its deliverables.

## Specs

- **S1 — Nombre y repo.** The product is PIP; the repository is `jai_pip`; it
  is a separate repository from `jai_faust`. Verbatim (L3):
  "vamos a crear un repo separado venga"
  "se llamara PIP"
  "y jai_pip"
  "el repo"
- **S2 — Identidad visual e interacción.** Verbatim (L3):
  "con un nombre potente (creo que dejamos claro el design de cara a hacer en 3d y con vida fisics etc, tipo bubble maskot que puedas cuando le pulses en ojo se abra boca (es un robot) en cuadrado como shell para prompt y tenga otro gadget que si le pulsas vamos por STT, tenga TTS mode tambien y más cosas que iremos agregando)"
  "bola blanca tipo rumba un ojo y con gadgets, clean smooth y con vida."
- **S3 — Interior: agente faust-based con expertise en configurar faust.**
  Verbatim (L3):
  "internagemente agent con harness faust based y ademas expertise en configurar faust"
  Verbatim (L1):
  "listo para desplegar cualquier abasado el el core de fausto, con mucha libertad"
  "Un hermes ultraligero pero mucho mas potente"
- **S4 — Conocimiento en el repo: tareas y skill maestra.** Verbatim (L3):
  "y dejemos todo este conocimiento como tareas y skill maestra en ese nuevo repo"
- **S5 — Repo separado: jai_faust no se modifica; PIP es consumidor.**
  Follows from L3 "vamos a crear un repo separado venga" plus the recorded
  faust boundary (`jai_faust` SPEC §13.2: jai_faust ships no model-calling
  runtime). PIP consumes `jai_faust` through its public interfaces
  (`show`/`session`/`plan` `--json`, `guard --stage pre-tool`, `grant`,
  MCP, ACP); it never patches, forks or replaces the faust core.
- **S6 — Origen del concepto (verbatim del plan previo).**
  From `jai_faust/odd/tasks/faust-harness-major.md` L1 (S4):
  "mostrar o directamente ofrecer un mini agent (tipo dot y el estilo design de bola blanca con ojos tipo rumba, con gadgets que se le pueden ir montando (moderno y vistoso)) con el producto (aislado y no necesariamente tien que instalarse) pero que ayude con su propia instalacion o configuracion de todos los Faust, sea a traves de dir de servicios, donde sea que se lance, iteractivamente sobre la marcha o con plan incial. Para ello dejaríamos vía libre a conectar el más sencillo conector de AI para funcionar de 10 sin conocer el provider (podemos hacer protocolo ACP no se), protocolo para memorias asi cualquiera le puede configurar a su gusto (especie de hermess (pero esta config podría ir ya en el FAUST YAML suyo apuntada))"
  From `jai_faust/odd/tasks/faust-session-config.md` L1:
  "pensemos que esta herramienta puede ser una absoluta locura ligera de cara a que se construyan agentes de tipo conversacional para desarrollo o tipo 'hermes' 'dots' etc que solo se tengan que preocupar por otras cosas"
- **S7 — Aislado y desplegable.** Verbatim (L1):
  "listo para desplegar cualquier abasado el el core de fausto, con mucha libertad"
  Verbatim (S6):
  "aislado y no necesariamente tien que instalarse"

## Tasks

- T1 [S1, S2, S4, S7] route: writer — commit: pending — `README.md` + `.gitignore`: the repository front door (what PIP is, the mascot brief, the faust connection, seed status, roadmap pointer). No LICENSE invented (human decision).
- T2 [S2, S6] route: writer — commit: pending — `design/pip-mascot.md`: visual and interaction spec of the ball-with-one-eye mascot, the eye-press square robot mouth prompt shell, the gadget rack (STT, TTS, extensible), states and 3D/physics notes.
- T3 [S3, S5, S6] route: writer — commit: pending — `docs/architecture.md`: the agent loop, provider/protocol posture (ACP), the faust-based harness (public interfaces, guard as PDP, session resolution, grants propose-only), and the faust-config expertise flows.
- T4 [S3, S4, S6] route: writer — commit: pending — `.agents/skills/pip/SKILL.md`: the master skill of the repo (identity, invariants, faust contract consumption, faust configuration expertise, mascot interaction map, roadmap pointer).
- T5 [S4, S7] route: writer — commit: pending — `odd/tasks/pip-roadmap.md`: ordered backlog of future units (agent core, faust harness wiring, config expertise, deployable packaging, 3D mascot physics, prompt shell, STT, TTS, gadget extensibility) with exit criteria.

## Log

- **L1** (2026-12-22, user verbatim): "Hemos realizado ya el primer mini agent (dot) que comentamos como feature adicional opcional para tener un mini agent listo para desplegar cualquier abasado el el core de fausto, con mucha libertad, y demás cosas que comentamos ?? Un hermes ultraligero pero mucho mas potente"
- **L2** (2026-12-22, user verbatim): "Se supone que ya planeamos todo esto!"
- **L3** (2026-12-22, user decision verbatim): "vamos a crear un repo separado venga

  con un nombre potente (creo que dejamos claro el design de cara a hacer en 3d y con vida fisics etc, tipo bubble maskot que puedas cuando le pulses en ojo se abra boca (es un robot) en cuadrado como shell para prompt y tenga otro gadget que si le pulsas vamos por STT, tenga TTS mode tambien y más cosas que iremos agregando)

  bola blanca tipo rumba un ojo y con gadgets, clean smooth y con vida.

  internagemente agent con harness faust based y ademas expertise en configurar faust

  Pongamos nombre

  creemos el repo

  y dejemos todo este conocimiento como tareas y skill maestra en ese nuevo repo

  se llamara PIP

  y jai_pip
  el repo"
- **L4** (2026-12-22, parent decision): repository path `/Users/javitxy/workspaces/ai_suite/jai_org_tools/jai_pip` (sibling of `jai_faust` in `jai_org_tools`); artifacts in English; `odd/` and `.agents/skills/` tracked in this repo (the tasks and the master skill are the point of the seed); no LICENSE chosen yet.
