package preset

// Tests for the machine-scoped preset store (PIP-13, S2): the path
// precedence (flag > env PIP_PRESET_FILE > the gitignored local default),
// strict schema validation (unknown fields rejected, string caps, version
// must be 1), atomic writes (temp + rename), and the honest states — absent
// file never fabricates a default, corrupt/unsupported/unreadable surface
// named errors. Hermetic: every test lives in t.TempDir(); no machine state.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
)

// TestResolvePathPrecedence pins the declaration precedence, in parity with
// the session dir convention: the -preset flag value wins over env
// PIP_PRESET_FILE, which wins over the gitignored local default.
func TestResolvePathPrecedence(t *testing.T) {
	t.Setenv("PIP_PRESET_FILE", "/declared/by/env")
	if got := ResolvePath("/declared/by/flag"); got != "/declared/by/flag" {
		t.Errorf("ResolvePath(flag) = %q, want the flag value", got)
	}
	if got := ResolvePath(""); got != "/declared/by/env" {
		t.Errorf("ResolvePath(empty) = %q, want the env value", got)
	}
	t.Setenv("PIP_PRESET_FILE", "")
	if got := ResolvePath(""); got != DefaultPath {
		t.Errorf("ResolvePath(empty, no env) = %q, want the gitignored default %q", got, DefaultPath)
	}
}

// TestDefaultPathIsGitignored pins the default's home: the gitignored local
// tmp/ directory (the session dir convention — local state never enters the
// repo).
func TestDefaultPathIsGitignored(t *testing.T) {
	if !strings.HasPrefix(DefaultPath, "tmp"+string(filepath.Separator)) {
		t.Errorf("DefaultPath = %q, want it under the gitignored tmp/ directory", DefaultPath)
	}
}

// TestLoadAbsentIsHonest pins the absent state: no file means no preset
// instanced — the named ErrNoPreset, never a fabricated default.
func TestLoadAbsentIsHonest(t *testing.T) {
	s := NewStore(filepath.Join(t.TempDir(), "pip-preset.json"))
	_, err := s.Load()
	if !errors.Is(err, ErrNoPreset) {
		t.Errorf("Load on absent file = %v, want ErrNoPreset", err)
	}
	exists, err := s.Exists()
	if err != nil {
		t.Fatalf("Exists: %v", err)
	}
	if exists {
		t.Errorf("Exists on absent file = true, want false")
	}
}

// TestLoadUnreadableIsHonest pins the unreadable state: a path that cannot
// be read (here: a directory) is a named error — never ErrNoPreset, never a
// silent fresh preset.
func TestLoadUnreadableIsHonest(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "a-directory"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	s := NewStore(filepath.Join(dir, "a-directory"))
	_, err := s.Load()
	if err == nil {
		t.Fatalf("Load on unreadable path = nil error, want a named error")
	}
	if errors.Is(err, ErrNoPreset) {
		t.Errorf("Load on unreadable path = ErrNoPreset, want a named read error")
	}
}

// TestLoadStrictValidation pins the schema contract: unknown fields are
// rejected at both levels, version must be exactly 1, version and user are
// required, every field must be a string, and the length caps hold (short
// fields 64 characters, notes 500 — boundaries inclusive).
func TestLoadStrictValidation(t *testing.T) {
	const shortCap = 64
	const notesCap = 500
	cases := []struct {
		name   string
		body   string
		want   error // nil means "valid"
		checks func(t *testing.T, p Preset)
	}{
		{
			name: "valid full preset",
			body: `{"version":1,"user":{"name":"Ana","reply_language":"es","address":"tú","notes":"nota"},"updated_at":"2026-12-28T00:00:00Z"}`,
			checks: func(t *testing.T, p Preset) {
				if p.Version != 1 || p.User.Name != "Ana" || p.User.ReplyLanguage != "es" || p.User.Address != "tú" || p.User.Notes != "nota" || p.UpdatedAt != "2026-12-28T00:00:00Z" {
					t.Errorf("loaded preset = %+v, want the declared values", p)
				}
			},
		},
		{
			name: "valid minimal preset (version + empty user)",
			body: `{"version":1,"user":{}}`,
			checks: func(t *testing.T, p Preset) {
				if p.Version != 1 || p.User != (User{}) || p.UpdatedAt != "" {
					t.Errorf("loaded preset = %+v, want version 1 and an empty user", p)
				}
			},
		},
		{
			name: "corrupt: not json",
			body: `not json at all`,
			want: ErrCorruptPreset,
		},
		{
			name: "corrupt: missing version",
			body: `{"user":{}}`,
			want: ErrCorruptPreset,
		},
		{
			name: "corrupt: missing user",
			body: `{"version":1}`,
			want: ErrCorruptPreset,
		},
		{
			name: "corrupt: version not a number",
			body: `{"version":"1","user":{}}`,
			want: ErrCorruptPreset,
		},
		{
			name: "corrupt: user not an object",
			body: `{"version":1,"user":"Ana"}`,
			want: ErrCorruptPreset,
		},
		{
			name: "corrupt: user field not a string",
			body: `{"version":1,"user":{"name":5}}`,
			want: ErrCorruptPreset,
		},
		{
			name: "corrupt: updated_at not a string",
			body: `{"version":1,"user":{},"updated_at":5}`,
			want: ErrCorruptPreset,
		},
		{
			name: "unsupported version",
			body: `{"version":2,"user":{}}`,
			want: ErrUnsupportedVersion,
		},
		{
			name: "unknown top-level field",
			body: `{"version":1,"user":{},"extra":true}`,
			want: ErrUnknownField,
		},
		{
			name: "unknown user field",
			body: `{"version":1,"user":{"nickname":"x"}}`,
			want: ErrUnknownField,
		},
		{
			name: "short field at the cap is valid",
			body: `{"version":1,"user":{"name":"` + strings.Repeat("n", shortCap) + `"}}`,
			checks: func(t *testing.T, p Preset) {
				if len([]rune(p.User.Name)) != shortCap {
					t.Errorf("name length = %d, want %d", len([]rune(p.User.Name)), shortCap)
				}
			},
		},
		{
			name: "short field over the cap is rejected",
			body: `{"version":1,"user":{"name":"` + strings.Repeat("n", shortCap+1) + `"}}`,
			want: ErrFieldTooLong,
		},
		{
			name: "notes at the cap are valid",
			body: `{"version":1,"user":{"notes":"` + strings.Repeat("n", notesCap) + `"}}`,
			checks: func(t *testing.T, p Preset) {
				if len([]rune(p.User.Notes)) != notesCap {
					t.Errorf("notes length = %d, want %d", len([]rune(p.User.Notes)), notesCap)
				}
			},
		},
		{
			name: "notes over the cap are rejected",
			body: `{"version":1,"user":{"notes":"` + strings.Repeat("n", notesCap+1) + `"}}`,
			want: ErrFieldTooLong,
		},
		{
			name: "updated_at over the short cap is rejected",
			body: `{"version":1,"user":{},"updated_at":"` + strings.Repeat("t", shortCap+1) + `"}`,
			want: ErrFieldTooLong,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pip-preset.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			p, err := NewStore(path).Load()
			if tc.want != nil {
				if !errors.Is(err, tc.want) {
					t.Fatalf("Load error = %v, want %v", err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load error = %v, want nil", err)
			}
			if tc.checks != nil {
				tc.checks(t, p)
			}
		})
	}
}

// TestLoadRejectsJSONNull pins R1-001/R3-001: a JSON null where the schema
// requires an object or a string is corrupt — never accepted as empty, never
// read as "absent". `user` must be an object, string fields must be strings,
// version must be a number; null is none of them, and the error names the
// offending field.
func TestLoadRejectsJSONNull(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string // the offending field the error must name
	}{
		{"null user", `{"version":1,"user":null}`, "user"},
		{"null version", `{"version":null,"user":{}}`, "version"},
		{"null name", `{"version":1,"user":{"name":null}}`, "user.name"},
		{"null reply_language", `{"version":1,"user":{"reply_language":null}}`, "user.reply_language"},
		{"null address", `{"version":1,"user":{"address":null}}`, "user.address"},
		{"null notes", `{"version":1,"user":{"notes":null}}`, "user.notes"},
		{"null updated_at", `{"version":1,"user":{},"updated_at":null}`, "updated_at"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pip-preset.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			p, err := NewStore(path).Load()
			if err == nil {
				t.Fatalf("Load(%s) = %+v, want the named ErrCorruptPreset — null is never accepted as empty", tc.body, p)
			}
			if !errors.Is(err, ErrCorruptPreset) {
				t.Errorf("Load(%s) error = %v, want ErrCorruptPreset", tc.body, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load(%s) error does not name %q: %v", tc.body, tc.want, err)
			}
		})
	}
}

// TestLoadDeterministicClassification pins R3-002: the same malformed
// document always yields the same sentinel error and names the same
// offending field — decoded maps are validated in sorted key order, never in
// the random map-iteration order.
func TestLoadDeterministicClassification(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string // the offending field the error must always name
	}{
		{
			name: "several unknown user fields",
			body: `{"version":1,"user":{"zz":"x","aa":"y","mm":"z"}}`,
			want: "user.aa", // sorted first among the unknown keys
		},
		{
			name: "several non-string user fields",
			body: `{"version":1,"user":{"notes":true,"name":5}}`,
			want: "user.name", // sorted first among the offenders
		},
		{
			name: "unknown top-level fields",
			body: `{"version":1,"user":{},"zz":1,"aa":2}`,
			want: "aa", // sorted first among the unknown top-level keys
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pip-preset.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			first := ""
			for i := 0; i < 100; i++ {
				_, err := NewStore(path).Load()
				if err == nil {
					t.Fatalf("Load(%s) = nil error, want the named validation error", tc.body)
				}
				if !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("Load(%s) error run %d = %v, want it to name %q", tc.body, i, err, tc.want)
				}
				if i == 0 {
					first = err.Error()
				} else if err.Error() != first {
					t.Fatalf("Load(%s) is nondeterministic:\n  run 0: %v\n  run %d: %v", tc.body, first, i, err)
				}
			}
		})
	}
}

// TestLoadUpdatedAtRFC3339 pins R2-003: a present `updated_at` is validated
// as an RFC 3339 timestamp — an unparseable timestamp is the honest named
// error, never silently kept.
func TestLoadUpdatedAtRFC3339(t *testing.T) {
	cases := []struct {
		name string
		body string
		want error // nil means "valid"
	}{
		{"valid RFC 3339", `{"version":1,"user":{},"updated_at":"2026-12-28T00:00:00Z"}`, nil},
		{"valid RFC 3339 with offset", `{"version":1,"user":{},"updated_at":"2026-12-28T01:00:00+01:00"}`, nil},
		{"not a timestamp", `{"version":1,"user":{},"updated_at":"yesterday"}`, ErrCorruptPreset},
		{"impossible month", `{"version":1,"user":{},"updated_at":"2026-13-28T00:00:00Z"}`, ErrCorruptPreset},
		{"date without time", `{"version":1,"user":{},"updated_at":"2026-12-28"}`, ErrCorruptPreset},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pip-preset.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			_, err := NewStore(path).Load()
			if tc.want != nil {
				if !errors.Is(err, tc.want) {
					t.Fatalf("Load(%s) error = %v, want %v", tc.body, err, tc.want)
				}
				return
			}
			if err != nil {
				t.Fatalf("Load(%s) error = %v, want nil", tc.body, err)
			}
		})
	}
}

// TestSaveAtomic pins the write contract: the preset file is written
// atomically (temp file + rename in the same directory, the directory is
// created when missing), the saved record reads back exactly, and no temp
// residue is left behind.
func TestSaveAtomic(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "pip-preset.json")
	s := NewStore(path)
	want := Preset{
		Version:   1,
		User:      User{Name: "Ana", ReplyLanguage: "es", Notes: "nota"},
		UpdatedAt: "2026-12-28T00:00:00Z",
	}
	if err := s.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load after Save: %v", err)
	}
	if got != want {
		t.Errorf("Load after Save = %+v, want %+v", got, want)
	}
	// The atomic write leaves no temp residue: the directory holds only the
	// preset file.
	entries, err := os.ReadDir(filepath.Join(dir, "nested"))
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "pip-preset.json" {
		t.Errorf("directory holds %v, want only pip-preset.json (no temp residue)", entries)
	}
	// The saved file is valid JSON on disk with the declared shape.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("saved file is not valid JSON: %v", err)
	}
	if _, ok := raw["version"]; !ok {
		t.Errorf("saved file has no version: %s", data)
	}
}

// TestSaveValidates pins the write-side validation: an over-cap field and a
// wrong version never reach disk.
func TestSaveValidates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pip-preset.json")
	s := NewStore(path)
	if err := s.Save(Preset{Version: 1, User: User{Name: strings.Repeat("n", 65)}}); err == nil {
		t.Errorf("Save with an over-cap short field = nil error, want ErrFieldTooLong")
	} else if !errors.Is(err, ErrFieldTooLong) {
		t.Errorf("Save over-cap error = %v, want ErrFieldTooLong", err)
	}
	if err := s.Save(Preset{Version: 2, User: User{}}); err == nil {
		t.Errorf("Save with version != 1 = nil error, want a named error")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("rejected Save wrote a file: %v", err)
	}
}

// TestSaveOverwrites pins that Save replaces an existing preset atomically.
func TestSaveOverwrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	s := NewStore(path)
	if err := s.Save(Preset{Version: 1, User: User{Name: "Ana"}}); err != nil {
		t.Fatalf("first Save: %v", err)
	}
	if err := s.Save(Preset{Version: 1, User: User{Name: "Bea"}}); err != nil {
		t.Fatalf("second Save: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.User.Name != "Bea" {
		t.Errorf("name after overwrite = %q, want %q", got.User.Name, "Bea")
	}
}

// TestSaveNewNoClobber pins R1-002 at the store level: SaveNew instances a
// preset without ever clobbering — an existing destination fails with the
// named ErrPresetExists, the stored preset stays untouched and no temp
// residue is left behind. Save (the --force path) keeps replacing
// atomically.
func TestSaveNewNoClobber(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "pip-preset.json")
	s := NewStore(path)
	first := Preset{Version: 1, User: User{Name: "Ana"}, UpdatedAt: "2026-12-28T00:00:00Z"}
	if err := s.SaveNew(first); err != nil {
		t.Fatalf("first SaveNew: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load after SaveNew: %v", err)
	}
	if got != first {
		t.Errorf("Load after SaveNew = %+v, want %+v", got, first)
	}
	// The existing destination refuses the no-clobber save, named.
	second := Preset{Version: 1, User: User{Name: "Bea"}, UpdatedAt: "2026-12-28T00:00:00Z"}
	err = s.SaveNew(second)
	if !errors.Is(err, ErrPresetExists) {
		t.Fatalf("SaveNew over an existing preset = %v, want ErrPresetExists", err)
	}
	// The stored preset is untouched and no temp residue remains.
	got2, err := s.Load()
	if err != nil {
		t.Fatalf("Load after refused SaveNew: %v", err)
	}
	if got2 != first {
		t.Errorf("refused SaveNew changed the stored preset: %+v, want %+v", got2, first)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "nested"))
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "pip-preset.json" {
		t.Errorf("directory holds %v, want only pip-preset.json (no temp residue)", entries)
	}
	// The rejected saves never reach disk: an over-cap field and an
	// unparseable updated_at fail with their named errors and nothing is
	// written.
	fresh := filepath.Join(dir, "fresh", "pip-preset.json")
	sf := NewStore(fresh)
	if err := sf.SaveNew(Preset{Version: 1, User: User{Name: strings.Repeat("n", 65)}}); !errors.Is(err, ErrFieldTooLong) {
		t.Errorf("SaveNew over-cap = %v, want ErrFieldTooLong", err)
	}
	if err := sf.SaveNew(Preset{Version: 1, User: User{}, UpdatedAt: "yesterday"}); !errors.Is(err, ErrCorruptPreset) {
		t.Errorf("SaveNew unparseable updated_at = %v, want ErrCorruptPreset", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "fresh")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("rejected SaveNew wrote a file: %v", err)
	}
}

// TestSaveNewConcurrentNoClobber pins R1-002 under real concurrency: N
// concurrent SaveNew over the same location — exactly one instances the
// preset, every other fails with the named ErrPresetExists, and the stored
// preset is exactly the winner's.
func TestSaveNewConcurrentNoClobber(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	s := NewStore(path)
	const workers = 16
	var wg sync.WaitGroup
	var mu sync.Mutex
	winner := -1
	refused := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			err := s.SaveNew(Preset{Version: 1, User: User{Name: fmt.Sprintf("user-%d", i)}, UpdatedAt: "2026-12-28T00:00:00Z"})
			switch {
			case err == nil:
				mu.Lock()
				winner = i
				mu.Unlock()
			case errors.Is(err, ErrPresetExists):
				mu.Lock()
				refused++
				mu.Unlock()
			default:
				t.Errorf("worker %d SaveNew = %v, want nil or ErrPresetExists", i, err)
			}
		}(i)
	}
	wg.Wait()
	if winner == -1 {
		t.Fatalf("no worker instanced the preset (%d refused)", refused)
	}
	if refused != workers-1 {
		t.Errorf("%d refusals, want %d — every loser must fail with ErrPresetExists", refused, workers-1)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.User.Name != fmt.Sprintf("user-%d", winner) {
		t.Errorf("stored preset = %q, want the winner's %q", got.User.Name, fmt.Sprintf("user-%d", winner))
	}
}

// TestReflectionMarkersRejected pins the delimiter hardening: a preset
// field value carrying the provider's reflection marker sequences could
// break out of the delimited "User reflection" data block and smuggle
// structure into the prompt — strict validation must reject them in any
// field value, at write (never reaches disk) and at read (a file on disk can
// never smuggle them in).
func TestReflectionMarkersRejected(t *testing.T) {
	const open = "<<<USER_REFLECTION"
	const close = "USER_REFLECTION>>>"
	loadCases := []struct {
		name string
		body string
	}{
		{"open marker in name", `{"version":1,"user":{"name":"a` + open + `b"}}`},
		{"close marker in notes", `{"version":1,"user":{"notes":"` + close + `"}}`},
		{"open marker in reply_language", `{"version":1,"user":{"reply_language":"` + open + `"}}`},
		{"close marker in address", `{"version":1,"user":{"address":"x ` + close + `"}}`},
		{"open marker in updated_at", `{"version":1,"user":{},"updated_at":"` + open + `"}`},
	}
	for _, tc := range loadCases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "pip-preset.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatalf("write preset: %v", err)
			}
			_, err := NewStore(path).Load()
			if err == nil {
				t.Fatalf("Load accepted %s — a reserved reflection marker could break out of the delimited block", tc.body)
			}
			if !errors.Is(err, ErrReservedMarker) {
				t.Errorf("Load(%s) error = %v, want ErrReservedMarker", tc.body, err)
			}
		})
	}
	// The write side: marker-carrying values never reach disk.
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	s := NewStore(path)
	if err := s.Save(Preset{Version: 1, User: User{Name: "a" + open + "b"}}); !errors.Is(err, ErrReservedMarker) {
		t.Errorf("Save with an open-marker user.name = %v, want ErrReservedMarker", err)
	}
	if err := s.SaveNew(Preset{Version: 1, User: User{Notes: close}}); !errors.Is(err, ErrReservedMarker) {
		t.Errorf("SaveNew with a close-marker user.notes = %v, want ErrReservedMarker", err)
	}
	if err := s.Save(Preset{Version: 1, User: User{}, UpdatedAt: open}); !errors.Is(err, ErrReservedMarker) {
		t.Errorf("Save with an open-marker updated_at = %v, want ErrReservedMarker", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a marker-carrying Save wrote a file: %v", err)
	}
	// Marker-adjacent text stays valid: only the literal marker sequences
	// are reserved.
	validPath := filepath.Join(t.TempDir(), "pip-preset.json")
	if err := os.WriteFile(validPath, []byte(`{"version":1,"user":{"name":"USER REFLECTION notes","notes":"reflection"}}`), 0o644); err != nil {
		t.Fatalf("write preset: %v", err)
	}
	if _, err := NewStore(validPath).Load(); err != nil {
		t.Errorf("Load rejected marker-adjacent text: %v", err)
	}
}

// TestSaveValidatesUpdatedAtRFC3339 pins the write-side R2-003: a present
// updated_at is validated as RFC 3339 before it reaches disk — an
// unparseable timestamp never reaches the file, an absent one stays absent.
func TestSaveValidatesUpdatedAtRFC3339(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "pip-preset.json")
	s := NewStore(path)
	if err := s.Save(Preset{Version: 1, User: User{}, UpdatedAt: "yesterday"}); !errors.Is(err, ErrCorruptPreset) {
		t.Errorf("Save with unparseable updated_at = %v, want ErrCorruptPreset", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("rejected Save wrote a file: %v", err)
	}
	want := Preset{Version: 1, User: User{Name: "Ana"}} // no updated_at: stays absent
	if err := s.Save(want); err != nil {
		t.Fatalf("Save without updated_at: %v", err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.UpdatedAt != "" {
		t.Errorf("absent updated_at became %q, want it to stay absent", got.UpdatedAt)
	}
}

// TestLoadRejectsNonRegularLocations pins S2/R1-002: only a regular file
// is present/valid at the preset location — a directory or a FIFO (a
// never-EOF or never-ending location) surfaces the named ErrNotRegularFile
// before any read, never an unbounded read and never "exists". The Exists
// assertion runs first: on unbounded-read code it fires before Load is ever
// called, so the proof stays deterministic without touching a blocking read.
func TestLoadRejectsNonRegularLocations(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("FIFOs are not available on this platform")
	}
	cases := []struct {
		name string
		make func(t *testing.T, dir string) string
	}{
		{"directory", func(t *testing.T, dir string) string {
			p := filepath.Join(dir, "a-directory")
			if err := os.Mkdir(p, 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			return p
		}},
		{"fifo", func(t *testing.T, dir string) string {
			p := filepath.Join(dir, "a-fifo")
			if err := syscall.Mkfifo(p, 0o644); err != nil {
				t.Fatalf("mkfifo: %v", err)
			}
			return p
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.make(t, t.TempDir())
			s := NewStore(path)
			exists, err := s.Exists()
			if err == nil && exists {
				t.Fatalf("Exists accepted a non-regular location (%s)", tc.name)
			}
			if !errors.Is(err, ErrNotRegularFile) {
				t.Fatalf("Exists(%s) = (%v, %v), want (false, ErrNotRegularFile)", tc.name, exists, err)
			}
			// Reached only once Exists refuses: Load must name the same
			// error before any read — a FIFO never opens for reading.
			if _, err := s.Load(); !errors.Is(err, ErrNotRegularFile) {
				t.Errorf("Load(%s) = %v, want ErrNotRegularFile", tc.name, err)
			}
		})
	}
}

// TestLoadRejectsOversizedFile pins S2/R1-002: a regular file over the
// documented size cap fails with the named ErrFileTooLarge — the read is
// bounded (cap+1 bytes), never unbounded. An oversized regular file still
// exists (it is regular); it is the load that refuses. The boundary holds
// too: a regular file of exactly the cap is read — the cap bounds, it does
// not exclude.
func TestLoadRejectsOversizedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	oversized := make([]byte, MaxPresetFileBytes+1)
	for i := range oversized {
		oversized[i] = ' '
	}
	if err := os.WriteFile(path, oversized, 0o644); err != nil {
		t.Fatalf("write oversized file: %v", err)
	}
	s := NewStore(path)
	exists, err := s.Exists()
	if err != nil || !exists {
		t.Errorf("Exists on an oversized regular file = (%v, %v), want (true, nil)", exists, err)
	}
	if _, err := s.Load(); !errors.Is(err, ErrFileTooLarge) {
		t.Errorf("Load on an oversized file = %v, want ErrFileTooLarge", err)
	}
	// Boundary: a valid preset padded with whitespace to exactly the cap
	// loads — the cap is inclusive at its limit.
	padded := filepath.Join(t.TempDir(), "padded.json")
	body := []byte(`{"version":1,"user":{}}`)
	if len(body) > MaxPresetFileBytes {
		t.Fatalf("test setup: the minimal preset does not fit the cap")
	}
	buf := make([]byte, MaxPresetFileBytes)
	copy(buf, body)
	for i := len(body); i < len(buf); i++ {
		buf[i] = ' '
	}
	if err := os.WriteFile(padded, buf, 0o644); err != nil {
		t.Fatalf("write padded file: %v", err)
	}
	if _, err := NewStore(padded).Load(); err != nil {
		t.Errorf("Load on a file of exactly the cap = %v, want nil", err)
	}
}

// TestLoadFollowsSymlinkToRegularFile pins the honest symlink state: a
// symlink resolving to a regular preset file is the instanced state — it
// exists and loads like the regular file itself.
func TestLoadFollowsSymlinkToRegularFile(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real.json")
	if err := os.WriteFile(real, []byte(`{"version":1,"user":{"name":"Ana"}}`), 0o644); err != nil {
		t.Fatalf("write real preset: %v", err)
	}
	link := filepath.Join(dir, "pip-preset.json")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	s := NewStore(link)
	exists, err := s.Exists()
	if err != nil || !exists {
		t.Fatalf("Exists on symlink-to-regular = (%v, %v), want (true, nil)", exists, err)
	}
	p, err := s.Load()
	if err != nil {
		t.Fatalf("Load on symlink-to-regular: %v", err)
	}
	if p.User.Name != "Ana" {
		t.Errorf("loaded name = %q, want %q", p.User.Name, "Ana")
	}
}

// TestLoadRejectsSymlinkToUnsafeTarget pins S2/R1-002: a symlink resolving
// to a non-regular or oversized target is refused the same way as the
// direct location — named error before any read of the target. As in
// TestLoadRejectsNonRegularLocations, Exists is asserted first so the RED
// proof never touches a read.
func TestLoadRejectsSymlinkToUnsafeTarget(t *testing.T) {
	dir := t.TempDir()
	targetDir := filepath.Join(dir, "target-dir")
	if err := os.Mkdir(targetDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	dirLink := filepath.Join(dir, "preset-dir-link.json")
	if err := os.Symlink(targetDir, dirLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	big := filepath.Join(dir, "target-big.json")
	if err := os.WriteFile(big, make([]byte, MaxPresetFileBytes+1), 0o644); err != nil {
		t.Fatalf("write big target: %v", err)
	}
	bigLink := filepath.Join(dir, "preset-big-link.json")
	if err := os.Symlink(big, bigLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	cases := []struct {
		name       string
		path       string
		wantExists bool
		wantErr    error
	}{
		// A symlink resolving to a non-regular target is refused at Exists
		// itself, before any read of the target.
		{"symlink to directory", dirLink, false, ErrNotRegularFile},
		// A symlink resolving to an oversized regular target still exists
		// (it is regular); the bounded load refuses it by size.
		{"symlink to oversized file", bigLink, true, ErrFileTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStore(tc.path)
			exists, err := s.Exists()
			if exists != tc.wantExists {
				t.Fatalf("Exists(%s) = %v, want %v", tc.name, exists, tc.wantExists)
			}
			if tc.wantExists {
				if err != nil {
					t.Fatalf("Exists(%s) error = %v, want nil", tc.name, err)
				}
			} else if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Exists(%s) error = %v, want %v", tc.name, err, tc.wantErr)
			}
			if _, err := s.Load(); !errors.Is(err, tc.wantErr) {
				t.Errorf("Load(%s) = %v, want %v", tc.name, err, tc.wantErr)
			}
		})
	}
}

// TestClear pins the removal contract: Clear removes the file, and clearing
// an absent preset is the honest named ErrNoPreset — never a silent success.
func TestClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pip-preset.json")
	s := NewStore(path)
	if err := s.Clear(); !errors.Is(err, ErrNoPreset) {
		t.Errorf("Clear on absent preset = %v, want ErrNoPreset", err)
	}
	if err := s.Save(Preset{Version: 1, User: User{Name: "Ana"}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := s.Clear(); err != nil {
		t.Errorf("Clear on instanced preset: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("preset file still exists after Clear: %v", err)
	}
	if err := s.Clear(); !errors.Is(err, ErrNoPreset) {
		t.Errorf("second Clear = %v, want ErrNoPreset", err)
	}
}
