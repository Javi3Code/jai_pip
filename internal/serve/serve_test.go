package serve

// Tests for the `pip serve` bridge: the HTTP handler
// serves the built web/dist assets and POST /api/prompt, through which the
// browser prompt shell reaches the existing mini loop. The tests drive the
// handler with net/http/httptest, a stub provider and the shared fake jai_faust
// harness (internal/faust/testdata/fake_faust.sh) — no real binary, network
// or machine state is touched.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

const fixtureRepo = "../../internal/agent/testdata/fixture-repo"

// apiResponse decodes the frozen API contract's JSON shape:
// success {"ok": true, "response": "<text>", "session": "<id>", "exitCode": 0} (the "session" field is additive — the run's session id), failure
// {"ok": false, "error": "<message>", "exitCode": <n>}.
type apiResponse struct {
	OK       bool   `json:"ok"`
	Response string `json:"response"`
	Session  string `json:"session"`
	Error    string `json:"error"`
	ExitCode int    `json:"exitCode"`
}

func postPrompt(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/prompt", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func get(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodePrompt(t *testing.T, rec *httptest.ResponseRecorder) apiResponse {
	t.Helper()
	var pr apiResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	return pr
}

// newTestHandler builds a handler for the stub wiring (deterministic
// conversation stand-in + stub resolver) against the fixture repo. The
// stand-in answers the prompt echoed back (the conversational turn's
// answer), so the served response carries the owner's prompt.
func newTestHandler(t *testing.T, dist string) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:     dist,
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"stub: {{prompt}}"}},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

// TestPromptHappyPathStubWiring pins the happy path at the HTTP level:
// a typed prompt reaches the conversational turn (stub wiring) and the
// model's answer comes back as {"ok": true, "response": ..., "exitCode":
// 0} with HTTP 200 — the response string is the answer, never the
// deterministic report.
func TestPromptHappyPathStubWiring(t *testing.T) {
	h := newTestHandler(t, t.TempDir())
	rec := postPrompt(t, h, `{"prompt":"add a greeting"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	pr := decodePrompt(t, rec)
	if !pr.OK {
		t.Errorf("ok = false, want true (error: %q)", pr.Error)
	}
	if pr.ExitCode != 0 {
		t.Errorf("exitCode = %d, want 0", pr.ExitCode)
	}
	if pr.Response != "stub: add a greeting" {
		t.Errorf("response = %q, want the model's answer %q (not the deterministic report)", pr.Response, "stub: add a greeting")
	}
}

// TestPromptHappyPathFaustWiringWithFakeFaust pins the production wiring
// at the HTTP level: the conversational turn through the faust resolver —
// the contract resolves through `show`, the model proposes a command, the
// command line passes the guard gate (`guard --stage pre-tool` is
// recorded) and runs through the gated executor, the honest observation
// rides back to the model, and the answer comes back as the response.
func TestPromptHappyPathFaustWiringWithFakeFaust(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0") // explicit opt-out: the proposed command runs through the local shell
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","purpose":"fixture","commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	p := &serveConversationProvider{replies: []string{
		"PROPOSE CMD: echo hello-from-fixture",
		"The command said hello-from-fixture; all good.",
	}}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "faust",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if !pr.OK || pr.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
	}
	if !strings.Contains(pr.Response, "hello-from-fixture") {
		t.Errorf("response does not carry the model's answer naming the command output:\n%s", pr.Response)
	}
	// The guard gate really ran: the fake faust recorded the verdict call.
	calls := f.Calls(t)
	found := false
	for _, c := range calls {
		if strings.Contains(c, "guard --stage pre-tool") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("the guard gate never ran; faust calls:\n%s", strings.Join(calls, "\n"))
	}
	// The command really ran through the gated seam and its observation
	// rode back to the model: the second conversation carries the honest
	// observation of the executed proposal.
	if len(p.conversations) != 2 || len(p.conversations[1]) != 3 {
		t.Fatalf("conversations = %+v, want the proposal then the observation fed back", p.conversations)
	}
	obs := p.conversations[1][2]
	if obs.Role != "observation" || !strings.Contains(obs.Text, "hello-from-fixture") {
		t.Errorf("observation does not carry the gated command output:\n%+v", obs)
	}
}

// TestPromptRejectedRequests pins the 400 contract: empty prompt, missing
// prompt field, malformed JSON and non-object JSON all fail with
// {"ok": false, "error": "<message>", "exitCode": 1} and HTTP 400 — and the
// loop never runs (the fake faust is never invoked).
func TestPromptRejectedRequests(t *testing.T) {
	f, _ := fausttest.New(t)
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "faust",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	cases := []struct {
		name string
		body string
	}{
		{"empty prompt", `{"prompt":""}`},
		{"missing prompt field", `{}`},
		{"malformed JSON", `{"prompt":`},
		{"non-object JSON", `"hello"`},
		{"null body", `null`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postPrompt(t, h, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
			pr := decodePrompt(t, rec)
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
	// Rejected input never reaches the loop: the fake faust was never called.
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("the loop ran despite rejected input; faust calls:\n%s", strings.Join(calls, "\n"))
	}
}

// TestPromptLoopFailureHonestError pins the failure contract: a loop failure
// is served honestly — the loop's error naming the component and the loop's
// exit code (2) in the exitCode field. Never a silent fallback, never a fake
// success. Three components are exercised: the faust contract resolution,
// an unrunnable faust binary, and the repo the loop cannot resolve.
func TestPromptLoopFailureHonestError(t *testing.T) {
	t.Run("faust contract resolution fails", func(t *testing.T) {
		f, _ := fausttest.New(t)
		f.Set(t, "show", fausttest.EnvDoc("show", false, `null`, 2), 2)
		h, err := New(Options{
			Dist:     t.TempDir(),
			Repo:     fixtureRepo,
			Provider: &serveConversationProvider{replies: []string{"ok"}},
			Resolver: "faust",
			FaustBin: f.Bin(),
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p"}`)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodePrompt(t, rec)
		if pr.OK {
			t.Errorf("ok = true, want false")
		}
		if pr.ExitCode != 2 {
			t.Errorf("exitCode = %d, want 2 (the mini loop's failure exit code)", pr.ExitCode)
		}
		if !strings.Contains(pr.Error, "faust") {
			t.Errorf("error does not name the faust component:\n%s", pr.Error)
		}
	})

	t.Run("faust binary cannot run", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "no-such-jai_faust")
		h, err := New(Options{
			Dist:     t.TempDir(),
			Repo:     fixtureRepo,
			Provider: &serveConversationProvider{replies: []string{"ok"}},
			Resolver: "faust",
			FaustBin: missing,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p"}`)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodePrompt(t, rec)
		if pr.OK || pr.ExitCode != 2 {
			t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
		}
		if !strings.Contains(pr.Error, "jai_faust") || !strings.Contains(pr.Error, missing) {
			t.Errorf("error does not name the faust binary condition %q:\n%s", missing, pr.Error)
		}
	})

	t.Run("repo cannot be resolved", func(t *testing.T) {
		h, err := New(Options{
			Dist:     t.TempDir(),
			Repo:     filepath.Join(t.TempDir(), "does-not-exist"),
			Provider: &serveConversationProvider{replies: []string{"ok"}},
			Resolver: "stub",
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p"}`)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
		}
		pr := decodePrompt(t, rec)
		if pr.OK || pr.ExitCode != 2 {
			t.Errorf("ok = %v, exitCode = %d, want false/2 (error: %q)", pr.OK, pr.ExitCode, pr.Error)
		}
		if !strings.Contains(pr.Error, "repo") {
			t.Errorf("error does not name the repo component:\n%s", pr.Error)
		}
	})
}

// TestMissingDistReturns503 pins the honest-build contract: when the dist
// directory or its index.html is absent, GET / returns HTTP 503 with a
// message naming the missing build — no silent empty page, no fallback HTML.
func TestMissingDistReturns503(t *testing.T) {
	t.Run("dist directory absent", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "no-dist")
		h := newTestHandler(t, missing)
		rec := get(t, h, http.MethodGet, "/")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503 (body: %s)", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if !strings.Contains(body, missing) {
			t.Errorf("message does not name the missing dist %q:\n%s", missing, body)
		}
		if strings.Contains(body, "<html") {
			t.Errorf("served fallback HTML instead of an honest message:\n%s", body)
		}
	})

	t.Run("index.html absent", func(t *testing.T) {
		h := newTestHandler(t, t.TempDir()) // fresh empty dir: no index.html
		rec := get(t, h, http.MethodGet, "/")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503 (body: %s)", rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "index.html") {
			t.Errorf("message does not name the missing index.html:\n%s", rec.Body.String())
		}
	})
}

// TestStaticAssetsServed pins the dist serving: with a built dist, GET /
// serves index.html and static assets are served from the dist directory.
func TestStaticAssetsServed(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html>PIP prompt shell</html>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dist, "assets"), 0o755); err != nil {
		t.Fatalf("mkdir assets: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dist, "assets", "app.js"), []byte("console.log(1)"), 0o644); err != nil {
		t.Fatalf("write app.js: %v", err)
	}
	h := newTestHandler(t, dist)

	rec := get(t, h, http.MethodGet, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "PIP prompt shell") {
		t.Errorf("GET / does not serve index.html:\n%s", rec.Body.String())
	}

	rec = get(t, h, http.MethodGet, "/assets/app.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/app.js status = %d, want 200", rec.Code)
	}
	if rec.Body.String() != "console.log(1)" {
		t.Errorf("GET /assets/app.js body = %q, want the asset content", rec.Body.String())
	}
}

// TestUnknownRoutesReturn404 pins the route surface: only POST /api/prompt
// and the dist routes are exposed; everything else is 404 — including
// non-POST methods on /api/prompt, other /api paths, and non-GET methods on
// static paths.
func TestUnknownRoutesReturn404(t *testing.T) {
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatalf("write index.html: %v", err)
	}
	h := newTestHandler(t, dist)

	cases := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/nope"},
		{http.MethodGet, "/api/prompt"},
		{http.MethodPost, "/api/other"},
		{http.MethodPut, "/api/prompt"},
		{http.MethodDelete, "/api/prompt"},
		{http.MethodPost, "/"},
		{http.MethodPost, "/assets/app.js"},
	}
	for _, tc := range cases {
		rec := get(t, h, tc.method, tc.path)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: status = %d, want 404 (body: %s)", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}

// TestNewValidatesOptions pins the construction-time validation: a missing
// dist, repo or provider, or an unknown resolver, fails honestly at wiring
// time (the CLI turns that into a usage error) instead of at request time.
func TestNewValidatesOptions(t *testing.T) {
	base := Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{"ok"}},
		Resolver: "stub",
	}
	cases := []struct {
		name   string
		mutate func(*Options)
	}{
		{"empty dist", func(o *Options) { o.Dist = "" }},
		{"empty repo", func(o *Options) { o.Repo = "" }},
		{"nil provider", func(o *Options) { o.Provider = nil }},
		{"unknown resolver", func(o *Options) { o.Resolver = "bogus" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			o := base
			tc.mutate(&o)
			if _, err := New(o); err == nil {
				t.Errorf("New accepted invalid options (%s), want an error", tc.name)
			}
		})
	}
	// The empty resolver defaults to the production faust wiring.
	o := base
	o.Resolver = ""
	if _, err := New(o); err != nil {
		t.Errorf("New with the default resolver: %v", err)
	}
}

// serveProbeRequests is the concurrency probe's request count: enough
// concurrent served runs to force maximal overlap on the shared provider.
const serveProbeRequests = 6

// serveKeyedMemoryAdapter is a deterministic stand-in memory backend for
// the concurrency probe: it returns a distinct document per query (the
// run's prompt), so every request's retrieved context is uniquely
// attributable.
type serveKeyedMemoryAdapter struct{}

func (a *serveKeyedMemoryAdapter) Name() string { return "keyed-serve-memory" }

func (a *serveKeyedMemoryAdapter) Search(_ context.Context, _ string) (string, error) {
	return "", nil
}

func (a *serveKeyedMemoryAdapter) Context(_ context.Context, query string, _ int) (string, error) {
	return "doc-for:" + query, nil
}

// serveProbeProvider pins the cross-request memory-context leak rule at
// the serve seam: one shared provider instance serves every concurrent
// request (the `pip serve` wiring), and it records the memory context
// observed at every Converse call — through the request's own per-call
// context — keyed by the request's prompt. Its barriers force the maximal
// overlap: every request completes its retrieval and its context is in
// flight BEFORE any model call reads one. Run under `go test -race`,
// the probe also catches any unsynchronized concurrent mutation of the
// shared provider state.
type serveProbeProvider struct {
	mu       sync.Mutex
	observed map[string][]string // prompt -> memory contexts observed (Converse)
	inPlan   chan string         // barrier: a request entered Converse (carries its prompt)
	release  chan struct{}       // closed by the test once every request reached Converse
}

func (p *serveProbeProvider) Name() string { return "serve-probe" }

func (p *serveProbeProvider) Plan(ctx context.Context, prompt string, _ agent.Contract) ([]string, error) {
	return nil, fmt.Errorf("serve-probe: not a plan provider")
}

func (p *serveProbeProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	p.observe(prompt, agent.MemoryContext(ctx))
	return "done: " + step, nil
}

func (p *serveProbeProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	prompt := ""
	for _, m := range messages {
		if m.Role == "user" {
			prompt = m.Text
			break
		}
	}
	p.inPlan <- prompt
	<-p.release
	p.observe(prompt, agent.MemoryContext(ctx))
	return "done: " + prompt, nil
}

func (p *serveProbeProvider) observe(prompt, seen string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.observed[prompt] = append(p.observed[prompt], seen)
}

// TestServeConcurrentPromptRequestsKeepMemoryContextPerRequest pins the
// concurrency advisory (pip-preset-followups L4) at the serve seam: with
// one shared provider across concurrent POST /api/prompt requests, each
// request's prompts must carry only its own run's retrieved memory
// context — request A's context must never appear in request B's prompts,
// and an absent retrieval must never fold a previous request's document.
// The frozen response contract stays exact on every request.
func TestServeConcurrentPromptRequestsKeepMemoryContextPerRequest(t *testing.T) {
	p := &serveProbeProvider{
		observed: make(map[string][]string),
		inPlan:   make(chan string, serveProbeRequests),
		release:  make(chan struct{}),
	}
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "stub",
		Memory:   &serveKeyedMemoryAdapter{},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	recs := make([]*httptest.ResponseRecorder, serveProbeRequests)
	var wg sync.WaitGroup
	for i := 0; i < serveProbeRequests; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodPost, "/api/prompt", strings.NewReader(fmt.Sprintf(`{"prompt":"concurrent prompt %d"}`, i)))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			recs[i] = rec
		}(i)
	}
	// Wait until every concurrent request reached Converse: every retrieval
	// completed and every context reached the shared provider.
	arrivals := make(map[string]bool, serveProbeRequests)
	for i := 0; i < serveProbeRequests; i++ {
		select {
		case got := <-p.inPlan:
			arrivals[got] = true
		case <-time.After(30 * time.Second):
			t.Fatalf("only %d of %d concurrent requests reached Converse", i, serveProbeRequests)
		}
	}
	for i := 0; i < serveProbeRequests; i++ {
		if !arrivals[fmt.Sprintf("concurrent prompt %d", i)] {
			t.Fatalf("request %d never reached Converse", i)
		}
	}
	close(p.release)
	wg.Wait()
	// The frozen response contract stays exact on every request.
	for i := 0; i < serveProbeRequests; i++ {
		if recs[i] == nil {
			t.Fatalf("request %d produced no response", i)
		}
		pr := decodePrompt(t, recs[i])
		if recs[i].Code != http.StatusOK || !pr.OK || pr.ExitCode != 0 {
			t.Fatalf("request %d: status = %d, ok = %v, exitCode = %d (error: %q)", i, recs[i].Code, pr.OK, pr.ExitCode, pr.Error)
		}
	}
	// Every request's observations carry only its own retrieved document.
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := 0; i < serveProbeRequests; i++ {
		prompt := fmt.Sprintf("concurrent prompt %d", i)
		want := "doc-for:" + prompt
		got := p.observed[prompt]
		if len(got) == 0 {
			t.Fatalf("request %q carries no provider observations", prompt)
		}
		for _, seen := range got {
			if seen != want {
				t.Errorf("request %q observed memory context %q, want only its own %q (cross-request leakage)", prompt, seen, want)
			}
		}
	}
}
