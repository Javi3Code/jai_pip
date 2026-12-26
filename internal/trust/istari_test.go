package trust

// Hermetic tests for the trust/provenance transport over jai_istari: a
// fake istari CLI stub (testdata/fake_istari.sh) emits the documented
// sbom/verify artifacts and exit codes (0 ok / 2 usage-error / 5 mismatch),
// so no test needs real python3 or the real istari repo. Every failure path
// is pinned as a named honest error — never a silent fallback, never a fake
// success, and a verify mismatch (exit 5) is never a pass.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeIstariScriptRel is the fake istari CLI stub: it emits the documented
// artifacts from $FAKE_ISTARI_DIR and never touches the real binary, the
// real python3, the network or any machine state.
const fakeIstariScriptRel = "testdata/fake_istari.sh"

// sbomDoc is the documented sbom manifest artifact the stub emits:
// schema istari.saruman.sbom/v1 with the file entries.
const sbomDoc = `{"schema":"istari.saruman.sbom/v1","tool":"saruman","file_count":1,"files":[{"path":"a.txt","size":2,"sha256":"2bd806c97f0e00af1a1fc5371d28688862b6c6f1bfda515336fb9cd8d0d84b08"}]}`

// fakeIstari prepares the fake istari CLI stub and returns an adapter wired
// to it (Root = the response directory, PythonBin = the stub) plus the
// response directory. The stub is invoked as `<python> -m istari.saruman
// <cmd> ...`, exactly the documented CLI surface.
func fakeIstari(t *testing.T, sbomOut string, sbomExit int, verifyOut string, verifyExit int) (*IstariAdapter, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FAKE_ISTARI_DIR", dir)
	src, err := filepath.Abs(fakeIstariScriptRel)
	if err != nil {
		t.Fatalf("resolve fake istari script: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read fake istari script: %v", err)
	}
	stub := filepath.Join(dir, "istari-stub")
	if err := os.WriteFile(stub, data, 0o755); err != nil {
		t.Fatalf("write fake istari stub: %v", err)
	}
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	write("sbom.out", sbomOut)
	write("sbom.exit", itoa(sbomExit))
	write("verify.out", verifyOut)
	write("verify.exit", itoa(verifyExit))
	return &IstariAdapter{Root: dir, PythonBin: stub}, dir
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := ""
	for n > 0 {
		digits = string(rune('0'+n%10)) + digits
		n /= 10
	}
	return digits
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

// TestRecordBuildsSbomRoundTrip pins the sbom record round-trip: Record
// invokes the documented CLI surface (`-m istari.saruman sbom <dir> --out
// <manifest>`) with PYTHONPATH pointing at the declared istari repo root,
// and returns the manifest artifact the backend wrote — the file on disk
// carries the backend's document verbatim.
func TestRecordBuildsSbomRoundTrip(t *testing.T) {
	a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
	repo := t.TempDir()
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	doc, err := a.Record(t.Context(), repo, manifest)
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if doc != sbomDoc {
		t.Errorf("Record document = %q, want the backend's manifest artifact", doc)
	}
	// The manifest artifact on disk carries the backend's document.
	onDisk := readFile(t, manifest)
	if onDisk != sbomDoc {
		t.Errorf("manifest artifact on disk = %q, want the backend's document", onDisk)
	}
	// The invocation ran the documented CLI surface with the manifest path.
	calls := readFile(t, filepath.Join(dir, "calls.log"))
	want := "-m istari.saruman sbom " + repo + " --out " + manifest
	if !strings.Contains(calls, want) {
		t.Errorf("calls.log does not carry the documented sbom invocation %q:\n%s", want, calls)
	}
	// PYTHONPATH points at the declared istari repo root.
	pythonpath := readFile(t, filepath.Join(dir, "pythonpath.log"))
	if !strings.Contains(pythonpath, dir) {
		t.Errorf("pythonpath.log does not carry the istari root %q:\n%s", dir, pythonpath)
	}
}

// TestVerifyPass pins the verify pass: exit 0 is a pass and the backend's
// public document comes back verbatim.
func TestVerifyPass(t *testing.T) {
	a, _ := fakeIstari(t, sbomDoc, 0, `{"status":"ok"}`, 0)
	doc, err := a.Verify(t.Context(), "repo", "manifest.json")
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if doc != `{"status":"ok"}` {
		t.Errorf("Verify document = %q, want the backend's public document", doc)
	}
}

// TestVerifyMismatchIsATrustFailure pins the fail-closed rule: exit 5 is a
// trust failure (a named *TrustMismatchError), never a pass — and the error
// names the backend, the directory and the manifest.
func TestVerifyMismatchIsATrustFailure(t *testing.T) {
	a, dir := fakeIstari(t, sbomDoc, 0, "", 5)
	if err := os.WriteFile(filepath.Join(dir, "verify.err"), []byte("sha256 mismatch: a.txt\n"), 0o644); err != nil {
		t.Fatalf("write verify.err: %v", err)
	}
	doc, err := a.Verify(t.Context(), "repo", "manifest.json")
	if err == nil {
		t.Fatalf("Verify with exit 5: expected a trust failure, got nil (a fake success), doc %q", doc)
	}
	if doc != "" {
		t.Errorf("Verify with exit 5 returned a document: %q", doc)
	}
	var mismatch *TrustMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("Verify error is not a *TrustMismatchError: %v", err)
	}
	for _, want := range []string{"mismatch", "jai_istari", "repo", "manifest.json"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("trust failure error does not name %q:\n%s", want, err)
		}
	}
}

// TestVerifyUsageErrorIsNamedError pins the fail-closed rule for tooling
// errors: exit 2 is a named usage/tooling error — never a trust mismatch,
// never a pass.
func TestVerifyUsageErrorIsNamedError(t *testing.T) {
	a, _ := fakeIstari(t, sbomDoc, 0, "", 2)
	_, err := a.Verify(t.Context(), "repo", "manifest.json")
	if err == nil {
		t.Fatal("Verify with exit 2: expected a named error, got nil (a fake success)")
	}
	var mismatch *TrustMismatchError
	if errors.As(err, &mismatch) {
		t.Errorf("exit 2 reported as a trust mismatch — the error must name a usage/tooling failure:\n%v", err)
	}
	for _, want := range []string{"jai_istari", "exit 2"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("usage error does not name %q:\n%s", want, err)
		}
	}
}

// TestMissingIstariRootFailsHonestly pins the fail-closed rule for the
// declaration env: a missing PIP_ISTARI_ROOT is a named honest error — the
// transport refuses to fall back or invent a root, and no invocation
// happens.
func TestMissingIstariRootFailsHonestly(t *testing.T) {
	t.Setenv("PIP_ISTARI_ROOT", "")
	a := &IstariAdapter{PythonBin: filepath.Join(t.TempDir(), "never-invoked")}
	_, err := a.Record(t.Context(), "repo", "manifest.json")
	if err == nil {
		t.Fatal("Record without PIP_ISTARI_ROOT: expected a named error, got nil (a fake success)")
	}
	if !strings.Contains(err.Error(), "PIP_ISTARI_ROOT") {
		t.Errorf("error does not name the declaration env PIP_ISTARI_ROOT:\n%s", err)
	}
	if !strings.Contains(err.Error(), "jai_istari") {
		t.Errorf("error does not name the backend:\n%s", err)
	}
}

// TestIstariRootMustBeAnExistingDirectory pins the fail-closed rule for a
// declared root that does not exist: a named honest error, never an
// invocation against a phantom root.
func TestIstariRootMustBeAnExistingDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-root")
	a := &IstariAdapter{Root: missing, PythonBin: filepath.Join(t.TempDir(), "never-invoked")}
	_, err := a.Record(t.Context(), "repo", "manifest.json")
	if err == nil {
		t.Fatal("Record with a missing root directory: expected a named error, got nil")
	}
	if !strings.Contains(err.Error(), missing) {
		t.Errorf("error does not name the missing root %q:\n%s", missing, err)
	}
}

// TestMissingPython3FailsHonestly pins the fail-closed rule for a missing
// python3: a named honest error naming the backend and the missing binary —
// never a silent fallback, never a fake success.
func TestMissingPython3FailsHonestly(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // hermetic: no python3 anywhere
	a := &IstariAdapter{Root: t.TempDir()}
	_, err := a.Record(t.Context(), "repo", "manifest.json")
	if err == nil {
		t.Fatal("Record without python3: expected a named error, got nil (a fake success)")
	}
	for _, want := range []string{"jai_istari", "python3"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not name %q:\n%s", want, err)
		}
	}
}

// TestMalformedManifestFailsHonestly pins the fail-closed rule for the
// manifest artifact: a malformed JSON artifact (or one declaring the wrong
// schema) fails with a named honest error — never a silent acceptance.
func TestMalformedManifestFailsHonestly(t *testing.T) {
	t.Run("not json", func(t *testing.T) {
		a, _ := fakeIstari(t, "this is not json", 0, "", 0)
		_, err := a.Record(t.Context(), "repo", filepath.Join(t.TempDir(), "manifest.json"))
		if err == nil {
			t.Fatal("Record with a malformed manifest: expected a named error, got nil (a fake success)")
		}
		if !strings.Contains(err.Error(), "manifest") {
			t.Errorf("error does not name the manifest artifact:\n%s", err)
		}
	})
	t.Run("wrong schema", func(t *testing.T) {
		a, _ := fakeIstari(t, `{"schema":"other.schema/v9"}`, 0, "", 0)
		_, err := a.Record(t.Context(), "repo", filepath.Join(t.TempDir(), "manifest.json"))
		if err == nil {
			t.Fatal("Record with a wrong-schema manifest: expected a named error, got nil")
		}
		if !strings.Contains(err.Error(), SbomSchema) {
			t.Errorf("error does not name the expected schema %q:\n%s", SbomSchema, err)
		}
	})
	t.Run("backend wrote no artifact", func(t *testing.T) {
		a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
		if err := os.WriteFile(filepath.Join(dir, "sbom.nowrite"), nil, 0o644); err != nil {
			t.Fatalf("write sbom.nowrite: %v", err)
		}
		_, err := a.Record(t.Context(), "repo", filepath.Join(t.TempDir(), "manifest.json"))
		if err == nil {
			t.Fatal("Record with no manifest artifact written: expected a named error, got nil (a fake success)")
		}
		if !strings.Contains(err.Error(), "manifest") {
			t.Errorf("error does not name the missing manifest artifact:\n%s", err)
		}
	})
}

// manifestDocOfExactSize builds a well-formed istari.saruman.sbom/v1
// document of exactly n bytes: the declared schema plus a padding field,
// so a boundary test can pin the ingestion ceiling from both sides.
func manifestDocOfExactSize(t *testing.T, n int) string {
	t.Helper()
	prefix := `{"schema":"` + SbomSchema + `","pad":"`
	suffix := `"}`
	if n <= len(prefix)+len(suffix) {
		t.Fatalf("size %d is too small for a manifest document", n)
	}
	return prefix + strings.Repeat("x", n-len(prefix)-len(suffix)) + suffix
}

// TestRecordEnforcesManifestIngestionBound pins the A8 rule: the declared
// maxManifestBytes ingestion ceiling is enforced on the FILE path too — the
// manifest artifact the backend wrote is read back bounded, exactly like the
// stdout path. An artifact over the ceiling fails with the named honest
// error (never a fake success, never unbounded ingestion); one exactly at
// the ceiling passes.
func TestRecordEnforcesManifestIngestionBound(t *testing.T) {
	writeArtifact := func(t *testing.T, dir, doc string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "sbom.artifact"), []byte(doc), 0o644); err != nil {
			t.Fatalf("write sbom.artifact: %v", err)
		}
	}
	t.Run("over the bound fails with the named error", func(t *testing.T) {
		huge := manifestDocOfExactSize(t, maxManifestBytes+1)
		// The child's stdout stays small (sbom.out): only the manifest
		// artifact the backend wrote is over the bound — the FILE path.
		a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
		writeArtifact(t, dir, huge)
		manifest := filepath.Join(t.TempDir(), "manifest.json")
		doc, err := a.Record(t.Context(), "repo", manifest)
		if err == nil {
			t.Fatalf("Record with a %d-byte manifest artifact: expected the ingestion-bound failure, got nil (a fake success), doc %d bytes", len(huge), len(doc))
		}
		if doc != "" {
			t.Errorf("Record with an over-bound manifest returned a document: %d bytes", len(doc))
		}
		for _, want := range []string{"manifest", "ingestion bound", "jai_istari"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error does not name %q:\n%s", want, err)
			}
		}
	})
	t.Run("exactly at the bound passes", func(t *testing.T) {
		doc := manifestDocOfExactSize(t, maxManifestBytes)
		a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
		writeArtifact(t, dir, doc)
		manifest := filepath.Join(t.TempDir(), "manifest.json")
		got, err := a.Record(t.Context(), "repo", manifest)
		if err != nil {
			t.Fatalf("Record with a %d-byte manifest artifact (exactly at the bound): %v", maxManifestBytes, err)
		}
		if got != doc {
			t.Errorf("Record returned %d bytes, want the backend's %d-byte manifest artifact", len(got), len(doc))
		}
	})
}

// TestFailureDetailCarriesBackendStderr pins the A10 rule: the child's
// stderr is captured (bounded, the same ingestion discipline) and included
// in the failure Detail — a mismatch (exit 5) or a usage/tooling error
// (exit 2) names the backend's diagnostics instead of degrading to "no
// output".
func TestFailureDetailCarriesBackendStderr(t *testing.T) {
	t.Run("mismatch detail names the backend stderr", func(t *testing.T) {
		a, dir := fakeIstari(t, sbomDoc, 0, "", 5)
		if err := os.WriteFile(filepath.Join(dir, "verify.err"), []byte("sha256 mismatch: a.txt\n"), 0o644); err != nil {
			t.Fatalf("write verify.err: %v", err)
		}
		_, err := a.Verify(t.Context(), "repo", "manifest.json")
		var mismatch *TrustMismatchError
		if !errors.As(err, &mismatch) {
			t.Fatalf("Verify error is not a *TrustMismatchError: %v", err)
		}
		if !strings.Contains(mismatch.Detail, "sha256 mismatch: a.txt") {
			t.Errorf("mismatch Detail does not carry the backend stderr:\n%s", mismatch.Detail)
		}
	})
	t.Run("usage error detail names the backend stderr", func(t *testing.T) {
		a, dir := fakeIstari(t, sbomDoc, 0, "", 2)
		if err := os.WriteFile(filepath.Join(dir, "verify.err"), []byte("istari.saruman: error: no such flag --bogus\n"), 0o644); err != nil {
			t.Fatalf("write verify.err: %v", err)
		}
		_, err := a.Verify(t.Context(), "repo", "manifest.json")
		if err == nil {
			t.Fatal("Verify with exit 2: expected a named error, got nil (a fake success)")
		}
		if !strings.Contains(err.Error(), "no such flag --bogus") {
			t.Errorf("usage error does not carry the backend stderr:\n%s", err)
		}
	})
	t.Run("stderr capture is bounded", func(t *testing.T) {
		a, dir := fakeIstari(t, sbomDoc, 0, "", 5)
		big := "sha256 mismatch: a.txt\n" + strings.Repeat("x", 2*maxManifestBytes)
		if err := os.WriteFile(filepath.Join(dir, "verify.err"), []byte(big), 0o644); err != nil {
			t.Fatalf("write verify.err: %v", err)
		}
		_, err := a.Verify(t.Context(), "repo", "manifest.json")
		var mismatch *TrustMismatchError
		if !errors.As(err, &mismatch) {
			t.Fatalf("Verify error is not a *TrustMismatchError: %v", err)
		}
		if len(mismatch.Detail) > 2*maxManifestBytes {
			t.Errorf("mismatch Detail is unbounded: %d bytes for a %d-byte stderr", len(mismatch.Detail), len(big))
		}
		if !strings.Contains(mismatch.Detail, "sha256 mismatch: a.txt") {
			t.Errorf("bounded stderr lost the backend's leading diagnostics:\n%.200s", mismatch.Detail)
		}
	})
}

// TestHungTransportFailsHonestly pins the A11 timeout branch: a call still
// running past the (test-shortened) callTimeout is a hung transport and
// fails with the named honest error — never a hang, never a fake success.
// The writer's seam: callTimeout is unexported and tests may shorten it.
func TestHungTransportFailsHonestly(t *testing.T) {
	a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
	a.callTimeout = 100 * time.Millisecond
	if err := os.WriteFile(filepath.Join(dir, "sbom.hang"), []byte("5"), 0o644); err != nil {
		t.Fatalf("write sbom.hang: %v", err)
	}
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	doc, err := a.Record(t.Context(), "repo", manifest)
	if err == nil {
		t.Fatal("hung transport: expected a named timeout error, got nil (a fake success)")
	}
	if doc != "" {
		t.Errorf("hung transport returned a document: %q", doc)
	}
	for _, want := range []string{"jai_istari", "sbom", "context deadline exceeded"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("timeout error does not name %q:\n%s", want, err)
		}
	}
}

// TestCallerContextFailureIsNamedHonestly pins the A11 ctx.Err() naming
// branch: a caller deadline or a cancelled caller context fails with the
// named honest error — the failure names the backend and the command even
// when the cause is cancellation, never a bare anonymous ctx.Err().
func TestCallerContextFailureIsNamedHonestly(t *testing.T) {
	t.Run("caller deadline", func(t *testing.T) {
		a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
		if err := os.WriteFile(filepath.Join(dir, "sbom.hang"), []byte("5"), 0o644); err != nil {
			t.Fatalf("write sbom.hang: %v", err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		manifest := filepath.Join(t.TempDir(), "manifest.json")
		_, err := a.Record(ctx, "repo", manifest)
		if err == nil {
			t.Fatal("caller deadline: expected a named error, got nil (a fake success)")
		}
		for _, want := range []string{"jai_istari", "sbom", "context deadline exceeded"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("caller-deadline error does not name %q:\n%s", want, err)
			}
		}
	})
	t.Run("caller cancellation", func(t *testing.T) {
		a, _ := fakeIstari(t, sbomDoc, 0, "", 0)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		manifest := filepath.Join(t.TempDir(), "manifest.json")
		_, err := a.Record(ctx, "repo", manifest)
		if err == nil {
			t.Fatal("cancelled caller context: expected a named error, got nil (a fake success)")
		}
		for _, want := range []string{"jai_istari", "sbom", "context canceled"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("cancellation error does not name %q:\n%s", want, err)
			}
		}
	})
}

// TestEmptyArgumentsAreRefused pins the fail-closed rule for empty
// arguments: an empty directory or manifest path is refused with a named
// error before any invocation — never a call against an empty surface.
func TestEmptyArgumentsAreRefused(t *testing.T) {
	a, dir := fakeIstari(t, sbomDoc, 0, "", 0)
	if _, err := a.Record(t.Context(), "  ", filepath.Join(t.TempDir(), "m.json")); err == nil {
		t.Error("Record with an empty directory: expected a named error, got nil")
	}
	if _, err := a.Record(t.Context(), "repo", " "); err == nil {
		t.Error("Record with an empty manifest path: expected a named error, got nil")
	}
	if _, err := a.Verify(t.Context(), "", "m.json"); err == nil {
		t.Error("Verify with an empty directory: expected a named error, got nil")
	}
	if _, err := a.Verify(t.Context(), "repo", ""); err == nil {
		t.Error("Verify with an empty manifest path: expected a named error, got nil")
	}
	// No invocation happened.
	if _, err := os.Stat(filepath.Join(dir, "calls.log")); !os.IsNotExist(err) {
		t.Errorf("expected no invocation, but calls.log exists: %v", err)
	}
}
