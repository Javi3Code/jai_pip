# PIP Gadget SDK — the public rack slot contract

Version: `1.0.0` (`SDK_VERSION` in `index.ts`). Entry point:
`web/src/rack/index.ts`. This document is tracked with the source (the repo's
`docs/` is gitignored local scaffolding, so SDK documentation lives here).

The SDK is PIP's **frozen, additive-only** public surface for mounting gadgets
on the rack (design/pip-mascot.md, "Extensible slots"). A gadget is anything
that mounts on a slot and presses as one element. The contract extends
**additively only**: existing fields, ids and behaviours never change; new
capabilities arrive as new additive exports or optional mount fields.

## Surface

```ts
import {
  registerGadget,   // mount a gadget; returns the (idempotent) unregister fn
  listGadgets,      // cached snapshot of the mounts, stable registration order
  pressGadget,      // press a gadget by id; never throws
  subscribe,        // registry change listener (register/unregister only)
  SDK_VERSION,      // semver-like version of this surface
  genericPillDescriptor, resolveGenericIconGlyph, GENERIC_ICON_FALLBACK,
} from './rack/index.ts';

import type { GadgetMount, GadgetListener, GenericPillDescriptor } from './rack/index.ts';
```

### `GadgetMount`

| Field     | Type                          | Meaning                                                        |
| --------- | ----------------------------- | -------------------------------------------------------------- |
| `id`      | `string`                      | Stable slot identity used by `pressGadget`.                     |
| `label`   | `string`                      | Human-readable pill label.                                      |
| `icon`    | `string \| undefined`         | Icon name; unknown names render the generic fallback glyph.     |
| `onPress` | `() => void \| Promise<void>` | The single press behaviour. Never throws (see error contract).  |
| `active`  | `boolean \| undefined`        | Optional active indicator state for the pill.                   |

### Minimal third-party example

```ts
import { registerGadget } from './rack/index.ts';

const unregister = registerGadget({
  id: 'weather', // any stable slot id — new ids included
  label: 'Weather',
  icon: 'cloud', // unknown icon → generic fallback glyph '✦'
  active: false,
  onPress: async () => {
    // do the thing; report honest failures via the shell channel (below),
    // never throw — a press can never crash the surface.
  },
});
// unregister() removes the gadget; safe to call more than once.
```

## Generic render path

The scene (App.tsx) renders every registered gadget. Gadgets with a
specialized branch keep it; **any gadget whose id has no specialized branch
renders through the generic path** — a generic pill with the mount's label, an
icon glyph (`resolveGenericIconGlyph`: a known glyph for the icon names PIP's
own gadgets use, the generic fallback `GENERIC_ICON_FALLBACK` otherwise), the
optional active indicator, and the press. A third-party gadget with a new id
therefore renders and presses with **no App.tsx edit**. The pure half of the
path (`genericPill.ts`) is unit-tested (`genericPill.test.ts`).

## Registry invariants (pinned by `registry.test.ts`)

- `listGadgets()` keeps stable registration order and returns a **cached
  snapshot**: the same array reference until the registry changes (what
  `useSyncExternalStore` requires). Treat it as read-only.
- The unregister function returned by `registerGadget` is **idempotent**: a
  second call changes nothing and notifies nobody.
- `pressGadget` resolves after `onPress` completes; an **unknown id resolves
  without throwing** — a press can never crash the surface.
- `subscribe` listeners are notified on **register and unregister only**.
- **Duplicate ids**: ids are NOT unique keys. Registering a second mount with
  an existing id is additive (both are listed in order); `pressGadget`
  dispatches the **first** matching mount; the unregister function removes
  **every** mount with that id.

## Error contract

Gadgets report failures **honestly** — never a fake success, never a silent
fallback:

- A gadget that can fail reports through its wiring's `reportFailure` channel,
  which the scene routes to the shell's `gadgetFailed` action: the shell
  renders the message in warning amber, naming the failing component (see the
  copy, new-session and skins gadgets in `web/src/gadgets/`).
- A gadget whose `onPress` throws or rejects: `pressGadget` propagates the
  rejection and the scene reports `gadget <id>: <detail>` through the same
  `gadgetFailed` channel. `pressGadget` itself never throws for an unknown id.

## Active indicator and motion

`active: true` on a mount lights the generic pill's active indicator (a lit
cyan dot with a soft pulse; the pill also exposes `aria-pressed`). The pulse
respects `prefers-reduced-motion`: under `reduce` the indicator becomes a
steady lit dot — the state stays legible, the motion is gone
(`web/src/index.css`).

## Files

- `index.ts` — the public entry point (this SDK surface + `SDK_VERSION`).
- `registry.ts` — the pure slot registry (no DOM, no React).
- `genericPill.ts` — the pure generic-pill descriptor.
- `SDK.md` — this document.
- Tests: `registry.test.ts`, `genericPill.test.ts`, `sdk.test.ts`
  (`npm test` in `web/`).