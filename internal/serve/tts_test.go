package serve

// Tests for the `pip serve` TTS bridge: POST /api/tts
// accepts JSON {"text": "..."} and forwards it to the configured TTS
// upstream (the host's omlx forwarder, default http://127.0.0.1:8082) at
// /v1/audio/speech with model Qwen3-TTS-12Hz-0.6B-Base-8bit, answering with
// the frozen contract: HTTP 200 audio/wav bytes on success, honest
// {"ok": false, "error": ..., "exitCode": n} JSON on failure. The tests
// drive the handler with net/http/httptest and a fake TTS server — no real
// omlx, network or machine state is touched.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// ttsAPIResponse decodes the frozen TTS failure contract's JSON shape:
// {"ok": false, "error": "<message>", "exitCode": <n>}.
type ttsAPIResponse struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error"`
	ExitCode int    `json:"exitCode"`
}

func decodeTTS(t *testing.T, rec *httptest.ResponseRecorder) ttsAPIResponse {
	t.Helper()
	var pr ttsAPIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	return pr
}

// postTTS posts a JSON /api/tts request carrying the given text.
func postTTS(t *testing.T, h http.Handler, text string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/tts", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// newTTSHandler builds a stub-wiring handler pointed at the given TTS
// upstream URL (the TTS bridge is independent of the prompt loop wiring).
func newTTSHandler(t *testing.T, ttsURL string, timeout time.Duration) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"ok"}},
		Resolver:   "stub",
		TTSURL:     ttsURL,
		TTSTimeout: timeout,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

// fakeTTSServer starts a fake omlx TTS upstream. The handler verifies the
// forwarded request (path, JSON body: model, input, voice) and answers with
// the given status and body bytes. It records the forwarded requests and
// their decoded input texts for assertions.
func fakeTTSServer(t *testing.T, status int, respBody []byte) (*httptest.Server, *[]*http.Request, *[]string) {
	t.Helper()
	var seen []*http.Request
	var inputs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		if r.URL.Path != "/v1/audio/speech" {
			t.Errorf("upstream path = %q, want /v1/audio/speech", r.URL.Path)
		}
		var fwd struct {
			Model string `json:"model"`
			Input string `json:"input"`
			Voice string `json:"voice"`
		}
		if err := json.NewDecoder(r.Body).Decode(&fwd); err != nil {
			t.Errorf("upstream request is not valid JSON: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if fwd.Model != "Qwen3-TTS-12Hz-0.6B-Base-8bit" {
			t.Errorf("upstream model = %q, want Qwen3-TTS-12Hz-0.6B-Base-8bit", fwd.Model)
		}
		if fwd.Voice != "default" {
			t.Errorf("upstream voice = %q, want default", fwd.Voice)
		}
		if fwd.Input == "" {
			t.Errorf("upstream input is empty")
		}
		inputs = append(inputs, fwd.Input)
		w.Header().Set("Content-Type", "audio/wav")
		w.WriteHeader(status)
		_, _ = w.Write(respBody)
	}))
	t.Cleanup(srv.Close)
	return srv, &seen, &inputs
}

// TestTTSHappyPath pins the happy path at the HTTP level: the posted
// text is forwarded to the TTS upstream and the wav bytes come back as
// HTTP 200 with Content-Type audio/wav. The fake upstream also verifies the
// forwarded request shape (path, model, input, voice).
func TestTTSHappyPath(t *testing.T) {
	wav := testWav()
	srv, seen, inputs := fakeTTSServer(t, http.StatusOK, wav)
	h := newTTSHandler(t, srv.URL, 0)
	rec := postTTS(t, h, "hola mundo")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "audio/wav" {
		t.Errorf("Content-Type = %q, want audio/wav", ct)
	}
	if !bytes.Equal(rec.Body.Bytes(), wav) {
		t.Errorf("body = %d bytes, want the upstream wav bytes (%d bytes)", rec.Body.Len(), len(wav))
	}
	if len(*seen) != 1 {
		t.Fatalf("upstream calls = %d, want 1", len(*seen))
	}
	// The forwarded input is the posted text.
	if len(*inputs) != 1 || (*inputs)[0] != "hola mundo" {
		t.Errorf("forwarded inputs = %v, want [\"hola mundo\"]", *inputs)
	}
}

// TestTTSEmptyTextRejected pins the 400 contract: empty or missing text
// fails with {"ok": false, "error": "...", "exitCode": 1} and HTTP 400 —
// and the TTS upstream is never called.
func TestTTSEmptyTextRejected(t *testing.T) {
	srv, seen, _ := fakeTTSServer(t, http.StatusOK, testWav())
	h := newTTSHandler(t, srv.URL, 0)
	cases := []struct {
		name string
		body string
	}{
		{"empty text", `{"text":""}`},
		{"missing text", `{}`},
		{"malformed JSON", `not json at all`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/tts", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
			pr := decodeTTS(t, rec)
			if pr.OK {
				t.Errorf("ok = true, want false")
			}
			if pr.ExitCode != 1 {
				t.Errorf("exitCode = %d, want 1", pr.ExitCode)
			}
			if pr.Error == "" {
				t.Errorf("error message is empty")
			}
		})
	}
	// Rejected input never reaches the TTS upstream.
	if len(*seen) != 0 {
		t.Errorf("the TTS upstream was called despite rejected input; calls = %d", len(*seen))
	}
}

// TestTTSUpstreamFailureHonestError pins the failure contract: an upstream
// non-2xx is served as {"ok": false, "error": "<message naming the TTS
// upstream>", "exitCode": 2} with HTTP 502 — never a silent fallback, never
// fake audio.
func TestTTSUpstreamFailureHonestError(t *testing.T) {
	srv, _, _ := fakeTTSServer(t, http.StatusInternalServerError, []byte(`{"error":"boom"}`))
	h := newTTSHandler(t, srv.URL, 0)
	rec := postTTS(t, h, "hola")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeTTS(t, rec)
	if pr.OK {
		t.Errorf("ok = true, want false")
	}
	if pr.ExitCode != 2 {
		t.Errorf("exitCode = %d, want 2", pr.ExitCode)
	}
	if !strings.Contains(pr.Error, srv.URL) {
		t.Errorf("error does not name the TTS upstream URL %q:\n%s", srv.URL, pr.Error)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

// TestTTSEmptyUpstreamBody pins the honesty contract: an upstream 2xx with
// an empty body is a failure (never fake audio) — HTTP 502, exitCode 2,
// naming the TTS upstream.
func TestTTSEmptyUpstreamBody(t *testing.T) {
	srv, _, _ := fakeTTSServer(t, http.StatusOK, []byte{})
	h := newTTSHandler(t, srv.URL, 0)
	rec := postTTS(t, h, "hola")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeTTS(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, srv.URL) {
		t.Errorf("error does not name the TTS upstream URL %q:\n%s", srv.URL, pr.Error)
	}
}

// TestTTSUpstreamUnreachable pins the failure contract for a dead TTS
// upstream: the request fails honestly with HTTP 502, exitCode 2, and an
// error naming the TTS upstream URL — never a silent fallback.
func TestTTSUpstreamUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := srv.URL
	srv.Close() // nothing listens there anymore
	h := newTTSHandler(t, deadURL, 0)
	rec := postTTS(t, h, "hola")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeTTS(t, rec)
	if pr.OK {
		t.Errorf("ok = true, want false")
	}
	if pr.ExitCode != 2 {
		t.Errorf("exitCode = %d, want 2", pr.ExitCode)
	}
	if !strings.Contains(pr.Error, deadURL) {
		t.Errorf("error does not name the TTS upstream URL %q:\n%s", deadURL, pr.Error)
	}
}

// TestTTSTimeout pins the bound on the upstream call: a hung TTS server
// cannot pin the request — the call is bounded by the configured timeout
// and the failure names the component (the TTS upstream URL / omlx) and the
// timeout condition.
func TestTTSTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	h := newTTSHandler(t, srv.URL, 50*time.Millisecond)
	rec := postTTS(t, h, "hola")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeTTS(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, srv.URL) {
		t.Errorf("error does not name the TTS upstream URL %q:\n%s", srv.URL, pr.Error)
	}
	if !strings.Contains(strings.ToLower(pr.Error), "timed out") {
		t.Errorf("error does not name the timeout condition:\n%s", pr.Error)
	}
	if !strings.Contains(pr.Error, "50ms") {
		t.Errorf("error does not name the configured timeout duration (50ms):\n%s", pr.Error)
	}
}

// TestTTSUpstreamBodyTooLarge pins the body cap: an upstream body beyond
// the bound fails honestly with HTTP 502, exitCode 2 — never a truncated
// wav served as success.
func TestTTSUpstreamBodyTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/wav")
		w.WriteHeader(http.StatusOK)
		// Stream maxTTSBodyBytes+1 bytes without buffering them all.
		chunk := make([]byte, 1<<20)
		for written := 0; written <= maxTTSBodyBytes; written += len(chunk) {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	t.Cleanup(srv.Close)
	h := newTTSHandler(t, srv.URL, 0)
	rec := postTTS(t, h, "hola")
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeTTS(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, srv.URL) {
		t.Errorf("error does not name the TTS upstream URL %q:\n%s", srv.URL, pr.Error)
	}
}

// TestTTSTRouteSurface pins the route surface: POST /api/tts is the exposed
// TTS route; other methods on it and unknown /api paths stay 404 (the
// existing route surface is untouched).
func TestTTSTRouteSurface(t *testing.T) {
	h := newTTSHandler(t, "http://127.0.0.1:1", 0)
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/tts"},
		{http.MethodPut, "/api/tts"},
		{http.MethodDelete, "/api/tts"},
		{http.MethodPost, "/api/tts/extra"},
		{http.MethodPost, "/api/other"},
	}
	for _, tc := range cases {
		rec := get(t, h, tc.method, tc.path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404 (body: %s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// TestTTSDefaultUpstream pins the default TTS upstream: an empty TTSURL
// option resolves to the host's omlx forwarder default, and the exported
// default constant is the frozen contract value.
func TestTTSDefaultUpstream(t *testing.T) {
	if DefaultTTSURL != "http://127.0.0.1:8082" {
		t.Errorf("DefaultTTSURL = %q, want http://127.0.0.1:8082", DefaultTTSURL)
	}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
		// TTSURL intentionally empty: the default applies.
	})
	if err != nil {
		t.Fatalf("New with the default TTS URL: %v", err)
	}
	s := h.(*Server)
	if s.opts.TTSURL != DefaultTTSURL {
		t.Errorf("resolved TTSURL = %q, want %q", s.opts.TTSURL, DefaultTTSURL)
	}
	if s.opts.TTSTimeout != DefaultTTSTimeout {
		t.Errorf("resolved TTSTimeout = %s, want %s", s.opts.TTSTimeout, DefaultTTSTimeout)
	}
}

// TestTTSDefaultTimeout pins the generous default bound for cold local
// model loads/swaps: the exported constant is 5 minutes (observed warm TTS
// is ~11.3s; the first call after a cold local TTS load failed at the
// previous 60s bound with the load window running past 60s), and an
// unset/empty TTSTimeout option resolves to it.
func TestTTSDefaultTimeout(t *testing.T) {
	if DefaultTTSTimeout != 5*time.Minute {
		t.Errorf("DefaultTTSTimeout = %s, want 5m0s", DefaultTTSTimeout)
	}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
		// TTSTimeout intentionally zero: the default applies.
	})
	if err != nil {
		t.Fatalf("New with the default TTS timeout: %v", err)
	}
	s := h.(*Server)
	if s.opts.TTSTimeout != DefaultTTSTimeout {
		t.Errorf("resolved TTSTimeout = %s, want %s", s.opts.TTSTimeout, DefaultTTSTimeout)
	}
}
