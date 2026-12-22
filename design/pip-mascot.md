# PIP mascot — visual and interaction contract

This document specifies what PIP looks like and how it is operated. It is a
contract for future implementation: everything here is specified, nothing is
built yet (see "Specified vs built" at the end).

**Visual authority.** Two reference images are the authority for the look:
one rest/idle pose and one prompt-open pose. They are not stored in this
repository; the Visual contract below is their exact description. This
contract supersedes the earlier "one eye" and "square robot mouth" concept:
the face is now a dark visor with two cyan pill eyes plus a mouth, and the
prompt shell is the mouth opening wide while a floating glassy prompt bar
takes the text.

## Concept

A glossy white sphere with a face — clean, smooth, alive. Not a character in
a costume: one rounded body wearing a dark visor faceplate, headphones and a
boom mic, standing on two little feet. The ball is the product; the hardware
and the gadgets are what you can do with it. It lives in 3D and moves with
physics: it breathes, blinks, sways and settles.

## The surface

PIP's surface is ONLY the mascot and its gadgets. There is no page, no window
chrome, no title bar, no state panel, no button panel, no legend or explanatory
text around it: the mascot on its dark stage, its gadget rack mounted on the
body, the floating prompt bar in front of the mouth when the shell is open. The
whole user interface is the ball and its gadgets — everything the user can do
is an interaction with the mascot's own elements (press the visor, press a
gadget, press a free slot, type in the prompt bar), never a control panel beside
it. States are reached by those interactions, not by buttons: press the visor
opens the shell; the STT gadget puts it in listening; the TTS gadget toggles
speaking; error has no visible control.

The human's words (verbatim, Spanish):

> "tiene algun defecto la mascota y que tiene que ser la superficie solo el
> robotillo y los gadget osea su ui es eso"

## Visual contract

- **Body:** a glossy white sphere. Smooth, no seams, no facets, no texture
  noise. Material reads as glossy satin plastic with strong speculars and rim
  lights. It rests on its feet, not flat on the floor.
- **Visor / faceplate:** a large black glossy visor on the upper front of the
  sphere — a wide rounded rectangle, corner radius about 40% of its height —
  with a thin cyan rim light along its edge. The visor is the face, the
  attention indicator, and the primary input: pressing it (or the eyes) opens
  the prompt shell.
- **Eyes:** exactly two. Glowing cyan vertical pills (roughly 1:2.2 aspect),
  slightly tilted outward, with soft bloom halos and no pupils. When the
  prompt shell is open they move up to the top of the sphere and narrow into
  small tilted glowing slits (alert).
- **Mouth:** at rest, a small pink/lilac smile below and centred on the visor —
  a rounded smile shape, softly glowing, warm pink-white. When the prompt
  shell is open, the mouth becomes a huge open dark cavity covering the front
  of the sphere, with a bright cyan glowing rim around the opening and a soft
  blue glow inside its bottom.
- **Headphones:** a dark charcoal headband arcing over the top of the sphere
  with a thin cyan light strip, and two dark rounded ear cups clamped on the
  sides. The visible ear cup carries a bright cyan glowing ring around a dark
  centre.
- **Boom mic:** a dark arm curving from the right ear cup down across the
  lower right of the face, ending in a small dark capsule with a glowing cyan
  bar.
- **Feet:** two small dark grey hemispherical feet at the bottom, angled
  outward like little shoes; the sphere rests on them.
- **Idle energy ticks:** two short cyan tick/sparkle marks floating just off
  the upper-left of the head — the idle energy accent.
- **STT HUD callout pill:** a floating glassy dark rounded pill with a light
  blue border at the upper right: a cyan waveform icon (5 bars), the label
  "STT" in light sans-serif, and a small cyan status dot. A thin curved cyan
  leader line connects the pill to the ear cup. It is the STT affordance.
- **Palette and material read:** white body, charcoal hardware, cyan glow
  accents, deep navy background, soft pink mouth. Glossy satin plastic,
  strong speculars and rim lights; cool key light from the upper left, warm
  bounce from the floor; faint reflection and a soft contact shadow under the
  ball.

## 3D and physics

The mascot lives in 3D and behaves with physics, not sprites:

- **Breathing:** a slow idle amplitude loop (scale/translate) while at rest.
- **Blink:** periodic eye blink on a randomized cadence.
- **Sway / roll:** the ball responds to pointer drag with sway and roll; it
  has mass and carries motion.
- **Damped settle:** inertia decays — a push or a roll does not stop
  instantly; damping brings it to rest.
- **Prompt-open camera:** in the prompt-open pose the camera sits closer and
  turned slightly, per the second reference.

## Interaction contract

| Input | Effect |
|---|---|
| Press the visor / eyes | The mouth opens wide (dark cavity, cyan rim) and the floating glassy prompt bar appears |
| Type in the prompt bar | Typed text enters the shell; the agent loop consumes it on send |
| Press the STT gadget | Captures speech and converts it to text, delivered to the prompt bar |
| Toggle the TTS gadget | Switches speak mode: PIP speaks its responses |
| Press an extensible slot | Activates whatever gadget occupies that slot |

No panel or chrome exists around the mascot (see "The surface"): no window
frame, no title bar, no state panel, no button panel, no legend. Every
interaction is a press on the mascot's own elements. The prompt bar is part of
the shell — it floats in front of the open mouth, not a separate window.

### Prompt shell (visor → mouth → prompt bar)

Pressing the visor (or the eyes) opens the mouth into the prompt shell. In
front of the mouth floats the prompt bar: a wide glassy rounded rectangle,
deep blue translucent, with a bright cyan glowing border, angled in
perspective and carrying a glow halo. It contains, left to right, a 4-point
sparkle icon, the placeholder "Escribe tu prompt..." in light grey/white, and
a cyan send arrow glyph. The prompt bar takes typed text and STT-delivered
text. Closing the shell returns the ball to rest.

### Gadget rack

- **STT gadget:** the HUD callout pill and ear-cup affordance; press to
  capture speech — the capture becomes text and lands in the prompt bar.
- **TTS mode toggle:** when on, PIP speaks its responses and the mouth
  animates with speech.
- **Extensible slots:** the rack keeps free slots for gadgets to come. A
  gadget is anything that mounts on a slot and presses as one element.

## State table

| State | Meaning | Visor, eyes and mouth | Gadgets and prompt bar | Transitions to |
|---|---|---|---|---|
| `idle` | At rest, nothing pending | Visor dark with cyan rim; two cyan pill eyes open, blinking; small pink smile | Ticks float upper-left; STT pill idle (dot steady) | `focused` (task activity), `prompt-open` (visor press) |
| `focused` | The agent is working on a task | Eyes steady and bright, posture leans slightly toward the work; breathing reduced | Ticks hidden; STT pill idle | `idle` (done), `prompt-open` (visor press), `error` |
| `prompt-open` | Mouth open as prompt shell | Mouth wide open: dark cavity, cyan rim, soft blue glow inside its bottom; eyes up top as narrow slits | Prompt bar floats in front of the mouth, focused, taking typed/STT text; ticks visible | `listening` (STT pressed), `idle` (shell closed), `speaking` (TTS on, response spoken) |
| `listening` | STT gadget capturing speech | Eyes alert; mouth open as in `prompt-open` | STT pill active: waveform bars animate, status dot pulses; mic capsule bar brightens; capture lands in the prompt bar | `prompt-open` (text captured), `error` (capture failed) |
| `speaking` | TTS mode speaking a response | Mouth animates open/closed with speech rhythm; eyes relaxed | TTS gadget active indicator lit; prompt bar shows the spoken text | `idle`, `focused`, `prompt-open` |
| `error` | Something failed (capture, provider, guard) | Cyan accents shift to a warning amber/red; a warning glyph appears in the visor | Whatever failed stays marked; the recovery path stays available | `idle` (acknowledged / recovered) |

The ball never sits in `error` without a path back to `idle`: pressing the
visor returns it to `idle`. The `error` state has no visible control of its own
— recovery is an interaction with the mascot, not a button.

The `error` state is defined here (the references do not show it): the cyan
accents — eye glow, visor rim, mic bar, HUD dot — shift to a warning
amber/red, and a warning glyph appears in the visor.

## 3D / pipeline notes

- The mascot is a real-time 3D scene: body, visor, eyes, mouth, headphones,
  boom mic, feet and gadget meshes on a physics body (mass, damping,
  restitution).
- Animation state maps 1:1 to the state table above; physics parameters
  (breath amplitude, blink cadence, damping, restitution) are tunable
  constants, not baked-in behavior.
- Input is press/toggle on body elements; the prompt shell receives text from
  the keyboard or from STT.

## Specified vs built

Everything in this document is specified. Nothing is implemented: no 3D scene,
no physics, no gadgets, no state machine exists yet. A visual design
direction — a self-contained living-3D artboard — lives at
`design/pip-mascot-3d/01-living-ball.html`; it is a design reference, not an
implementation. The build order lives in `odd/tasks/pip-roadmap.md`
(local-only scaffolding, ignored by git; units PIP-06 through PIP-10).
