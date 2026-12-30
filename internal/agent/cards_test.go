package agent

// Tests for the honest turn cards (wave 6, S1/S2): the conversational turn
// records, per proposed command, what was proposed and what came out — the
// command, the guard verdict, the sandbox observation, the exit code and
// the output — derived from the agent's real steps (guard verdict of
// internal/agent/faust.go + the sandbox/shell observation), never parsed
// from the prose of the messages. The honesty rule is pinned for every
// phase: verified is true ONLY when the guard allowed, the command really
// ran and exited 0; a proposal that was not executed is proposed/
// verified:false; a denial names the rule; a non-zero exit or a sandbox
// failure is failed with the exit code when known; an unknown outcome is
// never verified; long output is truncated with a visible marker. The cards
// persist in the session record (whole session) so a restart keeps them.
// Hermetic: the local shell executor runs read-only commands (`echo`,
// `exit N`, `yes|head`) against the fixture repo, the sandbox boundary is a
// fake jai-sandbox CLI script in a temp dir — no network, no machine state.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Javi3Code/jai_pip/internal/sandboxmcp"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// actingProvider is a ConversationProvider whose Act seam reports a
// scripted observation: the shape of the un-gated wiring (the stub serve
// provider), where no guard verdict and no real command execution exist.
type actingProvider struct {
	*scriptedProvider
	out string
	err error
}

func (p *actingProvider) Act(ctx context.Context, prompt string, step string) (string, error) {
	return p.out, p.err
}

// fakeSandboxClient writes a fake jai-sandbox CLI script into a temp dir
// and returns a client bound to it through PIP_SANDBOX_BIN (the env surface
// production uses): the script prints doc on stdout and exits with exit.
func fakeSandboxClient(t *testing.T, doc string, exit int) *sandboxmcp.Client {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "jai-sandbox")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' '%s'\nexit %d\n", doc, exit)
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake jai-sandbox CLI: %v", err)
	}
	t.Setenv("PIP_SANDBOX_BIN", bin)
	t.Setenv(SandboxImageEnvVar, "")
	return &sandboxmcp.Client{Timeout: 30 * time.Second}
}

// TestTurnCardsExecutedHonest pins the verified honesty rule: a guard
// allowed, the command really ran through the shell executor and exited 0 —
// the card carries the command, phase executed, verified true, exitCode 0
// and the real output.
func TestTurnCardsExecutedHonest(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo hello-cards", "done"}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: ShellExecutor{Dir: fixtureRepo}}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
	}
	c := rep.Cards[0]
	if c.Command != "echo hello-cards" {
		t.Errorf("Command = %q, want %q", c.Command, "echo hello-cards")
	}
	if c.Phase != "executed" {
		t.Errorf("Phase = %q, want %q", c.Phase, "executed")
	}
	if !c.Verified {
		t.Error("Verified = false, want true (guard allowed, ran, exited 0)")
	}
	if c.ExitCode == nil || *c.ExitCode != 0 {
		t.Errorf("ExitCode = %v, want 0", c.ExitCode)
	}
	if !strings.Contains(c.Output, "hello-cards") {
		t.Errorf("Output = %q, want the command's real output", c.Output)
	}
	if c.Reason != "" {
		t.Errorf("Reason = %q, want empty for a verified execution", c.Reason)
	}
}

// TestTurnCardsGuardDenialNamesTheRule pins the denial card: the guard
// denied the proposal, the inner executor never ran, the card is denied
// with verified false, the reason names the rule, no output and no exit
// code.
func TestTurnCardsGuardDenialNamesTheRule(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: rm -rf /", "Understood."}}
	inner := &scriptedExecutor{}
	ex := GatedExecutor{Guard: &allowGuard{decision: "deny"}, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(inner.cmds) != 0 {
		t.Fatalf("inner executor ran %d command(s) after a deny, want 0", len(inner.cmds))
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
	}
	c := rep.Cards[0]
	if c.Command != "rm -rf /" || c.Phase != "denied" {
		t.Errorf("card = %+v, want command rm -rf / in phase denied", c)
	}
	if c.Verified {
		t.Error("Verified = true for a denied command, want false")
	}
	if c.ExitCode != nil {
		t.Errorf("ExitCode = %v, want none for a denied command", c.ExitCode)
	}
	if c.Output != "" {
		t.Errorf("Output = %q, want no output for a denied command", c.Output)
	}
	if !strings.Contains(c.Reason, "denied by test guard") || !strings.Contains(c.Reason, "test") {
		t.Errorf("Reason = %q, want it to name the guard rule", c.Reason)
	}
}

// TestTurnCardsGuardErrorIsDeniedFailClosed pins the fail-closed guard: a
// guard error is a denial (the command does not run), never a verified or
// executed card.
func TestTurnCardsGuardErrorIsDeniedFailClosed(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo x", "done"}}
	inner := &scriptedExecutor{}
	guard := &allowGuard{err: errors.New("faust exit 2: invalid config")}
	ex := GatedExecutor{Guard: guard, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(inner.cmds) != 0 {
		t.Fatalf("inner executor ran %d command(s) on a guard error, want 0", len(inner.cmds))
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
	}
	c := rep.Cards[0]
	if c.Phase != "denied" || c.Verified {
		t.Errorf("card = %+v, want denied/verified:false (fail closed)", c)
	}
	if !strings.Contains(c.Reason, "faust exit 2") {
		t.Errorf("Reason = %q, want the guard failure named", c.Reason)
	}
	if c.ExitCode != nil || c.Output != "" {
		t.Errorf("card carries exitCode %v / output %q, want neither on a denial", c.ExitCode, c.Output)
	}
}

// TestTurnCardsFailedNonZeroExitCarriesExitCode pins the failure card: the
// guard allowed and the command ran but exited non-zero — failed, verified
// false, the real exit code and the output observed.
func TestTurnCardsFailedNonZeroExitCarriesExitCode(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo bad-cards; exit 3", "done"}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: ShellExecutor{Dir: fixtureRepo}}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
	}
	c := rep.Cards[0]
	if c.Phase != "failed" {
		t.Errorf("Phase = %q, want %q", c.Phase, "failed")
	}
	if c.Verified {
		t.Error("Verified = true for a non-zero exit, want false")
	}
	if c.ExitCode == nil || *c.ExitCode != 3 {
		t.Errorf("ExitCode = %v, want 3", c.ExitCode)
	}
	if !strings.Contains(c.Output, "bad-cards") {
		t.Errorf("Output = %q, want the observed output", c.Output)
	}
	if c.Reason == "" {
		t.Error("Reason is empty, want the failure named")
	}
}

// TestTurnCardsSandboxObservations pins the sandbox side of the honesty
// rule: the guard allowed and the sandbox observation decides — a zero
// exit is executed/verified with the sandbox output; a non-zero guest exit
// is failed with the guest exit code; a sandbox denial is failed with the
// named reason and no exit code; a sandbox result with no exit status is an
// unknown outcome — never verified.
func TestTurnCardsSandboxObservations(t *testing.T) {
	cases := []struct {
		name         string
		doc          string
		exit         int
		wantPhase    string
		wantVerified bool
		wantExitCode *int
		wantOutput   string
		wantReason   string
	}{
		{
			name:         "success",
			doc:          `{"exitCode":0,"signal":null,"stdout":"sandbox-out\n","stderr":""}`,
			exit:         0,
			wantPhase:    "executed",
			wantVerified: true,
			wantExitCode: intPtr(0),
			wantOutput:   "sandbox-out",
		},
		{
			name:         "non-zero guest exit",
			doc:          `{"exitCode":4,"signal":null,"stdout":"guest-out","stderr":"guest-err"}`,
			exit:         0,
			wantPhase:    "failed",
			wantVerified: false,
			wantExitCode: intPtr(4),
			wantOutput:   "guest-out",
			wantReason:   "exit",
		},
		{
			name:         "sandbox denied",
			doc:          `{"isError":true,"denied":"egress denied by policy"}`,
			exit:         1,
			wantPhase:    "failed",
			wantVerified: false,
			wantExitCode: nil,
			wantReason:   "egress denied by policy",
		},
		{
			name:         "unknown exit status",
			doc:          `{"exitCode":null,"signal":null,"stdout":"partial","stderr":""}`,
			exit:         0,
			wantPhase:    "failed",
			wantVerified: false,
			wantExitCode: nil,
			wantOutput:   "partial",
			wantReason:   "exit status unknown",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := fakeSandboxClient(t, tc.doc, tc.exit)
			p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo sandbox", "done"}}
			ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: SandboxExecutor{Dir: fixtureRepo, Client: client}}
			rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
			if err != nil {
				t.Fatalf("RunGatedConversational: %v", err)
			}
			if len(rep.Cards) != 1 {
				t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
			}
			c := rep.Cards[0]
			if c.Command != "echo sandbox" {
				t.Errorf("Command = %q, want %q", c.Command, "echo sandbox")
			}
			if c.Phase != tc.wantPhase {
				t.Errorf("Phase = %q, want %q", c.Phase, tc.wantPhase)
			}
			if c.Verified != tc.wantVerified {
				t.Errorf("Verified = %v, want %v", c.Verified, tc.wantVerified)
			}
			if (c.ExitCode == nil) != (tc.wantExitCode == nil) || (c.ExitCode != nil && *c.ExitCode != *tc.wantExitCode) {
				t.Errorf("ExitCode = %v, want %v", c.ExitCode, tc.wantExitCode)
			}
			if tc.wantOutput != "" && !strings.Contains(c.Output, tc.wantOutput) {
				t.Errorf("Output = %q, want it to contain %q", c.Output, tc.wantOutput)
			}
			if tc.wantReason != "" && !strings.Contains(c.Reason, tc.wantReason) {
				t.Errorf("Reason = %q, want it to contain %q", c.Reason, tc.wantReason)
			}
			if tc.wantVerified && c.Reason != "" {
				t.Errorf("Reason = %q, want empty for a verified execution", c.Reason)
			}
		})
	}
}

// TestTurnCardsBoundProposalIsProposedNotVerified pins the not-executed
// proposal: a proposal beyond MaxProposalSteps never reaches the executor —
// its card is proposed with verified false and a reason naming the bound,
// never a pass.
func TestTurnCardsBoundProposalIsProposedNotVerified(t *testing.T) {
	replies := make([]string, MaxProposalSteps+1)
	for i := range replies {
		replies[i] = "PROPOSE CMD: echo spin"
	}
	p := &scriptedProvider{replies: replies}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: ShellExecutor{Dir: fixtureRepo}}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err == nil {
		t.Fatal("expected the MaxProposalSteps bound error, got nil")
	}
	if len(rep.Cards) != MaxProposalSteps+1 {
		t.Fatalf("Cards = %d, want %d (the executed proposals plus the bounded one)", len(rep.Cards), MaxProposalSteps+1)
	}
	for i, c := range rep.Cards[:MaxProposalSteps] {
		if c.Phase != "executed" || !c.Verified {
			t.Errorf("card %d = %+v, want executed/verified", i, c)
		}
	}
	last := rep.Cards[len(rep.Cards)-1]
	if last.Command != "echo spin" || last.Phase != "proposed" {
		t.Errorf("bounded card = %+v, want command echo spin in phase proposed", last)
	}
	if last.Verified {
		t.Error("bounded card Verified = true, want false (the proposal never executed)")
	}
	if last.ExitCode != nil || last.Output != "" {
		t.Errorf("bounded card carries exitCode %v / output %q, want neither", last.ExitCode, last.Output)
	}
	if !strings.Contains(last.Reason, "MaxProposalSteps") {
		t.Errorf("Reason = %q, want the bound named", last.Reason)
	}
}

// TestTurnCardsUngatedSeamIsNeverVerified pins the honesty rule for an
// un-gated act seam (a provider's Act, no guard verdict and no real command
// execution): the card is proposed with verified false — never executed,
// never a pass — and its reason says why.
func TestTurnCardsUngatedSeamIsNeverVerified(t *testing.T) {
	p := &actingProvider{
		scriptedProvider: &scriptedProvider{replies: []string{"PROPOSE CMD: echo hi", "done"}},
		out:              "ok: echo hi\n",
	}
	rep, err := RunConversational(context.Background(), "p", fixtureRepo, p, StubResolver{})
	if err != nil {
		t.Fatalf("RunConversational: %v", err)
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
	}
	c := rep.Cards[0]
	if c.Command != "echo hi" || c.Phase != "proposed" {
		t.Errorf("card = %+v, want command echo hi in phase proposed", c)
	}
	if c.Verified {
		t.Error("Verified = true without a guard verdict, want false")
	}
	if c.ExitCode != nil {
		t.Errorf("ExitCode = %v, want none (no execution observed)", c.ExitCode)
	}
	if c.Reason == "" {
		t.Error("Reason is empty, want the missing guard verdict named")
	}
}

// TestTurnCardsGuardAllowedWithoutObservationIsNotVerified pins the
// unknown-outcome rule: the guard allowed but the inner executor reported no
// execution observation — the card is never verified and carries no exit
// code.
func TestTurnCardsGuardAllowedWithoutObservationIsNotVerified(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo hi", "done"}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: &scriptedExecutor{out: "hi\n"}}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want exactly one card", rep.Cards)
	}
	c := rep.Cards[0]
	if c.Phase != "executed" {
		t.Errorf("Phase = %q, want %q", c.Phase, "executed")
	}
	if c.Verified {
		t.Error("Verified = true without an execution observation, want false")
	}
	if c.ExitCode != nil {
		t.Errorf("ExitCode = %v, want none (exit status never observed)", c.ExitCode)
	}
	if c.Reason == "" {
		t.Error("Reason is empty, want the missing observation named")
	}
}

// TestTurnCardsOutputTruncationIsHonest pins the bounded output: a long
// output is truncated with a visible marker naming the real total, never
// silently cut and never unbounded.
func TestTurnCardsOutputTruncationIsHonest(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: yes x | head -n 5000", "done"}}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: ShellExecutor{Dir: fixtureRepo}}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	c := rep.Cards[0]
	if c.Phase != "executed" || !c.Verified {
		t.Fatalf("card = %+v, want executed/verified (the command itself succeeded)", c)
	}
	if !strings.Contains(c.Output, "truncated") {
		t.Errorf("Output carries no visible truncation marker:\n%s", c.Output)
	}
	if len(c.Output) > MaxCardOutputBytes+200 {
		t.Errorf("Output is %d bytes, want it bounded near MaxCardOutputBytes (%d)", len(c.Output), MaxCardOutputBytes)
	}
	// 5000 lines of "x\n" = 10000 bytes total: the marker names the real total.
	if !strings.Contains(c.Output, "10000") {
		t.Errorf("truncation marker does not name the real total (10000 bytes):\n%s", c.Output)
	}
}

// TestTurnCardsPersistInRecordAcrossRestart pins the durable side: the
// cards are persisted in the session record — the whole session's cards
// across turns — so a fresh store (a restart) serves them; the report
// carries only this turn's cards.
func TestTurnCardsPersistInRecordAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: ShellExecutor{Dir: fixtureRepo}}

	p1 := &scriptedProvider{replies: []string{"PROPOSE CMD: echo one", "done"}}
	rep1, err := RunGatedConversationalEventsPersisted(context.Background(), "p", fixtureRepo, p1, StubResolver{}, ex, nil, st, "cards-sid", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	if len(rep1.Cards) != 1 || !rep1.Cards[0].Verified {
		t.Fatalf("turn 1 Cards = %+v, want one verified card", rep1.Cards)
	}
	// Restart: a brand-new store over the same directory loads the record.
	restarted := session.NewStore(dir)
	rec, err := restarted.Load("cards-sid")
	if err != nil {
		t.Fatalf("turn 1 Load after restart: %v", err)
	}
	if len(rec.Cards) != 1 {
		t.Fatalf("record Cards after restart = %+v, want the turn's one card", rec.Cards)
	}
	if c := rec.Cards[0]; c.Command != "echo one" || c.Phase != "executed" || !c.Verified ||
		c.ExitCode == nil || *c.ExitCode != 0 || !strings.Contains(c.Output, "one") {
		t.Errorf("persisted card = %+v, want the honest executed card", c)
	}

	// Turn 2 in the same session: the report carries this turn's card only,
	// the record carries the whole session's cards.
	p2 := &scriptedProvider{replies: []string{"PROPOSE CMD: echo bad; exit 3", "done"}}
	rep2, err := RunGatedConversationalEventsPersisted(context.Background(), "q", fixtureRepo, p2, StubResolver{}, ex, nil, restarted, "cards-sid", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	if len(rep2.Cards) != 1 {
		t.Fatalf("turn 2 Cards = %+v, want only this turn's card", rep2.Cards)
	}
	if c := rep2.Cards[0]; c.Phase != "failed" || c.Verified || c.ExitCode == nil || *c.ExitCode != 3 {
		t.Errorf("turn 2 card = %+v, want the failed card with exitCode 3", c)
	}
	final, err := session.NewStore(dir).Load("cards-sid")
	if err != nil {
		t.Fatalf("turn 2 Load after restart: %v", err)
	}
	if len(final.Cards) != 2 {
		t.Fatalf("record Cards = %+v, want the whole session's cards (both turns)", final.Cards)
	}
	if final.Cards[0].Command != "echo one" || final.Cards[1].Command != "echo bad; exit 3" {
		t.Errorf("record Cards commands = %q, %q, want [echo one, echo bad; exit 3] chronological",
			final.Cards[0].Command, final.Cards[1].Command)
	}
	if final.Cards[1].Phase != "failed" {
		t.Errorf("persisted turn 2 card phase = %q, want failed", final.Cards[1].Phase)
	}
}

// TestResumePreservesPersistedTurnCards pins the resume honesty: a resumed
// run preserves the record's persisted cards across its step-boundary
// writes (the plan/act resume path does not build cards), so a later
// transcript still serves the session's cards.
func TestResumePreservesPersistedTurnCards(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	zero := 0
	cards := []session.Card{
		{Command: "echo x", Phase: "executed", Verified: true, ExitCode: &zero, Output: "x\n"},
	}
	rec := session.Record{
		SessionID:     "cards-resume",
		Repo:          fixtureRepo,
		Prompt:        "the request",
		Provider:      "scripted",
		Plan:          []string{"echo x"},
		LastCompleted: -1,
		Status:        session.StatusCancelled,
		Cards:         cards,
	}
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: ShellExecutor{Dir: fixtureRepo}}
	if _, err := ResumeGated(context.Background(), rec, StubResolver{}, ex, nil, st, nil, TrustVerify{}); err != nil {
		t.Fatalf("ResumeGated: %v", err)
	}
	final, err := st.Load("cards-resume")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(final.Cards, cards) {
		t.Errorf("the resumed run dropped or altered the persisted cards:\n got = %+v\nwant = %+v", final.Cards, cards)
	}
}

func intPtr(n int) *int { return &n }
