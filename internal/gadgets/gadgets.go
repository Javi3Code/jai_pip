// Package gadgets resolves the repo's faust-declared gadget connectors
// (S2 backend): the product's rack offers connectors declared by the repo's
// faust contract, mirroring faust's own gadget dock — one gadget per declared
// service, plus hook/procedure/budget, "none declared" for a bare manifest
// (jai_faust internal/agent/agent.go RenderBanner).
//
// The contract is read exclusively through PIP's public faust reads —
// `show --json` (the declared surfaces) and `session --json` (the
// store-computed capability grant status) — with the faust/v1 envelope and
// exit codes 0-5 mapped by internal/faust. Reads never execute: the resolver
// invokes nothing but the two reads, never a guard, never a grant, never a
// spawn.
//
// The grant boundary (honest, fail-closed):
//
//   - a service connector's status is the store-computed grant status of its
//     capability (services/<name>) in `session --json`, passed through
//     verbatim: granted | not_granted | expired. A capability the session
//     document does not vouch for fails closed to not_granted — the resolver
//     never presents a capability it cannot corroborate as granted, and an
//     expired grant never presents as granted.
//   - hook/procedure/budget connectors report not_granted: faust computes no
//     capability grant status for those surfaces (they are declarative
//     knowledge, not capabilities — jai_faust internal/suite Resolve emits no
//     capability for them), so no grant exists. The resolver never invents
//     one.
//   - PIP never grants: nothing here calls `grant --allow` (the owner-only
//     path), and the read surface does not even call `grant --propose`.
//     Enabling a connector is the owner's decision; this package only
//     reports.
//
// Declaration-surface scope: the connector families are exactly faust's
// gadget dock families — services, hooks, procedures, budgets. The tooling
// surface (mcp, skills, subagents, agents, permissions, model) is exposed by
// `show --json` and its entries carry capability grant status in
// `session --json`, but faust's gadget dock does not declare tooling as a
// gadget surface (RenderBanner mounts hook/procedure/budget/service:<name>
// only), so no tooling connectors are emitted — an honest gap, not an
// invented one.
package gadgets

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/Javi3Code/jai_pip/internal/faust"
)

// Connector kinds — faust's gadget dock families (jai_faust
// internal/agent/agent.go RenderBanner): one gadget per declared service,
// plus hook, procedure and budget.
const (
	KindHook      = "hook"
	KindProcedure = "procedure"
	KindBudget    = "budget"
	KindService   = "service"
)

// Grant status vocabulary: faust's grant store vocabulary, passed through
// verbatim from the store-computed capability status in `session --json`
// (jai_faust internal/manifest/capability_state.go: granted|not_granted|
// expired). A connector the store does not vouch for fails closed to
// StatusNotGranted; only StatusGranted means a grant permits the connector —
// enabling it stays the owner's decision, never PIP's.
const (
	StatusGranted    = "granted"
	StatusNotGranted = "not_granted"
	StatusExpired    = "expired"
)

// Connector is one faust-declared gadget connector candidate: the dock
// identity (ID, Kind, Name), the honest grant status, and the declared
// surface facts the web rack mounts through. Every detail field is additive
// (omitempty): a connector carries only what its declared surface declares.
type Connector struct {
	// ID is the stable dock id: "hook", "procedure", "budget" or
	// "service:<name>" — the same labels faust's gadget dock renders.
	ID string `json:"id"`
	// Kind is the declared surface family (KindHook, KindProcedure,
	// KindBudget, KindService).
	Kind string `json:"kind"`
	// Name is the dock label: the family name, or the service name.
	Name string `json:"name"`
	// Status is the honest grant status (granted|not_granted|expired),
	// derived from the store-computed capability status for services and
	// not_granted for the capability-less families.
	Status string `json:"status"`

	// CapabilityID is the faust capability identity of a declared surface
	// that has one ("services/<name>" for services); omitted for the
	// capability-less families.
	CapabilityID string `json:"capabilityId,omitempty"`
	// Cmd and Cwd are the declared operational facts of a service.
	Cmd string `json:"cmd,omitempty"`
	Cwd string `json:"cwd,omitempty"`
	// Readiness and Stop are the declared readiness and stop facts of a
	// service.
	Readiness *Readiness `json:"readiness,omitempty"`
	Stop      *Stop      `json:"stop,omitempty"`
	// Hooks are the declared hook entries of the hook connector, in
	// canonical order (pre_commit, pre_push, ci).
	Hooks []Hook `json:"hooks,omitempty"`
	// Procedures are the declared procedure declarations of the procedure
	// connector, in declaration order.
	Procedures []Procedure `json:"procedures,omitempty"`
	// Budgets are the declared members of the budget connector; only the
	// declared members ride.
	Budgets *Budgets `json:"budgets,omitempty"`
}

// Hook is one declared hook entry: the canonical key (pre_commit, pre_push,
// ci) and its declared form/value (the `show --json` hooks face shape).
type Hook struct {
	Name  string `json:"name"`
	Form  string `json:"form"`
	Value string `json:"value"`
}

// Procedure is one declared procedure declaration: the declarative knowledge
// as faust's `show --json` procedures face serves it — never executed here.
type Procedure struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers,omitempty"`
	Match    string   `json:"match,omitempty"`
	When     string   `json:"when,omitempty"`
	Path     string   `json:"path,omitempty"`
}

// Budgets is the declared budgets group: only the declared members ride; an
// absent member means unlimited for that dimension.
type Budgets struct {
	MaxTokens      *int `json:"maxTokens,omitempty"`
	MaxCommands    *int `json:"maxCommands,omitempty"`
	MaxWallSeconds *int `json:"maxWallSeconds,omitempty"`
	MaxWritesBytes *int `json:"maxWritesBytes,omitempty"`
}

// Readiness is a service's declared readiness probe.
type Readiness struct {
	Port *int           `json:"port,omitempty"`
	HTTP *HTTPReadiness `json:"http,omitempty"`
	Log  *LogReadiness  `json:"log,omitempty"`
}

// HTTPReadiness is the declared http readiness probe.
type HTTPReadiness struct {
	URL          string `json:"url"`
	ExpectStatus []any  `json:"expectStatus,omitempty"`
}

// LogReadiness is the declared log readiness probe.
type LogReadiness struct {
	Pattern string `json:"pattern"`
	Stream  string `json:"stream,omitempty"`
}

// Stop is a service's declared stop instruction.
type Stop struct {
	Signal   string `json:"signal,omitempty"`
	TimeoutS int    `json:"timeoutS,omitempty"`
}

// Resolver reads the repo's faust contract through the public reads and
// resolves the declared gadget connectors. It reads only: the client it is
// given serves `show --json` and `session --json` — nothing else is invoked,
// so reads never execute, nothing spawns and no grant is touched (PIP never
// grants).
type Resolver struct {
	Client *faust.Client
}

// showSurface is the subset of the `show --json` data document the resolver
// consumes: the declared dock surfaces. `services` pins required presence:
// the pointer distinguishes a missing key (or JSON null) — an honest error —
// from an explicit `"services": []` bare manifest, the valid empty-list
// outcome. hooks/procedures/budgets are omitempty keys of the faust show
// face — absent when the manifest declares none.
type showSurface struct {
	Services   *[]showService  `json:"services"`
	Hooks      *showHooks      `json:"hooks"`
	Procedures []showProcedure `json:"procedures"`
	Budgets    *showBudgets    `json:"budgets"`
}

type showService struct {
	Name      string         `json:"name"`
	Cmd       string         `json:"cmd"`
	Cwd       string         `json:"cwd"`
	Readiness *showReadiness `json:"readiness"`
	Stop      *showStopFace  `json:"stop"`
}

type showReadiness struct {
	Port *int          `json:"port,omitempty"`
	HTTP *showHTTPFace `json:"http,omitempty"`
	Log  *showLogFace  `json:"log,omitempty"`
}

type showHTTPFace struct {
	URL          string `json:"url"`
	ExpectStatus []any  `json:"expect_status,omitempty"`
}

type showLogFace struct {
	Pattern string `json:"pattern"`
	Stream  string `json:"stream,omitempty"`
}

type showStopFace struct {
	Signal   string `json:"signal"`
	TimeoutS int    `json:"timeout_s"`
}

// showHooks is the `show --json` hooks face: the three optional keys in the
// canonical HookOrder, omitted per key when the manifest declares no entry.
type showHooks struct {
	PreCommit *showHookEntry `json:"pre_commit,omitempty"`
	PrePush   *showHookEntry `json:"pre_push,omitempty"`
	CI        *showHookEntry `json:"ci,omitempty"`
}

type showHookEntry struct {
	Form  string `json:"form"`
	Value string `json:"value"`
}

type showProcedure struct {
	ID       string   `json:"id"`
	Triggers []string `json:"triggers"`
	Match    string   `json:"match,omitempty"`
	When     string   `json:"when"`
	Path     string   `json:"path"`
}

type showBudgets struct {
	MaxTokens      *int `json:"max_tokens,omitempty"`
	MaxCommands    *int `json:"max_commands,omitempty"`
	MaxWallSeconds *int `json:"max_wall_seconds,omitempty"`
	MaxWritesBytes *int `json:"max_writes_bytes,omitempty"`
}

// sessionCapabilities is the subset of the `session --json` data document the
// resolver consumes: the resolved capabilities with their store-computed
// grant status. `capabilities` pins required presence (a pointer): a missing
// key or JSON null is an honest error, never a silent degradation of every
// service to not_granted; an explicit `"capabilities": []` is valid (no
// capability vouched for).
type sessionCapabilities struct {
	Capabilities *[]struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"capabilities"`
}

// Resolve resolves the repo's declared gadget connectors. It reads the
// contract exclusively through the public reads (`show --json` for the
// declared surfaces, `session --json` for the store-computed grant status),
// honors the faust/v1 envelope and the exit codes 0-5 (the typed errors of
// internal/faust surface unchanged, wrapped with the failing read's name),
// validates the required presence of the data documents (a null document,
// an empty object, or a missing `services`/`capabilities` key fails honestly
// with the failing read's name — never a silent empty success or a silent
// not_granted degradation), and never executes anything.
//
// A bare manifest reports none declared: an empty list, never an error. A
// repo that cannot be resolved, or a faust read that fails, fails honestly
// with a named error — never a fake empty success.
func (r Resolver) Resolve(ctx context.Context, repoPath string) ([]Connector, error) {
	if r.Client == nil {
		return nil, fmt.Errorf("gadgets resolver: nil client")
	}
	info, err := os.Stat(repoPath)
	if err != nil {
		return nil, fmt.Errorf("repo %q: %w", repoPath, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("repo %q: not a directory", repoPath)
	}

	showEnv, err := r.Client.Show(ctx, repoPath)
	if err != nil {
		return nil, fmt.Errorf("gadgets: faust show: %w", err)
	}
	var surface showSurface
	if err := json.Unmarshal(showEnv.Data, &surface); err != nil {
		return nil, fmt.Errorf("gadgets: faust show data: %w", err)
	}
	if surface.Services == nil {
		// Required presence (R3-001): a JSON null document, an empty object,
		// or a document missing the `services` key is an honest error naming
		// the failing read — never a silent empty success. An explicit
		// `"services": []` is the valid bare-manifest empty list.
		return nil, errors.New(`gadgets: faust show data: document is null or missing the required "services" key — a bare manifest must declare "services": [] explicitly`)
	}

	sessEnv, err := r.Client.Session(ctx, repoPath)
	if err != nil {
		return nil, fmt.Errorf("gadgets: faust session: %w", err)
	}
	var caps sessionCapabilities
	if err := json.Unmarshal(sessEnv.Data, &caps); err != nil {
		return nil, fmt.Errorf("gadgets: faust session data: %w", err)
	}
	if caps.Capabilities == nil {
		// Required presence (R3-001): a session document without the
		// `capabilities` key must not silently degrade every service to
		// not_granted.
		return nil, errors.New(`gadgets: faust session data: document is null or missing the required "capabilities" key`)
	}
	grantStatus := make(map[string]string, len(*caps.Capabilities))
	for _, cap := range *caps.Capabilities {
		grantStatus[cap.ID] = cap.Status
	}

	// Dock order (jai_faust internal/agent/agent.go RenderBanner): hook,
	// procedure, budget, then one service:<name> gadget per declared
	// service, in declaration order. Deterministic: the same manifest always
	// resolves the same connectors.
	connectors := make([]Connector, 0, 3+len(*surface.Services))
	if hook, ok := hookConnectors(surface.Hooks); ok {
		connectors = append(connectors, hook)
	}
	if len(surface.Procedures) > 0 {
		connectors = append(connectors, Connector{
			ID:         "procedure",
			Kind:       KindProcedure,
			Name:       "procedure",
			Status:     StatusNotGranted, // no capability computes a grant status for procedures
			Procedures: procedureFaces(surface.Procedures),
		})
	}
	if surface.Budgets != nil {
		connectors = append(connectors, Connector{
			ID:      "budget",
			Kind:    KindBudget,
			Name:    "budget",
			Status:  StatusNotGranted, // no capability computes a grant status for budgets
			Budgets: budgetsFace(surface.Budgets),
		})
	}
	for _, svc := range *surface.Services {
		capID := "services/" + svc.Name
		status := grantStatus[capID]
		if status == "" {
			// Fail closed: a capability the session document does not vouch
			// for is never presented as granted.
			status = StatusNotGranted
		}
		connectors = append(connectors, serviceConnector(svc, capID, status))
	}
	return connectors, nil
}

// hookConnectors builds the single hook connector when at least one hook
// entry is declared (the dock mounts "hook" on len(hooks) > 0), with the
// declared entries in canonical order. The second return value reports
// whether any hook was declared.
func hookConnectors(h *showHooks) (Connector, bool) {
	if h == nil {
		return Connector{}, false
	}
	var entries []Hook
	add := func(name string, e *showHookEntry) {
		if e == nil {
			return
		}
		entries = append(entries, Hook{Name: name, Form: e.Form, Value: e.Value})
	}
	add("pre_commit", h.PreCommit)
	add("pre_push", h.PrePush)
	add("ci", h.CI)
	if len(entries) == 0 {
		return Connector{}, false
	}
	return Connector{
		ID:     "hook",
		Kind:   KindHook,
		Name:   "hook",
		Status: StatusNotGranted, // no capability computes a grant status for hooks
		Hooks:  entries,
	}, true
}

// procedureFaces maps the declared procedures to their connector faces, in
// declaration order.
func procedureFaces(procs []showProcedure) []Procedure {
	faces := make([]Procedure, 0, len(procs))
	for _, p := range procs {
		faces = append(faces, Procedure{
			ID:       p.ID,
			Triggers: p.Triggers,
			Match:    p.Match,
			When:     p.When,
			Path:     p.Path,
		})
	}
	return faces
}

// budgetsFace maps the declared budgets group to its connector face.
func budgetsFace(b *showBudgets) *Budgets {
	return &Budgets{
		MaxTokens:      b.MaxTokens,
		MaxCommands:    b.MaxCommands,
		MaxWallSeconds: b.MaxWallSeconds,
		MaxWritesBytes: b.MaxWritesBytes,
	}
}

// serviceConnector builds one service connector: the dock identity
// ("service:<name>"), the honest store-computed grant status of the
// services/<name> capability, and the declared operational facts.
func serviceConnector(svc showService, capID, status string) Connector {
	c := Connector{
		ID:           "service:" + svc.Name,
		Kind:         KindService,
		Name:         svc.Name,
		Status:       status,
		CapabilityID: capID,
		Cmd:          svc.Cmd,
	}
	if svc.Cwd != "" {
		c.Cwd = svc.Cwd
	}
	if r := svc.Readiness; r != nil {
		readiness := &Readiness{Port: r.Port}
		if r.HTTP != nil {
			readiness.HTTP = &HTTPReadiness{URL: r.HTTP.URL, ExpectStatus: r.HTTP.ExpectStatus}
		}
		if r.Log != nil {
			readiness.Log = &LogReadiness{Pattern: r.Log.Pattern, Stream: r.Log.Stream}
		}
		// An empty readiness face (no probe declared) carries no fact: omit
		// it rather than ride an empty object.
		if readiness.Port != nil || readiness.HTTP != nil || readiness.Log != nil {
			c.Readiness = readiness
		}
	}
	if s := svc.Stop; s != nil {
		c.Stop = &Stop{Signal: s.Signal, TimeoutS: s.TimeoutS}
	}
	return c
}
