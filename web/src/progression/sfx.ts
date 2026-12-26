/**
 * Progression sfx: tiny WebAudio blips for the juice feedback (C4).
 *
 * Honesty invariant: `playSfx` returns whether the sound was actually
 * scheduled — an unavailable or failing AudioContext returns false, never a
 * fake success. The UI never claims a sound that did not play; the visual
 * juice (glow / ring / particles) carries the feedback on its own.
 *
 * No DOM at module load: the AudioContext is created lazily on the first
 * play, so the module is import-safe in node (where there is no WebAudio and
 * every call honestly returns false).
 */

/** The feedback kinds a sound can carry (mirrors the juice kinds). */
export type SfxKind = 'xpGain' | 'care' | 'levelUp';

/** Note frequencies per kind (Hz): a rising arpeggio for level-up. */
const NOTES: Record<SfxKind, readonly number[]> = {
  xpGain: [880],
  care: [659.25, 880],
  levelUp: [523.25, 659.25, 783.99, 1046.5],
};

/** Per-note duration and gap, in seconds. */
const NOTE_SECONDS = 0.09;
const NOTE_GAP = 0.07;
const PEAK_GAIN = 0.08;

let context: AudioContext | null = null;

function getAudioContext(): AudioContext | null {
  try {
    const Ctor =
      globalThis.AudioContext ??
      (globalThis as { webkitAudioContext?: typeof AudioContext }).webkitAudioContext;
    if (!Ctor) return null;
    context ??= new Ctor();
    if (context.state === 'suspended') void context.resume();
    return context;
  } catch {
    return null;
  }
}

/**
 * Play the blip for a kind. Returns true only when the sound was actually
 * scheduled on a live AudioContext — never a fake success.
 */
export function playSfx(kind: SfxKind): boolean {
  const ac = getAudioContext();
  if (!ac) return false;
  try {
    const start = ac.currentTime + 0.01;
    const notes = NOTES[kind];
    notes.forEach((frequency, i) => {
      const at = start + i * (NOTE_SECONDS + NOTE_GAP);
      const oscillator = ac.createOscillator();
      const gain = ac.createGain();
      oscillator.type = kind === 'levelUp' ? 'triangle' : 'sine';
      oscillator.frequency.setValueAtTime(frequency, at);
      gain.gain.setValueAtTime(0, at);
      gain.gain.linearRampToValueAtTime(PEAK_GAIN, at + 0.012);
      gain.gain.exponentialRampToValueAtTime(0.0001, at + NOTE_SECONDS);
      oscillator.connect(gain);
      gain.connect(ac.destination);
      oscillator.start(at);
      oscillator.stop(at + NOTE_SECONDS + 0.02);
    });
    return true;
  } catch {
    return false;
  }
}