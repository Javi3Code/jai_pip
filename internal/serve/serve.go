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
// Only these two routes are exposed; everything else is 404.
package serve

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust"
)

// DefaultAddr is the default listen address: loopback only.
const DefaultAddr = "127.0.0.1:8798"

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
	return &Server{opts: opts, files: http.FileServer(http.Dir(opts.Dist))}, nil
}

// ServeHTTP routes the two exposed surfaces: POST /api/prompt runs the mini
// loop once; GET / and static assets serve the dist directory. Everything
// else is 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/api/prompt":
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		s.handlePrompt(w, r)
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
