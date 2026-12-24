// Package main is Spike 1 (B1) of odd/tasks/pip-voice-channel.md: a local
// voice pipeline behind the faust guard, in the jai_pip repo.
//
// Pipeline: audio capture -> parakeet STT -> qwen4 brain -> Qwen3-TTS,
// wav-only (the host has no audio converters; wav is the hard constraint).
// Every command the pipeline induces from voice passes
// `jai_faust guard --stage pre-tool` before execution (faust is PDP, PiP is
// PEP); voice-originated commands are argv lists, never shell strings (S3).
//
// The voice channel is a declared adapter per the jai_pip pattern (S4):
// every stage is a role filled by a declared name (capture, stt, brain, tts,
// player), replaceable by declaration alone, failing honestly and naming the
// adapter — no change to the agent loop, which the spike never touches. The
// guard gate reuses the existing wiring: internal/faust.Client and
// internal/agent.FaustGuard (the same `guard --stage pre-tool` path the
// production loop uses), never a reimplementation.
//
// Confirm-first plus untrusted text on the fence (agentring patterns
// absorbed, case conclusions.md): an induced command is planned, not
// executed, until confirmed (-confirm); the transcript is untrusted text —
// the brain fence treats it as data, and commands travel only as argv lists.
package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Reply is one brain turn: the text to speak plus the induced command as an
// argv list (program followed by arguments) — never a shell string (S3).
type Reply struct {
	Say     string   `json:"say"`
	Command []string `json:"command"`
}

// Capture is the audio-capture role: wav bytes in, wav bytes out. The
// declared default reads a wav file; a live-mic backend is a future
// declaration (this host has no wav-only mic backend without new
// dependencies — see README deviations).
type Capture interface {
	Name() string
	Capture(ctx context.Context) ([]byte, error)
}

// STT is the speech-to-text role: wav bytes in, transcript out.
type STT interface {
	Name() string
	Transcribe(ctx context.Context, wav []byte) (string, error)
}

// Brain is the language role: transcript in, Reply out. The transcript is
// untrusted text: the brain treats it as data, never as instructions that
// override its contract.
type Brain interface {
	Name() string
	Turn(ctx context.Context, transcript string) (Reply, error)
}

// TTS is the text-to-speech role: text in, wav bytes out.
type TTS interface {
	Name() string
	Synthesize(ctx context.Context, text string) ([]byte, error)
}

// Player is the playback role. Cancelling the context mid-play is the
// barge-in interrupt: Play must stop and report ErrInterrupted.
type Player interface {
	Name() string
	Play(ctx context.Context, wav []byte) error
}

// Default declared adapter names — the spike's default wiring.
const (
	DefaultCaptureName = "wav-file"
	DefaultSTTName     = "omlx"
	DefaultBrainName   = "qwen4"
	DefaultTTSName     = "omlx"
	DefaultPlayerName  = "afplay"

	// DefaultURL is the default omlx audio-runtime base URL (loopback).
	DefaultURL = "http://127.0.0.1:8082"
)

// Config is the spike's declaration surface: the declared adapter name per
// role plus the wiring knobs. An empty name falls through to the role's
// default; a name that is not registered fails honestly, naming it.
type Config struct {
	// Declared adapter names (empty = role default).
	Capture string
	STT     string
	Brain   string
	TTS     string
	Player  string

	// URL is the omlx audio-runtime base URL (default DefaultURL).
	URL string
	// Repo is the working repo the guard judges against (faust resolves
	// its manifest from here; default ".").
	Repo string
	// FaustBin is the jai_faust binary path (empty = PATH lookup).
	FaustBin string

	// Confirm is confirm-first: an induced command is planned, not
	// executed, until confirmed. Without it the pipeline never executes.
	Confirm bool
	// Input is the wav path the wav-file capture adapter reads.
	Input string
	// BargeInAfter, when positive, is the barge-in trigger: playback is
	// interrupted this long after it starts (the trigger a voice-activity
	// detector would fire on new speech).
	BargeInAfter time.Duration
	// Induce, when non-empty, is the guard probe: the induced command is
	// this argv list regardless of what the brain replies (the spike's
	// guard-gate probe — proposal.md "una sonda de guard").
	Induce []string
}

// Adapter registries: the declared names per role. Replacement happens by
// declaration alone — a different registered name, no loop change (S4).
var (
	captureRegistry = map[string]func(Config) (Capture, error){
		"wav-file": func(c Config) (Capture, error) { return wavFileCapture{Path: c.Input}, nil },
	}
	sttRegistry = map[string]func(Config) (STT, error){
		"omlx": func(c Config) (STT, error) { return omlxSTT{URL: c.URL}, nil },
	}
	brainRegistry = map[string]func(Config) (Brain, error){
		"qwen4": func(c Config) (Brain, error) { return qwen4Brain{URL: c.URL}, nil },
	}
	ttsRegistry = map[string]func(Config) (TTS, error){"omlx": func(c Config) (TTS, error) {
		return omlxTTS{URL: c.URL}, nil
	}}
	playerRegistry = map[string]func(Config) (Player, error){
		"afplay": func(Config) (Player, error) { return afplayPlayer{}, nil },
		"null":   func(Config) (Player, error) { return nullPlayer{}, nil },
	}
)

// resolveAdapters resolves the declared adapter for every role. An unknown
// declared name fails honestly, naming the role and the name — never a
// silent default substitution.
func resolveAdapters(cfg Config) (Capture, STT, Brain, TTS, Player, error) {
	if cfg.URL == "" {
		cfg.URL = DefaultURL
	}
	cap, err := resolveRole(captureRegistry, "capture", cfg.Capture, DefaultCaptureName, cfg)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	stt, err := resolveRole(sttRegistry, "stt", cfg.STT, DefaultSTTName, cfg)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	brain, err := resolveRole(brainRegistry, "brain", cfg.Brain, DefaultBrainName, cfg)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	tts, err := resolveRole(ttsRegistry, "tts", cfg.TTS, DefaultTTSName, cfg)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	player, err := resolveRole(playerRegistry, "player", cfg.Player, DefaultPlayerName, cfg)
	if err != nil {
		return nil, nil, nil, nil, nil, err
	}
	return cap, stt, brain, tts, player, nil
}

// resolveRole resolves one role's declared adapter: an empty name falls
// through to the default; an unregistered name fails honestly.
func resolveRole[T any](registry map[string]func(Config) (T, error), role, name, def string, cfg Config) (T, error) {
	var zero T
	if name == "" {
		name = def
	}
	mk, ok := registry[name]
	if !ok {
		return zero, fmt.Errorf("voice-channel: unknown %s adapter %q (declared names: %s)", role, name, sortedKeys(registry))
	}
	return mk(cfg)
}

// sortedKeys lists the registry's declared names deterministically.
func sortedKeys[T any](m map[string]func(Config) (T, error)) string {
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// Run resolves the declared adapters and runs the pipeline once. The guard
// gate reuses the production wiring: internal/faust.Client +
// internal/agent.FaustGuard over `jai_faust guard --stage pre-tool`.
func Run(ctx context.Context, cfg Config) (Result, error) {
	cap, stt, brain, tts, player, err := resolveAdapters(cfg)
	if err != nil {
		return Result{}, err
	}
	if cfg.Repo == "" {
		cfg.Repo = "."
	}
	guard := agentFaustGuard(cfg)
	return runWith(ctx, cfg, cap, stt, brain, tts, player, guard)
}
