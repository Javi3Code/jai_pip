package main

// The playback role: afplay (the host's built-in wav player) with
// barge-in interruption, and a null player for headless measurement.
//
// Barge-in: cancelling the play context mid-play kills the player process
// and Play reports ErrInterrupted — the same path a voice-activity
// detector's interrupt would take (see README, deviations).

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// afplayPlayer is the declared "afplay" player: it plays the wav through
// the host's afplay and stops on context cancellation (barge-in).
type afplayPlayer struct{}

// Name implements Player.
func (afplayPlayer) Name() string { return "afplay" }

// Play implements Player. The wav is written to the system temp directory
// (the player's own scratch, removed on return); cancelling ctx mid-play
// kills afplay and reports ErrInterrupted.
func (afplayPlayer) Play(ctx context.Context, wav []byte) error {
	f, err := os.CreateTemp("", "voice-spike-*.wav")
	if err != nil {
		return errf("voice-channel: player afplay: %v", err)
	}
	path := f.Name()
	defer os.Remove(path) // the player's own scratch: removed on return
	if _, err := f.Write(wav); err != nil {
		f.Close()
		return errf("voice-channel: player afplay: %v", err)
	}
	if err := f.Close(); err != nil {
		return errf("voice-channel: player afplay: %v", err)
	}
	cmd := exec.CommandContext(ctx, "afplay", path)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		// Barge-in: the context was cancelled mid-play.
		return ErrInterrupted
	}
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			return errf("voice-channel: player afplay: exited %d: %s", exitErr.ExitCode(), strings.TrimSpace(stderr.String()))
		}
		return errf("voice-channel: player afplay: %v", runErr)
	}
	return nil
}

// nullPlayer is the declared "null" player: playback is discarded (headless
// measurement). It still honours cancellation.
type nullPlayer struct{}

// Name implements Player.
func (nullPlayer) Name() string { return "null" }

// Play implements Player.
func (nullPlayer) Play(ctx context.Context, wav []byte) error {
	select {
	case <-ctx.Done():
		return ErrInterrupted
	case <-time.After(10 * time.Millisecond):
		return nil
	}
}
