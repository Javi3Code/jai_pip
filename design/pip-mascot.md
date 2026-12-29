# PIP mascot — visual and interaction contract

This document specifies what PIP looks like and how it is operated. It is the
contract for the implementation: the desktop-pet shell and the core interaction
are built; the progression and meta layers are still specified (see "Specified
vs built" at the end).

**Visual authority.** Two reference images are the authority for the look:
one rest/idle pose and one prompt-open pose. They are not stored in this
repository; the Visual contract below is their exact description. This
contract supersedes the earlier "one eye" and "square robot mouth" concept:
the face is now a dark visor with two cyan pill eyes plus a mouth. It also
supersedes the earlier mouth-shell prompt model (mouth opening wide while a
floating glassy prompt bar takes the text): clicking the visor now opens a
separate prompt panel beside the ball — see "Clarified UI" and "Prompt panel".

## Concept

A glossy white sphere with a face — clean, smooth, alive. Not a character in
a costume: one rounded body wearing a dark visor faceplate, headphones and a
boom mic, standing on two little feet. The ball is the product; the hardware
and the gadgets are what you can do with it. It lives in 3D and moves with
physics: it breathes, blinks, sways and settles. This is a requirement, not a
nice-to-have: the ball must look and move realistically — a true 3D glossy
sphere with physics, never a flat illustration (see "3D and physics").

## Desktop presence trial

The installed-style Electron surface differs from the ordinary browser stage:
only PIP is visible at rest. The two-row rack appears after **180 ms** on
the actual 3D silhouette, not the transparent margins. There is a 600 ms
grace period to cross the gap to a button; desktop click-through resumes
without waiting for that fade. An active prompt, listening, speaking, capture,
session selector or progression details keep tools available. The keyboard
route is focus → Enter on the visor. The whole faceplate, not just the
eye capsules, accepts a press; dragging still moves the pet.

The head turns and tilts behind the gaze, with a different rhythm from the
breath. Reduced motion suppresses the idle turn, tilt, breath and blink.
The visor follows a subdivided spherical grid: bending a flat boundary alone
left the middle of the face behind the body. The open mouth sits below the rim.

### Reproduce locally (from web/)

```sh
npm run test:pet
node_modules/.bin/electron electron/presence.test.cjs --shell-probe
node_modules/.bin/electron electron/presence.test.cjs --shell-probe --pip-controls=visor
```

Use `--preview` instead of `--shell-probe` for an interactive, offline shell.
Set `PIP_PROBE_DIR` to an existing empty directory to retain PNGs. The probe
uses a temporary profile, blocks web requests, denies device permission and
does not send a prompt. Voice states are visual previews, not live audio tests.

Local 520 × 480 Electron trial: both variants kept the controls hidden on
a quick pass and opened the prompt from the visor. Dwell exposed the rack
with zero presses versus one in visor-only mode, with no overlapping controls
in either empty-prompt layout. This is why dwell is the default. The probe
also checks the alpha channel, motion between frames, pointer routing at an
empty corner, keyboard activation, return to rest and voice states. Native
shell checks inject Electron input; they do not prove OS-level event delivery
to every application behind the pet, or general user preference.

## The surface

PIP's surface is ONLY the mascot and its gadgets. There is no page, no window
chrome, no title bar, no state panel, no button panel, no legend or explanatory
text around it: the mascot on its dark stage, its gadget rack mounted on the
body, and — when the prompt is open — the prompt panel beside the ball. The
whole user interface is the ball, its gadgets and the prompt panel — everything
the user can do is an interaction with the mascot's own elements (press the
visor, press a gadget, press a free slot) or with the prompt panel. Beyond
those, nothing sits beside the ball as chrome: the prompt panel is the one
sanctioned exception — it is the prompt-entry surface opened by pressing the
visor, not a general control panel. States
are reached by those interactions, not by buttons: press the visor opens the
prompt panel; the STT gadget puts it in listening; the TTS gadget toggles
speaking; error has no visible control.

The human's words (verbatim, Spanish):

> "tiene algun defecto la mascota y que tiene que ser la superficie solo el
> robotillo y los gadget osea su ui es eso"

## Clarified UI (human words)

The human's words (verbatim, Spanish), clarifying the prompt entry and the
session model:

> "Aclaremos la UI, debe ser como la bola que dijimos, pero que cuando le
> clickemos aparezca panel separado (a su lado) para escribir prompt. Luego lo
> coma de forma realista. A parte debe poder gestionar independientemente
> múltiples sesiones (principal tasks independientes). No se mezclan contextos."

Follow-up clarifications to the parent's questions:

- «Luego lo coma de forma realista» means the ball EATS the prompt on send —
  a realistic eating animation — and, more broadly, that the ball must look
  and move realistically (3D, physics, breathing), reinforcing the realistic
  3D ball requirement (roadmap PIP-06).
- Multi-session presentation: ONE ball plus a session selector/tabs that
  switches which session is active.

This clarification supersedes the earlier mouth-shell prompt model (mouth
opens wide + floating glassy prompt bar in front of the mouth): the prompt is
now typed in a separate panel beside the ball, opened by clicking the visor.
The ball itself is unchanged — glossy white sphere, dark visor faceplate with
two cyan pill eyes, headphones, boom mic, two little feet.

## Visual contract

- **Body:** a glossy white sphere. Smooth, no seams, no facets, no texture
  noise. Material reads as glossy satin plastic with strong speculars and rim
  lights. It rests on its feet, not flat on the floor.
- **Visor / faceplate:** a large black glossy visor on the upper front of the
  sphere — a wide rounded rectangle, corner radius about 40% of its height —
  with a thin cyan rim light along its edge. The visor is the face, the
  attention indicator, and the primary input: pressing it (or the eyes) opens
  the prompt panel beside the ball.
- **Eyes:** exactly two. Glowing cyan vertical pills (roughly 1:2.2 aspect),
  slightly tilted outward, with soft bloom halos and no pupils. When the
  prompt panel is open they widen with excited anticipation (about 1.22×),
  staying in place — the eyes never narrow into slits.
- **Mouth:** at rest, a small pink/lilac smile below and centred on the visor —
  a rounded smile shape, softly glowing, warm pink-white. When the prompt
  panel is open, the mouth opens wide into a huge dark cavity covering the
  front of the sphere, with a bright cyan glowing rim around the opening and a
  soft blue glow inside its bottom — the prompt-open reaction pose from the
  second reference. The prompt itself is typed in the panel beside the ball,
  not in the mouth. On send the ball EATS the prompt: a realistic eating
  animation (anticipation, chews, swallow) that absorbs the prompt into the
  mouth.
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
- **Gaze / attention:** at rest the eyes drift across the visor with subtle
  micro-saccades on a randomized cadence and follow the pointer with damped
  inertia, bounded to the visor; while the prompt panel is open they widen
  and stay in place, and under `prefers-reduced-motion` they hold at rest.
- **Sway / roll:** the ball responds to pointer drag with sway and roll; it
  has mass and carries motion.
- **Damped settle:** inertia decays — a push or a roll does not stop
  instantly; damping brings it to rest.
- **Realistic render (requirement):** the ball must look and move
  realistically — a true 3D glossy sphere with physics, breathing, blinking,
  swaying and settling; never a flat illustration or sprite (user
  clarification, reinforces roadmap PIP-06).
- **Prompt-open camera:** in the prompt-open pose the camera sits closer and
  turned slightly, per the second reference.

## Interaction contract

| Input | Effect |
|---|---|
| Press the visor / eyes | The prompt panel opens beside the ball; the mouth opens wide as the prompt-open reaction (dark cavity, cyan rim) and the eyes widen with excited anticipation |
| Type in the prompt panel | Typed text enters the panel; on send the ball eats the prompt (realistic eating animation) and the agent loop consumes it |
| Press the STT gadget | Captures speech and converts it to text, delivered to the prompt panel |
| Toggle the TTS gadget | Switches speak mode: PIP speaks its responses |
| Press an extensible slot | Activates whatever gadget occupies that slot |

No panel or chrome exists around the mascot (see "The surface"): no window
frame, no title bar, no state panel, no button panel, no legend. Every
interaction is a press on the mascot's own elements. The prompt panel beside
the ball is the single exception: it is the prompt-entry surface, opened by
pressing the visor — not chrome, and not a floating bar in front of the mouth.

### Prompt panel (visor press → panel beside the ball)

Pressing the visor (or the eyes) opens the prompt panel beside the ball. The
panel is a wide glassy rounded rectangle, deep blue translucent, with a bright
cyan glowing border and a glow halo. It contains, left to right, a 4-point
sparkle icon, the placeholder "Escribe tu prompt..." in light grey/white, and
a cyan send arrow glyph. The panel takes typed text and STT-delivered text.
While the panel is open the ball keeps its prompt-open reaction (mouth wide
open, eyes widened with excited anticipation), but the text is typed in the
panel, not in the mouth. On send, the ball eats the prompt — a realistic
eating animation that absorbs the prompt into the mouth — while the send
submits. Closing the panel returns the ball to rest.

### Gadget rack

- **STT gadget:** the HUD callout pill and ear-cup affordance; press to
  capture speech — the capture becomes text and lands in the prompt panel.
- **TTS mode toggle:** when on, PIP speaks its responses and the mouth
  animates with speech.
- **Session gadgets:** the new-session "+" icon and the active-sessions icon
  (count badge, opening the simplified selector) mount on the rack like any
  other gadget.
- **Extensible slots:** the rack keeps free slots for gadgets to come. A
  gadget is anything that mounts on a slot and presses as one element.

## Multi-session

The UI manages multiple independent sessions — each one a principal task.
Presentation: ONE ball plus a session selector/tabs that switches which
session is active. Each session is an independent task: sessions never mix
contexts — no shared prompt, memory or state between sessions. Switching
sessions switches the active task; the ball's states (state table below)
apply to the active session.

Session affordances: a small "+" icon creates a new session. An
active-sessions icon shows the count of active sessions; pressing it opens a
simplified session selector showing each session's current state (stopped /
running / completed / failed / cancelled). A completed session can be
continued with more prompts or discarded (which deletes that session's
residues/data).

## State table

| State | Meaning | Visor, eyes and mouth | Gadgets and prompt panel | Transitions to |
|---|---|---|---|---|
| `idle` | At rest, nothing pending | Visor dark with cyan rim; two cyan pill eyes open, blinking and drifting with the pointer; small pink smile | Ticks float upper-left; STT pill idle (dot steady) | `focused` (task activity), `prompt-open` (visor press) |
| `focused` | The agent is working on a task | Eyes steady and bright, posture leans slightly toward the work; breathing reduced | Ticks hidden; STT pill idle | `idle` (done), `prompt-open` (visor press), `error` |
| `prompt-open` | Prompt panel open beside the ball | Mouth wide open as the prompt-open reaction: dark cavity, cyan rim, soft blue glow inside its bottom; eyes widened with excited anticipation (about 1.22×) | Prompt panel open beside the ball, focused, taking typed/STT text; ticks visible | `listening` (STT pressed), `idle` (panel closed), `speaking` (TTS on, response spoken) |
| `listening` | STT gadget capturing speech | Eyes alert; mouth open as in `prompt-open`; mouth/eyes/mic react to the capture level | STT pill active: waveform bars animate, status dot pulses; mic capsule bar brightens; capture lands in the prompt panel | `prompt-open` (text captured), `error` (capture failed) |
| `speaking` | TTS mode speaking a response | Mouth animates open/closed with speech rhythm; eyes relaxed | TTS gadget active indicator lit; prompt panel shows the spoken text | `idle`, `focused`, `prompt-open` |
| `error` | Something failed (capture, provider, guard) | Cyan accents shift to a warning amber/red; a warning glyph appears in the visor; the mouth is tinted warning amber | Whatever failed stays marked; the recovery path stays available | `idle` (acknowledged / recovered) |

The ball never sits in `error` without a path back to `idle`: pressing the
visor returns it to `idle`. The `error` state has no visible control of its own
— recovery is an interaction with the mascot, not a button.

The `error` state is defined here (the references do not show it): the cyan
accents — eye glow, visor rim, mic bar, HUD dot — shift to a warning
amber/red, and a warning glyph appears in the visor.

### State wire-up (built)

The six named states are derived from the real runtime signals by the pure
module `web/src/mascot/state.ts` (`deriveMascotState`, precedence
`error` > `listening` > `speaking` > `focused` > `prompt-open` > `idle`;
`failing` = a capture failure or a submit/provider failure, `working` = a
submit in flight OR a session the server reports as `running`) and applied
to the scene through its pose table (`MASCOT_POSES`):

| State | Visibly built now |
|---|---|
| `idle` | Rest face, ticks floating upper-left, full breath, gaze drift + pointer attention |
| `focused` | Ticks hidden, reduced breathing, slight forward lean, steady bright eyes |
| `prompt-open` | Wide-open dark mouth cavity (cyan rim, blue inner glow), eyes widened 1.22× and held in place, ticks visible, prompt panel open |
| `listening` | Alert eyes (1.16×), wide mouth cavity, mic capsule bar brightened, STT pill waveform/dot active; the pose follows the real capture level (mic glow, accent glow, eye widen, mouth openness — `web/src/mascot/listen.ts`) when the mic adapter reports it |
| `speaking` | Relaxed eyes (0.62× vertical), mouth driven by the speech articulation envelope (`web/src/mascot/speak.ts`: syllable openness synced to the real audio window, eased every frame at 28/s), TTS indicator lit |
| `error` | Cyan accents shifted to warning amber (eyes, visor rim, mic bar, halo, eat orb, juice ring, sparks), warning glyph in the visor, and the mouth tinted warning amber too (`mouthColorFor` in `web/src/mascot/expression.ts`) so the whole pose reads coherent; idle/focused/speaking smiles keep pink/skin mouth; recovery by pressing the visor or the STT pill |

The warning amber is a palette entry (`PALETTE.warningAmber` in
`web/src/mascot/contract.ts`), the single source for the error accent — the
scene materials, the mouth, the juice ring, the particles, the visor glyph
and the eat orb all read it.

### Speech articulation (speaking mouth)

While TTS is really speaking, the `speech` drive (`startedAtMs`, `durationMs`)
drives the mouth through the pure module `web/src/mascot/speak.ts`
(`speakAt`): syllable openness from `../tts/rhythm.ts`, tied to the audio
window (closed at the start and end, zero without a valid duration) and eased
every frame. Under `prefers-reduced-motion` the mouth holds a steady speaking
openness (`SPEECH.reducedOpen`) — it still reads speaking, the oscillation
stops. The window edges are checked before the reduced-motion branch: before
`startedAtMs` or at/after the end the mouth is closed (0) even under reduced
motion, and the preview rest gap is closed while the synthetic utterance
interior holds steady, so reduced motion never claims speech outside the
window.

For deterministic visual validation, `?pip-state=speaking` passes a drive
marked `preview: true` (`speakAt` returns `preview: true`): the documented
preview-only simulation is a deterministic cyclic talk/rest envelope
(`previewSpeechOpen`) so captures across frames show the talking mouth. It
is never a claim of real audio, and the stage root still carries
`data-pip-preview="1"`. Reduced motion holds the steady pose inside the
preview utterance and closes the rest gap too. Mid-articulation frames hide the smile arc (mouth layer coherence
below), so no pink band sits under the open cavity.

### Listening level reaction

The mic adapter (`web/src/stt/mic.ts`) derives a REAL input level from the
captured buffer: RMS (`bufferRms`), normalized (`normalizeLevel`) and
attack/release smoothed (`stepLevel`) by the pure module
`web/src/mascot/listen.ts`; the session exposes `level()` and the scene
samples it through the `listenLevel` getter every frame. The listening pose
reacts subtly — additive mic-bar glow, accent glow, eye widen and mouth
openness (`listeningReaction`) — all clamped and bounded.

When no capture runs, `?pip-state=listening` presents a deterministic marked
level pulse (`previewListeningLevel`, cyclic raised cosine) so the state
reads alive in captures; it is preview-only (`data-pip-preview="1"`) and
never fakes real capture. Under `prefers-reduced-motion` the level reaction
is skipped and the listening base pose holds steady.

### Responsive framing and evolution layout

The app camera aims at the world origin from `(0, CAMERA.height, distance)`
(R3F's default `lookAt(0,0,0)`), so the projection depends on the camera
distance and the viewport aspect. Accessory sizes and positions live in
`EVOLUTION_LAYOUT` (`web/src/mascot/contract.ts`); the pure module
`web/src/mascot/layout.ts` owns the camera constants, the projection, and
`cameraDistanceFor(viewport)`: a deterministic binary solve for the smallest
camera distance that keeps the whole resting form inside the safe frame
inset (`FRAME_SAFE_NDC = 0.9`). `framingSamplePoints` covers the grown body
sphere, the halo ring, the crown band/points, the orbiting sparks (particles),
the idle energy ticks, the headband/ear housing, the mouth-cavity extents and
the feet — transformed with the largest evolution scale plus the breathing
margin (`PHYSICS.breathAmplitude` / `breathLiftAmplitude`), so breathing cannot
push a sampled extreme out of frame. `App.tsx` tracks `window.innerWidth/Height`
and `<ResponsiveCamera>` applies the solved distance and `lookAt(0,0,0)` on
every viewport change; the same solve covers desktop-pet transparent mode
(same canvas).

Measured solve: `distance 5.869` at 1280×800, 1024×768 and the 520×480 pet
window (worst |NDC| 0.900 vertical, 0.552 / 0.662 / 0.815 horizontal; body
presence 0.585 of the viewport height). The old fixed distance 4.6 projected
the form to |NDC| y 1.181 — clipped; the tests pin that regression. Narrower
aspects lengthen the camera (400×800, aspect 0.5 → 11.3) and the aspect sweep
0.5–2.5 keeps the fit with a body-presence floor of 0.28 (lowest observed
0.304 at aspect 0.5); required viewports keep presence above 0.5. The durable
probe `web/src/mascot/framing.probe.test.ts` pins the projection against an
independent view-matrix derivation, the solved distances/NDC numbers and
minimality, the envelope coverage with the breathing margin, and the
speech/listening/mouth boundary edges. Transient juice bursts (ring/particles) are cosmetic
feedback that expands past the resting form and fades; they are not part of
the resting frame envelope. The stage scales were restrained to
`[1, 1.04, 1.08, 1.12, 1.16]`; the root lift per scale unit (`liftPerScale`)
keeps the feet on the floor. The skin accent tints every accent surface
coherently (eyes, rim, mic bar, halo, crown, orbiters, juice ring, sparks),
warning amber in `error`. Under `prefers-reduced-motion` the orbiting sparks
hold fixed positions (no orbit or bob).

### Mouth layer coherence

The wide-open dark cavity and the pink smile arc are mutually exclusive
(`mouthLayers` / `MOUTH_CAVITY_SCALE = 1.4` in
`web/src/mascot/expression.ts`): when the mouth scale passes the cavity
threshold the cavity is revealed and the smile arc is hidden, for
prompt-open, listening and speech articulation alike; when the mouth is
closed/small the smile stays. No pink band shows under an open mouth; the
smile arc never renders together with the cavity.

Accessible state announcement: the app carries a visually hidden live region
(`role="status"`, `aria-live="polite"`, class `sr-only`) whose text is
`announcementForState(state)` from the same pure module — one stable sentence
per named state, so it changes only on a state transition and never spams on
a glance or physics tick. It is the accessible twin of the
`data-mascot-state` attribute.

Keyboard access and interaction: the visor press has a focusable affordance
(a transparent button over the visor area, `.visor-control` in
`web/src/index.css`; pointer events pass through to the canvas so pointer
press/drag/pet stay untouched). Enter/Space opens or closes the prompt panel;
its `aria-label` tracks the action (`Open prompt panel` / `Close prompt
panel`), with `aria-expanded` and `aria-controls="prompt-panel"`. When the
panel opens the prompt textarea receives focus; Escape closes the panel from
anywhere and restores focus to the visor control (the session selector's own
Escape stops propagation and closes only itself). Gadget buttons keep their
coherent `aria-pressed` / `aria-expanded` / `aria-label`; the state live
region is one sentence per state, never per tick.

Reduced motion (`prefers-reduced-motion: reduce`): eyes hold at rest, the
eat chomp and juice motion are dropped, the speaking mouth holds a steady
openness, the listening level reaction is skipped, the orbiting sparks hold
fixed positions, and the animated CSS affordances (STT waveform bars + dot,
TTS speaking pulse, session-running dot, generic active dot) hold steady.

### Visual validation overrides (off by default)

For deterministic automated visual validation the app honours four additive
URL query parameters on boot, parsed by the pure module
`web/src/mascot/preview.ts` (`parsePreviewQuery`); every unknown value is
ignored (never guessed):

- `?pip-state=<idle|focused|prompt-open|listening|speaking|error>` — forces
the named mascot state. With `prompt-open` the prompt panel is also opened
so the real panel appears beside the ball; with `speaking` the TTS gadget
also presents the lit speaking affordance (dot on, pulse) and the mascot
runs the preview speech envelope (`speech.preview = true`, deterministic
cyclic talk/rest) so captures across frames show the talking mouth; with
`listening` the STT pill presents the listening affordance (waveform/dot
active, `aria-pressed` true) and the mascot runs the preview listening level
pulse (`listenPreview`). Those gadget presentations and level/speech
envelopes are preview-only, never a claim of real audio or capture.
- `?pip-reduced-motion=1|true|0|false` — forces the reduced-motion pose on or
off independent of the OS media query and sets
`data-pip-reduced-motion="1"` on `<html>` so the CSS affordances hold steady
as well.
- `?pip-skin=<classic|mint|sunset|midnight|aurora>` — renders a skin from
`SKINS.ids` regardless of the meta save selection (visual audit of the
skins).
- `?pip-evolution=<spark|glow|pulse|surge|zenith>` — renders an evolution
stage from `EVOLUTION.names` regardless of level (visual audit of the
forms).

With no parameters the app behaves exactly as before. The active named state
is always reflected on the stage root element as
`data-mascot-state="<state>"`, and when any override is active the root
carries `data-pip-preview="1"` so a capture can tell a preview-driven render
from a live one. These are validation hooks, not a visible control: no UI
exposes them.

## 3D / pipeline notes

- The mascot is a real-time 3D scene: body, visor, eyes, mouth, headphones,
  boom mic, feet and gadget meshes on a physics body (mass, damping,
  restitution).
- Animation state maps 1:1 to the state table above; physics parameters
  (breath amplitude, blink cadence, gaze bounds, damping, restitution) are
  tunable constants, not baked-in behavior.
- Input is press/toggle on body elements; the prompt panel receives text from
  the keyboard or from STT.

## Specified vs built

Built: the desktop-pet shell (a transparent, frameless, always-on-top Electron
window rendering this app) and the core interaction — the side prompt panel
opened by pressing the visor, the eat-the-prompt animation on send, and the
session model (client-held session ids, the "+" new-session icon, the
active-sessions icon with its simplified selector, and continue/discard for
completed sessions). The 3D scene, physics, gadgets and state machine of this
contract exist in `web/`, including the six named states driving distinct
poses through the pure state table (`web/src/mascot/state.ts`), the
prompt-open/listening wide mouth cavity, the listening mic-bar boost plus the
real-capture level reaction (`web/src/mascot/listen.ts`), the focused
lean/reduced breath/steady eyes, the speaking mouth driven by the pure
articulation envelope (`web/src/mascot/speak.ts`), the error pose with the
shared warning amber tint (accents and mouth) and its concerned frown, the
restrained evolution accessory layout with a proven frame fit
(`web/src/mascot/layout.ts`), the keyboard-accessible visor control with
Escape focus restore, the sr-only live state announcement and the URL
visual-validation overrides for state, reduced motion, skin and evolution
(`web/src/mascot/preview.ts`, off by default).

Still specified, not built: the progression layer (XP/levels, mood/emotional
state, evolution, juice, bonding, persistent local save) and the meta layer
(achievements/badges, daily loop/streaks/quests, skins/unlockables).

A visual design direction — a self-contained living-3D artboard — lives at
`design/pip-mascot-3d/01-living-ball.html`; it is a design reference, not an
implementation. The build order is tracked in the project's internal
roadmap, which is not part of this published repository.
