package agent

// Tests for the audit redaction on the agent's persisted copies (wave 7,
// S2): card output is redacted before it is stored, the observation text
// stored in the session record is redacted, and the live model-history
// messages keep their text (the model needs them). Planted fake secrets
// only.

import (
	"context"
	"strings"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/session"
)

func TestCardOutputIsRedactedBeforeStored(t *testing.T) {
	p := &scriptedProvider{replies: []string{"PROPOSE CMD: echo creds", "done"}}
	inner := &scriptedExecutor{out: "API_KEY=fake-api-key-123456\nBearer fake-bearer-token-123456\n"}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}
	rep, err := RunGatedConversational(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex)
	if err != nil {
		t.Fatalf("RunGatedConversational: %v", err)
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want one card", rep.Cards)
	}
	out := rep.Cards[0].Output
	for _, secret := range []string{"fake-api-key-123456", "fake-bearer-token-123456"} {
		if strings.Contains(out, secret) {
			t.Errorf("card output still carries the fake secret %q: %q", secret, out)
		}
	}
	if !strings.Contains(out, "API_KEY=[REDACTED]") || !strings.Contains(out, "Bearer [REDACTED]") {
		t.Errorf("card output = %q, want redacted credential shapes", out)
	}
	if !strings.HasSuffix(out, "… [2 secret(s) redacted]") {
		t.Errorf("card output = %q, want the visible marker suffix with count 2", out)
	}
}

func TestStoredObservationRedactedModelHistoryUntouched(t *testing.T) {
	dir := t.TempDir()
	st := session.NewStore(dir)
	p := &scriptedProvider{replies: []string{
		"PROPOSE CMD: echo creds",
		"Done.",
	}}
	inner := &scriptedExecutor{out: "PASSWORD=fake-password-123456\n"}
	ex := GatedExecutor{Guard: &allowGuard{decision: "allow"}, Inner: inner}
	rep, err := RunGatedConversationalEventsPersisted(context.Background(), "p", fixtureRepo, p, StubResolver{}, ex, nil, st, "sess-redact-obs", nil, TrustVerify{})
	if err != nil {
		t.Fatalf("RunGatedConversationalEventsPersisted: %v", err)
	}
	if len(rep.Cards) != 1 {
		t.Fatalf("Cards = %+v, want one card", rep.Cards)
	}
	if strings.Contains(rep.Cards[0].Output, "fake-password-123456") {
		t.Errorf("card output carries the fake secret: %q", rep.Cards[0].Output)
	}

	// The live model history keeps the text: the model needs the real
	// observation (the leaked fake secret rides to the model untouched).
	if len(p.conversations) < 2 {
		t.Fatalf("conversations = %d, want at least 2", len(p.conversations))
	}
	var liveObs string
	for _, m := range p.conversations[1] {
		if m.Role == "observation" {
			liveObs = m.Text
		}
	}
	if !strings.Contains(liveObs, "fake-password-123456") {
		t.Errorf("model history observation was rewritten, want the live text kept: %q", liveObs)
	}
	if strings.Contains(liveObs, "redacted") {
		t.Errorf("model history observation carries a redaction marker: %q", liveObs)
	}

	// The persisted observation copy is redacted with the visible marker.
	rec, err := st.Load("sess-redact-obs")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var storedObs string
	for _, m := range rec.Messages {
		if m.Role == "observation" {
			storedObs = m.Text
			break
		}
	}
	if storedObs == "" {
		t.Fatalf("record messages carry no observation: %+v", rec.Messages)
	}
	if strings.Contains(storedObs, "fake-password-123456") {
		t.Errorf("stored observation still carries the fake secret: %q", storedObs)
	}
	if !strings.Contains(storedObs, "PASSWORD=[REDACTED]") {
		t.Errorf("stored observation = %q, want the assignment key kept and value redacted", storedObs)
	}
	if !strings.HasSuffix(storedObs, "… [1 secret(s) redacted]") {
		t.Errorf("stored observation = %q, want the visible marker suffix", storedObs)
	}
	if len(rec.Cards) != 1 || strings.Contains(rec.Cards[0].Output, "fake-password-123456") || !strings.HasSuffix(rec.Cards[0].Output, "… [1 secret(s) redacted]") {
		t.Errorf("persisted card output = %+v, want redacted with the visible marker", rec.Cards)
	}
}
