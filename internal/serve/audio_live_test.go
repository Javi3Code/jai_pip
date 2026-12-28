package serve

// Opt-in live round-trip test of the `pip serve` voice bridge against the
// real local omlx models (odd/tasks/pip-voice-live-models.md, S3 / task T2).
//
// The test is opt-in: it skips cleanly unless PIP_AUDIO_LIVE=1, so the
// normal suite never touches the real models, the network or machine state.
// On the machine that hosts the local omlx forwarder, run it with:
//
//	PIP_AUDIO_LIVE=1 go test -count=1 -run TestLiveAudioRoundTrip -v ./internal/serve/
//
// Upstream URLs come from the environment, falling back to the documented
// defaults (the host's omlx forwarder on loopback, DefaultSTTURL /
// DefaultTTSURL):
//
//	PIP_STT_URL  — STT upstream base URL  (default http://127.0.0.1:8082)
//	PIP_TTS_URL  — TTS upstream base URL  (default http://127.0.0.1:8082)
//
// No machine-specific paths are hardcoded beyond the loopback defaults.
//
// Round-trip: POST /api/tts {"text": "..."} must answer HTTP 200 with
// Content-Type audio/wav and RIFF/WAVE magic bytes; those exact bytes are
// then fed as the multipart "file" field of POST /api/stt, which must
// answer HTTP 200 with {"ok": true, "text": ..., "exitCode": 0} and a
// non-empty transcript. The bridge sends the frozen model names inherent
// to it — parakeet-tdt-0.6b-v3 for STT and Qwen3-TTS-12Hz-0.6B-Base-8bit
// for TTS — pinned below so a rename fails this test honestly instead of
// silently exercising a different model.
//
// Assertion honesty: real model transcription is not deterministic across
// model versions (wording, punctuation and spacing shift between model
// builds), so the transcript is asserted by honest shape only — non-empty
// text, ok:true, exitCode 0 — never by an exact string. Any breakage of
// the round-trip (unreachable upstream, cold-load timeout, non-wav bytes,
// empty transcript) fails the test with the bridge's honest error envelope
// (status + body) instead of being swallowed or retried silently.

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// liveAudioTimeout bounds each upstream call for real cold model
// loads/swaps: the observed cold TTS load exceeded the old 60s default
// (warm TTS ~11s, warm STT ~31s), so the live test wires generous
// 5-minute bounds through the same Options the CLI timeouts configure.
const liveAudioTimeout = 5 * time.Minute

// liveTTSText is the phrase spoken through the real TTS model. The
// transcript is asserted by shape only (see the file comment), so the
// phrase itself is not pinned.
const liveTTSText = "Hola, soy Pipe."

// liveEnvOr reads an environment variable, falling back to the documented
// default when it is unset or empty.
func liveEnvOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}

// TestLiveAudioRoundTrip exercises the real serve voice bridge against the
// local omlx models: TTS speaks a phrase into wav bytes, and those exact
// bytes come back from STT as a non-empty transcript. It skips cleanly
// unless PIP_AUDIO_LIVE=1 — the normal suite never runs it.
func TestLiveAudioRoundTrip(t *testing.T) {
	if os.Getenv("PIP_AUDIO_LIVE") != "1" {
		t.Skip("set PIP_AUDIO_LIVE=1 to run the opt-in live round-trip against the real local omlx models")
	}

	// Pin the frozen model names the bridge sends upstream (inherent to the
	// bridge code): a rename here must fail this test, not silently
	// exercise a different model through the real upstream.
	if sttModel != "parakeet-tdt-0.6b-v3" {
		t.Errorf("sttModel = %q, want the frozen parakeet-tdt-0.6b-v3", sttModel)
	}
	if ttsModel != "Qwen3-TTS-12Hz-0.6B-Base-8bit" {
		t.Errorf("ttsModel = %q, want the frozen Qwen3-TTS-12Hz-0.6B-Base-8bit", ttsModel)
	}

	sttURL := liveEnvOr("PIP_STT_URL", DefaultSTTURL)
	ttsURL := liveEnvOr("PIP_TTS_URL", DefaultTTSURL)

	// Build a real serve instance with the same wiring the stub tests use
	// (the voice bridges are independent of the prompt loop wiring) pointed
	// at the real upstreams, with cold-load-safe timeouts.
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   agent.StubProvider{},
		Resolver:   "stub",
		STTURL:     sttURL,
		STTTimeout: liveAudioTimeout,
		TTSURL:     ttsURL,
		TTSTimeout: liveAudioTimeout,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	// Serve over real HTTP so the handlers are exercised through the same
	// bridge code the CLI serves, including multipart upload parsing.
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	client := &http.Client{Timeout: liveAudioTimeout + time.Minute}

	// Stage 1 — TTS: POST /api/tts {"text": ...} must answer 200 audio/wav
	// with RIFF/WAVE magic and a non-empty body. A failure surfaces the
	// bridge's honest error envelope (status + body) verbatim.
	ttsBody, err := json.Marshal(map[string]string{"text": liveTTSText})
	if err != nil {
		t.Fatalf("marshal tts request: %v", err)
	}
	ttsStart := time.Now()
	ttsResp, err := client.Post(srv.URL+"/api/tts", "application/json", bytes.NewReader(ttsBody))
	if err != nil {
		t.Fatalf("POST /api/tts against %s: %v", ttsURL, err)
	}
	defer ttsResp.Body.Close()
	wav, err := io.ReadAll(ttsResp.Body)
	if err != nil {
		t.Fatalf("read /api/tts body: %v", err)
	}
	if ttsResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/tts: status = %d, want 200 (body: %s)", ttsResp.StatusCode, string(wav))
	}
	if ct := ttsResp.Header.Get("Content-Type"); ct != "audio/wav" {
		t.Fatalf("POST /api/tts: Content-Type = %q, want audio/wav", ct)
	}
	if len(wav) < 12 {
		t.Fatalf("POST /api/tts: body = %d bytes, want a non-empty wav", len(wav))
	}
	if string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		t.Fatalf("POST /api/tts: body carries no RIFF/WAVE magic (first bytes: %q)", wav[:12])
	}
	t.Logf("TTS round-trip: %d wav bytes from %s in %s", len(wav), ttsURL, time.Since(ttsStart).Round(time.Millisecond))

	// Stage 2 — STT: feed the exact TTS bytes as the multipart "file"
	// field of POST /api/stt. The transcript is asserted by honest shape
	// only — real model transcription is not deterministic across model
	// versions, so no exact-string comparison is made (see the file
	// comment). A failure surfaces the bridge's honest error envelope.
	var sttBody bytes.Buffer
	mw := multipart.NewWriter(&sttBody)
	fw, err := mw.CreateFormFile("file", "capture.wav")
	if err != nil {
		t.Fatalf("CreateFormFile: %v", err)
	}
	if _, err := fw.Write(wav); err != nil {
		t.Fatalf("write file part: %v", err)
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	sttStart := time.Now()
	sttResp, err := client.Post(srv.URL+"/api/stt", mw.FormDataContentType(), &sttBody)
	if err != nil {
		t.Fatalf("POST /api/stt against %s: %v", sttURL, err)
	}
	defer sttResp.Body.Close()
	sttRaw, err := io.ReadAll(sttResp.Body)
	if err != nil {
		t.Fatalf("read /api/stt body: %v", err)
	}
	if sttResp.StatusCode != http.StatusOK {
		t.Fatalf("POST /api/stt: status = %d, want 200 (body: %s)", sttResp.StatusCode, string(sttRaw))
	}
	var pr sttAPIResponse
	if err := json.Unmarshal(sttRaw, &pr); err != nil {
		t.Fatalf("POST /api/stt: response is not valid JSON: %v (body: %q)", err, string(sttRaw))
	}
	if !pr.OK {
		t.Fatalf("POST /api/stt: ok = false, want true (error: %q)", pr.Error)
	}
	if pr.ExitCode != 0 {
		t.Fatalf("POST /api/stt: exitCode = %d, want 0 (error: %q)", pr.ExitCode, pr.Error)
	}
	if strings.TrimSpace(pr.Text) == "" {
		t.Fatalf("POST /api/stt: text is empty, want a non-empty transcript (body: %s)", string(sttRaw))
	}
	t.Logf("STT round-trip: transcript %q from %s in %s", pr.Text, sttURL, time.Since(sttStart).Round(time.Millisecond))
}
