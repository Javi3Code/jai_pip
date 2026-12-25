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
// kills afplay and reports ErrInterrupted. A genuine afplay failure is
// reported as such even when it coincides with a cancellation (advisory
// A4): the failure wins, and ErrInterrupted is reserved for the child
// that was actually interrupted.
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
	if runErr != nil {
		// A real run failure wins over cancellation (advisory A4): the old
		// order checked ctx.Err() first, so a genuine afplay failure that
		// coincided with a barge-in cancel was masked as ErrInterrupted
		// and the run reported success over a real failure.
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			if ctx.Err() != nil && exitErr.ExitCode() < 0 {
				// Barge-in: the context was cancelled and the child died
				// by signal — the cancellation killed it. This is the only
				// path that reports ErrInterrupted: the child was actually
				// interrupted. A child that exits with a real code while
				// the context is cancelled failed on its own: the failure
				// wins.
				return ErrInterrupted
			}
			return errf("voice-channel: player afplay: exited %d: %s", exitErr.ExitCode(), strings.TrimSpace(stderr.String()))
		}
		return errf("voice-channel: player afplay: %v", runErr)
	}
	// The child completed on its own: the play happened. A cancellation
	// that arrived after completion is not an interruption.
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
