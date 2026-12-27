package serve

// Tests for the additive gadget route (S2 backend): GET /api/gadgets lists
// the repo's faust-declared gadget connectors with honest grant status, read
// exclusively through the faust public reads via the shared fake jai_faust
// harness. The pinned invariants:
//
//   - the frozen envelope family stays exact: success
//     {"ok": true, "gadgets": [...], "exitCode": 0} (HTTP 200), failure
//     {"ok": false, "error": ..., "exitCode": 2} (HTTP 502) — "gadgets" is
//     always present on success (an empty array when none are declared);
//     the additive faustExitCode field (omitempty) preserves the faust
//     exit-code mapping on typed faust failures;
//   - a bare manifest reports none declared: an empty list, never an error;
//   - faust read errors surface honestly — never a fake empty success;
//   - the route is a read surface: it never grants (no grant call, ever) and
//     never spawns anything;
//   - only GET is exposed: any other method is 404.

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
)

// gadgetsResult decodes the GET /api/gadgets envelope: success
// {"ok": true, "gadgets": [...], "exitCode": 0}, failure
// {"ok": false, "error": ..., "exitCode": n}. The raw map decodes the exact
// key set so the frozen-envelope and additive-field discipline is pinned.
type gadgetsResult struct {
	OK       bool             `json:"ok"`
	Gadgets  []map[string]any `json:"gadgets"`
	Error    string           `json:"error"`
	ExitCode int              `json:"exitCode"`
}

func getGadgets(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	return get(t, h, http.MethodGet, "/api/gadgets")
}

// newGadgetsHandler builds a faust-wired handler against the fake faust
// harness. The gadgets route reads faust regardless of the loop resolver,
// so the stub resolver keeps the test deterministic for the rest of the
// surface; the faust binary is the fake.
func newGadgetsHandler(t *testing.T, f *fausttest.Dir, repo string) http.Handler {
	t.Helper()
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     repo,
		Provider: agent.StubProvider{},
		Resolver: "stub",
		FaustBin: f.Bin(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

const declaredGadgetsShow = `{
  "name": "demo",
  "services": [
    {"name": "api", "cmd": "./api", "cwd": ".", "env": {},
     "readiness": {}, "stop": {"signal": "SIGTERM", "timeout_s": 10}}
  ],
  "hooks": {"pre_commit": {"form": "cmd", "value": "go test ./..."}}
}`

const declaredGadgetsSession = `{"capabilities": [
  {"id": "services/api", "type": "services", "name": "api",
   "fingerprint": "sha256:api", "status": "not_granted", "state": "resolved"}
]}`

// TestGadgetsRouteListsDeclaredConnectors pins the happy path: a repo whose
// manifest declares services and hooks answers GET /api/gadgets with the
// declared connectors in dock order and honest grant status — the ungranted
// service reports not_granted, never granted.
func TestGadgetsRouteListsDeclaredConnectors(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredGadgetsShow, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, declaredGadgetsSession, 0), 0)
	h := newGadgetsHandler(t, f, fixtureRepo)

	rec := getGadgets(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var res gadgetsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	if !res.OK || res.ExitCode != 0 {
		t.Fatalf("ok = %v, exitCode = %d, want true/0 (error: %q)", res.OK, res.ExitCode, res.Error)
	}
	if len(res.Gadgets) != 2 {
		t.Fatalf("gadgets = %d, want 2 (hook, service:api): %v", len(res.Gadgets), res.Gadgets)
	}
	if res.Gadgets[0]["id"] != "hook" || res.Gadgets[0]["kind"] != "hook" {
		t.Errorf("gadgets[0] = %v, want the hook connector", res.Gadgets[0])
	}
	api := res.Gadgets[1]
	if api["id"] != "service:api" || api["kind"] != "service" {
		t.Errorf("gadgets[1] = %v, want the service:api connector", api)
	}
	if api["status"] != "not_granted" {
		t.Errorf("service:api status = %v, want not_granted (the store-computed status, never invented)", api["status"])
	}
	if api["capabilityId"] != "services/api" {
		t.Errorf("service:api capabilityId = %v, want services/api", api["capabilityId"])
	}
}

// TestGadgetsRouteBareManifestEmptyList pins the bare-manifest contract at
// the HTTP level: none declared is an honest empty list with ok:true and
// exitCode 0 — never an error, never a fabricated connector.
func TestGadgetsRouteBareManifestEmptyList(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","commands":{},"services":[]}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)
	h := newGadgetsHandler(t, f, fixtureRepo)

	rec := getGadgets(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"ok":true`) || !strings.Contains(body, `"exitCode":0`) {
		t.Errorf("body does not carry the honest empty success: %s", body)
	}
	// "gadgets" is always present on success: an empty array, never omitted
	// and never null.
	if !strings.Contains(body, `"gadgets":[]`) {
		t.Errorf("body does not carry an empty gadgets array: %s", body)
	}
	var res gadgetsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if res.OK != true || res.ExitCode != 0 || len(res.Gadgets) != 0 {
		t.Errorf("result = %+v, want ok/0 with an empty gadget list", res)
	}
}

// TestGadgetsRouteFaustFailureHonest pins the honest-failure contract: a
// faust read failure (exit 2, invalid config) is served as the frozen
// failure shape — HTTP 502, ok:false, exitCode 2, the error naming the faust
// component, and the additive faustExitCode preserving the faust exit-code
// mapping. Never a fake empty success.
func TestGadgetsRouteFaustFailureHonest(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", false, "null", 2), 2)
	h := newGadgetsHandler(t, f, fixtureRepo)

	rec := getGadgets(t, h)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	if raw["ok"] != false {
		t.Errorf("ok = %v, want false", raw["ok"])
	}
	msg, _ := raw["error"].(string)
	if !strings.Contains(msg, "faust") || !strings.Contains(msg, "show") {
		t.Errorf("error = %q, want it to name the faust show read", msg)
	}
	if raw["exitCode"] != float64(2) {
		t.Errorf("exitCode = %v, want 2 (the upstream component failure)", raw["exitCode"])
	}
	if raw["faustExitCode"] != float64(2) {
		t.Errorf("faustExitCode = %v, want 2 (the faust exit-code mapping preserved)", raw["faustExitCode"])
	}
}

// TestGadgetsRouteBinaryMissingHonest pins the local-condition boundary: an
// unrunnable faust binary fails honestly (502, exitCode 2) naming the binary
// — and never masquerades as a faust exit code (no faustExitCode key).
func TestGadgetsRouteBinaryMissingHonest(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-jai_faust")
	h, err := New(Options{
		Dist:     t.TempDir(),
		Repo:     fixtureRepo,
		Provider: agent.StubProvider{},
		Resolver: "stub",
		FaustBin: missing,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := getGadgets(t, h)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502 (body: %s)", rec.Code, rec.Body.String())
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("response is not valid JSON: %v (body: %q)", err, rec.Body.String())
	}
	msg, _ := raw["error"].(string)
	if !strings.Contains(msg, "jai_faust") || !strings.Contains(msg, missing) {
		t.Errorf("error = %q, want it to name the faust binary condition %q", msg, missing)
	}
	if _, present := raw["faustExitCode"]; present {
		t.Errorf("faustExitCode present (%v) on a local binary condition: a missing binary never masquerades as a faust exit code", raw["faustExitCode"])
	}
	if raw["ok"] != false || raw["exitCode"] != float64(2) {
		t.Errorf("body = %v, want ok:false/exitCode:2", raw)
	}
}

// TestGadgetsRouteEnvelopeKeys pins the frozen envelope discipline exactly:
// the success body carries exactly {ok, gadgets, exitCode} (no error key, no
// invented keys) and the failure body carries exactly {ok, error, exitCode,
// faustExitCode} on a typed faust failure — "gadgets" is an array on success
// and absent on failure (never gadgets:null).
func TestGadgetsRouteEnvelopeKeys(t *testing.T) {
	t.Run("success keys exact", func(t *testing.T) {
		f, _ := fausttest.New(t)
		f.Set(t, "show", fausttest.EnvDoc("show", true, declaredGadgetsShow, 0), 0)
		f.Set(t, "session", fausttest.EnvDoc("session", true, declaredGadgetsSession, 0), 0)
		h := newGadgetsHandler(t, f, fixtureRepo)
		rec := getGadgets(t, h)
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatalf("response is not valid JSON: %v", err)
		}
		want := map[string]bool{"ok": true, "gadgets": true, "exitCode": true}
		for k := range raw {
			if !want[k] {
				t.Errorf("unexpected key %q on the success envelope (body: %s)", k, rec.Body.String())
			}
			delete(want, k)
		}
		if len(want) != 0 {
			t.Errorf("missing keys on the success envelope: %v", want)
		}
	})

	t.Run("failure keys exact", func(t *testing.T) {
		f, _ := fausttest.New(t)
		f.Set(t, "show", fausttest.EnvDoc("show", false, "null", 3), 3)
		h := newGadgetsHandler(t, f, fixtureRepo)
		rec := getGadgets(t, h)
		var raw map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
			t.Fatalf("response is not valid JSON: %v", err)
		}
		// {ok, gadgets, error, exitCode, faustExitCode} — faustExitCode rides
		// on the typed faust failure (exit 3 preserved); nothing else.
		// {ok, error, exitCode, faustExitCode} — faustExitCode rides on the
		// typed faust failure (exit 3 preserved); "gadgets" is absent on a
		// failure (never gadgets:null); nothing else.
		want := map[string]bool{"ok": true, "error": true, "exitCode": true, "faustExitCode": true}
		for k := range raw {
			if !want[k] {
				t.Errorf("unexpected key %q on the failure envelope (body: %s)", k, rec.Body.String())
			}
			delete(want, k)
		}
		if len(want) != 0 {
			t.Errorf("missing keys on the failure envelope: %v", want)
		}
		if _, present := raw["gadgets"]; present {
			t.Errorf("gadgets key present on the failure envelope (%v): a failure never emits gadgets:null — gadgets is an array on success and absent on failure", raw["gadgets"])
		}
		if strings.Contains(rec.Body.String(), `"gadgets":null`) {
			t.Errorf("failure body emits gadgets:null (body: %s)", rec.Body.String())
		}
	})
}

// TestGadgetsRouteMethodNotAllowed pins the method surface: only GET is
// exposed; POST (and any other method) is 404.
func TestGadgetsRouteMethodNotAllowed(t *testing.T) {
	f, _ := fausttest.New(t)
	h := newGadgetsHandler(t, f, fixtureRepo)
	rec := get(t, h, http.MethodPost, "/api/gadgets")
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/gadgets: status = %d, want 404 (body: %s)", rec.Code, rec.Body.String())
	}
}

// TestGadgetsRouteNeverGrants pins the grant boundary at the HTTP level:
// serving the gadget list invokes only the two public reads — no grant call
// of any kind (PIP never grants; grant --propose is not even invoked by this
// read surface), no guard, no spawn.
func TestGadgetsRouteNeverGrants(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredGadgetsShow, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, declaredGadgetsSession, 0), 0)
	h := newGadgetsHandler(t, f, fixtureRepo)

	rec := getGadgets(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	calls := f.Calls(t)
	want := []string{"show --json", "session --json"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("faust calls = %q, want exactly %q (reads only)", calls, want)
	}
}
