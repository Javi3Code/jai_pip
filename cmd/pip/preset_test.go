package main

// Tests for the `pip preset` subcommand family (PIP-13, S2): show/init/clear
// over the machine-scoped preset store, with the path precedence (flag >
// env PIP_PRESET_FILE > the gitignored local default), honest states (absent
// never fabricates a default; corrupt/unsupported surface named errors),
// init refusing to overwrite without --force, clear requiring --force, and
// PIP never guessing user data (missing flags stay absent). Hermetic: every
// preset lives in t.TempDir(); no machine state, no built binary needed —
// the CLI run path is exercised in-process like the other cmd/pip tests.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/preset"
	"github.com/Javi3Code/jai_pip/internal/provider"
)

// presetTestPath returns a fresh preset file path inside t.TempDir().
func presetTestPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "pip-preset.json")
}

// TestRunPresetShowAbsentIsHonest pins the absent state at the CLI level:
// `pip preset show` with no file reports the honest none state (exit 0),
// never a fabricated preset.
func TestRunPresetShowAbsentIsHonest(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"preset", "show", "-preset", path}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "no preset instanced") {
		t.Errorf("stdout does not report the honest none state:\n%s", out.String())
	}
	if strings.Contains(out.String(), `"version"`) {
		t.Errorf("stdout fabricates a preset:\n%s", out.String())
	}
}

// TestRunPresetInitThenShow pins the instance-and-read round trip: init
// instances a preset from the explicit owner flags, show prints it back,
// and the file on disk holds exactly the declared shape.
func TestRunPresetInitThenShow(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"preset", "init", "-preset", path, "-name", "Ana", "-reply-language", "es", "-address", "tú", "-notes", "nota"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("init exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	var out2, errBuf2 bytes.Buffer
	code = run([]string{"preset", "show", "-preset", path}, &out2, &errBuf2)
	if code != 0 {
		t.Fatalf("show exit code = %d, want 0 (stderr: %s)", code, errBuf2.String())
	}
	var p struct {
		Version int `json:"version"`
		User    struct {
			Name          string `json:"name"`
			ReplyLanguage string `json:"reply_language"`
			Address       string `json:"address"`
			Notes         string `json:"notes"`
		} `json:"user"`
	}
	if err := json.Unmarshal([]byte(out2.String()), &p); err != nil {
		t.Fatalf("show stdout is not the preset JSON: %v\n%s", err, out2.String())
	}
	if p.Version != 1 || p.User.Name != "Ana" || p.User.ReplyLanguage != "es" || p.User.Address != "tú" || p.User.Notes != "nota" {
		t.Errorf("shown preset = %+v, want the instanced values", p)
	}
}

// TestRunPresetInitOmitsMissingFlags pins "PIP never guesses user data":
// flags that were not given stay absent from the stored preset — the file
// holds no key for them at all.
func TestRunPresetInitOmitsMissingFlags(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"preset", "init", "-preset", path, "-name", "Ana"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("init exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read preset file: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("preset file is not valid JSON: %v", err)
	}
	var user map[string]json.RawMessage
	if err := json.Unmarshal(raw["user"], &user); err != nil {
		t.Fatalf("user object is not valid JSON: %v", err)
	}
	for _, key := range []string{"reply_language", "address", "notes"} {
		if _, ok := user[key]; ok {
			t.Errorf("preset invents user data: key %q present without a flag: %s", key, data)
		}
	}
}

// TestRunPresetInitRefusesOverwriteWithoutForce pins the destructive
// guard: init over an existing preset without --force is a named refusal
// (exit 1) and leaves the stored preset untouched.
func TestRunPresetInitRefusesOverwriteWithoutForce(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset", "init", "-preset", path, "-name", "Ana"}, &out, &errBuf); code != 0 {
		t.Fatalf("first init exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	var out2, errBuf2 bytes.Buffer
	code := run([]string{"preset", "init", "-preset", path, "-name", "Bea"}, &out2, &errBuf2)
	if code != 1 {
		t.Fatalf("overwrite without --force exit code = %d, want 1 (stderr: %s)", code, errBuf2.String())
	}
	if !strings.Contains(errBuf2.String(), "refusing to overwrite") {
		t.Errorf("refusal does not name the refusal:\n%s", errBuf2.String())
	}
	if !strings.Contains(errBuf2.String(), "--force") {
		t.Errorf("refusal does not name --force:\n%s", errBuf2.String())
	}
	if out2.Len() != 0 {
		t.Errorf("stdout not empty on refusal: %q", out2.String())
	}
	// The stored preset is untouched.
	var out3, errBuf3 bytes.Buffer
	if code := run([]string{"preset", "show", "-preset", path}, &out3, &errBuf3); code != 0 {
		t.Fatalf("show exit code = %d, want 0 (stderr: %s)", code, errBuf3.String())
	}
	if !strings.Contains(out3.String(), "Ana") || strings.Contains(out3.String(), "Bea") {
		t.Errorf("refused overwrite changed the stored preset:\n%s", out3.String())
	}
}

// TestRunPresetInitForceOverwrites pins the explicit overwrite: with
// --force, init replaces the existing preset.
func TestRunPresetInitForceOverwrites(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset", "init", "-preset", path, "-name", "Ana"}, &out, &errBuf); code != 0 {
		t.Fatalf("first init exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	var out2, errBuf2 bytes.Buffer
	code := run([]string{"preset", "init", "-preset", path, "-name", "Bea", "--force"}, &out2, &errBuf2)
	if code != 0 {
		t.Fatalf("overwrite with --force exit code = %d, want 0 (stderr: %s)", code, errBuf2.String())
	}
	var out3, errBuf3 bytes.Buffer
	if code := run([]string{"preset", "show", "-preset", path}, &out3, &errBuf3); code != 0 {
		t.Fatalf("show exit code = %d, want 0 (stderr: %s)", code, errBuf3.String())
	}
	if !strings.Contains(out3.String(), "Bea") || strings.Contains(out3.String(), "Ana") {
		t.Errorf("overwrite with --force did not replace the preset:\n%s", out3.String())
	}
}

// TestRunPresetInitRejectsOverCapFlags pins the length caps at the CLI
// boundary: an over-cap owner flag value is a usage error (exit 1) and
// nothing is written.
func TestRunPresetInitRejectsOverCapFlags(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"preset", "init", "-preset", path, "-name", strings.Repeat("n", 65)}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("over-cap -name exit code = %d, want 1 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "cap") {
		t.Errorf("over-cap refusal does not name the cap:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "user.name") {
		t.Errorf("over-cap refusal does not name the schema field from the single-sourced internal/preset validation:\n%s", errBuf.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("over-cap init wrote a file: %v", err)
	}
	var out2, errBuf2 bytes.Buffer
	code = run([]string{"preset", "init", "-preset", path, "-notes", strings.Repeat("n", 501)}, &out2, &errBuf2)
	if code != 1 {
		t.Fatalf("over-cap -notes exit code = %d, want 1 (stderr: %s)", code, errBuf2.String())
	}
}

// TestRunPresetInitConcurrentNoClobber pins R1-002 at the CLI level: N
// concurrent `pip preset init` over the same location — exactly one
// instances the preset, every other refuses (exit 1, the named "refusing to
// overwrite" message naming --force), and the stored preset is exactly the
// winner's. The save must never clobber a concurrently instanced preset.
func TestRunPresetInitConcurrentNoClobber(t *testing.T) {
	path := presetTestPath(t)
	const workers = 8
	names := []string{"Ana", "Bea", "Cy", "Dee", "Eve", "Fox", "Gus", "Hal"}
	codes := make([]int, workers)
	stdouts := make([]string, workers)
	stderrs := make([]string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			var out, errBuf bytes.Buffer
			codes[i] = run([]string{"preset", "init", "-preset", path, "-name", names[i]}, &out, &errBuf)
			stdouts[i] = out.String()
			stderrs[i] = errBuf.String()
		}(i)
	}
	wg.Wait()
	winners := 0
	winner := -1
	for i := 0; i < workers; i++ {
		if codes[i] == 0 {
			winners++
			winner = i
		} else if codes[i] == 1 {
			if !strings.Contains(stderrs[i], "refusing to overwrite") || !strings.Contains(stderrs[i], "--force") {
				t.Errorf("init %d refusal does not name the refusal and --force:\n%s", i, stderrs[i])
			}
			if stdouts[i] != "" {
				t.Errorf("init %d refusal wrote stdout: %q", i, stdouts[i])
			}
		} else {
			t.Errorf("init %d exit code = %d, want 0 (the winner) or 1 (the refusal): %s", i, codes[i], stderrs[i])
		}
	}
	if winners != 1 {
		t.Fatalf("%d concurrent inits succeeded (codes %v), want exactly one — the save must never clobber", winners, codes)
	}
	// The stored preset is exactly the winner's.
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset", "show", "-preset", path}, &out, &errBuf); code != 0 {
		t.Fatalf("show exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), names[winner]) {
		t.Errorf("stored preset = %s, want the winner's (%q)", out.String(), names[winner])
	}
	for _, other := range names {
		if other != names[winner] && strings.Contains(out.String(), other) {
			t.Errorf("stored preset holds a loser's name %q: %s", other, out.String())
		}
	}
}

// TestRunPresetInitRejectsReflectionMarkers pins the CLI boundary: init with
// an owner flag value carrying a reserved reflection marker is a usage error
// (exit 1) and writes nothing — the value could break out of the provider's
// delimited "User reflection" data block.
func TestRunPresetInitRejectsReflectionMarkers(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	code := run([]string{"preset", "init", "-preset", path, "-name", "a<<<USER_REFLECTIONb"}, &out, &errBuf)
	if code != 1 {
		t.Fatalf("init with an open-marker -name exit code = %d, want 1 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "reserved reflection marker") {
		t.Errorf("init refusal does not name the reserved marker rejection:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "user.name") {
		t.Errorf("init refusal does not name the offending field:\n%s", errBuf.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("marker-carrying init wrote a file: %v", err)
	}
	var out2, errBuf2 bytes.Buffer
	code = run([]string{"preset", "init", "-preset", path, "-notes", "x USER_REFLECTION>>>"}, &out2, &errBuf2)
	if code != 1 {
		t.Fatalf("init with a close-marker -notes exit code = %d, want 1 (stderr: %s)", code, errBuf2.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("marker-carrying init wrote a file: %v", err)
	}
}

// TestRunPresetShowRejectsReflectionMarkers pins the read boundary: a preset
// file on disk carrying a marker in a field is a named error (exit 2) —
// never delivered, never silently shown.
func TestRunPresetShowRejectsReflectionMarkers(t *testing.T) {
	path := presetTestPath(t)
	if err := os.WriteFile(path, []byte(`{"version":1,"user":{"name":"a<<<USER_REFLECTIONb"}}`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	var out, errBuf bytes.Buffer
	code := run([]string{"preset", "show", "-preset", path}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("show of a marker-carrying preset exit code = %d, want 2 (stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "reserved reflection marker") {
		t.Errorf("show error does not name the reserved marker rejection:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on marker rejection: %q", out.String())
	}
}

// TestRunPathPresetFlagCorruptIsHonestError pins the run-path wiring: a
// corrupt declared preset fails the run honestly with the store's named
// error before the loop starts — never a silent skip, never a usage error
// (the -preset flag is part of the run surface, in parity with the session
// flags).
func TestRunPathPresetFlagCorruptIsHonestError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_PRESET_FILE", "")
	t.Setenv("PATH", t.TempDir()) // hermetic: no omlx-client anywhere
	path := presetTestPath(t)
	if err := os.WriteFile(path, []byte(`not json`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub", "-preset", path}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (the corrupt preset surfaces before the loop; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "corrupt preset") {
		t.Errorf("stderr does not surface the named corrupt preset error:\n%s", errBuf.String())
	}
	if strings.Contains(errBuf.String(), "omlx-client") {
		t.Errorf("the corrupt preset did not surface before the transport failure:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on preset failure: %q", out.String())
	}
}

// TestServePathPresetFlagCorruptIsHonestError pins the serve-path wiring: an
// unsupported-version declared preset fails the server start honestly with
// the store's named error — the server never starts, never a silent skip.
func TestServePathPresetFlagCorruptIsHonestError(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_PRESET_FILE", "")
	path := presetTestPath(t)
	if err := os.WriteFile(path, []byte(`{"version":2,"user":{}}`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	var out, errBuf bytes.Buffer
	code := run([]string{"serve", "-repo", fixtureRepo, "-preset", path}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (the unsupported preset surfaces before the listener; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "unsupported preset version") {
		t.Errorf("stderr does not surface the named unsupported-version error:\n%s", errBuf.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout not empty on preset failure: %q", out.String())
	}
}

// TestRunPathPresetFlagAcceptedWithInstancedPreset pins the happy wiring:
// with a valid instanced preset declared, the run path accepts -preset and
// the run proceeds to the model call (failing only on the hermetic fake
// transport) — the wiring never breaks the run and never fabricates a
// preset failure.
func TestRunPathPresetFlagAcceptedWithInstancedPreset(t *testing.T) {
	t.Setenv("PIP_PROVIDER", "")
	t.Setenv("PIP_PRESET_FILE", "")
	path := presetTestPath(t)
	if err := os.WriteFile(path, []byte(`{"version":1,"user":{"name":"Ana"}}`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	fakeOmlxClientOnPath(t, "{}", 1, "connection refused")
	var out, errBuf bytes.Buffer
	code := run([]string{"-prompt", "p", "-repo", fixtureRepo, "-resolver", "stub", "-preset", path}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2 (the transport failure; stderr: %s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "omlx-client") {
		t.Errorf("the run did not reach the transport with a valid preset wired:\n%s", errBuf.String())
	}
	if strings.Contains(errBuf.String(), "preset") {
		t.Errorf("a valid preset surfaced a preset error:\n%s", errBuf.String())
	}
}

// writeValidPreset writes a minimal valid preset file with the given name.
func writeValidPreset(t *testing.T, path, name string) {
	t.Helper()
	body := fmt.Sprintf(`{"version":1,"user":{"name":%q}}`, name)
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
}

// TestResolveRunPresetPathPrecedence pins the run/serve wiring resolution:
// the -preset flag wins over env PIP_PRESET_FILE, which wins over the
// gitignored local default (resolved relative to the process working
// directory, like the session dir convention); no preset instanced at the
// resolved location is the empty path — the provider prompts stay
// byte-identical to a run without a preset.
func TestResolveRunPresetPathPrecedence(t *testing.T) {
	flagPath := presetTestPath(t)
	writeValidPreset(t, flagPath, "Ana")
	envPath := presetTestPath(t)
	writeValidPreset(t, envPath, "Bea")
	t.Setenv("PIP_PRESET_FILE", envPath)
	// The flag wins over the env.
	got, err := resolveRunPresetPath(flagPath)
	if err != nil {
		t.Fatalf("resolveRunPresetPath(flag): %v", err)
	}
	if got != flagPath {
		t.Errorf("resolveRunPresetPath(flag) = %q, want the flag path %q", got, flagPath)
	}
	// The env wins over the default.
	got, err = resolveRunPresetPath("")
	if err != nil {
		t.Fatalf("resolveRunPresetPath(env): %v", err)
	}
	if got != envPath {
		t.Errorf("resolveRunPresetPath(empty) = %q, want the env path %q", got, envPath)
	}
	// No preset instanced is the empty path.
	t.Setenv("PIP_PRESET_FILE", "")
	empty := t.TempDir()
	t.Chdir(empty)
	got, err = resolveRunPresetPath("")
	if err != nil {
		t.Fatalf("resolveRunPresetPath with nothing instanced: %v", err)
	}
	if got != "" {
		t.Errorf("resolveRunPresetPath with nothing instanced = %q, want the empty path", got)
	}
	// The default resolves relative to the working directory.
	if err := os.MkdirAll(filepath.Join(empty, "tmp"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	writeValidPreset(t, filepath.Join(empty, "tmp", "pip-preset.json"), "Cy")
	got, err = resolveRunPresetPath("")
	if err != nil {
		t.Fatalf("resolveRunPresetPath(default): %v", err)
	}
	if got != preset.DefaultPath {
		t.Errorf("resolveRunPresetPath(default) = %q, want the gitignored default %q", got, preset.DefaultPath)
	}
}

// TestResolveRunPresetPathHonestFailures pins the wiring honesty: a
// corrupt, unsupported-version, marker-carrying or unreadable instanced
// preset fails with the store's named error — never a silent skip that
// pretends there is no preset.
func TestResolveRunPresetPathHonestFailures(t *testing.T) {
	cases := []struct {
		name string
		body string
		want error
	}{
		{"corrupt", `not json`, preset.ErrCorruptPreset},
		{"unsupported version", `{"version":2,"user":{}}`, preset.ErrUnsupportedVersion},
		{"reserved marker", `{"version":1,"user":{"name":"a<<<USER_REFLECTIONb"}}`, preset.ErrReservedMarker},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := presetTestPath(t)
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			got, err := resolveRunPresetPath(path)
			if err == nil {
				t.Fatalf("resolveRunPresetPath(%s) = %q, nil error, want the named failure", tc.body, got)
			}
			if !errors.Is(err, tc.want) {
				t.Errorf("resolveRunPresetPath(%s) error = %v, want %v", tc.body, err, tc.want)
			}
			if got != "" {
				t.Errorf("resolveRunPresetPath(%s) = %q, want the empty path on failure", tc.body, got)
			}
		})
	}
	// An unreadable location (a directory) is a named error too — never
	// ErrNoPreset, never a silent skip.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a-directory"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	got, err := resolveRunPresetPath(filepath.Join(dir, "a-directory"))
	if err == nil {
		t.Fatalf("resolveRunPresetPath(unreadable) = %q, nil error, want a named error", got)
	}
	if errors.Is(err, preset.ErrNoPreset) {
		t.Errorf("resolveRunPresetPath(unreadable) = ErrNoPreset, want a named read error")
	}
}

// TestApplyRunPresetWiresProviderSeam pins the seam wiring: the declared
// jai_inference connector resolves to the adapter whose PresetPath seam
// carries the resolved declaration; no preset instanced is the empty path;
// any other declared connector has no preset seam and the declaration stays
// inert — never a silent substitution.
func TestApplyRunPresetWiresProviderSeam(t *testing.T) {
	p, err := provider.Default().Resolve(provider.DefaultName)
	if err != nil {
		t.Fatalf("resolve the default connector: %v", err)
	}
	jp, ok := p.(*provider.JaiInferenceProvider)
	if !ok {
		t.Fatalf("the default connector resolved to %T, want *provider.JaiInferenceProvider", p)
	}
	applyRunPreset(p, "/declared/preset.json")
	if jp.PresetPath != "/declared/preset.json" {
		t.Errorf("PresetPath = %q, want the declared path", jp.PresetPath)
	}
	applyRunPreset(p, "")
	if jp.PresetPath != "" {
		t.Errorf("PresetPath = %q, want the empty path (no preset instanced)", jp.PresetPath)
	}
	// Another declared connector has no preset seam: inert, never a panic,
	// never a silent substitution.
	stub := agent.StubProvider{}
	applyRunPreset(stub, "/declared/preset.json")
}

// TestRunPresetUsageStatesCwdRelativeDefault pins R2-001: the docs state the
// default honestly — the gitignored local default tmp/pip-preset.json is an
// installation-level path resolved at runtime, relative to the process
// working directory (like the session dir convention).
func TestRunPresetUsageStatesCwdRelativeDefault(t *testing.T) {
	var out, errBuf bytes.Buffer
	run([]string{"preset"}, &out, &errBuf) // usage error: prints the preset usage
	if !strings.Contains(errBuf.String(), "working directory") {
		t.Errorf("preset usage does not state the cwd-relative default:\n%s", errBuf.String())
	}
}

// TestRunPresetClearRequiresForce pins the destructive guard on clear:
// without --force it is a usage error (exit 1) and the preset stays.
func TestRunPresetClearRequiresForce(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset", "init", "-preset", path, "-name", "Ana"}, &out, &errBuf); code != 0 {
		t.Fatalf("init exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	var out2, errBuf2 bytes.Buffer
	code := run([]string{"preset", "clear", "-preset", path}, &out2, &errBuf2)
	if code != 1 {
		t.Fatalf("clear without --force exit code = %d, want 1 (stderr: %s)", code, errBuf2.String())
	}
	if !strings.Contains(errBuf2.String(), "--force") {
		t.Errorf("clear refusal does not name --force:\n%s", errBuf2.String())
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("clear without --force removed the preset: %v", err)
	}
}

// TestRunPresetClearWithForce pins the explicit removal: with --force the
// preset is removed (exit 0), and clearing an absent preset is the honest
// named error (exit 1) — never a silent success.
func TestRunPresetClearWithForce(t *testing.T) {
	path := presetTestPath(t)
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset", "init", "-preset", path, "-name", "Ana"}, &out, &errBuf); code != 0 {
		t.Fatalf("init exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	var out2, errBuf2 bytes.Buffer
	code := run([]string{"preset", "clear", "-preset", path, "--force"}, &out2, &errBuf2)
	if code != 0 {
		t.Fatalf("clear with --force exit code = %d, want 0 (stderr: %s)", code, errBuf2.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("clear with --force did not remove the preset: %v", err)
	}
	var out3, errBuf3 bytes.Buffer
	code = run([]string{"preset", "clear", "-preset", path, "--force"}, &out3, &errBuf3)
	if code != 1 {
		t.Fatalf("clear of absent preset exit code = %d, want 1 (stderr: %s)", code, errBuf3.String())
	}
	if !strings.Contains(errBuf3.String(), "no preset") {
		t.Errorf("clear of absent preset does not report the honest none state:\n%s", errBuf3.String())
	}
}

// TestRunPresetShowHonestErrors pins the honest failure states at the CLI
// level: a corrupt file and an unsupported version are named errors (exit
// 2) — never a silent fresh preset, never a fabricated default.
func TestRunPresetShowHonestErrors(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"corrupt", `not json`, "corrupt"},
		{"unsupported version", `{"version":2,"user":{}}`, "version"},
		{"null user", `{"version":1,"user":null}`, "corrupt"},
		{"null name", `{"version":1,"user":{"name":null}}`, "corrupt"},
		{"unparseable updated_at", `{"version":1,"user":{},"updated_at":"yesterday"}`, "corrupt"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := presetTestPath(t)
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			var out, errBuf bytes.Buffer
			code := run([]string{"preset", "show", "-preset", path}, &out, &errBuf)
			if code != 2 {
				t.Fatalf("exit code = %d, want 2 (stderr: %s)", code, errBuf.String())
			}
			if !strings.Contains(errBuf.String(), tc.want) {
				t.Errorf("stderr does not name the failure (%q):\n%s", tc.want, errBuf.String())
			}
			if out.Len() != 0 {
				t.Errorf("stdout not empty on failure: %q", out.String())
			}
		})
	}
}

// TestRunPresetPathPrecedence pins the declaration precedence at the CLI
// level: env PIP_PRESET_FILE declares the location when -preset is not
// given, and the -preset flag wins over the env declaration.
func TestRunPresetPathPrecedence(t *testing.T) {
	envPath := presetTestPath(t)
	flagPath := presetTestPath(t)
	t.Setenv("PIP_PRESET_FILE", envPath)
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset", "init", "-name", "Ana"}, &out, &errBuf); code != 0 {
		t.Fatalf("init via env exit code = %d, want 0 (stderr: %s)", code, errBuf.String())
	}
	if _, err := os.Stat(envPath); err != nil {
		t.Errorf("env-declared preset path not written: %v", err)
	}
	var out2, errBuf2 bytes.Buffer
	if code := run([]string{"preset", "init", "-preset", flagPath, "-name", "Bea"}, &out2, &errBuf2); code != 0 {
		t.Fatalf("init via flag exit code = %d, want 0 (stderr: %s)", code, errBuf2.String())
	}
	if _, err := os.Stat(flagPath); err != nil {
		t.Errorf("flag-declared preset path not written (flag must win over env): %v", err)
	}
}

// TestRunPresetUsage pins the subcommand contract: `pip preset` with no
// subcommand and with an unknown subcommand are usage errors (exit 1)
// printing the usage; positional arguments are refused.
func TestRunPresetUsage(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"preset"}, &out, &errBuf); code != 1 {
		t.Errorf("`pip preset` with no subcommand exit code = %d, want 1", code)
	}
	if !strings.Contains(errBuf.String(), "pip preset") {
		t.Errorf("usage does not name pip preset:\n%s", errBuf.String())
	}
	var out2, errBuf2 bytes.Buffer
	if code := run([]string{"preset", "bogus"}, &out2, &errBuf2); code != 1 {
		t.Errorf("unknown subcommand exit code = %d, want 1", code)
	}
	if !strings.Contains(errBuf2.String(), "bogus") {
		t.Errorf("unknown subcommand error does not name it:\n%s", errBuf2.String())
	}
	path := presetTestPath(t)
	var out3, errBuf3 bytes.Buffer
	if code := run([]string{"preset", "show", "-preset", path, "extra"}, &out3, &errBuf3); code != 1 {
		t.Errorf("positional argument exit code = %d, want 1", code)
	}
}

// TestRunTopLevelUsageMentionsPreset pins the help text update: the
// top-level usage documents the `pip preset` subcommand family.
func TestRunTopLevelUsageMentionsPreset(t *testing.T) {
	var out, errBuf bytes.Buffer
	run(nil, &out, &errBuf) // usage error: prints the top-level usage
	if !strings.Contains(errBuf.String(), "pip preset") {
		t.Errorf("top-level usage does not mention pip preset:\n%s", errBuf.String())
	}
}
