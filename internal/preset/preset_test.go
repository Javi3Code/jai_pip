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
	"os"
	"path/filepath"
	"strings"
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
