package redact

// Tests for the credential redaction pass (wave 7, S2): every listed
// credential shape is rewritten to [REDACTED], assignments keep their key,
// PEM private-key blocks are removed whole, the visible marker carries the
// honest count, and non-secret text is never rewritten. Planted fake
// secrets only — never a real credential.

import (
	"fmt"
	"strings"
	"testing"
)

func marker(n int) string {
	return fmt.Sprintf(" … [%d secret(s) redacted]", n)
}

// TestRedactCredentialShapes pins every listed credential shape and the
// honest marker: the secret never survives, [REDACTED] replaces it, the
// marker ends the stored text and names the exact count.
func TestRedactCredentialShapes(t *testing.T) {
	cases := []struct {
		name       string
		in         string
		secret     string
		wantSubstr string
		wantCount  int
	}{
		{
			name:       "bearer token",
			in:         "Authorization: Bearer fake-bearer-token-123456",
			secret:     "fake-bearer-token-123456",
			wantSubstr: "Bearer [REDACTED]",
			wantCount:  1,
		},
		{
			name:       "sk key",
			in:         "config value sk-fake1234567890abcdef here",
			secret:     "sk-fake1234567890abcdef",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "sk_live key",
			in:         "stripe key sk_live_fake1234567890abcdef here",
			secret:     "sk_live_fake1234567890abcdef",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "ghp token",
			in:         "token ghp_fake1234567890abcdefabcdef here",
			secret:     "ghp_fake1234567890abcdefabcdef",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "gho token",
			in:         "token gho_fake1234567890abcdefabcdef here",
			secret:     "gho_fake1234567890abcdefabcdef",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "github_pat token",
			in:         "token github_pat_fake1234567890abcdefabcdef here",
			secret:     "github_pat_fake1234567890abcdefabcdef",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "aws access key",
			in:         "aws AKIAIOSFODNN7EXAMPLE here",
			secret:     "AKIAIOSFODNN7EXAMPLE",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "KEY assignment keeps key",
			in:         "KEY=fake-key-value-123456",
			secret:     "fake-key-value-123456",
			wantSubstr: "KEY=[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "PASSWORD assignment keeps key",
			in:         "PASSWORD=fake-password-123456",
			secret:     "fake-password-123456",
			wantSubstr: "PASSWORD=[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "TOKEN assignment keeps key",
			in:         "TOKEN=fake-token-123456",
			secret:     "fake-token-123456",
			wantSubstr: "TOKEN=[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "SECRET assignment keeps key",
			in:         "SECRET=fake-secret-123456",
			secret:     "fake-secret-123456",
			wantSubstr: "SECRET=[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "API_KEY assignment keeps key",
			in:         "API_KEY=fake-api-key-123456",
			secret:     "fake-api-key-123456",
			wantSubstr: "API_KEY=[REDACTED]",
			wantCount:  1,
		},
		{
			name:       "PEM private key block",
			in:         "before\n-----BEGIN RSA PRIVATE KEY-----\nfake-base64-line-1\nfake-base64-line-2\n-----END RSA PRIVATE KEY-----\nafter",
			secret:     "fake-base64-line-1",
			wantSubstr: "before\n[REDACTED]\nafter",
			wantCount:  1,
		},
		{
			name:       "OPENSSH private key block",
			in:         "-----BEGIN OPENSSH PRIVATE KEY-----\nfake-openssh-body\n-----END OPENSSH PRIVATE KEY-----",
			secret:     "fake-openssh-body",
			wantSubstr: "[REDACTED]",
			wantCount:  1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, n := Redact(tc.in)
			if n != tc.wantCount {
				t.Errorf("count = %d, want %d (out: %q)", n, tc.wantCount, out)
			}
			if strings.Contains(out, tc.secret) {
				t.Errorf("redacted text still carries the fake secret %q: %q", tc.secret, out)
			}
			if !strings.Contains(out, tc.wantSubstr) {
				t.Errorf("redacted text = %q, want it to contain %q", out, tc.wantSubstr)
			}
			if !strings.HasSuffix(out, marker(tc.wantCount)) {
				t.Errorf("redacted text = %q, want it to end with %q", out, marker(tc.wantCount))
			}
		})
	}
}

// TestRedactQuotedAssignmentsKeepTheirQuotes pins the quote-preservation
// rule (wave 7, S2 follow-up): when an assignment's value ends at a quote,
// the quote is never absorbed into the redacted value — it stays outside
// the redaction so a quoted command line keeps its quotes and the honest
// marker count is unchanged. Planted fake secrets only.
func TestRedactQuotedAssignmentsKeepTheirQuotes(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		secret    string
		wantOut   string
		wantCount int
	}{
		{
			name:      "double-quoted assignment in a command string",
			in:        `echo "API_KEY=fake-quoted-key-123456" exited 0:`,
			secret:    "fake-quoted-key-123456",
			wantOut:   `echo "API_KEY=[REDACTED]" exited 0:`,
			wantCount: 1,
		},
		{
			name:      "single-quoted assignment in a command string",
			in:        `echo 'PASSWORD=fake-quoted-password-123456' exited 0:`,
			secret:    "fake-quoted-password-123456",
			wantOut:   `echo 'PASSWORD=[REDACTED]' exited 0:`,
			wantCount: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, n := Redact(tc.in)
			if n != tc.wantCount {
				t.Errorf("count = %d, want %d (out: %q)", n, tc.wantCount, out)
			}
			if strings.Contains(out, tc.secret) {
				t.Errorf("redacted text still carries the fake secret %q: %q", tc.secret, out)
			}
			if !strings.HasPrefix(out, tc.wantOut) {
				t.Errorf("redacted text = %q, want it to start with %q", out, tc.wantOut)
			}
			if !strings.HasSuffix(out, marker(tc.wantCount)) {
				t.Errorf("redacted text = %q, want it to end with %q", out, marker(tc.wantCount))
			}
		})
	}
}

// TestRedactHonestMarkerCount pins the count when several secrets appear in
// one text: the marker names the real number of redacted secrets.
func TestRedactHonestMarkerCount(t *testing.T) {
	in := "PASSWORD=fake-password-123456\nBearer fake-bearer-token-123456\ntoken ghp_fake1234567890abcdefabcdef"
	out, n := Redact(in)
	if n != 3 {
		t.Fatalf("count = %d, want 3 (out: %q)", n, out)
	}
	for _, secret := range []string{"fake-password-123456", "fake-bearer-token-123456", "ghp_fake1234567890abcdefabcdef"} {
		if strings.Contains(out, secret) {
			t.Errorf("redacted text still carries %q: %q", secret, out)
		}
	}
	if !strings.HasSuffix(out, marker(3)) {
		t.Errorf("redacted text = %q, want it to end with %q", out, marker(3))
	}
}

// TestRedactLeavesNonSecretTextUntouched pins the never-silent-rewrite rule:
// ordinary text without credentials is returned byte-identical, count 0 and
// no marker.
func TestRedactLeavesNonSecretTextUntouched(t *testing.T) {
	cases := []string{
		"hello world\nno credentials here",
		"this is a task-runner note with the word monkey in it",
		"go test ./internal/agent ./internal/serve",
		"",
	}
	for _, in := range cases {
		out, n := Redact(in)
		if n != 0 {
			t.Errorf("Redact(%q) count = %d, want 0", in, n)
		}
		if out != in {
			t.Errorf("Redact(%q) = %q, want it byte-identical", in, out)
		}
		if strings.Contains(out, "redacted") {
			t.Errorf("Redact(%q) added a marker with no secret: %q", in, out)
		}
	}
}

// TestRedactIsIdempotentOnCanonicalOutput pins the idempotent-composition
// rule (wave 7 advisory): redacting an already canonical redacted output
// again keeps the text byte-identical and the count honest — the carried
// count equals the [REDACTED] placeholders actually present, never 0. The
// marker is this package's own canonical format, so re-redaction strips it
// and carries its count through instead of dropping it. Planted fake
// secrets only.
func TestRedactIsIdempotentOnCanonicalOutput(t *testing.T) {
	in := "config API_KEY=fake-api-key-123456 here"
	first, n1 := Redact(in)
	if n1 != 1 {
		t.Fatalf("first Redact count = %d, want 1 (out: %q)", n1, first)
	}
	second, n2 := Redact(first)
	if second != first {
		t.Errorf("re-redacted text = %q, want it byte-identical to %q", second, first)
	}
	if n2 != n1 {
		t.Errorf("re-redacted count = %d, want %d: the carried marker count must survive re-redaction", n2, n1)
	}
	if placeholders := strings.Count(second, "[REDACTED]"); n2 != placeholders {
		t.Errorf("re-redacted count = %d, want %d: the count must match the [REDACTED] placeholders actually present", n2, placeholders)
	}
}

// TestRedactCompositionCarriesEmbeddedMarker pins the composition rule
// (wave 7 advisory): an uncertain question is built from an already
// redacted command, so the composed string carries the canonical marker
// mid-string. Redacting the composed string again must end with exactly one
// canonical trailing marker whose count matches the placeholders actually
// present — the embedded marker is stripped and its count carried through,
// never left mid-string and never dropped. This mirrors
// agent.uncertainQuestion(safeCmd) followed by the redaction pass. Planted
// fake secrets only.
func TestRedactCompositionCarriesEmbeddedMarker(t *testing.T) {
	cmd := "echo API_KEY=fake-composed-key-123456"
	safeCmd, n := Redact(cmd)
	if n != 1 {
		t.Fatalf("command Redact count = %d, want 1 (out: %q)", n, safeCmd)
	}
	question := fmt.Sprintf("The guard could not judge %q safely. Could you reformulate the command or run it yourself?", safeCmd)
	out, count := Redact(question)
	if strings.Contains(out, "fake-composed-key-123456") {
		t.Errorf("composed text still carries the fake secret: %q", out)
	}
	if !strings.HasSuffix(out, marker(1)) {
		t.Errorf("composed text = %q, want it to end with the single canonical marker %q", out, marker(1))
	}
	if got := strings.Count(out, "secret(s) redacted]"); got != 1 {
		t.Errorf("composed text = %q, want exactly one marker, got %d (the embedded marker must not survive mid-string)", out, got)
	}
	if placeholders := strings.Count(out, "[REDACTED]"); count != placeholders {
		t.Errorf("composed count = %d, want %d: the count must match the placeholders actually present", count, placeholders)
	}
}

// TestRedactRawSecretRemovedWhenFreshAndNestedCombined pins the combined
// composition case: fresh text carrying a new secret composed around an
// already canonical redacted segment. Both secrets must be absent, the
// result must end with exactly one canonical marker, and the count must
// equal the placeholders actually present (the carried count plus the new
// redaction). Planted fake secrets only.
func TestRedactRawSecretRemovedWhenFreshAndNestedCombined(t *testing.T) {
	nestedSafe, n := Redact("token ghp_fake1234567890abcdefabcdef")
	if n != 1 {
		t.Fatalf("nested Redact count = %d, want 1 (out: %q)", n, nestedSafe)
	}
	combined := fmt.Sprintf("run %q then export PASSWORD=fake-combined-password-123456", nestedSafe)
	out, count := Redact(combined)
	for _, secret := range []string{"ghp_fake1234567890abcdefabcdef", "fake-combined-password-123456"} {
		if strings.Contains(out, secret) {
			t.Errorf("combined text still carries the fake secret %q: %q", secret, out)
		}
	}
	if !strings.HasSuffix(out, marker(2)) {
		t.Errorf("combined text = %q, want it to end with the single canonical marker %q", out, marker(2))
	}
	if got := strings.Count(out, "secret(s) redacted]"); got != 1 {
		t.Errorf("combined text = %q, want exactly one marker, got %d", out, got)
	}
	if placeholders := strings.Count(out, "[REDACTED]"); count != placeholders {
		t.Errorf("combined count = %d, want %d: the count must match the placeholders actually present", count, placeholders)
	}
}

// TestRedactBadgeProseWithoutPlaceholdersIsUntouched pins the provenance
// limit of plain text (wave 7 advisory follow-up): a badge-format literal
// in ordinary prose — the exact " … [N secret(s) redacted]" shape but with
// no [REDACTED] placeholder anywhere — carries no evidence of a real
// redaction, so it is never stripped, moved or counted: the text stays
// byte-identical with count 0, exactly as before the marker handling
// existed. Planted fake secrets only.
func TestRedactBadgeProseWithoutPlaceholdersIsUntouched(t *testing.T) {
	in := "Help: … [9 secret(s) redacted] is the badge."
	out, n := Redact(in)
	if n != 0 {
		t.Errorf("Redact(%q) count = %d, want 0: a badge literal without placeholders is not a redaction", in, n)
	}
	if out != in {
		t.Errorf("Redact(%q) = %q, want it byte-identical: marker-only prose must not be moved or stripped", in, out)
	}
}

// TestRedactBadgeProseNextToFreshSecretDoesNotInflateCount pins the
// inflation rule (wave 7 advisory follow-up): a badge-format literal next
// to a fresh synthetic secret must not inflate that secret's trailing
// count — the count names the redactions that really happened (the fresh
// secret only), and the prose badge is left untouched (no placeholder
// evidence, so it is not PIP's marker). Planted fake secrets only.
func TestRedactBadgeProseNextToFreshSecretDoesNotInflateCount(t *testing.T) {
	in := "Help: … [9 secret(s) redacted] is the badge. TOKEN=fake-badge-adjacent-key-1"
	out, n := Redact(in)
	if strings.Contains(out, "fake-badge-adjacent-key-1") {
		t.Errorf("redacted text still carries the fake secret: %q", out)
	}
	if n != 1 {
		t.Errorf("count = %d, want 1: the badge literal must not inflate the fresh secret's count (out: %q)", n, out)
	}
	if !strings.HasSuffix(out, marker(1)) {
		t.Errorf("redacted text = %q, want it to end with %q", out, marker(1))
	}
	if !strings.Contains(out, "… [9 secret(s) redacted]") {
		t.Errorf("redacted text = %q, want the prose badge left untouched", out)
	}
}

// TestRedactCarriedCountIsThePlaceholderCount pins the trust rule (wave 7
// advisory follow-up): the count carried through composition is the number
// of [REDACTED] placeholders actually present, never the number quoted by
// the marker — a marker quoting a different count than the placeholders is
// normalized to the honest placeholder count. Planted fake secrets only.
func TestRedactCarriedCountIsThePlaceholderCount(t *testing.T) {
	in := "x [REDACTED] … [5 secret(s) redacted]"
	out, n := Redact(in)
	if n != 1 {
		t.Errorf("count = %d, want 1: the carried count must be the placeholder count, not the marker's quoted 5 (out: %q)", n, out)
	}
	if !strings.HasSuffix(out, marker(1)) {
		t.Errorf("redacted text = %q, want it to end with %q", out, marker(1))
	}
}

// TestRedactMarkerCountsNeverOverflowTheCarriedCount pins the overflow
// guard (wave 7 advisory follow-up): repeated badge literals quoting huge
// counts must never accumulate into the carried count — the count is
// derived from the placeholders actually present, so no untrusted integer
// arithmetic can overflow it. Planted fake secrets only.
func TestRedactMarkerCountsNeverOverflowTheCarriedCount(t *testing.T) {
	in := "x [REDACTED]" + strings.Repeat(" … [9223372036854775807 secret(s) redacted]", 3)
	out, n := Redact(in)
	if n != 1 {
		t.Errorf("count = %d, want 1: huge quoted marker counts must never enter the carried count (out: %q)", n, out)
	}
	if !strings.HasSuffix(out, marker(1)) {
		t.Errorf("redacted text = %q, want it to end with %q", out, marker(1))
	}
}

// TestRedactSubsumedPlaceholdersAreNotDoubleCounted pins the subsumption
// rule (wave 7 advisory follow-up, verifier blocker): a fresh redaction can
// consume an existing [REDACTED] placeholder whole — a quoted assignment
// value or a PEM block that swallows it — and the marker quoted inside such
// a value goes with it. Only placeholders that SURVIVE in the output
// contribute to the count: a normal string input with one resulting
// placeholder must never display two, and the count must match the
// baseline (a subsumed placeholder is not a second redaction). Planted fake
// secrets only.
func TestRedactSubsumedPlaceholdersAreNotDoubleCounted(t *testing.T) {
	cases := []struct {
		name      string
		in        string
		wantOut   string
		wantCount int
	}{
		{
			name:      "quoted value subsumes an embedded placeholder and its marker",
			in:        `TOKEN="a [REDACTED] b … [1 secret(s) redacted]"`,
			wantOut:   `TOKEN=[REDACTED] … [1 secret(s) redacted]`,
			wantCount: 1,
		},
		{
			name:      "fresh PEM block subsumes an embedded placeholder",
			in:        "-----BEGIN RSA PRIVATE KEY-----\nfake [REDACTED] body\n-----END RSA PRIVATE KEY-----",
			wantOut:   "[REDACTED] … [1 secret(s) redacted]",
			wantCount: 1,
		},
		{
			name:      "PEM block subsumes a placeholder beside a surviving marker",
			in:        "-----BEGIN RSA PRIVATE KEY-----\nfake [REDACTED] body\n-----END RSA PRIVATE KEY----- … [1 secret(s) redacted]",
			wantOut:   "[REDACTED] … [1 secret(s) redacted] … [1 secret(s) redacted]",
			wantCount: 1,
		},
		{
			name:      "quoted value subsumes a placeholder while another placeholder survives",
			in:        `TOKEN="a [REDACTED] b … [1 secret(s) redacted]" and KEY=[REDACTED]`,
			wantOut:   `TOKEN=[REDACTED] and KEY=[REDACTED] … [2 secret(s) redacted]`,
			wantCount: 2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, n := Redact(tc.in)
			if n != tc.wantCount {
				t.Errorf("count = %d, want %d (out: %q)", n, tc.wantCount, out)
			}
			if out != tc.wantOut {
				t.Errorf("out = %q, want %q", out, tc.wantOut)
			}
			if placeholders := strings.Count(out, "[REDACTED]"); n != placeholders {
				t.Errorf("count = %d, want %d: the count must match the placeholders actually present in the output", n, placeholders)
			}
		})
	}
}

// TestRedactIsPureAndDeterministic pins the pure contract: the same input
// always yields the same output and count.
func TestRedactIsPureAndDeterministic(t *testing.T) {
	in := "API_KEY=fake-api-key-123456 and AKIAIOSFODNN7EXAMPLE"
	a, na := Redact(in)
	b, nb := Redact(in)
	if a != b || na != nb {
		t.Errorf("Redact not deterministic: (%q,%d) vs (%q,%d)", a, na, b, nb)
	}
}
