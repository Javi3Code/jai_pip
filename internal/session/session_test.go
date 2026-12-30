package session

// Tests for the durable session state store (S3): the record round-trips
// through the declared state location, the store is opt-in (default off is
// a no-op), a broken sink is counted and ignored, and an unknown or invalid
// session fails honestly with a named error. Hermetic: every test keeps its
// state in a fresh t.TempDir() — no machine state.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func testRecord() Record {
	return Record{
		SessionID:     "pip-test",
		Repo:          "/repo",
		Prompt:        "do the thing",
		Provider:      "stub",
		Plan:          []string{"step one", "step two", "step three"},
		Results:       []string{"step one => done: step one"},
		LastCompleted: 0,
		Status:        StatusRunning,
	}
}

// TestSaveLoadRoundTrip pins the S3 record contract: a record written to
// the declared state location reads back field for field, and the record
// file is the only file the store leaves in the directory (the atomic
// write leaves no temp scratch behind).
func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	rec := testRecord()
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := st.Load("pip-test")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, rec) {
		t.Errorf("round-trip mismatch:\n got = %+v\nwant = %+v", got, rec)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read state dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "pip-test.json" {
		t.Errorf("state dir holds %v, want exactly [pip-test.json] (no temp scratch)", entries)
	}
}

// TestSaveOverwrites pins the step-boundary update rule: a later save of
// the same session replaces the record (the resumable record always
// carries the latest completed index).
func TestSaveOverwrites(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save (first): %v", err)
	}
	rec := testRecord()
	rec.LastCompleted = 2
	rec.Results = []string{"a", "b", "c"}
	rec.Status = StatusCompleted
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save (second): %v", err)
	}
	got, err := st.Load("pip-test")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.LastCompleted != 2 || got.Status != StatusCompleted || len(got.Results) != 3 {
		t.Errorf("record not replaced by the later save: %+v", got)
	}
}

// TestLoadUnknownSession pins the honest failure: a session id with no
// record fails with the named ErrUnknownSession — never an invented record.
func TestLoadUnknownSession(t *testing.T) {
	st := NewStore(t.TempDir())
	if _, err := st.Load("pip-nope"); !errors.Is(err, ErrUnknownSession) {
		t.Errorf("Load(unknown) = %v, want it to wrap the named ErrUnknownSession", err)
	}
}

// TestLoadInvalidSessionID pins the path-traversal guard: a session id that
// cannot name a record file (a path, a traversal) fails with the named
// ErrInvalidSessionID and never touches the filesystem outside the state
// directory.
func TestLoadInvalidSessionID(t *testing.T) {
	st := NewStore(t.TempDir())
	// A backslash is a plain filename rune on Unix (only the path separator
	// and traversal are rejected); "a/b" is the separator case.
	for _, id := range []string{"", ".", "..", "../../escape", "a/b", "/abs/path"} {
		if _, err := st.Load(id); !errors.Is(err, ErrInvalidSessionID) {
			t.Errorf("Load(%q) = %v, want it to wrap the named ErrInvalidSessionID", id, err)
		}
	}
}

// TestSaveInvalidSessionIDIsCountedAndIgnored pins the broken-sink rule for
// an invalid id: the save fails (counted), never writes outside the state
// directory, and never panics.
func TestSaveInvalidSessionIDIsCountedAndIgnored(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	rec := testRecord()
	rec.SessionID = "../escape"
	if err := st.Save(rec); err == nil {
		t.Fatal("Save(invalid id): expected error, got nil")
	}
	if st.Failures() == 0 {
		t.Error("invalid-id save was not counted as a failure")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.json")); err == nil {
		t.Error("an invalid-id save wrote outside the state directory")
	}
}

// TestFromEnvDefaultOff pins the opt-in declaration (S3): with PIP_SESSION_DIR
// unset the store is disabled — a nil store whose Save is a no-op and whose
// Load fails with the named ErrStoreDisabled. Default off means no state and
// no behavior change.
func TestFromEnvDefaultOff(t *testing.T) {
	t.Setenv("PIP_SESSION_DIR", "")
	st := FromEnv()
	if st != nil {
		t.Fatalf("FromEnv with PIP_SESSION_DIR unset = %v, want nil (default off)", st)
	}
	if err := st.Save(testRecord()); err != nil {
		t.Errorf("Save on a disabled store = %v, want nil (no-op)", err)
	}
	if _, err := st.Load("pip-test"); !errors.Is(err, ErrStoreDisabled) {
		t.Errorf("Load on a disabled store = %v, want it to wrap the named ErrStoreDisabled", err)
	}
	if st.Enabled() {
		t.Error("a disabled store reports Enabled() = true")
	}
	if st.Failures() != 0 {
		t.Errorf("Failures() = %d on a disabled store, want 0", st.Failures())
	}
}

// TestFromEnvDeclared pins the declaration: PIP_SESSION_DIR=<dir> enables a
// store writing records into that directory.
func TestFromEnvDeclared(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PIP_SESSION_DIR", dir)
	st := FromEnv()
	if st == nil || !st.Enabled() {
		t.Fatalf("FromEnv with PIP_SESSION_DIR set = %v, want an enabled store", st)
	}
	if st.Dir() != dir {
		t.Errorf("Dir() = %q, want %q", st.Dir(), dir)
	}
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pip-test.json")); err != nil {
		t.Errorf("record file not written to the declared directory: %v", err)
	}
}

// TestBrokenSinkIsCountedAndIgnored pins the S3 neutrality rule at the
// store level: a state location that cannot be written (a path held by a
// regular file) makes every save fail — counted in Failures() and returned
// to the caller, which ignores it — and never panics or writes anywhere
// else.
func TestBrokenSinkIsCountedAndIgnored(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	st := NewStore(filepath.Join(blocker, "state"))
	rec := testRecord()
	for i := range 3 {
		if err := st.Save(rec); err == nil {
			t.Fatalf("Save %d on a broken sink: expected error, got nil", i)
		}
	}
	if st.Failures() != 3 {
		t.Errorf("Failures() = %d, want 3 (every broken save counted)", st.Failures())
	}
}

// TestSaveCreatesTheStateDir pins the declaration ergonomics: the first
// save creates the declared directory (a fresh PIP_SESSION_DIR works
// without a manual mkdir).
func TestSaveCreatesTheStateDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fresh", "state")
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pip-test.json")); err != nil {
		t.Errorf("record not written under the created directory: %v", err)
	}
}

// TestListEmptyDir pins the listing contract on a fresh declaration: an
// empty — or never-written — state directory lists no records: an honest
// empty list, never an error and never invented records.
func TestListEmptyDir(t *testing.T) {
	st := NewStore(t.TempDir())
	recs, err := st.List()
	if err != nil {
		t.Fatalf("List on an empty state dir: %v", err)
	}
	if len(recs) != 0 {
		t.Errorf("List on an empty state dir = %v, want no records", recs)
	}
	fresh := NewStore(filepath.Join(t.TempDir(), "fresh"))
	recs, err = fresh.List()
	if err != nil {
		t.Fatalf("List on a never-written state dir: %v", err)
	}
	if len(recs) != 0 {
		t.Errorf("List on a never-written state dir = %v, want no records", recs)
	}
}

// TestListMostRecentFirst pins the listing order (S6): records come back
// most recently active first — the record file's modification time (the
// last step boundary the run wrote) descending.
func TestListMostRecentFirst(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	base := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		id  string
		age time.Duration
	}{
		{"sess-old", 2 * time.Hour},
		{"sess-mid", time.Hour},
		{"sess-new", 0},
	} {
		rec := testRecord()
		rec.SessionID = tc.id
		if err := st.Save(rec); err != nil {
			t.Fatalf("Save(%s): %v", tc.id, err)
		}
		mtime := base.Add(-tc.age)
		if err := os.Chtimes(filepath.Join(dir, tc.id+".json"), mtime, mtime); err != nil {
			t.Fatalf("chtimes %s: %v", tc.id, err)
		}
	}
	recs, err := st.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []string{"sess-new", "sess-mid", "sess-old"}
	if len(recs) != len(want) {
		t.Fatalf("List returned %d records, want %d: %+v", len(recs), len(want), recs)
	}
	for i, id := range want {
		if recs[i].SessionID != id {
			t.Errorf("List[%d] = %q, want %q (most recently active first)", i, recs[i].SessionID, id)
		}
	}
}

// TestListTieBreakBySessionID pins the deterministic order: records last
// written at the same time come back ordered by session id.
func TestListTieBreakBySessionID(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	mtime := time.Date(2024, 1, 1, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"sess-b", "sess-a"} {
		rec := testRecord()
		rec.SessionID = id
		if err := st.Save(rec); err != nil {
			t.Fatalf("Save(%s): %v", id, err)
		}
		if err := os.Chtimes(filepath.Join(dir, id+".json"), mtime, mtime); err != nil {
			t.Fatalf("chtimes %s: %v", id, err)
		}
	}
	recs, err := st.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(recs) != 2 || recs[0].SessionID != "sess-a" || recs[1].SessionID != "sess-b" {
		t.Errorf("List = %v, want [sess-a sess-b] (id tie-break)", recs)
	}
}

// TestListDisabledStore pins the honest failure: a disabled store (no
// declaration) fails List with the named ErrStoreDisabled — the serve
// surface turns that into an honest empty list; the store itself never
// invents records.
func TestListDisabledStore(t *testing.T) {
	var st *Store
	if _, err := st.List(); !errors.Is(err, ErrStoreDisabled) {
		t.Errorf("List on a nil store = %v, want it to wrap the named ErrStoreDisabled", err)
	}
	if _, err := NewStore("").List(); !errors.Is(err, ErrStoreDisabled) {
		t.Errorf("List on an empty-dir store = %v, want it to wrap the named ErrStoreDisabled", err)
	}
}

// TestListCorruptRecordIsHonest pins the honesty rule for the scan: a
// record file that cannot be parsed fails the listing honestly — never a
// silently skipped corrupt record.
func TestListCorruptRecordIsHonest(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt record: %v", err)
	}
	if _, err := NewStore(dir).List(); err == nil {
		t.Fatal("List with a corrupt record: expected an honest error, got nil")
	}
}

// TestListIgnoresForeignEntries pins the scan rule: only regular <id>.json
// files whose id names a record file are records. Directories, non-json
// files, the store's transient write temps and ids that cannot name a
// record file are foreign and ignored.
func TestListIgnoresForeignEntries(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "sub.json"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, name := range []string{"notes.txt", ".pip-session-abc.tmp", ".json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	recs, err := st.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(recs) != 1 || recs[0].SessionID != "pip-test" {
		t.Errorf("List = %v, want exactly the one record file", recs)
	}
}

// TestDiscardDeletesRecord pins the S7 residue cleanup: Discard removes the
// session's record file — the only per-session residue the store leaves —
// and the session then loads as the named ErrUnknownSession.
func TestDiscardDeletesRecord(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := st.Discard("pip-test"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pip-test.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("record file still present after Discard: %v", err)
	}
	if _, err := st.Load("pip-test"); !errors.Is(err, ErrUnknownSession) {
		t.Errorf("Load after Discard = %v, want it to wrap the named ErrUnknownSession", err)
	}
}

// TestDiscardUnknownSession pins the honest failure: a session id with no
// record fails Discard with the named ErrUnknownSession — never a silent
// success.
func TestDiscardUnknownSession(t *testing.T) {
	st := NewStore(t.TempDir())
	if err := st.Discard("pip-nope"); !errors.Is(err, ErrUnknownSession) {
		t.Errorf("Discard(unknown) = %v, want it to wrap the named ErrUnknownSession", err)
	}
}

// TestDiscardInvalidSessionID pins the path-traversal guard on the delete
// path: a session id that cannot name a record file fails with the named
// ErrInvalidSessionID and never deletes anything — inside or outside the
// state directory.
func TestDiscardInvalidSessionID(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "state")
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// A file one level above the state directory that a traversal id
	// ("../escape") would resolve to: it must survive the rejected discard.
	outside := filepath.Join(root, "escape.json")
	if err := os.WriteFile(outside, []byte("x"), 0o644); err != nil {
		t.Fatalf("write outside file: %v", err)
	}
	for _, id := range []string{"", ".", "..", "../escape", "a/b", "/abs/path"} {
		if err := st.Discard(id); !errors.Is(err, ErrInvalidSessionID) {
			t.Errorf("Discard(%q) = %v, want it to wrap the named ErrInvalidSessionID", id, err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("a traversal discard deleted the file outside the state directory: %v", err)
	}
	if _, err := st.Load("pip-test"); err != nil {
		t.Errorf("the state record was touched by a rejected discard: %v", err)
	}
}

// TestDiscardDisabledStore pins the honest failure: a disabled store fails
// Discard with the named ErrStoreDisabled — never a silent success.
func TestDiscardDisabledStore(t *testing.T) {
	var st *Store
	if err := st.Discard("pip-test"); !errors.Is(err, ErrStoreDisabled) {
		t.Errorf("Discard on a nil store = %v, want it to wrap the named ErrStoreDisabled", err)
	}
}

// TestDiscardLeavesOtherRecords pins the scope of the residue cleanup:
// discarding one session removes only that session's record file.
func TestDiscardLeavesOtherRecords(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	for _, id := range []string{"keep-me", "discard-me"} {
		rec := testRecord()
		rec.SessionID = id
		if err := st.Save(rec); err != nil {
			t.Fatalf("Save(%s): %v", id, err)
		}
	}
	if err := st.Discard("discard-me"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if _, err := st.Load("keep-me"); err != nil {
		t.Errorf("the other session's record was touched: %v", err)
	}
}

// TestRecordJSONShape pins the on-disk shape: one JSON object with the S3
// fields, readable by hand (the record is a declared artifact, not an
// opaque blob).
func TestRecordJSONShape(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "pip-test.json"))
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	text := string(data)
	for _, want := range []string{
		`"session_id": "pip-test"`,
		`"repo": "/repo"`,
		`"prompt": "do the thing"`,
		`"provider": "stub"`,
		`"plan"`,
		`"results"`,
		`"last_completed": 0`,
		`"status": "running"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("record JSON lacks %s:\n%s", want, text)
		}
	}
}

// TestRecordMessagesRoundTrip pins the conversation persistence of the
// record (T2, S4): a record carrying the session's conversation messages
// round-trips through the declared state location field for field — the
// roles and texts of the user prompts, assistant replies and harness
// observations, oldest first, preserved exactly alongside every existing
// field.
func TestRecordMessagesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	rec := testRecord()
	rec.Messages = []Message{
		{Role: "user", Text: "hola"},
		{Role: "assistant", Text: "Hola. Soy PIP."},
		{Role: "observation", Text: "command \"echo hi\" exited 0:\nhi\n"},
	}
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := st.Load("pip-test")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got.Messages, rec.Messages) {
		t.Errorf("messages round-trip mismatch:\n got = %+v\nwant = %+v", got.Messages, rec.Messages)
	}
	if !reflect.DeepEqual(got, rec) {
		t.Errorf("record round-trip mismatch:\n got = %+v\nwant = %+v", got, rec)
	}
}

// TestRecordWithoutMessagesKeepsShape pins the additive compatibility of
// the conversation field (T2, S4): a record saved without a conversation
// marshals without the "messages" key — the existing record JSON shape is
// unchanged — and a legacy record JSON written without the field loads as
// a valid record with no conversation: every existing field intact, the
// new field honestly empty. A record without the new field stays valid.
func TestRecordWithoutMessagesKeepsShape(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	if err := st.Save(testRecord()); err != nil {
		t.Fatalf("Save: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "pip-test.json"))
	if err != nil {
		t.Fatalf("read record: %v", err)
	}
	if strings.Contains(string(data), `"messages"`) {
		t.Errorf("a record without a conversation carries the messages key:\n%s", data)
	}
	// A legacy record (the shape before the conversation field existed)
	// loads as a valid record: no conversation, every existing field
	// intact — the additive field never breaks an existing record.
	legacy := []byte(`{
  "session_id": "pip-legacy",
  "repo": "/repo",
  "prompt": "old prompt",
  "provider": "stub",
  "plan": ["step"],
  "results": ["step => done"],
  "last_completed": 0,
  "status": "completed"
}
`)
	if err := os.WriteFile(filepath.Join(dir, "pip-legacy.json"), legacy, 0o644); err != nil {
		t.Fatalf("write legacy record: %v", err)
	}
	got, err := st.Load("pip-legacy")
	if err != nil {
		t.Fatalf("Load legacy record: %v", err)
	}
	if got.Messages != nil {
		t.Errorf("legacy record Messages = %+v, want nil (no conversation)", got.Messages)
	}
	if got.SessionID != "pip-legacy" || got.Prompt != "old prompt" || got.Status != StatusCompleted ||
		len(got.Plan) != 1 || len(got.Results) != 1 || got.LastCompleted != 0 || got.Provider != "stub" || got.Repo != "/repo" {
		t.Errorf("legacy record fields = %+v, want the existing fields intact", got)
	}
}
