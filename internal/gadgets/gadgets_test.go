package gadgets_test

// Tests for the faust-declared gadget connector resolver (S2 backend): the
// resolver reads the repo's faust contract exclusively through the public
// reads (`show --json`, `session --json`) via the shared fake jai_faust
// harness — no real binary, network or machine state is touched. The pinned
// invariants:
//
//   - declared surfaces (services, hooks, procedures, budgets — faust's own
//     gadget dock families, jai_faust internal/agent/agent.go RenderBanner)
//     resolve as connector candidates in dock order;
//   - a service connector carries the honest grant status derived from the
//     store-computed capability status in `session --json`
//     (services/<name>); a capability the store does not vouch for fails
//     closed to not_granted; an expired grant passes through as expired —
//     never presented as granted;
//   - hook/procedure/budget connectors report not_granted: faust computes no
//     capability grant status for those surfaces (they are declarative
//     knowledge, not capabilities), so no grant exists — the resolver never
//     invents one;
//   - a bare manifest reports none declared: an empty list, never an error;
//   - faust read errors surface honestly with the typed exit-code mapping
//     preserved — never a fake empty success;
//   - reads never execute: the only faust calls are `show --json` and
//     `session --json` — no guard, no grant (PIP never grants, at most
//     proposes, and this resolver does not even propose), nothing spawned.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/faust"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/gadgets"
)

// declaredShowData is a `show --json` data document declaring every dock
// surface: two services, two hooks, one procedure, one budgets group.
const declaredShowData = `{
  "name": "demo",
  "services": [
    {"name": "api", "cmd": "./api --port 8080", "cwd": ".", "env": {},
     "readiness": {"http": {"url": "http://127.0.0.1:8080/health", "expect_status": [200]}},
     "stop": {"signal": "SIGTERM", "timeout_s": 10}},
    {"name": "worker", "cmd": "./worker", "cwd": ".", "env": {},
     "readiness": {}, "stop": {"signal": "SIGTERM", "timeout_s": 10}}
  ],
  "hooks": {
    "pre_commit": {"form": "cmd", "value": "go test ./..."},
    "ci": {"form": "cmd", "value": "go vet ./..."}
  },
  "procedures": [
    {"id": "version-policy", "triggers": ["version", "bump"], "match": "substring",
     "when": "task_match", "path": "docs/policy.md"}
  ],
  "budgets": {"max_tokens": 200000, "max_commands": 200}
}`

// grantedSessionData is a `session --json` data document whose store-computed
// capability status grants services/api and leaves services/worker ungranted.
const grantedSessionData = `{"capabilities": [
  {"id": "services/api", "type": "services", "name": "api",
   "fingerprint": "sha256:api", "status": "granted", "state": "authorized"},
  {"id": "services/worker", "type": "services", "name": "worker",
   "fingerprint": "sha256:worker", "status": "not_granted", "state": "resolved"}
]}`

func setDeclaredFaust(t *testing.T, f *fausttest.Dir) {
	t.Helper()
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredShowData, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, grantedSessionData, 0), 0)
}

// TestResolveDeclaredSurfacesAsConnectors pins the happy path: every declared
// dock surface resolves as a connector candidate, in faust's gadget dock order
// (hook, procedure, budget, then services in declaration order), with the
// honest store-computed grant status per service capability.
func TestResolveDeclaredSurfacesAsConnectors(t *testing.T) {
	f, c := fausttest.New(t)
	setDeclaredFaust(t, f)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(connectors) != 5 {
		t.Fatalf("connectors = %d, want 5 (hook, procedure, budget, service:api, service:worker): %+v", len(connectors), connectors)
	}

	// Dock order and identity.
	wantIDs := []string{"hook", "procedure", "budget", "service:api", "service:worker"}
	for i, want := range wantIDs {
		if connectors[i].ID != want {
			t.Errorf("connectors[%d].ID = %q, want %q", i, connectors[i].ID, want)
		}
	}
	wantKinds := []string{gadgets.KindHook, gadgets.KindProcedure, gadgets.KindBudget, gadgets.KindService, gadgets.KindService}
	for i, want := range wantKinds {
		if connectors[i].Kind != want {
			t.Errorf("connectors[%d].Kind = %q, want %q", i, connectors[i].Kind, want)
		}
	}

	// Hook connector: both declared hooks ride, in canonical order
	// (pre_commit before ci), with their declared form/value.
	hook := connectors[0]
	if len(hook.Hooks) != 2 {
		t.Fatalf("hook connector entries = %d, want 2", len(hook.Hooks))
	}
	if hook.Hooks[0].Name != "pre_commit" || hook.Hooks[0].Form != "cmd" || hook.Hooks[0].Value != "go test ./..." {
		t.Errorf("hook entry 0 = %+v, want pre_commit/cmd/go test ./...", hook.Hooks[0])
	}
	if hook.Hooks[1].Name != "ci" {
		t.Errorf("hook entry 1 = %+v, want ci", hook.Hooks[1])
	}
	// No capability computes a grant status for hooks: honest not_granted.
	if hook.Status != gadgets.StatusNotGranted {
		t.Errorf("hook connector status = %q, want %q (faust computes no capability grant for hooks)", hook.Status, gadgets.StatusNotGranted)
	}

	// Procedure connector: the declared procedure rides with its facts.
	proc := connectors[1]
	if len(proc.Procedures) != 1 {
		t.Fatalf("procedure connector entries = %d, want 1", len(proc.Procedures))
	}
	p := proc.Procedures[0]
	if p.ID != "version-policy" || p.Path != "docs/policy.md" || p.When != "task_match" || p.Match != "substring" {
		t.Errorf("procedure = %+v, want version-policy/docs/policy.md/task_match/substring", p)
	}
	if len(p.Triggers) != 2 || p.Triggers[0] != "version" || p.Triggers[1] != "bump" {
		t.Errorf("procedure triggers = %v, want [version bump]", p.Triggers)
	}
	if proc.Status != gadgets.StatusNotGranted {
		t.Errorf("procedure connector status = %q, want %q", proc.Status, gadgets.StatusNotGranted)
	}

	// Budget connector: only the declared members ride.
	bud := connectors[2]
	if bud.Budgets == nil {
		t.Fatal("budget connector carries no budgets")
	}
	if bud.Budgets.MaxTokens == nil || *bud.Budgets.MaxTokens != 200000 {
		t.Errorf("budgets.max_tokens = %v, want 200000", bud.Budgets.MaxTokens)
	}
	if bud.Budgets.MaxCommands == nil || *bud.Budgets.MaxCommands != 200 {
		t.Errorf("budgets.max_commands = %v, want 200", bud.Budgets.MaxCommands)
	}
	if bud.Budgets.MaxWallSeconds != nil {
		t.Errorf("budgets.max_wall_seconds = %v, want absent (not declared)", *bud.Budgets.MaxWallSeconds)
	}
	if bud.Status != gadgets.StatusNotGranted {
		t.Errorf("budget connector status = %q, want %q", bud.Status, gadgets.StatusNotGranted)
	}

	// Service connectors: honest store-computed grant status, capability id
	// and the declared operational facts.
	api := connectors[3]
	if api.Status != gadgets.StatusGranted {
		t.Errorf("service:api status = %q, want %q (store-computed grant)", api.Status, gadgets.StatusGranted)
	}
	if api.CapabilityID != "services/api" {
		t.Errorf("service:api capabilityId = %q, want services/api", api.CapabilityID)
	}
	if api.Cmd != "./api --port 8080" {
		t.Errorf("service:api cmd = %q, want ./api --port 8080", api.Cmd)
	}
	if api.Readiness == nil || api.Readiness.HTTP == nil || api.Readiness.HTTP.URL != "http://127.0.0.1:8080/health" {
		t.Errorf("service:api readiness = %+v, want the declared http readiness", api.Readiness)
	}
	if api.Stop == nil || api.Stop.Signal != "SIGTERM" || api.Stop.TimeoutS != 10 {
		t.Errorf("service:api stop = %+v, want SIGTERM/10", api.Stop)
	}
	worker := connectors[4]
	if worker.Status != gadgets.StatusNotGranted {
		t.Errorf("service:worker status = %q, want %q (store-computed not_granted)", worker.Status, gadgets.StatusNotGranted)
	}
	if worker.CapabilityID != "services/worker" {
		t.Errorf("service:worker capabilityId = %q, want services/worker", worker.CapabilityID)
	}
}

// TestResolveBareManifestReportsNoneDeclared pins the bare-manifest contract:
// a repo whose manifest declares no dock surface reports none declared — an
// empty list (never nil), never an error, never a fabricated connector.
func TestResolveBareManifestReportsNoneDeclared(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","commands":{},"services":[]}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve on a bare manifest: %v (want none declared, never an error)", err)
	}
	if connectors == nil {
		t.Fatal("connectors = nil, want an empty list")
	}
	if len(connectors) != 0 {
		t.Errorf("connectors = %+v, want an empty list", connectors)
	}
}

// TestResolveServiceWithoutCapabilityFailsClosedNotGranted pins the
// fail-closed boundary: a declared service whose capability the session
// document does not vouch for reports not_granted — the resolver never
// presents a capability it cannot corroborate as granted.
func TestResolveServiceWithoutCapabilityFailsClosedNotGranted(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","services":[{"name":"ghost","cmd":"./ghost","cwd":".","env":{},"readiness":{},"stop":{"signal":"SIGTERM","timeout_s":10}}]}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(connectors) != 1 {
		t.Fatalf("connectors = %d, want 1", len(connectors))
	}
	if connectors[0].Status != gadgets.StatusNotGranted {
		t.Errorf("status = %q, want %q (capability absent from the session document: fail closed)", connectors[0].Status, gadgets.StatusNotGranted)
	}
}

// TestResolveExpiredGrantPassesThroughHonestly pins the honest-status
// boundary: an expired grant is not a grant — the store-computed status rides
// through as expired, never presented as granted.
func TestResolveExpiredGrantPassesThroughHonestly(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredShowData, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[
  {"id":"services/api","type":"services","name":"api","fingerprint":"sha256:api","status":"expired","state":"resolved"},
  {"id":"services/worker","type":"services","name":"worker","fingerprint":"sha256:worker","status":"not_granted","state":"resolved"}
]}`, 0), 0)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	var api, worker *gadgets.Connector
	for i := range connectors {
		switch connectors[i].ID {
		case "service:api":
			api = &connectors[i]
		case "service:worker":
			worker = &connectors[i]
		}
	}
	if api == nil || worker == nil {
		t.Fatalf("service connectors missing: %+v", connectors)
	}
	if api.Status != gadgets.StatusExpired {
		t.Errorf("service:api status = %q, want %q (an expired grant never presents as granted)", api.Status, gadgets.StatusExpired)
	}
	if worker.Status != gadgets.StatusNotGranted {
		t.Errorf("service:worker status = %q, want %q", worker.Status, gadgets.StatusNotGranted)
	}
}

// TestResolveFaustReadErrorsSurfaceHonestly pins the honest-failure contract:
// a faust read failure is the typed exit-code error, preserved through the
// wrap — never a fake empty success, never a swallowed error.
func TestResolveFaustReadErrorsSurfaceHonestly(t *testing.T) {
	t.Run("show fails with exit 2", func(t *testing.T) {
		f, c := fausttest.New(t)
		f.Set(t, "show", fausttest.EnvDoc("show", false, "null", 2), 2)
		_, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
		var ci *faust.ConfigInvalidError
		if !errors.As(err, &ci) {
			t.Fatalf("error = %v (%T), want *faust.ConfigInvalidError (exit 2 mapping preserved)", err, err)
		}
		if !strings.Contains(err.Error(), "show") {
			t.Errorf("error = %q, want it to name the failing read (show)", err)
		}
	})

	t.Run("session fails with exit 3", func(t *testing.T) {
		f, c := fausttest.New(t)
		// A valid show document first: the session read is the failing one
		// this subtest pins (a null/invalid show document is now its own
		// honest error, pinned by TestResolveShowDataPresenceValidation).
		f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","services":[]}`, 0), 0)
		f.Set(t, "session", fausttest.EnvDoc("session", false, "null", 3), 3)
		_, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
		var nf *faust.NotFoundError
		if !errors.As(err, &nf) {
			t.Fatalf("error = %v (%T), want *faust.NotFoundError (exit 3 mapping preserved)", err, err)
		}
		if !strings.Contains(err.Error(), "session") {
			t.Errorf("error = %q, want it to name the failing read (session)", err)
		}
	})

	t.Run("malformed envelope is not a fake empty success", func(t *testing.T) {
		f, c := fausttest.New(t)
		f.Set(t, "show", "not json at all", 0)
		_, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
		var malformed *faust.MalformedError
		if !errors.As(err, &malformed) {
			t.Fatalf("error = %v (%T), want *faust.MalformedError", err, err)
		}
	})
}

// TestResolveReadsOnlyNeverExecutes pins the read-only boundary: resolving
// connectors invokes exactly the two public reads and nothing else — no
// guard, no grant (PIP never grants; the resolver does not even propose),
// no spawn. Reads never execute.
func TestResolveReadsOnlyNeverExecutes(t *testing.T) {
	f, c := fausttest.New(t)
	setDeclaredFaust(t, f)

	if _, err := (gadgets.Resolver{Client: c}).Resolve(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	calls := f.Calls(t)
	want := []string{"show --json", "session --json"}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Errorf("faust calls = %q, want exactly %q (reads only: no guard, no grant, no spawn)", calls, want)
	}
	for _, call := range calls {
		if strings.Contains(call, "grant") || strings.Contains(call, "guard") {
			t.Errorf("faust call %q violates the read-only/grant boundary", call)
		}
	}
}

// TestResolveMissingRepoIsHonestError pins the repo boundary: a repo that
// cannot be resolved fails with a named error before any faust read — the
// fake binary is never invoked.
func TestResolveMissingRepoIsHonestError(t *testing.T) {
	f, c := fausttest.New(t)
	missing := t.TempDir() + "/does-not-exist"
	_, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), missing)
	if err == nil {
		t.Fatal("Resolve on a missing repo: expected an error, got nil")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error = %q, want it to name the repo %q", err, missing)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("faust was invoked despite the unresolvable repo: %q", calls)
	}
}

// TestResolveNilClientIsHonestError pins the wiring boundary: a nil faust
// client fails with a named error, never a panic and never a fake result.
func TestResolveNilClientIsHonestError(t *testing.T) {
	_, err := gadgets.Resolver{}.Resolve(context.Background(), t.TempDir())
	if err == nil {
		t.Fatal("Resolve with a nil client: expected an error, got nil")
	}
	if !strings.Contains(err.Error(), "client") {
		t.Errorf("error = %q, want it to name the nil client condition", err)
	}
}

// TestResolveShowDataPresenceValidation pins R3-001 on the show read: a
// successful faust response whose data document is JSON null, an empty
// object, or otherwise omits the required `services` key fails honestly with
// an error naming the failing read — never a silent empty success, never a
// silent bare-manifest degradation. An explicit `"services": []` stays the
// valid empty-list outcome (pinned by TestResolveBareManifestReportsNoneDeclared).
func TestResolveShowDataPresenceValidation(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"data is JSON null", "null"},
		{"data is an empty object", "{}"},
		{"data omits the services key", `{"name":"demo","hooks":{"pre_commit":{"form":"cmd","value":"go test ./..."}}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, c := fausttest.New(t)
			f.Set(t, "show", fausttest.EnvDoc("show", true, tc.data, 0), 0)
			f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)
			connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
			if err == nil {
				t.Fatalf("Resolve on show data %s: expected an honest error, got nil (silent empty success); connectors = %+v", tc.data, connectors)
			}
			if !strings.Contains(err.Error(), "show") {
				t.Errorf("error = %q, want it to name the failing read (show)", err)
			}
		})
	}
}

// TestResolveSessionDataPresenceValidation pins R3-001 on the session read:
// a session data document that is JSON null, an empty object, or omits the
// required `capabilities` key fails honestly with an error naming the failing
// read — never a silent degradation of every service to not_granted. An
// explicit `"capabilities": []` stays valid (no capability vouched for).
func TestResolveSessionDataPresenceValidation(t *testing.T) {
	cases := []struct {
		name string
		data string
	}{
		{"data is JSON null", "null"},
		{"data is an empty object", "{}"},
		{"data omits the capabilities key", `{"session":"abc123"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, c := fausttest.New(t)
			f.Set(t, "show", fausttest.EnvDoc("show", true, declaredShowData, 0), 0)
			f.Set(t, "session", fausttest.EnvDoc("session", true, tc.data, 0), 0)
			connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
			if err == nil {
				t.Fatalf("Resolve on session data %s: expected an honest error, got nil (silent not_granted degradation); connectors = %+v", tc.data, connectors)
			}
			if !strings.Contains(err.Error(), "session") {
				t.Errorf("error = %q, want it to name the failing read (session)", err)
			}
		})
	}
}

// TestResolveUnknownCapabilityStatusPassesThroughVerbatim pins the verifier
// note: a capability status the resolver's vocabulary does not know rides
// through verbatim — it is never presented as granted, never normalized away.
func TestResolveUnknownCapabilityStatusPassesThroughVerbatim(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","services":[{"name":"api","cmd":"./api","cwd":".","env":{},"readiness":{},"stop":{"signal":"SIGTERM","timeout_s":10}}]}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[
  {"id":"services/api","type":"services","name":"api","fingerprint":"sha256:api",
   "status":"awaiting_owner","state":"resolved"}
]}`, 0), 0)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(connectors) != 1 {
		t.Fatalf("connectors = %d, want 1: %+v", len(connectors), connectors)
	}
	if connectors[0].Status != "awaiting_owner" {
		t.Errorf("status = %q, want %q (an unknown capability status passes through verbatim)", connectors[0].Status, "awaiting_owner")
	}
	if connectors[0].Status == gadgets.StatusGranted {
		t.Errorf("status = %q: an uncorroborated/unknown status is never presented as granted", connectors[0].Status)
	}
}

// TestResolveDeclaredEmptyBudgetsStaysHonest pins the verifier note: a
// declared-but-empty budgets group (`"budgets": {}`) stays honest as the dock
// declares it — the budget connector rides with the empty declared face, never
// dropped and never populated with invented members.
func TestResolveDeclaredEmptyBudgetsStaysHonest(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","services":[],"budgets":{}}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[]}`, 0), 0)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(connectors) != 1 {
		t.Fatalf("connectors = %d, want 1 (the declared budget connector): %+v", len(connectors), connectors)
	}
	bud := connectors[0]
	if bud.ID != "budget" || bud.Kind != gadgets.KindBudget {
		t.Fatalf("connector = %+v, want the budget connector", bud)
	}
	if bud.Budgets == nil {
		t.Fatal("budgets connector carries no budgets face: the declared-but-empty group was dropped")
	}
	if bud.Budgets.MaxTokens != nil || bud.Budgets.MaxCommands != nil ||
		bud.Budgets.MaxWallSeconds != nil || bud.Budgets.MaxWritesBytes != nil {
		t.Errorf("budgets members = %+v, want all absent (declared-but-empty: no member is invented)", bud.Budgets)
	}
	if bud.Status != gadgets.StatusNotGranted {
		t.Errorf("budget status = %q, want %q", bud.Status, gadgets.StatusNotGranted)
	}
}

// TestResolveDuplicateServiceNamesShareCapabilityStatus pins the verifier
// note: two declared services sharing a name resolve the same
// `services/<name>` capability — both connectors share that capability's
// store-computed status and capability id.
func TestResolveDuplicateServiceNamesShareCapabilityStatus(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, `{"name":"demo","services":[
  {"name":"api","cmd":"./api","cwd":".","env":{},"readiness":{},"stop":{"signal":"SIGTERM","timeout_s":10}},
  {"name":"api","cmd":"./api --worker","cwd":".","env":{},"readiness":{},"stop":{"signal":"SIGTERM","timeout_s":10}}
]}`, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", true, `{"capabilities":[
  {"id":"services/api","type":"services","name":"api","fingerprint":"sha256:api","status":"granted","state":"authorized"}
]}`, 0), 0)

	connectors, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if len(connectors) != 2 {
		t.Fatalf("connectors = %d, want 2: %+v", len(connectors), connectors)
	}
	for i, want := range []string{"./api", "./api --worker"} {
		if connectors[i].Name != "api" || connectors[i].ID != "service:api" {
			t.Errorf("connectors[%d] = %+v, want service:api", i, connectors[i])
		}
		if connectors[i].CapabilityID != "services/api" {
			t.Errorf("connectors[%d].capabilityId = %q, want services/api (duplicate names share the capability)", i, connectors[i].CapabilityID)
		}
		if connectors[i].Status != gadgets.StatusGranted {
			t.Errorf("connectors[%d].status = %q, want %q (both share the services/api grant status)", i, connectors[i].Status, gadgets.StatusGranted)
		}
		if connectors[i].Cmd != want {
			t.Errorf("connectors[%d].cmd = %q, want %q (each declaration keeps its own cmd)", i, connectors[i].Cmd, want)
		}
	}
}

// TestResolveRepoPathFileIsHonestErrorWithoutInvokingFaust pins the verifier
// note: a repo path that is a regular file errors honestly (not a directory)
// before any faust read — the fake binary is never invoked.
func TestResolveRepoPathFileIsHonestErrorWithoutInvokingFaust(t *testing.T) {
	f, c := fausttest.New(t)
	setDeclaredFaust(t, f)
	file := filepath.Join(t.TempDir(), "not-a-repo")
	if err := os.WriteFile(file, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write file fixture: %v", err)
	}

	_, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), file)
	if err == nil {
		t.Fatal("Resolve on a repo path that is a file: expected an error, got nil")
	}
	if !strings.Contains(err.Error(), file) {
		t.Errorf("error = %q, want it to name the repo path %q", err, file)
	}
	if calls := f.Calls(t); len(calls) != 0 {
		t.Errorf("faust was invoked despite the unresolvable repo path: %q", calls)
	}
}

// TestResolveSessionExitFiveTypedError pins the verifier note: a session read
// failing with faust exit 5 surfaces as the typed CapabilityNotGrantedError,
// wrapped with the failing read's name (session) — never a swallowed error,
// never a fake empty result.
func TestResolveSessionExitFiveTypedError(t *testing.T) {
	f, c := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, declaredShowData, 0), 0)
	f.Set(t, "session", fausttest.EnvDoc("session", false, "null", 5), 5)

	_, err := gadgets.Resolver{Client: c}.Resolve(context.Background(), t.TempDir())
	var cng *faust.CapabilityNotGrantedError
	if !errors.As(err, &cng) {
		t.Fatalf("error = %v (%T), want *faust.CapabilityNotGrantedError (exit 5 mapping preserved)", err, err)
	}
	if cng.ExitCode() != 5 {
		t.Errorf("ExitCode() = %d, want 5", cng.ExitCode())
	}
	if !strings.Contains(err.Error(), "session") {
		t.Errorf("error = %q, want it to name the failing read (session)", err)
	}
}
