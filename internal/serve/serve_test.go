package serve

// Tests for the `pip serve` bridge: the HTTP handler
// serves the built web/dist assets and POST /api/prompt, through which the
// browser prompt shell reaches the existing mini loop. The tests drive the
// handler with net/http/httptest, a stub provider and the shared fake jai_faust
// harness (internal/faust/testdata/fake_faust.sh) — no real binary, network
// or machine state is touched.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

// newTestHandler builds a handler for the stub wiring (deterministic stub
// provider + stub resolver) against the fixture repo.
func newTestHandler(t *testing.T, dist string) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:     dist,
		Repo:     fixtureRepo,
		Provider: agent.StubProvider{},
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

// TestPromptHappyPathStubWiring pins the happy path at the HTTP level:
// a typed prompt reaches the mini loop (stub wiring) and the loop's report
// comes back as {"ok": true, "response": ..., "exitCode": 0} with HTTP 200.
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
	if !strings.Contains(pr.Response, "PIP report") {
		t.Errorf("response does not carry the loop report:\n%s", pr.Response)
	}
	if !strings.Contains(pr.Response, "add a greeting") {
		t.Errorf("response does not carry the prompt:\n%s", pr.Response)
	}
	if !strings.Contains(pr.Response, "provider: stub") {
		t.Errorf("response does not name the stub provider:\n%s", pr.Response)
	}
}

// TestPromptHappyPathFaustWiringWithFakeFaust pins the production wiring at
// the HTTP level: the declared commands provider + faust resolver runs the
// loop through the fake jai_faust harness — the contract resolves through
// `show`, the plan step is the declared command, and every command line
// passes the guard gate (`guard --stage pre-tool` is recorded).
func TestPromptHappyPathFaustWiringWithFakeFaust(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0") // explicit opt-out: the fixture command runs through the local shell
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"fixture-repo","purpose":"fixture","commands":{"greet":{"cmd":"echo hello-from-fixture","cwd":"","timeout_s":30,"env":{}}}}`, 0), 0)
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: agent.CommandProvider{},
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
		t.Errorf("response does not carry the gated command output:\n%s", pr.Response)
	}
	if !strings.Contains(pr.Response, "provider: commands") {
		t.Errorf("response does not name the commands provider:\n%s", pr.Response)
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
		Provider: agent.CommandProvider{},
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
			Provider: agent.CommandProvider{},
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
			Provider: agent.CommandProvider{},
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
			Provider: agent.StubProvider{},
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
		Provider: agent.StubProvider{},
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
