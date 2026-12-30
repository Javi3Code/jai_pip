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
