package serve

// Tests for the turn cards and plan-ledger step states on the wire (wave 6,
// S1/S2): POST /api/prompt success bodies and GET /api/transcript carry the
// additive optional cards array derived from the agent's real steps (guard
// verdict + sandbox/shell observation), GET /api/sessions entries carry the
// additive optional steps array with honest states, and the frozen
// envelopes stay byte-identical when the additive fields are absent. Never
// cards:null or steps:null. Hermetic: the stub wiring, the shared fake
// jai_faust harness, a fake jai-sandbox CLI script in a temp dir and fresh
// t.TempDir() state — no network, no machine state.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/faust/fausttest"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// cardsOf decodes the body's additive "cards" array: each card as a raw
// map so key presence (never null) is asserted too.
func cardsOf(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatalf("body is not valid JSON: %v (body: %q)", err, string(body))
	}
	raw, ok := m["cards"]
	if !ok {
		return nil
	}
	if raw == nil {
		t.Fatalf("body carries cards:null: %s", body)
	}
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("cards is not an array: %s", body)
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		card, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("card is not an object: %s", body)
		}
		out = append(out, card)
	}
	return out
}

// stepsOf decodes one /api/sessions entry's additive "steps" array.
func stepsOf(t *testing.T, entry map[string]any) []map[string]any {
	t.Helper()
	raw, ok := entry["steps"]
	if !ok {
		return nil
	}
	if raw == nil {
		t.Fatalf("session entry carries steps:null: %+v", entry)
	}
	arr, ok := raw.([]any)
	if !ok {
		t.Fatalf("steps is not an array: %+v", entry)
	}
	out := make([]map[string]any, 0, len(arr))
	for _, item := range arr {
		step, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("step is not an object: %+v", entry)
		}
		out = append(out, step)
	}
	return out
}

// declareSandboxResult installs a fake jai-sandbox CLI that prints doc on
// stdout and exits with exit, wired through PIP_SANDBOX_BIN (the env
// surface production uses).
func declareSandboxResult(t *testing.T, doc string, exit int) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "jai-sandbox")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' '%s'\nexit %d\n", doc, exit)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake jai-sandbox CLI: %v", err)
	}
	t.Setenv("PIP_SANDBOX_BIN", bin)
}

// faustShowDoc is the fixture contract the faust wiring resolves.
const faustShowDoc = `{"name":"fixture-repo","purpose":"fixture","commands":{}}`

// TestPromptCardsExecutedHonest pins the verified honesty rule on the wire:
// a guard allowed, the command really ran and exited 0 — the success body
// carries the additive cards array with the exact pinned shape.
func TestPromptCardsExecutedHonest(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0") // opt-out: the command runs through the local shell
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: echo hello-cards",
		"Listo.",
	}})
	rec := postPrompt(t, h, `{"prompt":"hazlo","session":"sess-card-exec"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want exactly one card", cards)
	}
	card := cards[0]
	if card["command"] != "echo hello-cards" {
		t.Errorf("command = %v, want echo hello-cards", card["command"])
	}
	if card["phase"] != "executed" {
		t.Errorf("phase = %v, want executed", card["phase"])
	}
	if card["verified"] != true {
		t.Errorf("verified = %v, want true (guard allowed, ran, exited 0)", card["verified"])
	}
	if code, ok := card["exitCode"].(float64); !ok || code != 0 {
		t.Errorf("exitCode = %v, want 0", card["exitCode"])
	}
	if out, _ := card["output"].(string); !strings.Contains(out, "hello-cards") {
		t.Errorf("output = %q, want the command's real output", out)
	}
	if reason, ok := card["reason"].(string); !ok || reason != "" {
		t.Errorf("reason = %v, want the empty string", card["reason"])
	}
	if _, has := card["error"]; has {
		t.Errorf("card carries an error key: %+v", card)
	}
}

// TestPromptCardsDeniedNamesTheRule pins the denial card on the wire: the
// faust guard denied the command, the sandbox boundary was never reached,
// and the card is denied with verified false, the rule named in the reason,
// no output and no exit code.
func TestPromptCardsDeniedNamesTheRule(t *testing.T) {
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	f.Set(t, "guard", fausttest.GuardDoc("deny", 5), 5)
	capture := declareSandboxCLI(t, "success")
	t.Setenv(agent.SandboxExecEnvVar, "") // unset: the sandbox is the default

	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: rm -rf /",
		"Understood — the guard denied it.",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 — a denial is an observation, never an abort (body: %s)", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(capture); err == nil {
		t.Error("the sandbox boundary was reached despite the guard deny (capture file written)")
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want exactly one card", cards)
	}
	card := cards[0]
	if card["command"] != "rm -rf /" {
		t.Errorf("command = %v, want rm -rf /", card["command"])
	}
	if card["phase"] != "denied" {
		t.Errorf("phase = %v, want denied", card["phase"])
	}
	if card["verified"] != false {
		t.Errorf("verified = %v, want false", card["verified"])
	}
	if _, has := card["exitCode"]; has {
		t.Errorf("denied card carries exitCode: %+v", card)
	}
	if out, _ := card["output"].(string); out != "" {
		t.Errorf("denied card output = %q, want no output", out)
	}
	reason, _ := card["reason"].(string)
	if !strings.Contains(reason, "deny_paths[0]") || !strings.Contains(reason, "this path is denied") {
		t.Errorf("reason = %q, want it to name the guard rule", reason)
	}
}

// TestPromptCardsFailedNonZeroExit pins the failure card on the wire: the
// guard allowed, the command ran and exited non-zero — failed, verified
// false, the real exit code and the observed output.
func TestPromptCardsFailedNonZeroExit(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0")
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: echo bad-cards; exit 3",
		"Noted.",
	}})
	rec := postPrompt(t, h, `{"prompt":"do it"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want exactly one card", cards)
	}
	card := cards[0]
	if card["phase"] != "failed" {
		t.Errorf("phase = %v, want failed", card["phase"])
	}
	if card["verified"] != false {
		t.Errorf("verified = %v, want false", card["verified"])
	}
	if code, ok := card["exitCode"].(float64); !ok || code != 3 {
		t.Errorf("exitCode = %v, want 3", card["exitCode"])
	}
	if out, _ := card["output"].(string); !strings.Contains(out, "bad-cards") {
		t.Errorf("output = %q, want the observed output", out)
	}
	if reason, _ := card["reason"].(string); reason == "" {
		t.Error("reason is empty, want the failure named")
	}
}

// TestPromptCardsFailedOnSandboxFailure pins the sandbox side on the wire:
// a non-zero guest exit and a sandbox denial are both failed with verified
// false — the non-zero exit carries the guest exit code, the denial names
// the reason and carries no exit code.
func TestPromptCardsFailedOnSandboxFailure(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "") // unset: the sandbox is the default
	for _, tc := range []struct {
		name       string
		doc        string
		exit       int
		wantCode   *int
		wantReason string
	}{
		{
			name:     "non-zero guest exit",
			doc:      `{"exitCode":127,"signal":null,"stdout":"sh: gofmt: not found\n","stderr":"sh: gofmt: not found\n"}`,
			exit:     0,
			wantCode: intPtrServe(127),
		},
		{
			name:       "sandbox denied",
			doc:        `{"isError":true,"denied":"egress denied by policy"}`,
			exit:       1,
			wantCode:   nil,
			wantReason: "egress denied by policy",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			declareSandboxResult(t, tc.doc, tc.exit)
			f, _ := fausttest.New(t)
			f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
			h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
				"PROPOSE CMD: gofmt -l .",
				"Noted.",
			}})
			rec := postPrompt(t, h, `{"prompt":"check"}`)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
			}
			cards := cardsOf(t, rec.Body.Bytes())
			if len(cards) != 1 {
				t.Fatalf("cards = %+v, want exactly one card", cards)
			}
			card := cards[0]
			if card["phase"] != "failed" {
				t.Errorf("phase = %v, want failed", card["phase"])
			}
			if card["verified"] != false {
				t.Errorf("verified = %v, want false", card["verified"])
			}
			if tc.wantCode == nil {
				if _, has := card["exitCode"]; has {
					t.Errorf("card carries exitCode %v, want none (exit unknown)", card["exitCode"])
				}
			} else if code, ok := card["exitCode"].(float64); !ok || int(code) != *tc.wantCode {
				t.Errorf("exitCode = %v, want %d", card["exitCode"], *tc.wantCode)
			}
			if tc.wantReason != "" {
				if reason, _ := card["reason"].(string); !strings.Contains(reason, tc.wantReason) {
					t.Errorf("reason = %q, want it to contain %q", reason, tc.wantReason)
				}
			}
		})
	}
}

// TestPromptCardOutputTruncationOnTheWire pins the honest truncation marker
// on the wire: a long output is bounded and carries the visible marker
// naming the real total.
func TestPromptCardOutputTruncationOnTheWire(t *testing.T) {
	t.Setenv(agent.SandboxExecEnvVar, "0")
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	h := newFaustHandler(t, f, &serveConversationProvider{replies: []string{
		"PROPOSE CMD: yes x | head -n 5000",
		"Listo.",
	}})
	rec := postPrompt(t, h, `{"prompt":"loud"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	cards := cardsOf(t, rec.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("cards = %+v, want exactly one card", cards)
	}
	out, _ := cards[0]["output"].(string)
	if !strings.Contains(out, "truncated") {
		t.Errorf("output carries no visible truncation marker:\n%s", out)
	}
	if len(out) > agent.MaxCardOutputBytes+200 {
		t.Errorf("output is %d bytes, want it bounded near MaxCardOutputBytes (%d)", len(out), agent.MaxCardOutputBytes)
	}
	if !strings.Contains(out, "10000") {
		t.Errorf("truncation marker does not name the real total (10000 bytes):\n%s", out)
	}
	if cards[0]["verified"] != true {
		t.Errorf("verified = %v, want true (the command itself exited 0)", cards[0]["verified"])
	}
}

// TestPromptCardsAbsentKeepsEnvelopeByteIdentical pins the additive-only
// discipline: a turn with no proposal carries no "cards" key at all, and
// the success body stays byte-identical to the frozen envelope (ok,
// response, session, messages, exitCode).
func TestPromptCardsAbsentKeepsEnvelopeByteIdentical(t *testing.T) {
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"hola","session":"sess-plain"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	got := strings.TrimRight(rec.Body.String(), "\n")
	want := `{"ok":true,"response":"Hola.","session":"sess-plain","messages":[{"role":"user","text":"hola"},{"role":"assistant","text":"Hola."}],"exitCode":0}`
	if got != want {
		t.Errorf("prompt success body without cards =\n%s\nwant the frozen envelope byte-identical:\n%s", got, want)
	}
}

// TestTranscriptCardsAcrossRestart pins the durable transcript cards: a
// prompt turn with a real execution persists its card in the session
// record, and a fresh handler over the same state directory (a restart)
// serves the session's cards from GET /api/transcript alongside the
// unchanged messages.
func TestTranscriptCardsAcrossRestart(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv(agent.SandboxExecEnvVar, "0")
	f, _ := fausttest.New(t)
	f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
	h, err := New(Options{
		Dist: t.TempDir(),
		Repo: fixtureRepo,
		Provider: &serveConversationProvider{replies: []string{
			"PROPOSE CMD: echo transcript-card",
			"Listo.",
		}},
		Resolver:   "faust",
		FaustBin:   f.Bin(),
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	rec := postPrompt(t, h, `{"prompt":"hazlo","session":"sess-tr-cards"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}

	// Restart: a brand-new handler over the same state directory, no
	// in-memory state carried over.
	h2, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New restart: %v", err)
	}
	tr := get(t, h2, http.MethodGet, "/api/transcript?session=sess-tr-cards")
	if tr.Code != http.StatusOK {
		t.Fatalf("transcript status = %d, want 200 (body: %s)", tr.Code, tr.Body.String())
	}
	if strings.Contains(tr.Body.String(), `"cards":null`) {
		t.Errorf("transcript carries cards:null: %s", tr.Body.String())
	}
	cards := cardsOf(t, tr.Body.Bytes())
	if len(cards) != 1 {
		t.Fatalf("transcript cards = %+v, want the session's one persisted card", cards)
	}
	card := cards[0]
	if card["command"] != "echo transcript-card" || card["phase"] != "executed" || card["verified"] != true {
		t.Errorf("transcript card = %+v, want command echo transcript-card executed/verified", card)
	}
	if code, ok := card["exitCode"].(float64); !ok || code != 0 {
		t.Errorf("transcript card exitCode = %v, want 0", card["exitCode"])
	}
	if out, _ := card["output"].(string); !strings.Contains(out, "transcript-card") {
		t.Errorf("transcript card output = %q, want the real output", out)
	}

	// The transcript messages are unchanged: the pinned {role,text} turns.
	var trBody struct {
		OK       bool   `json:"ok"`
		Session  string `json:"session"`
		Messages []struct {
			Role string `json:"role"`
			Text string `json:"text"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(tr.Body.Bytes(), &trBody); err != nil {
		t.Fatalf("decode transcript: %v", err)
	}
	if !trBody.OK || trBody.Session != "sess-tr-cards" {
		t.Errorf("transcript envelope = %+v, want ok/session", trBody)
	}
	wantRoles := []string{"user", "assistant", "observation", "assistant"}
	if len(trBody.Messages) != len(wantRoles) {
		t.Fatalf("transcript messages = %+v, want %d turns", trBody.Messages, len(wantRoles))
	}
	for i, role := range wantRoles {
		if trBody.Messages[i].Role != role {
			t.Errorf("messages[%d].Role = %q, want %q", i, trBody.Messages[i].Role, role)
		}
	}
}

// TestTranscriptCardsAbsentKeepsBodyByteIdentical pins the additive-only
// discipline on the transcript: a record without cards answers the exact
// pinned {"ok","session","messages"} body — no "cards" key, never null.
func TestTranscriptCardsAbsentKeepsBodyByteIdentical(t *testing.T) {
	stateDir := t.TempDir()
	st := session.NewStore(stateDir)
	if err := st.Save(session.Record{
		SessionID: "sess-plain-tr",
		Repo:      fixtureRepo,
		Prompt:    "hola",
		Status:    session.StatusCompleted,
		Messages: []session.Message{
			{Role: "user", Text: "hola"},
			{Role: "assistant", Text: "Hola."},
		},
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	h, err := New(Options{
		Dist:       t.TempDir(),
		Repo:       fixtureRepo,
		Provider:   &serveConversationProvider{replies: []string{"Hola."}},
		Resolver:   "stub",
		SessionDir: stateDir,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	tr := get(t, h, http.MethodGet, "/api/transcript?session=sess-plain-tr")
	if tr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", tr.Code, tr.Body.String())
	}
	got := strings.TrimRight(tr.Body.String(), "\n")
	want := `{"ok":true,"session":"sess-plain-tr","messages":[{"role":"user","text":"hola"},{"role":"assistant","text":"Hola."}]}`
	if got != want {
		t.Errorf("transcript body without cards =\n%s\nwant the frozen body byte-identical:\n%s", got, want)
	}
}

// TestSessionsStepsHonestStates pins the additive steps array of GET
// /api/sessions entries and its honesty rule: an executed+verified card is
// a verified step, denials are denied, failures failed, and a proposal that
// did not run (or an unverified outcome) is pending — never verified.
func TestSessionsStepsHonestStates(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", stateDir)
	st := session.NewStore(stateDir)
	zero, three := 0, 3
	if err := st.Save(session.Record{
		SessionID: "sess-steps",
		Repo:      fixtureRepo,
		Prompt:    "p",
		Status:    session.StatusCompleted,
		Cards: []session.Card{
			{Command: "echo ok", Phase: "executed", Verified: true, ExitCode: &zero, Output: "ok\n"},
			{Command: "rm -rf /", Phase: "denied", Verified: false, Reason: "deny_paths[0]: this path is denied"},
			{Command: "false", Phase: "failed", Verified: false, ExitCode: &three, Reason: "exit 3"},
			{Command: "echo later", Phase: "proposed", Verified: false, Reason: "bounded"},
			{Command: "echo unverified", Phase: "executed", Verified: false, Reason: "no execution observation"},
		},
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := st.Save(session.Record{
		SessionID: "sess-no-cards",
		Repo:      fixtureRepo,
		Prompt:    "plain",
		Status:    session.StatusCompleted,
		Messages:  []session.Message{{Role: "user", Text: "plain"}},
	}); err != nil {
		t.Fatalf("Save plain: %v", err)
	}
	h := newTestHandler(t, t.TempDir())
	rec := getSessions(t, h)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), `"steps":null`) {
		t.Errorf("sessions body carries steps:null: %s", rec.Body.String())
	}
	var body struct {
		OK       bool             `json:"ok"`
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	entries := map[string]map[string]any{}
	for _, entry := range body.Sessions {
		id, _ := entry["id"].(string)
		entries[id] = entry
	}
	steps := stepsOf(t, entries["sess-steps"])
	want := []struct {
		index   float64
		command string
		state   string
	}{
		{1, "echo ok", "verified"},
		{2, "rm -rf /", "denied"},
		{3, "false", "failed"},
		{4, "echo later", "pending"},
		{5, "echo unverified", "pending"},
	}
	if len(steps) != len(want) {
		t.Fatalf("steps = %+v, want %d entries", steps, len(want))
	}
	for i, w := range want {
		step := steps[i]
		if step["index"] != w.index {
			t.Errorf("steps[%d].index = %v, want %v", i, step["index"], w.index)
		}
		if step["command"] != w.command {
			t.Errorf("steps[%d].command = %v, want %q", i, step["command"], w.command)
		}
		if step["state"] != w.state {
			t.Errorf("steps[%d].state = %v, want %q", i, step["state"], w.state)
		}
	}
	if len(stepsOf(t, entries["sess-no-cards"])) != 0 {
		t.Errorf("record without cards carries steps: %+v", entries["sess-no-cards"])
	}
	if _, has := entries["sess-no-cards"]["steps"]; has {
		t.Errorf("record without cards carries a steps key: %+v", entries["sess-no-cards"])
	}
	// The existing entry fields stay intact on the carded session.
	if entries["sess-steps"]["status"] != session.StatusCompleted || entries["sess-steps"]["prompt"] != "p" {
		t.Errorf("entry fields changed: %+v", entries["sess-steps"])
	}
}

// TestSessionsStepsEndToEnd pins the steps array derived from real runs:
// a verified execution through the gated wiring lands as a verified step,
// while an un-gated stub proposal (no guard verdict, no real execution)
// lands as pending — never verified.
func TestSessionsStepsEndToEnd(t *testing.T) {
	t.Run("gated execution is a verified step", func(t *testing.T) {
		stateDir := t.TempDir()
		t.Setenv(agent.SandboxExecEnvVar, "0")
		f, _ := fausttest.New(t)
		f.Set(t, "show", fausttest.EnvDoc("show", true, faustShowDoc, 0), 0)
		h, err := New(Options{
			Dist: t.TempDir(),
			Repo: fixtureRepo,
			Provider: &serveConversationProvider{replies: []string{
				"PROPOSE CMD: echo step-ok",
				"Listo.",
			}},
			Resolver:   "faust",
			FaustBin:   f.Bin(),
			SessionDir: stateDir,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p","session":"sess-step-ok"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
		if cards := cardsOf(t, rec.Body.Bytes()); len(cards) != 1 || cards[0]["phase"] != "executed" || cards[0]["verified"] != true {
			t.Fatalf("prompt cards = %+v, want one executed/verified card", cards)
		}
		resp := getSessions(t, h)
		if strings.Contains(resp.Body.String(), `"steps":null`) {
			t.Errorf("sessions body carries steps:null: %s", resp.Body.String())
		}
		var body struct {
			Sessions []map[string]any `json:"sessions"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode sessions: %v", err)
		}
		if len(body.Sessions) != 1 {
			t.Fatalf("sessions = %+v, want the one session", body.Sessions)
		}
		steps := stepsOf(t, body.Sessions[0])
		if len(steps) != 1 || steps[0]["command"] != "echo step-ok" || steps[0]["state"] != "verified" || steps[0]["index"] != float64(1) {
			t.Errorf("steps = %+v, want [{index 1, command echo step-ok, state verified}]", steps)
		}
	})

	t.Run("ungated proposal is pending, never verified", func(t *testing.T) {
		stateDir := t.TempDir()
		h, err := New(Options{
			Dist:       t.TempDir(),
			Repo:       fixtureRepo,
			Provider:   &serveConversationProvider{replies: []string{"PROPOSE CMD: step one", "done"}},
			Resolver:   "stub",
			SessionDir: stateDir,
		})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		rec := postPrompt(t, h, `{"prompt":"p","session":"sess-step-pending"}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
		}
		cards := cardsOf(t, rec.Body.Bytes())
		if len(cards) != 1 {
			t.Fatalf("cards = %+v, want one card", cards)
		}
		if cards[0]["phase"] != "proposed" || cards[0]["verified"] != false {
			t.Errorf("ungated card = %+v, want proposed/verified:false (no guard verdict, nothing really ran)", cards[0])
		}
		resp := getSessions(t, h)
		var body struct {
			Sessions []map[string]any `json:"sessions"`
		}
		if err := json.Unmarshal(resp.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode sessions: %v", err)
		}
		if len(body.Sessions) != 1 {
			t.Fatalf("sessions = %+v, want the one session", body.Sessions)
		}
		steps := stepsOf(t, body.Sessions[0])
		if len(steps) != 1 || steps[0]["command"] != "step one" || steps[0]["state"] != "pending" {
			t.Errorf("steps = %+v, want [{index 1, command step one, state pending}] — never verified", steps)
		}
	})
}

func intPtrServe(n int) *int { return &n }
