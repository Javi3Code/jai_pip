/**
 * Thin wav playback adapter (PIP-09 T1). The only DOM-touching part of the
 * TTS module: an HTMLAudioElement over an object URL. Unit tests cover the
 * pure parts (./speaking.ts, ./rhythm.ts, ./client.ts), not the audio
 * device. Failures are honest (S4): an undecodable body or an unavailable
 * duration throws an error naming the `tts` component — never a silent
 * fallback.
 */

export interface WavPlayback {
  /** Audio duration of the utterance in ms (finite, > 0). */
  durationMs: number;
  /** Stop playback immediately (toggle off / new utterance). */
  stop(): void;
}

/**
 * Play `wav` bytes; resolves once playback has actually started, with the
 * utterance duration. `onEnded` fires when the audio finishes naturally.
 */
export async function playWav(
  wav: ArrayBuffer,
  onEnded: () => void,
): Promise<WavPlayback> {
  const url = URL.createObjectURL(new Blob([wav], { type: 'audio/wav' }));
  const audio = new Audio(url);

  const revoke = () => URL.revokeObjectURL(url);

  try {
    await new Promise<void>((resolve, reject) => {
      const onMeta = () => {
        cleanup();
        resolve();
      };
      const onErr = () => {
        cleanup();
        reject(new Error('tts playback: audio could not be decoded'));
      };
      const cleanup = () => {
        audio.removeEventListener('loadedmetadata', onMeta);
        audio.removeEventListener('error', onErr);
      };
      audio.addEventListener('loadedmetadata', onMeta, { once: true });
      audio.addEventListener('error', onErr, { once: true });
    });

    if (!Number.isFinite(audio.duration) || audio.duration <= 0) {
      throw new Error('tts playback: audio duration unavailable');
    }

    audio.onended = () => {
      revoke();
      onEnded();
    };
    await audio.play();
  } catch (err) {
    revoke();
    throw err instanceof Error ? err : new Error(String(err));
  }

  return {
    durationMs: audio.duration * 1000,
    stop() {
      audio.onended = null;
      audio.pause();
      revoke();
    },
  };
}