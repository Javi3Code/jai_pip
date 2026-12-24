# Spike 1 (B1) — local voice pipeline behind the faust guard

`odd/tasks/pip-voice-channel.md` B1: capture → parakeet STT → qwen4 brain →
Qwen3-TTS, wav-only, every induced command governed by
`jai_faust guard --stage pre-tool` (faust is PDP, PiP is PEP). The voice
channel is a declared adapter per the jai_pip pattern (S4): declared name per
role, replaceable by declaration alone, honest failure, no change to the
agent loop.

Verdict source: `research/pip-voice-channel/` (jai_labs) — hybrid; agentring
patterns absorbed: confirm-first, untrusted text on the fence, argv-only
commands, supply-chain minimalism (stdlib only, no provider SDKs).

## Run it

Prerequisites (all on the host, nothing installed): the omlx audio runtime on
`http://127.0.0.1:8082` (parakeet-tdt-0.6b-v3, Qwen3-TTS-12Hz-0.6B-Base-8bit,
qwen4), a built `jai_faust` binary, macOS `afplay`.

```sh
# build the guard (jai_faust repo, build only — never modified)
cd ../jai_faust && go build -o /tmp/jai_faust ./cmd/jai_faust

# generate a spoken request (wav-only: TTS output is wav)
curl -s http://127.0.0.1:8082/v1/audio/speech -H 'Content-Type: application/json' \
  -d '{"model":"Qwen3-TTS-12Hz-0.6B-Base-8bit","input":"Please run the command git status","voice":"default"}' \
  -o fixtures/spoken-request.wav

# one voice turn, end to end (confirm-first: -confirm executes after the guard)
go run ./spikes/voice-channel \
  -input fixtures/spoken-request.wav -confirm \
  -faust-bin /tmp/jai_faust -repo . -measure

# guard probe: induce a denied command, watch exit 2
go run ./spikes/voice-channel -input fixtures/spoken-request.wav -confirm \
  -induce "rm -rf /tmp/voice-spike-never" -faust-bin /tmp/jai_faust -repo .
echo $?   # 2

# barge-in: interrupt playback 500 ms after it starts
go run ./spikes/voice-channel -input fixtures/spoken-danger.wav -confirm \
  -faust-bin /tmp/jai_faust -repo . -player afplay -barge-in-after 500ms
```

Tests (deterministic, no network): `go test ./spikes/voice-channel/`.
Live-gated: `PIP_SPIKE_FAUST_BIN=<bin>` (real guard), `PIP_SPIKE_AUDIO=1`
(real afplay barge-in), `PIP_SPIKE_LIVE=1` (real omlx round trip).

## Declared adapters (S4)

| Role | Declared names | Default |
|---|---|---|
| capture | `wav-file` | `wav-file` |
| stt | `omlx` | `omlx` |
| brain | `qwen4` | `qwen4` |
| tts | `omlx` | `omlx` |
| player | `afplay`, `null` | `afplay` |

An unknown declared name fails honestly, naming it. The guard gate reuses the
production wiring (`internal/faust.Client` + `internal/agent.FaustGuard`),
never a reimplementation; the spike never touches `internal/`, `cmd/` or
`go.mod`.

## Checks (observed 2026-12-24)

1. **Latency ≤ 5 s to first spoken word**: `first_word_ms=1818.7`
   (stt=66.6, brain=779.8, guard=9.9, exec=15.4, tts=947.0). PASS.
2. **Barge-in**: afplay playback interrupted at the 500 ms trigger
   (`playback: interrupted (barge-in)`); `TestBargeInAfplayLive` passes. PASS.
3. **Guard deny blocks an induced command with exit 2**: real faust deny on
   `rm -rf …` (named rule `deny_commands[0]`), command not executed,
   `exit=2`; allow path `exit=0`. PASS.
4. **wav-only**: no ffmpeg/sox on the host (`which` exit 1), no spike source
   references them (`TestNoFFmpegSoxInSpikeSources`), all audio RIFF/WAVE
   PCM. PASS.

## Deviations from the case's absorbed patterns

- **Live mic capture not wired.** The host has no wav-only mic backend
  without new dependencies; a Swift AVAudioEngine probe aborts in this
  headless context (no TCC microphone grant for non-interactive processes).
  The capture adapter is declared `wav-file` (fixture/recorded wav); a mic
  backend is a future declaration. Barge-in is verified with an explicit
  interrupt trigger (`-barge-in-after`) that fires the same interrupt path a
  voice-activity detector would; the named S2S gate (B3) covers realtime.
- **The "loop" is one fenced brain turn + the gated argv executor, not
  `agent.RunGated`.** RunGated's executor shape is shell-string based
  (`sh -c`), which would violate S3 (argv-only). The spike reuses the loop's
  Guard seam (`agent.Guard`/`FaustGuard`) and leaves the loop untouched (S4).
- **`first_word_ms` marks audio-ready**, not the first audio sample: omlx's
  `/v1/audio/speech` returns the whole wav in one body (no streaming).
- **`-induce` guard probe.** Parakeet transcribed "rm -rf" as "RMRF", so the
  deny path could not be induced naturally by voice; the probe (proposal.md's
  "sonda de guard") exercises the gate end to end with a forced argv.

## Files

- `adapters.go` — roles, declared names, registries, `Config`, `Run`.
- `pipeline.go` — the turn: capture → STT → brain → confirm-first → guard →
  argv exec → TTS → interruptible playback; timings; exit codes.
- `guardgate.go` — `GuardedArgvExecutor`: faust verdict per command line,
  then argv execution without a shell (S3).
- `omlx.go` — omlx STT/TTS + qwen4 brain adapters (stdlib only).
- `capture.go`, `player.go`, `wav.go` — wav-file capture, afplay/null
  players, wav helpers.
- `main.go` — CLI.
- `fixtures/` — spoken request/danger wavs (TTS-generated).