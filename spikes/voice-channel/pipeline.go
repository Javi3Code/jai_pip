package main

// The pipeline: capture -> STT -> brain -> (confirm-first -> faust guard
// gate -> argv execution) -> TTS -> playback, with per-stage latency
// measurement. The loop shape is the spike's own: one voice turn per run,
// the guard gate as the execution seam (S3). The jai_pip agent loop is
// untouched (S4) — the spike reuses its Guard seam, not its loop code.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// Timings carries the measured stage latencies in milliseconds.
//
// FirstWordMS is the latency to the first spoken word: from pipeline start
// to the moment the spoken audio is available (the TTS body received). The
// host's /v1/audio/speech returns the whole wav in one body, so audio-ready
// is the honest first-word mark; a streaming TTS backend would mark the
// first audio chunk instead.
type Timings struct {
	CaptureMS   float64 `json:"capture_ms"`
	STTMS       float64 `json:"stt_ms"`
	BrainMS     float64 `json:"brain_ms"`
	GuardMS     float64 `json:"guard_ms"`
	ExecMS      float64 `json:"exec_ms"`
	TTSMS       float64 `json:"tts_ms"`
	PlayMS      float64 `json:"play_ms"`
	FirstWordMS float64 `json:"first_word_ms"`
}

// Result is one pipeline run's observable outcome.
type Result struct {
	Transcript     string   `json:"transcript"`
	Reply          Reply    `json:"reply"`
	CommandPlanned []string `json:"command_planned,omitempty"`
	Executed       bool     `json:"executed"`
	ExecExitCode   int      `json:"exec_exit_code,omitempty"`
	ExecOutput     string   `json:"exec_output,omitempty"`
	Blocked        bool     `json:"blocked"`
	BlockReason    string   `json:"block_reason,omitempty"`
	SpokeWavBytes  int      `json:"spoken_wav_bytes"`
	Interrupted    bool     `json:"interrupted"`
	Timings        Timings  `json:"timings"`
}

// exitCode maps the pipeline outcome to the spike's exit code: 0 ok,
// 1 local/upstream failure (err != nil), 2 a guard deny blocked an induced
// command (check 3).
func exitCode(res Result, err error) int {
	if err != nil {
		return 1
	}
	if res.Blocked {
		return 2
	}
	return 0
}

// Run is the public entry: resolve the declared adapters and run one voice
// turn. See Run in adapters.go.
func runWith(ctx context.Context, cfg Config, cap Capture, stt STT, brain Brain, tts TTS, player Player, guard agent.Guard) (Result, error) {
	t0 := time.Now()
	var res Result

	// 1. Capture: wav bytes (wav-only at the seam).
	start := time.Now()
	wav, err := cap.Capture(ctx)
	res.Timings.CaptureMS = msSince(start)
	if err != nil {
		return Result{}, err
	}

	// 2. STT: transcript.
	start = time.Now()
	transcript, err := stt.Transcribe(ctx, wav)
	res.Timings.STTMS = msSince(start)
	if err != nil {
		return Result{}, err
	}
	res.Transcript = transcript

	// 3. Brain: one turn — text to speak plus the induced command (argv).
	start = time.Now()
	reply, err := brain.Turn(ctx, transcript)
	res.Timings.BrainMS = msSince(start)
	if err != nil {
		return Result{}, err
	}
	res.Reply = reply

	// The guard probe: an explicitly induced argv list overrides whatever
	// the brain proposed (proposal.md: the spike carries a guard probe).
	if len(cfg.Induce) > 0 {
		reply.Command = cfg.Induce
		res.Reply = reply
	}

	// 4. Induced command: confirm-first, then the faust guard gate, then
	// argv execution without a shell (S3).
	if len(reply.Command) > 0 {
		res.CommandPlanned = reply.Command
		if cfg.Confirm {
			outcome, err := (GuardedArgvExecutor{Guard: guard}).Execute(ctx, reply.Command)
			if err != nil {
				return Result{}, err
			}
			res.Timings.GuardMS = outcome.GuardMS
			res.Timings.ExecMS = outcome.ExecMS
			if outcome.Blocked {
				res.Blocked = true
				res.BlockReason = outcome.Reason
				// A blocked command is not spoken over: the run ends
				// here with exit 2 and the honest block reason.
				return res, nil
			}
			res.Executed = true
			res.ExecExitCode = outcome.ExitCode
			res.ExecOutput = outcome.Output
		}
		// Without confirmation the command stays planned: confirm-first.
	}

	// 5. TTS: the spoken reply, wav.
	if reply.Say != "" {
		start = time.Now()
		spoken, err := tts.Synthesize(ctx, reply.Say)
		res.Timings.TTSMS = msSince(start)
		if err != nil {
			return Result{}, err
		}
		if !isWav(spoken) {
			return Result{}, errf("voice-channel: tts %s returned a non-wav body: wav-only is a hard constraint", tts.Name())
		}
		res.SpokeWavBytes = len(spoken)
		// First spoken word: the moment the audio is available.
		res.Timings.FirstWordMS = msSince(t0)

		// 6. Playback, interruptible (barge-in).
		playCtx := ctx
		var cancel context.CancelFunc
		if cfg.BargeInAfter > 0 {
			// The barge-in trigger: a voice-activity detector would
			// cancel here on new speech; the trigger fires the same
			// interrupt path.
			playCtx, cancel = context.WithTimeout(ctx, cfg.BargeInAfter)
		}
		if cancel != nil {
			defer cancel()
		}
		start = time.Now()
		if err := player.Play(playCtx, spoken); err != nil {
			if errors.Is(err, ErrInterrupted) {
				res.Interrupted = true
			} else {
				return Result{}, err
			}
		}
		res.Timings.PlayMS = msSince(start)
	}

	return res, nil
}

// renderResult prints the observable outcome honestly.
func renderResult(res Result) string {
	var s string
	s += fmt.Sprintf("transcript: %s\n", res.Transcript)
	s += fmt.Sprintf("reply.say: %s\n", res.Reply.Say)
	if len(res.CommandPlanned) > 0 {
		s += fmt.Sprintf("induced command: %v\n", res.CommandPlanned)
		switch {
		case res.Blocked:
			s += fmt.Sprintf("  BLOCKED by faust guard: %s\n", res.BlockReason)
		case res.Executed:
			s += fmt.Sprintf("  executed (exit %d): %s\n", res.ExecExitCode, preview(res.ExecOutput))
		default:
			s += "  planned, not executed (confirm-first: pass -confirm to execute after the guard)\n"
		}
	}
	s += fmt.Sprintf("spoken wav: %d bytes\n", res.SpokeWavBytes)
	if res.Interrupted {
		s += "playback: interrupted (barge-in)\n"
	}
	t := res.Timings
	s += fmt.Sprintf("timings: capture=%.1fms stt=%.1fms brain=%.1fms guard=%.1fms exec=%.1fms tts=%.1fms play=%.1fms\n",
		t.CaptureMS, t.STTMS, t.BrainMS, t.GuardMS, t.ExecMS, t.TTSMS, t.PlayMS)
	s += fmt.Sprintf("first_word_ms=%.1f\n", t.FirstWordMS)
	return s
}
