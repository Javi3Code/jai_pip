package serve

// Tests for the `pip serve` STT bridge: POST /api/stt
// accepts a multipart wav capture and forwards it to the configured STT
// upstream (the host's omlx forwarder, default http://127.0.0.1:8082) at
// /v1/audio/transcriptions with model parakeet-tdt-0.6b-v3, answering with
// the frozen JSON contract. The tests drive the handler with
// net/http/httptest and a fake STT server — no real omlx, network or machine
// state is touched.

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// testWav builds a minimal byte slice carrying the RIFF/WAVE magic:
// "RIFF" at offset 0 and "WAVE" at offset 8. The bridge only checks the
// magic; the payload shape is the browser encoder's contract.
func testWav() []byte {
	return []byte("RIFF\x24\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00\x80\x3e\x00\x00\x80\x3e\x00\x00\x01\x00\x10\x00data\x00\x00\x00\x00")
}

// sttAPIResponse decodes the frozen STT contract's JSON shape:
// success {"ok": true, "text": "<transcript>", "exitCode": 0}, failure
// {"ok": false, "error": "<message>", "exitCode": <n>}.
type sttAPIResponse struct {
	OK       bool   `json:"ok"`
	Text     string `json:"text"`
	Error    string `json:"error"`
	ExitCode int    `json:"exitCode"`
}

func decodeSTT(t *testing.T, rec *httptest.ResponseRecorder) sttAPIResponse {
	t.Helper()
	var pr sttAPIResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	return pr
}

// postSTTFile posts a multipart /api/stt request carrying one file field.
// withFile=false omits the file field entirely (the missing-file case).
func postSTTFile(t *testing.T, h http.Handler, filename string, data []byte, withFile bool) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if withFile {
		fw, err := mw.CreateFormFile("file", filename)
		if err != nil {
			t.Fatalf("CreateFormFile: %v", err)
		}
		if _, err := fw.Write(data); err != nil {
			t.Fatalf("write file part: %v", err)
		}
	}
	if err := mw.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/stt", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// newSTTTestHandler builds a stub-wiring handler pointed at the given STT
// upstream URL (the STT bridge is independent of the prompt loop wiring).
func newSTTTestHandler(t *testing.T, sttURL string, timeout time.Duration) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"ok"}},
		Resolver:   "stub",
		STTURL:     sttURL,
		STTTimeout: timeout,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

// fakeSTTServer starts a fake omlx STT upstream. The handler verifies the
// forwarded request (path, multipart fields) and answers with the given
// status and JSON body. It records the forwarded requests for assertions.
func fakeSTTServer(t *testing.T, status int, respBody string) (*httptest.Server, *[]*http.Request) {
	t.Helper()
	var seen []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		if r.URL.Path != "/v1/audio/transcriptions" {
			t.Errorf("upstream path = %q, want /v1/audio/transcriptions", r.URL.Path)
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			t.Errorf("upstream request is not a valid multipart form: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if got := r.MultipartForm.Value["model"]; len(got) != 1 || got[0] != "parakeet-tdt-0.6b-v3" {
			t.Errorf("upstream model field = %v, want [parakeet-tdt-0.6b-v3]", got)
		}
		files := r.MultipartForm.File["file"]
		if len(files) != 1 {
			t.Errorf("upstream file field count = %d, want 1", len(files))
		} else if files[0].Filename != "capture.wav" {
			t.Errorf("upstream file filename = %q, want capture.wav", files[0].Filename)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, respBody)
	}))
	t.Cleanup(srv.Close)
	return srv, &seen
}

// TestSTTHappyPath pins the happy path at the HTTP level: a wav
// capture is forwarded to the STT upstream and the transcript comes back as
// {"ok": true, "text": ..., "exitCode": 0} with HTTP 200. The fake upstream
// also verifies the forwarded request shape (path, model, file field).
func TestSTTHappyPath(t *testing.T) {
	srv, seen := fakeSTTServer(t, http.StatusOK, `{"text":"hello from the mic","language":"en","duration":1.0}`)
	h := newSTTTestHandler(t, srv.URL, 0)
	rec := postSTTFile(t, h, "capture.wav", testWav(), true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	pr := decodeSTT(t, rec)
	if !pr.OK {
		t.Errorf("ok = false, want true (error: %q)", pr.Error)
	}
	if pr.ExitCode != 0 {
		t.Errorf("exitCode = %d, want 0", pr.ExitCode)
	}
	if pr.Text != "hello from the mic" {
		t.Errorf("text = %q, want %q", pr.Text, "hello from the mic")
	}
	if len(*seen) != 1 {
		t.Fatalf("upstream calls = %d, want 1", len(*seen))
	}
}

// TestSTTEmptyTranscriptIsSuccess pins the honesty contract: an empty
// transcript from the upstream is a success with "text": "" — the shell
// decides what an empty capture means, the bridge stays honest.
func TestSTTEmptyTranscriptIsSuccess(t *testing.T) {
	srv, _ := fakeSTTServer(t, http.StatusOK, `{"text":"","language":null,"duration":1.0}`)
	h := newSTTTestHandler(t, srv.URL, 0)
	rec := postSTTFile(t, h, "capture.wav", testWav(), true)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeSTT(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if pr.Text != "" {
		t.Errorf("text = %q, want empty", pr.Text)
	}
	// The success shape must carry the text key even when empty.
	if !strings.Contains(rec.Body.String(), `"text":""`) {
		t.Errorf("success body does not carry \"text\":\"\":\n%s", rec.Body.String())
	}
}

// TestSTTUpstreamFailureHonestError pins the failure contract: an upstream
// non-2xx is served as {"ok": false, "error": "<message naming the STT
// upstream>", "exitCode": 2} with HTTP 502 — never a silent fallback, never
// fake text.
func TestSTTUpstreamFailureHonestError(t *testing.T) {
	t.Run("upstream 5xx", func(t *testing.T) {
		srv, _ := fakeSTTServer(t, http.StatusInternalServerError, `{"error":"boom"}`)
		h := newSTTTestHandler(t, srv.URL, 0)
		rec := postSTTFile(t, h, "capture.wav", testWav(), true)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodeSTT(t, rec)
		if pr.OK {
			t.Errorf("ok = true, want false")
		}
		if pr.ExitCode != 2 {
			t.Errorf("exitCode = %d, want 2", pr.ExitCode)
		}
		if !strings.Contains(pr.Error, srv.URL) {
			t.Errorf("error does not name the STT upstream URL %q:\n%s", srv.URL, pr.Error)
		}
	})

	t.Run("upstream 2xx without a string text field", func(t *testing.T) {
		srv, _ := fakeSTTServer(t, http.StatusOK, `{"language":"en","duration":1.0}`)
		h := newSTTTestHandler(t, srv.URL, 0)
		rec := postSTTFile(t, h, "capture.wav", testWav(), true)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodeSTT(t, rec)
		if pr.OK || pr.ExitCode != 2 {
			t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
		}
		if !strings.Contains(pr.Error, srv.URL) {
			t.Errorf("error does not name the STT upstream URL %q:\n%s", srv.URL, pr.Error)
		}
	})

	t.Run("upstream 2xx with non-JSON body", func(t *testing.T) {
		srv, _ := fakeSTTServer(t, http.StatusOK, `not json at all`)
		h := newSTTTestHandler(t, srv.URL, 0)
		rec := postSTTFile(t, h, "capture.wav", testWav(), true)
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodeSTT(t, rec)
		if pr.OK || pr.ExitCode != 2 {
			t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
		}
	})
}

// TestSTTUpstreamUnreachable pins the failure contract for a dead STT
// upstream: the request fails honestly with HTTP 502, exitCode 2, and an
// error naming the STT upstream URL — never a silent fallback.
func TestSTTUpstreamUnreachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := srv.URL
	srv.Close() // nothing listens there anymore
	h := newSTTTestHandler(t, deadURL, 0)
	rec := postSTTFile(t, h, "capture.wav", testWav(), true)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeSTT(t, rec)
	if pr.OK {
		t.Errorf("ok = true, want false")
	}
	if pr.ExitCode != 2 {
		t.Errorf("exitCode = %d, want 2", pr.ExitCode)
	}
	if !strings.Contains(pr.Error, deadURL) {
		t.Errorf("error does not name the STT upstream URL %q:\n%s", deadURL, pr.Error)
	}
}

// TestSTTTimeout pins the bound on the upstream call: a hung STT server
// cannot pin the request — the call is bounded by the configured timeout
// and the failure names the component (the STT upstream URL / omlx).
func TestSTTTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(2 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	h := newSTTTestHandler(t, srv.URL, 50*time.Millisecond)
	rec := postSTTFile(t, h, "capture.wav", testWav(), true)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodeSTT(t, rec)
	if pr.OK || pr.ExitCode != 2 {
		t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Error, srv.URL) {
		t.Errorf("error does not name the STT upstream URL %q:\n%s", srv.URL, pr.Error)
	}
	if !strings.Contains(strings.ToLower(pr.Error), "timed out") {
		t.Errorf("error does not name the timeout condition:\n%s", pr.Error)
	}
	if !strings.Contains(pr.Error, "50ms") {
		t.Errorf("error does not name the configured timeout duration (50ms):\n%s", pr.Error)
	}
}

// TestSTTRejectedRequests pins the 400 contract: a missing or empty file
// field, or a body that is not a wav (no RIFF/WAVE magic), fails with
// {"ok": false, "error": "...", "exitCode": 1} and HTTP 400 — and the STT
// upstream is never called.
func TestSTTRejectedRequests(t *testing.T) {
	srv, seen := fakeSTTServer(t, http.StatusOK, `{"text":"should never happen"}`)
	h := newSTTTestHandler(t, srv.URL, 0)
	cases := []struct {
		name     string
		filename string
		data     []byte
		withFile bool
	}{
		{"missing file field", "", nil, false},
		{"empty file field", "capture.wav", []byte{}, true},
		{"non-wav bytes", "capture.wav", []byte("this is not a wav capture"), true},
		{"truncated RIFF header", "capture.wav", []byte("RIFF"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postSTTFile(t, h, tc.filename, tc.data, tc.withFile)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
			pr := decodeSTT(t, rec)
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
	// Rejected input never reaches the STT upstream.
	if len(*seen) != 0 {
		t.Errorf("the STT upstream was called despite rejected input; calls = %d", len(*seen))
	}
}

// TestSTTRouteSurface pins the route surface: POST /api/stt is the exposed
// STT route; other methods on it and unknown /api paths stay 404 (the
// existing route surface is untouched).
func TestSTTRouteSurface(t *testing.T) {
	h := newSTTTestHandler(t, "http://127.0.0.1:1", 0)
	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/stt"},
		{http.MethodPut, "/api/stt"},
		{http.MethodDelete, "/api/stt"},
		{http.MethodPost, "/api/stt/extra"},
		{http.MethodPost, "/api/other"},
	}
	for _, tc := range cases {
		rec := get(t, h, tc.method, tc.path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404 (body: %s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// TestSTTDefaultUpstream pins the default STT upstream: an empty STTURL
// option resolves to the host's omlx forwarder default, and the exported
// default constant is the frozen contract value.
func TestSTTDefaultUpstream(t *testing.T) {
	if DefaultSTTURL != "http://127.0.0.1:8082" {
		t.Errorf("DefaultSTTURL = %q, want http://127.0.0.1:8082", DefaultSTTURL)
	}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
		// STTURL intentionally empty: the default applies.
	})
	if err != nil {
		t.Fatalf("New with the default STT URL: %v", err)
	}
	s := h.(*Server)
	if s.opts.STTURL != DefaultSTTURL {
		t.Errorf("resolved STTURL = %q, want %q", s.opts.STTURL, DefaultSTTURL)
	}
}

// TestSTTDefaultTimeout pins the generous default bound for cold local
// model loads: the exported constant is 3 minutes (observed warm STT
// through the bridge is ~31s; the cold parakeet-tdt-0.6b-v3 load can
// exceed a minute), and an unset/empty STTTimeout option resolves to it.
func TestSTTDefaultTimeout(t *testing.T) {
	if DefaultSTTTimeout != 3*time.Minute {
		t.Errorf("DefaultSTTTimeout = %s, want 3m0s", DefaultSTTTimeout)
	}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
		// STTTimeout intentionally zero: the default applies.
	})
	if err != nil {
		t.Fatalf("New with the default STT timeout: %v", err)
	}
	s := h.(*Server)
	if s.opts.STTTimeout != DefaultSTTTimeout {
		t.Errorf("resolved STTTimeout = %s, want %s", s.opts.STTTimeout, DefaultSTTTimeout)
	}
}
