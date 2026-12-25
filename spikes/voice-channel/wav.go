package main

// wav-only helpers: the host has no audio converters, so wav (RIFF/WAVE) is
// the hard constraint end to end — capture, STT input, TTS output and
// playback all carry wav and nothing else.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"time"
)

// ErrInterrupted is the honest outcome of a barge-in interrupt: playback
// stopped because the context was cancelled mid-play.
var ErrInterrupted = errors.New("playback interrupted (barge-in)")

// isWav reports whether data carries the RIFF/WAVE magic: "RIFF" at offset
// 0 and "WAVE" at offset 8.
func isWav(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

// ErrCorruptWavChunk is the named error for a wav header whose chunk walk
// cannot complete: a header shorter than the minimal wav, a chunk size that
// overruns the buffer (corrupt or truncated header), or a header with no
// fmt chunk.
var ErrCorruptWavChunk = errors.New("corrupt wav chunk header")

// wavSampleRate reads the PCM sample rate from a 16-bit mono wav's fmt
// chunk. It reports false when the header does not carry one.
func wavSampleRate(data []byte) (int, bool) {
	sr, err := wavSampleRateChecked(data)
	return sr, err == nil
}

// wavSampleRateChecked is the honest walk: a corrupt header fails with
// ErrCorruptWavChunk instead of a bare false. Every chunk size is validated
// against the remaining buffer BEFORE the cursor advances (advisory A5):
// the size is a uint32 read from the file, and advancing with an
// unvalidated size overruns the buffer — on 32-bit builds a size above
// 2^31 converts to a negative int and drives the cursor backwards, an
// infinite loop. The validation fails closed on every overrunning size.
func wavSampleRateChecked(data []byte) (int, error) {
	if len(data) < 44 {
		return 0, errf("voice-channel: wav: %w: header is %d bytes, shorter than the 44-byte minimal wav", ErrCorruptWavChunk, len(data))
	}
	// Walk the chunks from offset 12 until the "fmt " chunk is found.
	off := 12
	for off+8 <= len(data) {
		id := string(data[off : off+4])
		raw := binary.LittleEndian.Uint32(data[off+4 : off+8])
		// Validate the chunk size against the remaining buffer before
		// advancing the cursor (A5): a size past the buffer is a corrupt
		// header, never a cursor the walk may follow.
		if uint64(raw) > uint64(len(data)-(off+8)) {
			return 0, errf("voice-channel: wav: %w: chunk %q at offset %d declares size %d, past the %d-byte buffer", ErrCorruptWavChunk, id, off, raw, len(data))
		}
		size := int(raw)
		if id == "fmt " && off+8+16 <= len(data) {
			return int(binary.LittleEndian.Uint32(data[off+8+4 : off+8+8])), nil
		}
		off += 8 + size
		if size%2 != 0 {
			off++ // chunk padding
		}
	}
	return 0, errf("voice-channel: wav: %w: no fmt chunk in the header", ErrCorruptWavChunk)
}

// writeToneWav builds a 16-bit mono PCM wav of the given duration at the
// given sample rate and frequency: the spike's deterministic audio fixture
// (test tones and the barge-in playback probe).
func writeToneWav(d time.Duration, sampleRate int, freq float64) []byte {
	samples := int(d.Seconds() * float64(sampleRate))
	dataSize := samples * 2
	buf := make([]byte, 44+dataSize)
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+dataSize))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16) // fmt chunk size
	binary.LittleEndian.PutUint16(buf[20:22], 1)  // PCM
	binary.LittleEndian.PutUint16(buf[22:24], 1)  // mono
	binary.LittleEndian.PutUint32(buf[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(buf[28:32], uint32(sampleRate*2)) // byte rate
	binary.LittleEndian.PutUint16(buf[32:34], 2)                    // block align
	binary.LittleEndian.PutUint16(buf[34:36], 16)                   // bits per sample
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(dataSize))
	for i := 0; i < samples; i++ {
		v := int16(math.Sin(2*math.Pi*freq*float64(i)/float64(sampleRate)) * 12000)
		binary.LittleEndian.PutUint16(buf[44+i*2:46+i*2], uint16(v))
	}
	return buf
}

// lookPath resolves a binary path (a seam the tests use to probe the host).
func lookPath(name string) (string, error) {
	return exec.LookPath(name)
}

// msSince renders an elapsed duration in milliseconds.
func msSince(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000.0
}

// errf formats an honest failure naming the failing component.
func errf(format string, args ...any) error {
	return fmt.Errorf(format, args...)
}
