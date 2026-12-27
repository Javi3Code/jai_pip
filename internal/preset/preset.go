// Package preset is PIP's machine-scoped preset store (PIP-13, S2): a
// single JSON file at installation level reflecting the user — the OS
// assistant's reflection of its owner («Planteemos cosas, es OS Assistant,
// reflejo del user»). The file lives where the installation declares it,
// in parity with the session dir convention: the -preset flag, over env
// PIP_PRESET_FILE, over the gitignored local default (DefaultPath, under
// the repo's gitignored tmp/) — local state never enters the repo.
//
// The schema is strict and honest: {"version":1,"user":{...},"updated_at"?}
// — unknown fields are rejected, string lengths are capped (short fields
// 64 characters, notes 500), and version must be 1. The honest states are
// named, never invented: an absent file means no preset instanced (never a
// fabricated default); a corrupt file, an unsupported version or an
// unreadable location surface named errors — never a silent fresh preset.
// Writes are atomic (temp file + rename in the same directory), so a reader
// never observes a half-written preset and a crash leaves either the
// previous or the new one.
//
// The preset is data, never authority: it carries no capability, enables
// nothing and grants nothing (S3); it is delivered into prompts as a
// clearly delimited reflection (T2), and PIP never guesses user data — a
// field that was not declared stays absent.
package preset

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// Version is the only supported preset schema version: a file carrying any
// other version is the named ErrUnsupportedVersion — never silently
// reinterpreted.
const Version = 1

// FileEnvVar is the environment declaration of the preset file location
// (the PIP_SESSION_DIR precedent): env PIP_PRESET_FILE=<path>.
const FileEnvVar = "PIP_PRESET_FILE"

// The length caps of the preset strings, in characters (runes): the short
// fields (name, reply_language, address, updated_at) cap at
// MaxShortFieldLen, the free-form notes at MaxNotesLen. The caps bound the
// declared text that T2 folds into the provider prompt.
const (
	MaxShortFieldLen = 64
	MaxNotesLen      = 500
)

// DefaultPath is the preset file location the CLI falls back to when
// neither the -preset flag nor env PIP_PRESET_FILE declares one: the
// gitignored local tmp/ directory (the session dir convention — local state
// never enters the repo).
var DefaultPath = filepath.Join("tmp", "pip-preset.json")

// Named outcomes of the preset store: honest, named errors — never an
// invented preset, never a silent fresh default.
var (
	// ErrNoPreset names the absent state: no preset file is instanced at
	// the declared location. It is the honest "none" state, never a
	// fabricated default.
	ErrNoPreset = errors.New("no preset instanced")
	// ErrCorruptPreset names a preset file that cannot be read as the
	// declared JSON schema: malformed JSON, a missing required field, a
	// non-string field — an honest named failure, never a silent fresh
	// preset.
	ErrCorruptPreset = errors.New("corrupt preset file")
	// ErrUnsupportedVersion names a preset file whose version is not the
	// supported one: it is never silently reinterpreted.
	ErrUnsupportedVersion = errors.New("unsupported preset version")
	// ErrUnknownField names a field outside the declared schema (top
	// level or inside "user"): strict validation rejects it — never
	// silently dropped, never stored.
	ErrUnknownField = errors.New("unknown preset field")
	// ErrFieldTooLong names a preset string over its length cap (short
	// fields 64 characters, notes 500).
	ErrFieldTooLong = errors.New("preset field exceeds its length cap")
)

// User is the owner reflection the preset carries. Every field is
// optional and stays absent when not declared — PIP never guesses user
// data. Name, ReplyLanguage and Address cap at MaxShortFieldLen
// characters; Notes caps at MaxNotesLen.
type User struct {
	Name          string `json:"name,omitempty"`
	ReplyLanguage string `json:"reply_language,omitempty"`
	Address       string `json:"address,omitempty"`
	Notes         string `json:"notes,omitempty"`
}

// Preset is the machine-scoped preset file: the schema version (always
// Version on disk), the owner reflection, and the optional update
// timestamp (RFC 3339, stamped by the CLI at init).
type Preset struct {
	Version   int    `json:"version"`
	User      User   `json:"user"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// ResolvePath applies the preset file precedence, in parity with the
// session dir convention: the declared flag value wins over env
// PIP_PRESET_FILE, which wins over the gitignored local default.
func ResolvePath(flagValue string) string {
	if flagValue != "" {
		return flagValue
	}
	if env := os.Getenv(FileEnvVar); env != "" {
		return env
	}
	return DefaultPath
}

// Store reads and writes the preset file at a declared location.
type Store struct {
	path string
}

// NewStore returns a store over the preset file at path.
func NewStore(path string) *Store { return &Store{path: path} }

// Path returns the declared preset file location.
func (s *Store) Path() string { return s.path }

// Exists reports whether a preset file is instanced at the declared
// location. A missing file is the honest false; any other stat failure is
// a named error — never a silent "absent".
func (s *Store) Exists() (bool, error) {
	_, err := os.Stat(s.path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("stat %s: %w", s.path, err)
}

// Load reads and strictly validates the preset file. The honest states: an
// absent file fails with the named ErrNoPreset (never a fabricated
// default); an unreadable location, malformed JSON, a missing required
// field or a non-string field fail with the named ErrCorruptPreset; a
// version other than Version fails with the named ErrUnsupportedVersion; a
// field outside the declared schema fails with the named ErrUnknownField;
// a string over its cap fails with the named ErrFieldTooLong — every
// failure named, never a silent fresh preset.
func (s *Store) Load() (Preset, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Preset{}, fmt.Errorf("load: %w at %s", ErrNoPreset, s.path)
		}
		return Preset{}, fmt.Errorf("load: read %s: %w", s.path, err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Preset{}, fmt.Errorf("load: %w %s: %w", ErrCorruptPreset, s.path, err)
	}
	// Strict top-level schema: only version, user and updated_at exist.
	for k := range raw {
		switch k {
		case "version", "user", "updated_at":
		default:
			return Preset{}, fmt.Errorf("load: %w %s: %q", ErrUnknownField, s.path, k)
		}
	}
	// version is required and must be exactly Version.
	vRaw, ok := raw["version"]
	if !ok {
		return Preset{}, fmt.Errorf("load: %w %s: missing required field %q", ErrCorruptPreset, s.path, "version")
	}
	var version int
	if err := json.Unmarshal(vRaw, &version); err != nil {
		return Preset{}, fmt.Errorf("load: %w %s: %q is not a number", ErrCorruptPreset, s.path, "version")
	}
	if version != Version {
		return Preset{}, fmt.Errorf("load: %w %s: version %d (want %d)", ErrUnsupportedVersion, s.path, version, Version)
	}
	// user is required and an object of optional string fields.
	uRaw, ok := raw["user"]
	if !ok {
		return Preset{}, fmt.Errorf("load: %w %s: missing required field %q", ErrCorruptPreset, s.path, "user")
	}
	var um map[string]json.RawMessage
	if err := json.Unmarshal(uRaw, &um); err != nil {
		return Preset{}, fmt.Errorf("load: %w %s: %q is not an object", ErrCorruptPreset, s.path, "user")
	}
	var user User
	for k, v := range um {
		var cap int
		switch k {
		case "name":
			cap = MaxShortFieldLen
		case "reply_language":
			cap = MaxShortFieldLen
		case "address":
			cap = MaxShortFieldLen
		case "notes":
			cap = MaxNotesLen
		default:
			return Preset{}, fmt.Errorf("load: %w %s: user.%s", ErrUnknownField, s.path, k)
		}
		var val string
		if err := json.Unmarshal(v, &val); err != nil {
			return Preset{}, fmt.Errorf("load: %w %s: user.%s is not a string", ErrCorruptPreset, s.path, k)
		}
		if utf8.RuneCountInString(val) > cap {
			return Preset{}, fmt.Errorf("load: %w %s: user.%s exceeds %d characters", ErrFieldTooLong, s.path, k, cap)
		}
		switch k {
		case "name":
			user.Name = val
		case "reply_language":
			user.ReplyLanguage = val
		case "address":
			user.Address = val
		case "notes":
			user.Notes = val
		}
	}
	// updated_at is an optional string, capped like the other short fields.
	var updatedAt string
	if aRaw, ok := raw["updated_at"]; ok {
		if err := json.Unmarshal(aRaw, &updatedAt); err != nil {
			return Preset{}, fmt.Errorf("load: %w %s: %q is not a string", ErrCorruptPreset, s.path, "updated_at")
		}
		if utf8.RuneCountInString(updatedAt) > MaxShortFieldLen {
			return Preset{}, fmt.Errorf("load: %w %s: %q exceeds %d characters", ErrFieldTooLong, s.path, "updated_at", MaxShortFieldLen)
		}
	}
	return Preset{Version: version, User: user, UpdatedAt: updatedAt}, nil
}

// Save writes the preset atomically: the directory is created when missing,
// a temp file in the same directory is written and renamed over the preset
// file, so a reader never observes a half-written preset and a crash leaves
// either the previous or the new one. The preset is validated before the
// write — an over-cap field or a wrong version never reaches disk.
func (s *Store) Save(p Preset) error {
	if p.Version != Version {
		return fmt.Errorf("save: %w %s: version %d (want %d)", ErrUnsupportedVersion, s.path, p.Version, Version)
	}
	if err := validateUser(p.User); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	if utf8.RuneCountInString(p.UpdatedAt) > MaxShortFieldLen {
		return fmt.Errorf("save: %w %s: %q exceeds %d characters", ErrFieldTooLong, s.path, "updated_at", MaxShortFieldLen)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("save: mkdir %s: %w", dir, err)
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return fmt.Errorf("save: marshal preset: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".pip-preset-*.tmp")
	if err != nil {
		return fmt.Errorf("save: create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("save: write temp %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("save: close temp %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("save: rename into %s: %w", dir, err)
	}
	return nil
}

// Clear removes the preset file from the declared location. An absent
// preset fails with the named ErrNoPreset — never a silent success.
func (s *Store) Clear() error {
	if err := os.Remove(s.path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("clear: %w at %s", ErrNoPreset, s.path)
		}
		return fmt.Errorf("clear: remove %s: %w", s.path, err)
	}
	return nil
}

// validateUser checks the owner reflection against the length caps — the
// write-side mirror of the load-side validation, so an over-cap preset
// never reaches disk.
func validateUser(u User) error {
	for _, f := range []struct {
		name string
		val  string
		cap  int
	}{
		{"user.name", u.Name, MaxShortFieldLen},
		{"user.reply_language", u.ReplyLanguage, MaxShortFieldLen},
		{"user.address", u.Address, MaxShortFieldLen},
		{"user.notes", u.Notes, MaxNotesLen},
	} {
		if utf8.RuneCountInString(f.val) > f.cap {
			return fmt.Errorf("%w %s exceeds %d characters", ErrFieldTooLong, f.name, f.cap)
		}
	}
	return nil
}
