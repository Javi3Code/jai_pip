// Package redact is PIP's pure credential-redaction pass (wave 7, S2):
// what PIP persists or emits about what it did never carries credentials,
// and a redaction is visible, never silent.
//
// Redact rewrites the pinned credential shapes to [REDACTED]:
//
//   - Bearer <token>
//   - sk-… / sk_live_… style keys
//   - ghp_ / gho_ / github_pat_ tokens
//   - AKIA… AWS access keys
//   - KEY= / PASSWORD= / TOKEN= / SECRET= / API_KEY= assignments (the key is
//     kept and only the value is redacted)
//   - PEM private-key blocks (BEGIN … PRIVATE KEY … END … PRIVATE KEY)
//
// Non-secret text is returned byte-identical: no rewrite, no marker. When
// at least one secret was redacted the result ends with the visible marker
// " … [N secret(s) redacted]" naming the honest count. The function is pure
// and deterministic and never touches the network, disk or process state.
//
// Redaction is idempotent under composition: an already canonical redacted
// string can be redacted again inside a fresh one (an uncertain question is
// built from a redacted command that already carries its own marker), so a
// canonical marker is normalized away after the credential passes — but
// only when an existing placeholder survives them, and the count is then
// the number of placeholders actually present in the output, never the
// number quoted by the marker. A fresh redaction may subsume an existing
// placeholder (a quoted value or PEM block redacted whole); a subsumed
// placeholder is not a second redaction. The result ends with exactly one
// honest marker whose count matches the placeholders present.
package redact

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	pemBlockRe = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)

	// Assignments keep the key and redact the value. The key is an env-style
	// name ending in KEY/PASSWORD/TOKEN/SECRET (with optional UPPER_ prefixes
	// such as API_KEY or GITHUB_TOKEN) followed by "=". A Bearer value is
	// consumed whole so its token cannot survive as a trailing word. The bare
	// value class excludes quote characters so a quote that ends a quoted
	// command string (echo "API_KEY=X") stays outside the redaction instead
	// of being absorbed into the redacted value.
	assignmentRe = regexp.MustCompile(`(?i)\b((?:[A-Za-z0-9]+_)*(?:API_KEY|KEY|PASSWORD|TOKEN|SECRET))(\s*=\s*)((?i:Bearer\s+)?(?:"[^"\n]*"|'[^'\n]*'|[^\s,;"']+))`)

	bearerRe = regexp.MustCompile(`\bBearer\s+(\[REDACTED\]|[A-Za-z0-9._~+/=-]{4,})`)
	skKeyRe  = regexp.MustCompile(`\bsk[-_][A-Za-z0-9_-]{4,}`)
	ghTokRe  = regexp.MustCompile(`\b(?:ghp|gho|github_pat)_[A-Za-z0-9_]{4,}`)
	awsKeyRe = regexp.MustCompile(`\bAKIA[0-9A-Z]{8,}\b`)

	// markerRe matches this package's own canonical visible marker
	// (" … [N secret(s) redacted]"). The quoted number is format evidence
	// only — it is never trusted as a count, so a badge-format literal in
	// ordinary prose can never inflate a count or overflow the carry.
	markerRe = regexp.MustCompile(` … \[[0-9]+ secret\(s\) redacted\]`)

	redactedPlaceholder = "[REDACTED]"
)

// Redact rewrites every credential shape in s to [REDACTED] and returns the
// redacted text plus the number of secrets redacted. Text without any
// credential is returned byte-identical with count 0 and no marker; when
// count > 0 the result ends with the visible marker
// " … [N secret(s) redacted]".
//
// Idempotent composition (wave 7 advisory): a canonical marker already
// present in s — at the end (re-redaction of canonical output) or mid-string
// (an already-redacted command composed into a fresh question/reason) — is
// normalized away only when an existing [REDACTED] placeholder survives the
// credential passes, the evidence that a redaction really happened and was
// not subsumed by a fresh one (a quoted value or PEM block redacted whole
// consumes its placeholder and any marker inside it). The count is then the
// number of placeholders actually present in the output — surviving
// existing plus fresh — never the number quoted by the marker: a
// badge-format literal in ordinary prose (no surviving placeholder) is left
// byte-identical, a badge next to a fresh secret cannot inflate its count,
// and no untrusted integer arithmetic can overflow the carry. Plain text
// carries no provenance, so a badge literal without surviving placeholder
// evidence is indistinguishable from PIP's own marker and is never treated
// as one.
func Redact(s string) (string, int) {
	out := s
	count := 0

	// PEM blocks first: the whole block is one secret and its body may
	// contain text that resembles other shapes.
	out, n := replaceMatches(pemBlockRe, out, func(string) (string, bool) {
		return redactedPlaceholder, true
	})
	count += n

	// Assignments before loose token patterns so an assignment's value is
	// redacted as one secret (the key is kept). An already-redacted value
	// is left untouched.
	out, n = replaceMatches(assignmentRe, out, func(match string) (string, bool) {
		sub := assignmentRe.FindStringSubmatch(match)
		if len(sub) < 4 {
			return match, false
		}
		key, sep, value := sub[1], sub[2], sub[3]
		trimmed := strings.Trim(value, "\"'")
		if trimmed == redactedPlaceholder {
			return match, false
		}
		return key + sep + redactedPlaceholder, true
	})
	count += n

	// Bearer tokens: keep the scheme word, redact the token.
	out, n = replaceMatches(bearerRe, out, func(match string) (string, bool) {
		sub := bearerRe.FindStringSubmatch(match)
		if len(sub) < 2 || sub[1] == redactedPlaceholder {
			return match, false
		}
		return "Bearer " + redactedPlaceholder, true
	})
	count += n

	for _, re := range []*regexp.Regexp{skKeyRe, ghTokRe, awsKeyRe} {
		out, n = replaceMatches(re, out, func(string) (string, bool) {
			return redactedPlaceholder, true
		})
		count += n
	}

	// Idempotent composition: normalize the canonical marker away only when
	// an existing placeholder survived the passes above (a fresh redaction
	// may have subsumed it whole). The count is then the placeholders
	// actually present in the output — surviving existing plus fresh — never
	// the number quoted by the marker. Without surviving evidence the marker
	// is ordinary prose: the text is left untouched and only the fresh count
	// stands.
	if markerRe.MatchString(s) {
		if placeholders := strings.Count(out, redactedPlaceholder); placeholders > count {
			out = markerRe.ReplaceAllString(out, "")
			count = strings.Count(out, redactedPlaceholder)
		}
	}

	if count > 0 {
		out += fmt.Sprintf(" … [%d secret(s) redacted]", count)
	}
	return out, count
}

// replaceMatches replaces every match of re in s with the result of fn;
// fn reports whether the match was really a secret (false leaves the match
// verbatim and uncounted). It returns the rewritten text and the count.
func replaceMatches(re *regexp.Regexp, s string, fn func(match string) (string, bool)) (string, int) {
	matches := re.FindAllStringIndex(s, -1)
	if len(matches) == 0 {
		return s, 0
	}
	var b strings.Builder
	b.Grow(len(s))
	last := 0
	count := 0
	for _, loc := range matches {
		b.WriteString(s[last:loc[0]])
		match := s[loc[0]:loc[1]]
		repl, ok := fn(match)
		if ok {
			b.WriteString(repl)
			count++
		} else {
			b.WriteString(match)
		}
		last = loc[1]
	}
	b.WriteString(s[last:])
	return b.String(), count
}
