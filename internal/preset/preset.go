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
// 64 characters, notes 500), the provider's reserved reflection marker
// sequences are rejected in any field value (a marker-carrying value could
// break out of the delimited "User reflection" data block), and version must
// be 1. `user` must be a JSON object and every declared string a JSON
// string: a JSON null is corrupt, never read as empty or absent
// (R1-001/R3-001), and a present `updated_at` is validated as an RFC 3339
// timestamp (R2-003). The honest states are named, never invented: an absent
// file means no preset instanced (never a fabricated default); a corrupt
// file, an unsupported version or an unreadable location surface named errors
// — never a silent fresh preset. Only a regular file is present/valid
// (S2, R1-002): a device, FIFO or directory — directly or through a
// symlink — fails with the named ErrNotRegularFile, a file over the
// documented size cap (MaxPresetFileBytes) with the named ErrFileTooLarge,
// and no load read ever exceeds the cap. Writes are atomic (temp file + rename in the
// same directory), so a reader never observes a half-written preset and a
// crash leaves either the previous or the new one. SaveNew instances without
// ever clobbering: its link fails when the destination already exists
// (R1-002).
//
// The preset is data, never authority: it carries no capability, enables
// nothing and grants nothing (S3); it is delivered into prompts as a
// clearly delimited reflection (T2), and PIP never guesses user data — a
// field that was not declared stays absent.
package preset

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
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

// MaxPresetFileBytes is the documented size cap of the preset file: the
// strict schema (short fields 64 characters, notes 500) can never declare
// anything near it, and the cap bounds the load read — a file over the cap
// fails with the named ErrFileTooLarge, and no read of the preset file ever
// exceeds the cap (S2, R1-002).
const MaxPresetFileBytes = 64 * 1024

// The provider's reserved reflection marker sequences: the "User
// reflection" data block T2 folds into the provider prompt is delimited by
// them, so a preset field value carrying either sequence could break out of
// the block and smuggle structure into the prompt. Strict validation
// rejects them in any preset field value — at write (Validate, which the CLI
// inherits) and at read (Load, so a file on disk can never smuggle them in).
const (
	ReflectionMarkerOpen  = "<<<USER_REFLECTION"
	ReflectionMarkerClose = "USER_REFLECTION>>>"
)

// DefaultPath is the preset file location the CLI falls back to when
// neither the -preset flag nor env PIP_PRESET_FILE declares one: the
// gitignored local tmp/ directory (the session dir convention — local state
// never enters the repo). The path is relative and resolved at runtime:
// it names an installation-level location relative to the process working
// directory (R2-001 — like the session dir convention, the default only
// holds where the process runs).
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
	// ErrReservedMarker names a preset field value carrying one of the
	// provider's reserved reflection marker sequences: it could break out of
	// the delimited "User reflection" data block — rejected honestly, never
	// stored, never delivered.
	ErrReservedMarker = errors.New("preset field contains a reserved reflection marker")
	// ErrPresetExists names the state a preset is already instanced at the
	// declared location: the no-clobber SaveNew refuses — it never
	// overwrites, so a concurrent init can never clobber the winner
	// (R1-002).
	ErrPresetExists = errors.New("preset already instanced")
	// ErrNotRegularFile names a preset location that is not a regular file:
	// a character/block device, a FIFO or a directory — directly or through
	// a symlink — is never a preset. The named error fires before any read,
	// so a never-EOF location can never reach an unbounded read (S2,
	// R1-002).
	ErrNotRegularFile = errors.New("preset location is not a regular file")
	// ErrFileTooLarge names a preset file over the documented size cap
	// (MaxPresetFileBytes): the load read is bounded, and an over-cap file
	// fails with the named error instead of exhausting memory (S2, R1-002).
	ErrFileTooLarge = errors.New("preset file exceeds the size cap")
)

// User is the owner reflection the preset carries. Every field is
// optional and stays absent when not declared — PIP never guesses user
// data. Name, ReplyLanguage and Address cap at MaxShortFieldLen
// characters; Notes caps at MaxNotesLen. No field may carry a reserved
// reflection marker sequence (ReflectionMarkerOpen/Close): the values ride
// into the provider prompt as a delimited data block and a marker could
// break out of it.
type User struct {
	Name          string `json:"name,omitempty"`
	ReplyLanguage string `json:"reply_language,omitempty"`
	Address       string `json:"address,omitempty"`
	Notes         string `json:"notes,omitempty"`
}

// Preset is the machine-scoped preset file: the schema version (always
// Version on disk), the owner reflection — required, a JSON object on disk,
// never null (R2-002) — and the optional update timestamp (RFC 3339,
// stamped by the CLI at init).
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
// location. Only a regular file is present: a non-regular location — a
// device, FIFO or directory, directly or through a symlink — fails with the
// named ErrNotRegularFile, never "exists" and never an invitation to read
// it (S2, R1-002). A missing file is the honest false; any other stat
// failure is a named error — never a silent "absent".
func (s *Store) Exists() (bool, error) {
	info, err := os.Stat(s.path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("stat %s: %w: location mode %s", s.path, ErrNotRegularFile, info.Mode())
		}
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("stat %s: %w", s.path, err)
}

// Load reads and strictly validates the preset file. The honest states: an
// absent file fails with the named ErrNoPreset (never a fabricated
// default); a non-regular location — a device, FIFO or directory, directly
// or through a symlink — fails with the named ErrNotRegularFile before any
// read (S2, R1-002); a file over the documented size cap fails with the
// named ErrFileTooLarge and the read itself is bounded (S2, R1-002); an
// unreadable location, malformed JSON, a missing required
// field or a non-string field fail with the named ErrCorruptPreset; a
// version other than Version fails with the named ErrUnsupportedVersion; a
// field outside the declared schema fails with the named ErrUnknownField;
// string over its cap fails with the named ErrFieldTooLong; a JSON null
// where the schema requires a value fails with the named ErrCorruptPreset
// (null is never accepted as empty or absent — R1-001/R3-001); an
// unparseable updated_at fails with the named ErrCorruptPreset (R2-003); a
// field value carrying a reserved reflection marker fails with the named
// ErrReservedMarker; every failure named, never a silent fresh preset.
// Decoded maps are validated in sorted key order (R3-002), so the same
// malformed document always yields the same sentinel error and names the
// same offending field.
func (s *Store) Load() (Preset, error) {
	data, err := readPresetBounded(s.path)
	if err != nil {
		return Preset{}, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Preset{}, fmt.Errorf("load: %w %s: %w", ErrCorruptPreset, s.path, err)
	}
	// Strict top-level schema: only version, user and updated_at exist.
	// Iterated in sorted key order (R3-002), so the same malformed document
	// always names the same offending field.
	for _, k := range sortedKeys(raw) {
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
	if jsonNull(vRaw) {
		return Preset{}, fmt.Errorf("load: %w %s: %q is null, want a number — null is not a value, never absent", ErrCorruptPreset, s.path, "version")
	}
	var version int
	if err := json.Unmarshal(vRaw, &version); err != nil {
		return Preset{}, fmt.Errorf("load: %w %s: %q is not a number", ErrCorruptPreset, s.path, "version")
	}
	if version != Version {
		return Preset{}, fmt.Errorf("load: %w %s: version %d (want %d)", ErrUnsupportedVersion, s.path, version, Version)
	}
	// user is required and must be a JSON object of optional string fields
	// (R2-002): a null user is corrupt — null is not an object and never an
	// empty user (R1-001/R3-001).
	uRaw, ok := raw["user"]
	if !ok {
		return Preset{}, fmt.Errorf("load: %w %s: missing required field %q", ErrCorruptPreset, s.path, "user")
	}
	if jsonNull(uRaw) {
		return Preset{}, fmt.Errorf("load: %w %s: %q is null, want an object — null is not an object, never an empty user", ErrCorruptPreset, s.path, "user")
	}
	var um map[string]json.RawMessage
	if err := json.Unmarshal(uRaw, &um); err != nil {
		return Preset{}, fmt.Errorf("load: %w %s: %q is not an object", ErrCorruptPreset, s.path, "user")
	}
	// The user fields are validated in sorted key order (R3-002): the same
	// malformed document always yields the same sentinel error and names the
	// same offending field.
	var user User
	for _, k := range sortedKeys(um) {
		v := um[k]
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
		if jsonNull(v) {
			return Preset{}, fmt.Errorf("load: %w %s: user.%s is null, want a string — null is not a string, never an empty value", ErrCorruptPreset, s.path, k)
		}
		var val string
		if err := json.Unmarshal(v, &val); err != nil {
			return Preset{}, fmt.Errorf("load: %w %s: user.%s is not a string", ErrCorruptPreset, s.path, k)
		}
		if utf8.RuneCountInString(val) > cap {
			return Preset{}, fmt.Errorf("load: %w %s: user.%s exceeds %d characters", ErrFieldTooLong, s.path, k, cap)
		}
		if err := checkReservedMarker("user."+k, val); err != nil {
			return Preset{}, fmt.Errorf("load: %s: %w", s.path, err)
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
	// updated_at is an optional string, capped like the other short fields,
	// and validated as an RFC 3339 timestamp when present (R2-003): an
	// unparseable timestamp is the honest named error, never silently kept.
	var updatedAt string
	if aRaw, ok := raw["updated_at"]; ok {
		if jsonNull(aRaw) {
			return Preset{}, fmt.Errorf("load: %w %s: %q is null, want a string — null is not a string, never an empty value", ErrCorruptPreset, s.path, "updated_at")
		}
		if err := json.Unmarshal(aRaw, &updatedAt); err != nil {
			return Preset{}, fmt.Errorf("load: %w %s: %q is not a string", ErrCorruptPreset, s.path, "updated_at")
		}
		if utf8.RuneCountInString(updatedAt) > MaxShortFieldLen {
			return Preset{}, fmt.Errorf("load: %w %s: %q exceeds %d characters", ErrFieldTooLong, s.path, "updated_at", MaxShortFieldLen)
		}
		if err := checkReservedMarker("updated_at", updatedAt); err != nil {
			return Preset{}, fmt.Errorf("load: %s: %w", s.path, err)
		}
		if _, err := time.Parse(time.RFC3339, updatedAt); err != nil {
			return Preset{}, fmt.Errorf("load: %w %s: %q is not a valid RFC 3339 timestamp", ErrCorruptPreset, s.path, updatedAt)
		}
	}
	return Preset{Version: version, User: user, UpdatedAt: updatedAt}, nil
}

// readPresetBounded reads the preset file with every read bounded (S2,
// R1-002): the location is checked before any read — only a regular file
// is read, so a device, FIFO or directory (directly or through a symlink)
// fails with the named ErrNotRegularFile and a never-EOF location can never
// reach an unbounded read — and the read itself never exceeds
// MaxPresetFileBytes+1 bytes, so an over-cap file fails with the named
// ErrFileTooLarge instead of exhausting memory. The regularity and size are
// re-checked on the opened file (fstat), so the bound holds even against a
// concurrent swap of the location.
func readPresetBounded(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load: %w at %s", ErrNoPreset, path)
		}
		return nil, fmt.Errorf("load: stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("load: %s: %w: location mode %s", path, ErrNotRegularFile, info.Mode())
	}
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("load: %w at %s", ErrNoPreset, path)
		}
		return nil, fmt.Errorf("load: open %s: %w", path, err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return nil, fmt.Errorf("load: stat %s: %w", path, err)
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("load: %s: %w: location mode %s", path, ErrNotRegularFile, info.Mode())
	} else if info.Size() > MaxPresetFileBytes {
		return nil, fmt.Errorf("load: %s: %w: %d bytes (cap %d)", path, ErrFileTooLarge, info.Size(), MaxPresetFileBytes)
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxPresetFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("load: read %s: %w", path, err)
	}
	if int64(len(data)) > MaxPresetFileBytes {
		return nil, fmt.Errorf("load: %s: %w: over %d bytes", path, ErrFileTooLarge, MaxPresetFileBytes)
	}
	return data, nil
}

// jsonNull reports whether a raw JSON value is the literal null. The strict
// schema treats null honestly: wherever the schema requires an object, a
// string or a number, a null is corrupt — it is never read as empty, absent
// or a zero value (R1-001/R3-001).
func jsonNull(raw json.RawMessage) bool {
	return string(bytes.TrimSpace(raw)) == "null"
}

// sortedKeys returns the keys of a decoded JSON object in sorted order: the
// strict validation iterates decoded maps in a stable order (R3-002), so the
// same malformed document always yields the same sentinel error and names the
// same offending field.
func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// checkReservedMarker rejects a reserved reflection marker sequence in a
// preset field value — the single source of the delimiter hardening, reached
// from validateUser and Validate (write side) and from Load (read side), so
// the rule never drifts between them.
func checkReservedMarker(field, val string) error {
	if strings.Contains(val, ReflectionMarkerOpen) || strings.Contains(val, ReflectionMarkerClose) {
		return fmt.Errorf("%w: %s", ErrReservedMarker, field)
	}
	return nil
}

// Save writes the preset atomically, replacing any preset already instanced
// (the explicit --force path): the directory is created when missing, a temp
// file in the same directory is written and renamed over the preset file, so
// a reader never observes a half-written preset and a crash leaves either the
// previous or the new one. The preset is validated before the write — an
// over-cap field, an unparseable timestamp or a wrong version never reaches
// disk. To instance without ever clobbering, use SaveNew.
func (s *Store) Save(p Preset) error {
	if err := Validate(p); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("save: mkdir %s: %w", dir, err)
	}
	tmpName, err := writeTempPreset(dir, p)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("save: rename into %s: %w", dir, err)
	}
	return nil
}

// SaveNew instances the preset without ever clobbering (R1-002): the temp
// file is written in the same directory and hard-linked over the preset
// file — the link fails when the destination already exists (EEXIST, the
// named ErrPresetExists), so a concurrent init can never overwrite a preset
// another writer instanced. The preset is validated before the write,
// exactly as Save validates it.
func (s *Store) SaveNew(p Preset) error {
	if err := Validate(p); err != nil {
		return fmt.Errorf("save: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("save: mkdir %s: %w", dir, err)
	}
	tmpName, err := writeTempPreset(dir, p)
	if err != nil {
		return err
	}
	if err := os.Link(tmpName, s.path); err != nil {
		os.Remove(tmpName)
		if errors.Is(err, os.ErrExist) {
			return fmt.Errorf("save: %w at %s", ErrPresetExists, s.path)
		}
		return fmt.Errorf("save: link into %s: %w", s.path, err)
	}
	if err := os.Remove(tmpName); err != nil {
		return fmt.Errorf("save: remove temp %s (the preset was instanced): %w", tmpName, err)
	}
	return nil
}

// writeTempPreset marshals the preset into a temp file in dir and returns
// its name — the atomic-write preparation shared by Save and SaveNew.
func writeTempPreset(dir string, p Preset) (string, error) {
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", fmt.Errorf("save: marshal preset: %w", err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".pip-preset-*.tmp")
	if err != nil {
		return "", fmt.Errorf("save: create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return "", fmt.Errorf("save: write temp %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return "", fmt.Errorf("save: close temp %s: %w", tmpName, err)
	}
	return tmpName, nil
}

// Validate is the single source of the write-side schema validation
// (R2-004): the version must be Version, every owner string within its cap
// and free of reserved reflection markers, and a present updated_at an RFC
// 3339 timestamp within the short cap, free of markers too.
// Store.Save, Store.SaveNew and the CLI all route through it — the caps and
// the rules never drift between the store and the CLI.
func Validate(p Preset) error {
	if p.Version != Version {
		return fmt.Errorf("%w: version %d (want %d)", ErrUnsupportedVersion, p.Version, Version)
	}
	if err := validateUser(p.User); err != nil {
		return err
	}
	if p.UpdatedAt != "" {
		if utf8.RuneCountInString(p.UpdatedAt) > MaxShortFieldLen {
			return fmt.Errorf("%w: updated_at exceeds %d characters", ErrFieldTooLong, MaxShortFieldLen)
		}
		if err := checkReservedMarker("updated_at", p.UpdatedAt); err != nil {
			return err
		}
		if _, err := time.Parse(time.RFC3339, p.UpdatedAt); err != nil {
			return fmt.Errorf("%w: updated_at %q is not a valid RFC 3339 timestamp", ErrCorruptPreset, p.UpdatedAt)
		}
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
// write-side mirror of the load-side validation, so an over-cap preset never
// reaches disk. It is reached only through Validate (R2-004).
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
			return fmt.Errorf("%w: %s exceeds %d characters", ErrFieldTooLong, f.name, f.cap)
		}
		if err := checkReservedMarker(f.name, f.val); err != nil {
			return err
		}
	}
	return nil
}
