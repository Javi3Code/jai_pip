// Package serve implements the `pip serve` subcommand's HTTP bridge
// (PIP-07 T2, S1+S3): it serves the built web prompt shell (the -dist
// directory, web/dist by default) and exposes POST /api/prompt, through
// which the browser prompt shell reaches the existing provider-agnostic
// mini loop — the same wiring as `pip -prompt`: the declared connector plus
// the faust resolver with the guard gate (or the deterministic stub wiring
// for tests).
//
// The API contract (odd/tasks/pip-prompt-shell.md, frozen — do not diverge):
//
//	POST /api/prompt, Content-Type application/json, body {"prompt": "<text>"}
//	  success: {"ok": true, "response": "<text>", "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message>", "exitCode": <n>}
//	  empty/missing prompt or malformed JSON → exitCode 1, HTTP 400
//	  loop failure → the mini loop's honest error, with the exitCode field
//	  mirroring the mini loop's exit code (2 = loop/transport failure
//	  naming the component), served as HTTP 502 — the loop is the upstream
//	  component behind this endpoint. Never a silent fallback, never a fake
//	  success.
//
//	GET / and static assets serve the -dist directory; when the dist
//	directory or its index.html is absent, GET / returns HTTP 503 with an
//	honest message naming the missing build — no silent empty page, no
//	fallback HTML.
//
// The STT bridge (PIP-08 T2, S1+S3) adds one more route:
//
//	POST /api/stt, multipart form field "file" (wav bytes). The handler
//	forwards the capture to the configured STT upstream (the host's omlx
//	forwarder, -stt-url, default http://127.0.0.1:8082) at
//	/v1/audio/transcriptions with model parakeet-tdt-0.6b-v3:
//
//	  success: {"ok": true, "text": "<transcript>", "exitCode": 0}  (HTTP 200)
//	  failure: {"ok": false, "error": "<message naming the component>",
//	           "exitCode": <n>}
//
//	missing/empty file field or a non-wav body → exitCode 1, HTTP 400
//	upstream non-2xx, unreachable, timeout, or a body without a string
//	"text" → exitCode 2, HTTP 502. An empty transcript is a success with
//	"text": "" — the bridge stays honest: never a silent fallback, never
//	fake text.
//
// Only these routes are exposed; everything else is 404.
package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust"
)

// DefaultAddr is the default listen address: loopback only.
const DefaultAddr = "127.0.0.1:8798"

// DefaultSTTURL is the default STT upstream: the host's omlx audio runtime
// loopback forwarder (PIP-08 S3, stock local-audio-runtime).
const DefaultSTTURL = "http://127.0.0.1:8082"

// DefaultSTTTimeout bounds the upstream STT call so a hung STT server
// cannot pin the request.
const DefaultSTTTimeout = 60 * time.Second

// sttModel is the frozen transcription model of the host's omlx runtime
// (PIP-08 S3): parakeet-tdt-0.6b-v3, model_type audio_stt.
const sttModel = "parakeet-tdt-0.6b-v3"

// maxSTTUploadBytes bounds the accepted wav capture (and the forwarded
// multipart body): a browser capture is a few MB at most.
const maxSTTUploadBytes = 64 << 20

// Options configures the serve handler.
type Options struct {
	// Dist is the built web assets directory (web/dist by default).
	Dist string
	// Repo is the working repo the mini loop runs against.
	Repo string
	// Provider is the resolved declared provider connector the loop speaks
	// (the CLI resolves it through the provider registry before wiring).
	Provider agent.Provider
	// Resolver selects the contract resolver: "faust" (production wiring,
	// the default) or "stub" (tests/determinism).
	Resolver string
	// FaustBin is the jai_faust binary path for the faust resolver.
	FaustBin string
	// STTURL is the STT upstream base URL the /api/stt bridge forwards to
	// (the host's omlx forwarder; default http://127.0.0.1:8082).
	STTURL string
	// STTTimeout bounds the upstream STT call (default 60s).
	STTTimeout time.Duration
}

// Server is the pip serve HTTP handler.
type Server struct {
	opts  Options
	files http.Handler
}

// New builds the serve handler. It validates the wiring at construction
// time (the CLI turns a failure here into a usage error) instead of at
// request time.
func New(opts Options) (http.Handler, error) {
	if opts.Dist == "" {
		return nil, errors.New("serve: dist directory is required")
	}
	if opts.Repo == "" {
		return nil, errors.New("serve: repo is required")
	}
	if opts.Provider == nil {
		return nil, errors.New("serve: provider is required")
	}
	switch opts.Resolver {
	case "":
		opts.Resolver = "faust"
	case "faust", "stub":
	default:
		return nil, fmt.Errorf("serve: resolver must be faust or stub, got %q", opts.Resolver)
	}
	if opts.STTURL == "" {
		opts.STTURL = DefaultSTTURL
	}
	if opts.STTTimeout <= 0 {
		opts.STTTimeout = DefaultSTTTimeout
	}
	return &Server{opts: opts, files: http.FileServer(http.Dir(opts.Dist))}, nil
}

// ServeHTTP routes the exposed surfaces: POST /api/prompt runs the mini
// loop once, POST /api/stt bridges a wav capture to the STT upstream, and
// GET / and static assets serve the dist directory. Everything else is 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/prompt":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handlePrompt(w, r)
	case r.URL.Path == "/api/stt":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handleSTT(w, r)
	case strings.HasPrefix(r.URL.Path, "/api/"):
		http.NotFound(w, r)
	case r.Method != http.MethodGet && r.Method != http.MethodHead:
		http.NotFound(w, r)
	case r.URL.Path == "/" && !s.distReady():
		s.writeMissingBuild(w)
	default:
		s.files.ServeHTTP(w, r)
	}
}

// distReady reports whether the built web assets are present: the dist
// directory must contain index.html.
func (s *Server) distReady() bool {
	info, err := os.Stat(filepath.Join(s.opts.Dist, "index.html"))
	return err == nil && info.Mode().IsRegular()
}

// writeMissingBuild answers GET / with HTTP 503 and an honest message
// naming the missing build — no silent empty page, no fallback HTML.
func (s *Server) writeMissingBuild(w http.ResponseWriter) {
	missing := filepath.Join(s.opts.Dist, "index.html")
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusServiceUnavailable)
	fmt.Fprintf(w, "pip serve: web assets are not built: %s not found — build the web app first (web/dist)\n", missing)
}

// promptRequest is the frozen request body: {"prompt": "<text>"}.
type promptRequest struct {
	Prompt string `json:"prompt"`
}

// promptResponse is the frozen response shape: success
// {"ok": true, "response": "<text>", "exitCode": 0}, failure
// {"ok": false, "error": "<message>", "exitCode": <n>}. The omitempty tags
// keep each shape exact: a success carries no "error" key, a failure carries
// no "response" key.
type promptResponse struct {
	OK       bool   `json:"ok"`
	Response string `json:"response,omitempty"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exitCode"`
}

func writeJSON(w http.ResponseWriter, status int, body promptResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// sttResponse is the frozen STT response shape: success
// {"ok": true, "text": "<transcript>", "exitCode": 0}, failure
// {"ok": false, "error": "<message>", "exitCode": <n>}. The pointer Text
// keeps each shape exact: a success always carries "text" (even when the
// transcript is empty — an empty transcript is a success), a failure carries
// no "text" key; the omitempty tags keep the failure shape free of "text".
type sttResponse struct {
	OK       bool    `json:"ok"`
	Text     *string `json:"text,omitempty"`
	Error    string  `json:"error,omitempty"`
	ExitCode int     `json:"exitCode"`
}

func writeSTT(w http.ResponseWriter, status int, body sttResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeSTTFailure answers with the frozen failure shape: an honest error
// naming the failing component and the exit code (1 = bad request, 2 = STT
// upstream failure). Never a silent fallback, never fake text.
func writeSTTFailure(w http.ResponseWriter, status, exitCode int, msg string) {
	writeSTT(w, status, sttResponse{Error: msg, ExitCode: exitCode})
}

// handleSTT bridges one wav capture to the STT upstream (PIP-08 T2,
// S1+S3): it validates the multipart request (a non-empty "file" field
// carrying a RIFF/WAVE wav), forwards the capture to
// <stt-url>/v1/audio/transcriptions with model parakeet-tdt-0.6b-v3, and
// answers with the frozen JSON contract. The upstream call is bounded by
// the configured timeout so a hung STT server cannot pin the request.
func (s *Server) handleSTT(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxSTTUploadBytes); err != nil {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: malformed multipart form: "+err.Error())
		return
	}
	files := r.MultipartForm.File["file"]
	if len(files) == 0 || files[0].Size <= 0 {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: missing or empty file field (expected a wav capture)")
		return
	}
	fh, err := files[0].Open()
	if err != nil {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: cannot read the file field: "+err.Error())
		return
	}
	defer fh.Close()
	data, err := io.ReadAll(io.LimitReader(fh, maxSTTUploadBytes+1))
	if err != nil {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: cannot read the file field: "+err.Error())
		return
	}
	if len(data) > maxSTTUploadBytes {
		writeSTTFailure(w, http.StatusBadRequest, 1, fmt.Sprintf("stt request: capture exceeds the %d byte limit", maxSTTUploadBytes))
		return
	}
	if !isWav(data) {
		writeSTTFailure(w, http.StatusBadRequest, 1, "stt request: body is not a wav capture (RIFF/WAVE header missing)")
		return
	}

	// Forward the capture to the STT upstream as multipart: field "file"
	// (the wav bytes) and field "model" (the frozen transcription model).
	var fwd bytes.Buffer
	mw := multipart.NewWriter(&fwd)
	part, err := mw.CreateFormFile("file", "capture.wav")
	if err != nil {
		writeSTTFailure(w, http.StatusInternalServerError, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}
	if _, err := part.Write(data); err != nil {
		writeSTTFailure(w, http.StatusInternalServerError, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}
	if err := mw.WriteField("model", sttModel); err != nil {
		writeSTTFailure(w, http.StatusInternalServerError, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}
	if err := mw.Close(); err != nil {
		writeSTTFailure(w, http.StatusInternalServerError, 2, "stt: cannot build the upstream request: "+err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), s.opts.STTTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.opts.STTURL+"/v1/audio/transcriptions", &fwd)
	if err != nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx): %v", s.opts.STTURL, err))
		return
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		// Unreachable or timed out: name the component (the STT upstream
		// URL / omlx) honestly. Never a silent fallback, never fake text.
		if errors.Is(err, context.DeadlineExceeded) {
			writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) timed out after %s", s.opts.STTURL, s.opts.STTTimeout))
			return
		}
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) unreachable: %v", s.opts.STTURL, err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) returned HTTP %d", s.opts.STTURL, resp.StatusCode))
		return
	}
	var up struct {
		Text *string `json:"text"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&up); err != nil || up.Text == nil {
		writeSTTFailure(w, http.StatusBadGateway, 2, fmt.Sprintf("stt: upstream %s (omlx) returned a response without a string text field", s.opts.STTURL))
		return
	}
	writeSTT(w, http.StatusOK, sttResponse{OK: true, Text: up.Text, ExitCode: 0})
}

// isWav reports whether data carries the RIFF/WAVE magic: "RIFF" at offset
// 0 and "WAVE" at offset 8. The host has no ffmpeg/sox (PIP-08 S3), so the
// capture must be a wav the browser encoded itself.
func isWav(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WAVE"
}

// handlePrompt runs the mini loop once for the posted prompt and answers
// with the frozen JSON contract.
func (s *Server) handlePrompt(w http.ResponseWriter, r *http.Request) {
	var req promptRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, promptResponse{
			Error:    "prompt request: malformed JSON body: " + err.Error(),
			ExitCode: 1,
		})
		return
	}
	if req.Prompt == "" {
		writeJSON(w, http.StatusBadRequest, promptResponse{
			Error:    "prompt request: prompt is empty",
			ExitCode: 1,
		})
		return
	}
	rep, err := s.runLoop(r.Context(), req.Prompt)
	if err != nil {
		// Loop failure: serve the mini loop's honest error — it names the
		// failing component (faust, the guard, the transport, the repo) —
		// with the exitCode field mirroring the mini loop's exit code (2 =
		// loop/transport failure). HTTP 502 because the loop is the upstream
		// component behind this endpoint. Never a silent fallback, never a
		// fake success.
		writeJSON(w, http.StatusBadGateway, promptResponse{
			Error:    err.Error(),
			ExitCode: 2,
		})
		return
	}
	writeJSON(w, http.StatusOK, promptResponse{
		OK:       true,
		Response: rep.Render(),
		ExitCode: 0,
	})
}

// runLoop runs the mini loop once with the prompt, through the same code
// path as `pip -prompt`: the declared connector fills the Provider seam;
// the faust wiring resolves the contract through jai_faust and gates every
// command line through the guard gate, the stub wiring keeps the
// deterministic stub resolver for tests.
func (s *Server) runLoop(ctx context.Context, prompt string) (agent.Report, error) {
	switch s.opts.Resolver {
	case "stub":
		return agent.Run(ctx, prompt, s.opts.Repo, s.opts.Provider, agent.StubResolver{})
	default: // "faust": production wiring
		client := &faust.Client{Bin: s.opts.FaustBin}
		guarded := agent.GatedExecutor{
			Guard: agent.FaustGuard{Client: client, Dir: s.opts.Repo},
			Inner: agent.ShellExecutor{Dir: s.opts.Repo},
		}
		return agent.RunGated(ctx, prompt, s.opts.Repo, s.opts.Provider, agent.FaustResolver{Client: client}, guarded)
	}
}
