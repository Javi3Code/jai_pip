# PIP mascot — visual and interaction contract

This document specifies what PIP looks like and how it is operated. It is a
contract for future implementation: everything here is specified, nothing is
built yet (see "Specified vs built" at the end).

## Concept

A white smooth ball, "rumba"-like: one eye, clean, smooth, alive. Not a
character in a costume — one rounded body with a single expressive eye and a
small rack of mounted gadgets. The ball is the product; the gadgets are what
you can do with it.

## Visual contract

- **Body:** white, smooth, rounded — a ball. No seams, no facets, no texture
  noise. The surface reads as one clean object.
- **Eye:** exactly one eye. It is the face, the attention indicator, and the
  primary input: pressing it opens the prompt shell.
- **Mouth:** a square robot mouth. Hidden by default; when the eye is pressed
  it opens as the prompt shell. Square, mechanical, deliberate — the robot
  half of the mascot.
- **Gadget rack:** slots on the ball's body where gadgets mount. Each gadget
  is a physical, pressable element of the ball.

## 3D and physics

The mascot lives in 3D and behaves with physics, not sprites:

- **Breathing:** a slow idle amplitude loop while at rest.
- **Bounce / roll:** the ball responds to input and motion with bounce and
  roll; it has mass and settles.
- **Inertia:** motion carries — a push or a roll does not stop instantly;
  damping brings it to rest.

## Interaction contract

| Input | Effect |
|---|---|
| Press the eye | Opens the square robot mouth as the prompt shell |
| Press the STT gadget | Captures speech and converts it to text, delivered to the prompt shell |
| Toggle the TTS gadget | Switches speak mode: PIP speaks its responses |
| Press an extensible slot | Activates whatever gadget occupies that slot |

### Prompt shell (eye → mouth)

Pressing the eye opens the square robot mouth. The mouth is the prompt shell:
typed (or STT-delivered) text enters through it and the agent loop consumes
it. Closing the mouth returns the ball to rest.

### Gadget rack

- **STT gadget:** press to capture speech; the capture becomes text and lands
  in the prompt shell.
- **TTS mode toggle:** when on, PIP speaks its responses.
- **Extensible slots:** the rack keeps free slots for gadgets to come. A
  gadget is anything that mounts on a slot and presses as one element.

## State table

| State | Meaning | Visual | Gadgets mounted / active | Transitions to |
|---|---|---|---|---|
| `idle` | At rest, nothing pending | Breathing loop; eye open | None | `focused` (task activity), `prompt-open` (eye press) |
| `focused` | The agent is working on a task | Attention posture toward the work; reduced breathing | None (rack visible) | `idle` (done), `prompt-open` (eye press), `error` |
| `prompt-open` | Square robot mouth open as prompt shell | Mouth open; eye attentive | STT can mount into the shell | `listening` (STT pressed), `idle` (mouth closed), `speaking` (TTS on, response spoken) |
| `listening` | STT gadget capturing speech | STT gadget active indicator | STT active | `prompt-open` (text captured), `error` (capture failed) |
| `speaking` | TTS mode speaking a response | Mouth animates with speech | TTS active | `idle`, `focused`, `prompt-open` |
| `error` | Something failed (capture, provider, guard) | Distinct error signal on the ball | Whatever failed stays marked | `idle` (acknowledged / recovered) |

The ball never sits in `error` without a path back to `idle`.

## 3D / pipeline notes

- The mascot is a real-time 3D scene: one body, one eye, mouth and gadget
  meshes on a physics body (mass, damping, restitution).
- Animation state maps 1:1 to the state table above; physics parameters
  (breath amplitude, damping, restitution) are tunable constants, not
  baked-in behavior.
- Input is press/toggle on body elements; the prompt shell receives text from
  the keyboard or from STT.

## Specified vs built

Everything in this document is specified. Nothing is implemented: no 3D
scene, no physics, no gadgets, no state machine exists yet. The build order
lives in `odd/tasks/pip-roadmap.md` (local-only scaffolding, ignored by git;
units PIP-06 through PIP-10).