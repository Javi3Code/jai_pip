package main

// The capture role: the declared default reads a wav file (a fixture or a
// previously recorded capture). A live-mic backend is a future declaration;
// this host has no wav-only mic backend available without new dependencies
// (see README, deviations). Whatever the declared capture is, its output is
// wav bytes and nothing else — the wav-only constraint holds at the seam.

import (
	"context"
	"os"
)

// wavFileCapture is the declared "wav-file" capture adapter: it reads the
// wav at Path and fails honestly when the file is missing or is not a wav.
type wavFileCapture struct {
	Path string
}

// Name implements Capture.
func (w wavFileCapture) Name() string { return "wav-file" }

// Capture implements Capture: read the file, validate the RIFF/WAVE magic.
func (w wavFileCapture) Capture(ctx context.Context) ([]byte, error) {
	if w.Path == "" {
		return nil, errf("voice-channel: capture wav-file: no input wav declared (-input)")
	}
	data, err := os.ReadFile(w.Path)
	if err != nil {
		return nil, errf("voice-channel: capture wav-file: %v", err)
	}
	if !isWav(data) {
		return nil, errf("voice-channel: capture wav-file: %q is not a wav (RIFF/WAVE header missing): wav-only is a hard constraint on this host", w.Path)
	}
	return data, nil
}
