// Package session is PIP's durable session state store (S3/S4): one JSON
// record per session — session id, repo, prompt, provider, plan steps,
// per-step results, the conversation messages of a conversational session
// (T2, S4), the turn cards (wave 6, S1/S2), last completed index and status — written to a declared
// state location so a cancelled or crashed run leaves a resumable record.
//
// The store is strictly opt-in, declared by env PIP_SESSION_DIR=<dir> (the
// PIP_EVENT_LOG precedent): one record file per session
// (<dir>/<session-id>.json), written atomically (temp file + rename) at
// step boundaries. With the declaration off there is no store and no
// writes — behavior is byte-identical to a PIP without this package.
//
// Like the event stream, the state store is behavior-neutral: a broken sink
// (unwritable location, failing write) is counted (Failures) and ignored —
// it never fails a run and never changes a loop decision. The store owns
// the durable session lifecycle; the serve run registry (the cancel
// surface) stays in-memory.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Javi3Code/jai_pip/internal/redact"
)

// The session record statuses (S3): a record is written at step boundaries
// while the run is in flight (running), and finalized when the run answers
// (completed, failed or cancelled).
const (
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

// Named outcomes of the state store: honest, named errors — never an
// invented record, never a silent success.
var (
	// ErrUnknownSession names the load of a session id with no record in
	// the state directory.
	ErrUnknownSession = errors.New("unknown session")
	// ErrSessionCompleted names the resume of a session whose record is
	// already completed: there is nothing left to resume.
	ErrSessionCompleted = errors.New("session already completed")
	// ErrSessionNoPlan names the resume of a record with no plan (a
	// conversational session record): there are no plan steps to re-run, so
	// resume is an honest named failure instead of a misleading "0 of 0"
	// success that mutates the record.
	ErrSessionNoPlan = errors.New("session has no plan")
	// ErrStoreDisabled names the use of a store while the declaration is
	// off: PIP_SESSION_DIR is not set, so no state location is declared.
	ErrStoreDisabled = errors.New("session state store disabled: set PIP_SESSION_DIR=<dir> to enable")
	// ErrInvalidSessionID names a session id that cannot name a record
	// file (a path separator, a traversal, an empty id): it is never
	// written to or read from the state directory — the path-traversal
	// guard of the store.
	ErrInvalidSessionID = errors.New("invalid session id")
)

// Record is the durable session state record (S3): everything a resumed
// run needs to continue a session without re-planning — the session id,
// the repo and prompt the run was given, the provider name, the plan
// steps, the per-step results, the conversation messages of a
// conversational session (T2, S4), the honest turn cards (wave 6, S1/S2),
// the last completed index (-1 when no step has completed) and the run
// status.
//
// Invariant maintained by the loop: Results carries exactly the completed
// steps — len(Results) == LastCompleted+1 (empty when LastCompleted < 0).
// The failed or killed step of a previous run is not completed progress:
// it is re-run on resume, and its old result is never reported as new.
type Record struct {
	SessionID     string   `json:"session_id"`
	Repo          string   `json:"repo"`
	Prompt        string   `json:"prompt"`
	Provider      string   `json:"provider"`
	Plan          []string `json:"plan"`
	Results       []string `json:"results"`
	LastCompleted int      `json:"last_completed"`
	// Messages carries the conversation of a conversational session (T2,
	// S4): the user prompts, assistant replies and harness observations,
	// oldest first — the history a follow-up prompt in the same session
	// continues from, persisted so the conversation survives across turns
	// instead of being folded into a text report. Additive: the field is
	// omitempty, so a record written without a conversation (a plan/act
	// record, or a record from before the field existed) keeps its exact
	// JSON shape and stays a valid record — the existing fields and their
	// shape are unchanged.
	Messages []Message `json:"messages,omitempty"`
	// Cards carries the honest turn cards of the session (wave 6, S1/S2):
	// one structured card per proposed command — the command, the phase
	// (proposed|executed|denied|failed), the verified flag, the exit code
	// when known, the bounded output and the reason — collected across the
	// session's turns, oldest first. Persisted so GET /api/transcript serves
	// the whole session's cards after a restart. Additive: the field is
	// omitempty, so a record without cards keeps its exact JSON shape.
	Cards  []Card `json:"cards,omitempty"`
	Status string `json:"status"`
}

// Card is one honest turn card persisted in a session record (wave 6,
// S1/S2): what was proposed and what came out. The session package owns the
// durable shape; the agent package's TurnCard is the loop's live form and
// the serve layer renders the pinned wire shape from it.
//
// Honesty: Phase is "proposed" (proposed, not executed), "executed" (guard
// allowed and the command really ran), "denied" (the guard denied; Reason
// names the rule) or "failed" (ran and exited non-zero, or the sandbox
// failed; ExitCode is set when known). Verified is true ONLY when the guard
// allowed, the command really ran and exited 0 — never for a proposal, a
// denial, a failure or an unknown outcome. Output is bounded (truncated
// honestly with a visible marker when long).
type Card struct {
	// Command is the command line that was proposed.
	Command string `json:"command"`
	// Phase is the honest phase: proposed|executed|denied|failed.
	Phase string `json:"phase"`
	// Verified is true ONLY when the guard allowed, the command really ran
	// and exited 0.
	Verified bool `json:"verified"`
	// ExitCode is the observed exit code when known; nil (omitted, never
	// null) when unknown.
	ExitCode *int `json:"exitCode,omitempty"`
	// Output is the observed output, bounded and truncated honestly with a
	// visible marker when long; empty when nothing ran.
	Output string `json:"output"`
	// Reason names the guard rule on a denial, the failure on a failed card
	// or why an outcome is unverified; empty for a verified execution.
	Reason string `json:"reason"`
	// Uncertain marks a denial the guard could not judge safely (wave 7,
	// S3): a fail-closed / unjudgeable rule or an unclassifiable verdict.
	// Additive and omitempty: absent on every plain denial and every other
	// card, so the persisted record shape stays byte-identical without it.
	Uncertain bool `json:"uncertain,omitempty"`
	// Question names what the owner can do for an uncertain denial
	// (reformulate the command or run it themselves); present only when
	// Uncertain is true.
	Question string `json:"question,omitempty"`
}

// Message is one turn of the conversation persisted in a session record
// (T2, S4): the speaker's role and the turn's text. The session package
// owns this durable shape so the record is a self-contained artifact; the
// agent package's conversational Message is the loop's live form of the
// same turn, and the loop converts between the two at the record boundary.
// The roles are the loop's: "user" (the owner's prompts), "assistant"
// (the model's replies, verbatim) and "observation" (the harness feedback
// after a proposed command).
type Message struct {
	// Role is the turn's speaker ("user", "assistant" or "observation").
	Role string `json:"role"`
	// Text is the turn's content.
	Text string `json:"text"`
}

// Store writes and reads session state records in a declared directory.
// A nil *Store is a valid disabled store: every method is safe (Save is a
// no-op, Load fails with the named ErrStoreDisabled), so callers can always
// hold one without nil checks at the call sites.
type Store struct {
	dir      string
	mu       sync.Mutex
	failures int64
}

// NewStore returns a store writing records to dir.
func NewStore(dir string) *Store { return &Store{dir: dir} }

// FromEnv builds the store from the environment declaration (S3): a store
// when PIP_SESSION_DIR names a location, nil otherwise (opt-in, silent by
// default — the PIP_EVENT_LOG precedent). The directory is not created
// here; the first Save creates it, and an unwritable location is a broken
// sink: counted and ignored, never fatal.
func FromEnv() *Store {
	dir := os.Getenv("PIP_SESSION_DIR")
	if dir == "" {
		return nil
	}
	return NewStore(dir)
}

// Enabled reports whether the store is declared and active. A nil *Store is
// disabled.
func (s *Store) Enabled() bool { return s != nil && s.dir != "" }

// Dir returns the declared state directory ("" when disabled).
func (s *Store) Dir() string {
	if s == nil {
		return ""
	}
	return s.dir
}

// validSessionID reports whether id can name a record file inside the state
// directory: non-empty, a single path component, and not "." or "..". The
// guard keeps a client-supplied session id (the serve cancel handle) from
// escaping the state directory.
func validSessionID(id string) bool {
	if id == "" || id == "." || id == ".." || id == modelSelectionID {
		return false
	}
	if strings.ContainsRune(id, '/') || strings.ContainsRune(id, filepath.Separator) {
		return false
	}
	return filepath.Base(id) == id
}

// IsValid reports whether id can name a record file inside the state
// directory: non-empty, a single path component, and not "." or "..". It
// is the store's path-traversal guard, exported for the serve boundary:
// a client-supplied session id is validated here before the run
// registers, so an invalid id is rejected honestly (400, exitCode 1)
// instead of "succeeding" with a silent persistence no-op. The store's
// Save, Load and Discard enforce the same guard — one guard, never two
// that can drift.
func IsValid(id string) bool { return validSessionID(id) }

// path returns the record file path for session.
func (s *Store) path(session string) string {
	return filepath.Join(s.dir, session+".json")
}

// Save writes the record atomically: a temp file in the state directory is
// written and renamed over the record file, so a reader never observes a
// half-written record and a crash leaves either the previous or the new
// record. A disabled store is a no-op (nil error). A broken sink — an
// invalid id, an unwritable location, a failing write — is counted
// (Failures) and returned to the caller, which ignores it (S3: a broken
// state sink never fails a run).
func (s *Store) Save(rec Record) error {
	if !s.Enabled() {
		return nil
	}
	if !validSessionID(rec.SessionID) {
		s.mu.Lock()
		s.failures++
		s.mu.Unlock()
		return fmt.Errorf("save: %w %q", ErrInvalidSessionID, rec.SessionID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		s.failures++
		return fmt.Errorf("save: mkdir %s: %w", s.dir, err)
	}
	// Audit redaction (wave 7, S2): the persisted record carries no
	// credentials at all — every stored string field (repo/prompt/provider,
	// plan entries, results entries, every message text regardless of role,
	// and every card string) is run through the pure redaction pass on a
	// copy before it is marshalled, with the visible marker. Non-secret
	// text is byte-identical. The live in-memory conversation used as model
	// history keeps its text; on resume the stored (redacted, marked) copy
	// is what replays — accepted behaviour. SessionID is never rewritten
	// because it names the record file.
	rec = redactRecord(rec)
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		s.failures++
		return fmt.Errorf("save: marshal record %q: %w", rec.SessionID, err)
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(s.dir, ".pip-session-*.tmp")
	if err != nil {
		s.failures++
		return fmt.Errorf("save: create temp in %s: %w", s.dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		s.failures++
		return fmt.Errorf("save: write temp %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		s.failures++
		return fmt.Errorf("save: close temp %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, s.path(rec.SessionID)); err != nil {
		os.Remove(tmpName)
		s.failures++
		return fmt.Errorf("save: rename into %s: %w", s.dir, err)
	}
	return nil
}

// Load reads the record for session from the state directory. A disabled
// store fails with the named ErrStoreDisabled; an invalid session id with
// the named ErrInvalidSessionID; an unknown session with the named
// ErrUnknownSession — honest named failures, never an invented record.
func (s *Store) Load(session string) (Record, error) {
	if !s.Enabled() {
		return Record{}, ErrStoreDisabled
	}
	if !validSessionID(session) {
		return Record{}, fmt.Errorf("load: %w %q", ErrInvalidSessionID, session)
	}
	data, err := os.ReadFile(s.path(session))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Record{}, fmt.Errorf("load: %w %q", ErrUnknownSession, session)
		}
		return Record{}, fmt.Errorf("load: read %s: %w", s.path(session), err)
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return Record{}, fmt.Errorf("load: parse record %q: %w", session, err)
	}
	return rec, nil
}

// List reads every session record in the state directory and returns them
// most recently active first: the record file's modification time — the
// last step boundary the run wrote — descending, with ties broken by
// session id so the order is deterministic (S6: the session selector).
//
// The scan reads only regular <id>.json files whose id names a record
// file; directories, non-json files, the store's transient write temps
// (.pip-session-*.tmp) and ids that cannot name a record file are foreign
// and ignored. A disabled store fails with the named ErrStoreDisabled; a
// missing directory is the honest empty list (a fresh declaration); a
// record that cannot be parsed fails honestly — never a silently skipped
// corrupt record.
func (s *Store) List() ([]Record, error) {
	if !s.Enabled() {
		return nil, ErrStoreDisabled
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("list: read %s: %w", s.dir, err)
	}
	type dated struct {
		rec Record
		mod time.Time
	}
	var found []dated
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		if !validSessionID(id) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil, fmt.Errorf("list: stat %s: %w", e.Name(), err)
		}
		rec, err := s.Load(id)
		if err != nil {
			return nil, err
		}
		found = append(found, dated{rec: rec, mod: info.ModTime()})
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].mod.Equal(found[j].mod) {
			return found[i].rec.SessionID < found[j].rec.SessionID
		}
		return found[i].mod.After(found[j].mod)
	})
	recs := make([]Record, 0, len(found))
	for _, d := range found {
		recs = append(recs, d.rec)
	}
	return recs, nil
}

// Discard deletes the session's record file from the state directory — the
// residue cleanup of a session (S7). The record file is the only per-session
// artifact the store leaves behind: the atomic write's temp file is renamed
// over the record (or removed on failure), so there is no other residue to
// clean.
//
// A disabled store fails with the named ErrStoreDisabled; an invalid id
// with the named ErrInvalidSessionID (the path-traversal guard, the same
// one Load enforces); an unknown session with the named ErrUnknownSession —
// honest named failures, never a silent success. Discarding a record whose
// status is "running" is the store's job to allow: whether a run is actually
// in flight is the serve run registry's knowledge, and the caller refuses a
// live run before calling Discard (a stale "running" record of a crashed
// run is exactly the residue this cleanup exists for).
func (s *Store) Discard(session string) error {
	if !s.Enabled() {
		return ErrStoreDisabled
	}
	if !validSessionID(session) {
		return fmt.Errorf("discard: %w %q", ErrInvalidSessionID, session)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.Remove(s.path(session)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("discard: %w %q", ErrUnknownSession, session)
		}
		return fmt.Errorf("discard: remove %s: %w", s.path(session), err)
	}
	return nil
}

// Failures returns the number of sink failures counted so far (broken sinks
// are counted and ignored — S3).
func (s *Store) Failures() int64 {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.failures
}

// redactRecord returns a copy of rec with every persisted string field run
// through the credential redaction pass (wave 7, S2). SessionID is kept
// verbatim because it names the record file; phases, status, roles and
// exit codes are non-secret enum/scalar fields and stay unchanged. Nil
// slices stay nil so the record's exact JSON shape is preserved when the
// fields are absent.
func redactRecord(rec Record) Record {
	out := rec
	redactText := func(s string) string {
		red, _ := redact.Redact(s)
		return red
	}
	out.Repo = redactText(rec.Repo)
	out.Prompt = redactText(rec.Prompt)
	out.Provider = redactText(rec.Provider)
	out.Status = redactText(rec.Status)
	if rec.Plan != nil {
		out.Plan = make([]string, len(rec.Plan))
		for i, entry := range rec.Plan {
			out.Plan[i] = redactText(entry)
		}
	}
	if rec.Results != nil {
		out.Results = make([]string, len(rec.Results))
		for i, entry := range rec.Results {
			out.Results[i] = redactText(entry)
		}
	}
	if rec.Messages != nil {
		out.Messages = make([]Message, len(rec.Messages))
		for i, m := range rec.Messages {
			out.Messages[i] = Message{Role: m.Role, Text: redactText(m.Text)}
		}
	}
	if rec.Cards != nil {
		out.Cards = make([]Card, len(rec.Cards))
		for i, c := range rec.Cards {
			c.Command = redactText(c.Command)
			c.Phase = redactText(c.Phase)
			c.Output = redactText(c.Output)
			c.Reason = redactText(c.Reason)
			c.Question = redactText(c.Question)
			if c.ExitCode != nil {
				code := *c.ExitCode
				c.ExitCode = &code
			}
			out.Cards[i] = c
		}
	}
	return out
}
