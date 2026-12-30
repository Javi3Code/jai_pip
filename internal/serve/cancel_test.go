package serve

// Tests for the serve cancellation contract (S2): a per-request run
// registry keyed by session id, and the additive POST /api/cancel route
// that cancels a running run. A cancelled run answers through the existing
// honest error path (502 / exitCode 2 with the named cancellation detail);
// unknown and finished sessions answer honestly (named errors, never a fake
// success); the frozen /api/prompt, /api/stt and /api/tts response shapes
// stay exact. Hermetic: a blocking fake provider stands in for a running
// step — no signals, no processes, no machine state.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/agent"
)

// blockingProvider blocks every Converse call until the run context is
// cancelled or release closes — the fake model-call analogue of a running
// command that ctx kills (the conversational turn blocks on the model
// call, the harness seam's front door). It signals the prompt it entered
// on entered (buffered, never blocks the loop).
type blockingProvider struct {
	entered chan string
	release chan struct{}
}

func (p *blockingProvider) Name() string { return "blocking" }

func (p *blockingProvider) Plan(ctx context.Context, prompt string, c agent.Contract) ([]string, error) {
	return nil, fmt.Errorf("blocking provider is not a plan provider")
}

func (p *blockingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return "done: " + step, nil
}

func (p *blockingProvider) Converse(ctx context.Context, system string, messages []agent.Message) (string, error) {
	prompt := ""
	for _, m := range messages {
		if m.Role == "user" {
			prompt = m.Text
			break
		}
	}
	select {
	case p.entered <- prompt:
	default:
	}
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-p.release:
		return "done: " + prompt, nil
	}
}

// cancelResult decodes the /api/cancel envelope: success
// {"ok": true, "exitCode": 0}, failure {"ok": false, "error": ...,
// "exitCode": n}.
type cancelResult struct {
	OK       bool   `json:"ok"`
	Error    string `json:"error"`
	ExitCode int    `json:"exitCode"`
}

func postCancel(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/cancel", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeCancel(t *testing.T, rec *httptest.ResponseRecorder) cancelResult {
	t.Helper()
	var cr cancelResult
	if err := json.Unmarshal(rec.Body.Bytes(), &cr); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	return cr
}

// newBlockingHandler builds a stub-wiring handler whose model calls
// block until released or cancelled.
func newBlockingHandler(t *testing.T, p *blockingProvider) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: p,
		Resolver: "stub",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

// TestServeCancelCancelsRunningRun pins S2 end to end: a running run is
// cancelled through POST /api/cancel by its session id; the cancelled run
// answers through the existing honest error path (502, exitCode 2, the
// named cancellation detail, the frozen failure shape without a "response"
// key); a finished session and an unknown session answer honestly with
// named errors — never a fake success.
func TestServeCancelCancelsRunningRun(t *testing.T) {
	p := &blockingProvider{entered: make(chan string, 4), release: make(chan struct{})}
	defer close(p.release)
	h := newBlockingHandler(t, p)

	// Start a run under a declared session id; it blocks on its first
	// model call.
	type promptResult struct{ rec *httptest.ResponseRecorder }
	promptDone := make(chan promptResult, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/prompt",
			strings.NewReader(`{"prompt":"p","session":"sess-run"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		promptDone <- promptResult{rec}
	}()
	select {
	case prompt := <-p.entered:
		if prompt != "p" {
			t.Fatalf("the run entered the model call for prompt %q, want %q", prompt, "p")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the run never started its first model call")
	}

	// Cancel the running run: an honest success, the exact frozen envelope.
	rec := postCancel(t, h, `{"session":"sess-run"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if got := strings.TrimRight(rec.Body.String(), "\n"); got != `{"ok":true,"exitCode":0}` {
		t.Errorf("cancel success body = %s, want the exact {\"ok\":true,\"exitCode\":0} envelope", got)
	}

	// The cancelled run answers through the existing honest error path:
	// 502, exitCode 2, the named cancellation detail, and the frozen failure
	// shape (no "response" key).
	select {
	case res := <-promptDone:
		pr := res.rec
		if pr.Code != http.StatusBadGateway {
			t.Errorf("cancelled run status = %d, want 502 (body: %s)", pr.Code, pr.Body.String())
		}
		body := pr.Body.String()
		var api apiResponse
		if err := json.Unmarshal([]byte(body), &api); err != nil {
			t.Fatalf("cancelled run response is not valid JSON: %v (body: %q)", err, body)
		}
		if api.OK {
			t.Error("cancelled run: ok = true, want false (never a fake success)")
		}
		if api.ExitCode != 2 {
			t.Errorf("cancelled run exitCode = %d, want 2 (the mini loop's failure exit code)", api.ExitCode)
		}
		if !strings.Contains(api.Error, "run cancelled") {
			t.Errorf("cancelled run error does not carry the named cancellation detail:\n%s", api.Error)
		}
		if strings.Contains(body, `"response"`) {
			t.Errorf("the frozen failure shape carries a \"response\" key:\n%s", body)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the cancelled run never answered")
	}

	// The session is now finished: cancelling it again answers honestly with
	// the named finished error — never a fake success.
	rec = postCancel(t, h, `{"session":"sess-run"}`)
	if rec.Code != http.StatusConflict {
		t.Errorf("cancel of a finished session: status = %d, want 409 (body: %s)", rec.Code, rec.Body.String())
	}
	cr := decodeCancel(t, rec)
	if cr.OK {
		t.Error("cancel of a finished session: ok = true, want false (never a fake success)")
	}
	if cr.ExitCode != 1 {
		t.Errorf("cancel of a finished session: exitCode = %d, want 1", cr.ExitCode)
	}
	if !strings.Contains(cr.Error, "already finished") || !strings.Contains(cr.Error, "sess-run") {
		t.Errorf("cancel of a finished session: error does not name the finished session:\n%s", cr.Error)
	}

	// An unknown session answers honestly with the named unknown error.
	rec = postCancel(t, h, `{"session":"never-ran"}`)
	if rec.Code != http.StatusNotFound {
		t.Errorf("cancel of an unknown session: status = %d, want 404 (body: %s)", rec.Code, rec.Body.String())
	}
	cr = decodeCancel(t, rec)
	if cr.OK {
		t.Error("cancel of an unknown session: ok = true, want false (never a fake success)")
	}
	if cr.ExitCode != 1 {
		t.Errorf("cancel of an unknown session: exitCode = %d, want 1", cr.ExitCode)
	}
	if !strings.Contains(cr.Error, "unknown session") || !strings.Contains(cr.Error, "never-ran") {
		t.Errorf("cancel of an unknown session: error does not name the unknown session:\n%s", cr.Error)
	}
}

// TestServeCancelRejectedRequests pins the /api/cancel request contract:
// malformed JSON, a missing session field and an empty session are honest
// 400s (exitCode 1), and the route is POST-only (GET is 404 like every
// non-exposed method).
func TestServeCancelRejectedRequests(t *testing.T) {
	h := newTestHandler(t, t.TempDir())
	cases := []struct {
		name string
		body string
	}{
		{"malformed JSON", `{"session":`},
		{"missing session field", `{}`},
		{"empty session", `{"session":""}`},
		{"non-object JSON", `"sess-run"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postCancel(t, h, tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
			}
			cr := decodeCancel(t, rec)
			if cr.OK {
				t.Error("ok = true, want false")
			}
			if cr.ExitCode != 1 {
				t.Errorf("exitCode = %d, want 1", cr.ExitCode)
			}
			if cr.Error == "" {
				t.Error("error message is empty")
			}
		})
	}
	rec := get(t, h, http.MethodGet, "/api/cancel")
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/cancel: status = %d, want 404 (the route is POST-only)", rec.Code)
	}
}

// TestServePromptSessionBusyIsHonest pins the registry's collision rule: a
// second run declaring a session id that already has a running run is
// refused honestly (400, exitCode 1, the named busy error) — the registry
// never silently loses a run's cancel handle — and the first run completes
// normally once released.
func TestServePromptSessionBusyIsHonest(t *testing.T) {
	p := &blockingProvider{entered: make(chan string, 4), release: make(chan struct{})}
	h := newBlockingHandler(t, p)

	type promptResult struct{ rec *httptest.ResponseRecorder }
	first := make(chan promptResult, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/prompt",
			strings.NewReader(`{"prompt":"p","session":"dup-session"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		first <- promptResult{rec}
	}()
	select {
	case <-p.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("the first run never started its first model call")
	}

	// The same session id declared by a second concurrent run: refused
	// before the loop runs (a watchdog fails the test instead of hanging if
	// the refusal ever regresses into a blocked run).
	dupDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/api/prompt",
			strings.NewReader(`{"prompt":"p","session":"dup-session"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		dupDone <- rec
	}()
	var rec *httptest.ResponseRecorder
	select {
	case rec = <-dupDone:
	case <-time.After(15 * time.Second):
		t.Fatal("the duplicate running session was not refused (the second run blocked instead of being refused)")
	}
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("duplicate running session: status = %d, want 400 (body: %s)", rec.Code, rec.Body.String())
	}
	pr := decodePrompt(t, rec)
	if pr.OK {
		t.Error("duplicate running session: ok = true, want false")
	}
	if pr.ExitCode != 1 {
		t.Errorf("duplicate running session: exitCode = %d, want 1", pr.ExitCode)
	}
	if !strings.Contains(pr.Error, "dup-session") {
		t.Errorf("duplicate running session: error does not name the session:\n%s", pr.Error)
	}

	// Releasing lets the first run complete normally.
	close(p.release)
	select {
	case res := <-first:
		if res.rec.Code != http.StatusOK {
			t.Errorf("first run status = %d, want 200 (body: %s)", res.rec.Code, res.rec.Body.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the first run never completed after release")
	}
}
