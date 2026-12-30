package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelSelectionPersistenceAndListIsolation(t *testing.T) {
	dir := t.TempDir()
	got, err := LoadModelSelection(dir)
	if err != nil || got != "" {
		t.Fatalf("absent LoadModelSelection = (%q, %v), want (\"\", nil)", got, err)
	}
	if err := SaveModelSelection(dir, "qwen4"); err != nil {
		t.Fatalf("SaveModelSelection: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ModelSelectionFileName))
	if err != nil {
		t.Fatalf("read selection file: %v", err)
	}
	if string(data) != `{"model":"qwen4"}` {
		t.Errorf("selection file = %q, want {\"model\":\"qwen4\"}", string(data))
	}
	got, err = LoadModelSelection(dir)
	if err != nil || got != "qwen4" {
		t.Fatalf("LoadModelSelection = (%q, %v), want (qwen4, nil)", got, err)
	}

	// The selection file is not a session record: the record store's List
	// never surfaces it and Load refuses the reserved id.
	st := NewStore(dir)
	if err := st.Save(Record{
		SessionID:     "real-session",
		Repo:          "r",
		Prompt:        "p",
		LastCompleted: -1,
		Status:        StatusCompleted,
	}); err != nil {
		t.Fatalf("Save record: %v", err)
	}
	recs, err := st.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(recs) != 1 || recs[0].SessionID != "real-session" {
		t.Errorf("List = %+v, want only the real session record (selection file ignored)", recs)
	}
	if _, err := st.Load("model-selection"); err == nil {
		t.Error("Load(\"model-selection\") succeeded, want the reserved id rejected")
	}
	if IsValid("model-selection") {
		t.Error("IsValid(\"model-selection\") = true, want the reserved selection filename rejected as a session id")
	}
}

// TestLoadModelSelectionSilentWhenFileDoesNotExist pins A1: whenever the
// selection file does not exist the load is the silent none state — including
// when the session dir cannot even be traversed because an ancestor is a
// file (PIP_SESSION_DIR=<file>/sub), which must not warn on every run.
func TestLoadModelSelectionSilentWhenFileDoesNotExist(t *testing.T) {
	absentDir := filepath.Join(t.TempDir(), "missing")
	if got, err := LoadModelSelection(absentDir); err != nil || got != "" {
		t.Errorf("LoadModelSelection(absent dir) = (%q, %v), want (\"\", nil)", got, err)
	}
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	dirUnderFile := filepath.Join(blocker, "sub")
	if got, err := LoadModelSelection(dirUnderFile); err != nil || got != "" {
		t.Errorf("LoadModelSelection(<file>/sub) = (%q, %v), want (\"\", nil) — the file does not exist", got, err)
	}
}

// TestLoadModelSelectionNamedErrorWhenFileExistsButUnreadableOrCorrupt pins
// the other half of A1: a selection file that exists but cannot be parsed or
// read stays a named error naming the selection file.
func TestLoadModelSelectionNamedErrorWhenFileExistsButUnreadableOrCorrupt(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ModelSelectionFileName), []byte("{not json"), 0o644); err != nil {
		t.Fatalf("write corrupt selection: %v", err)
	}
	if got, err := LoadModelSelection(dir); err == nil || got != "" || !strings.Contains(err.Error(), ModelSelectionFileName) {
		t.Errorf("LoadModelSelection(corrupt) = (%q, %v), want the named parse error naming %s", got, err, ModelSelectionFileName)
	}

	unreadableDir := t.TempDir()
	unreadablePath := filepath.Join(unreadableDir, ModelSelectionFileName)
	if err := os.WriteFile(unreadablePath, []byte(`{"model":"qwen4"}`), 0o644); err != nil {
		t.Fatalf("write unreadable selection: %v", err)
	}
	if err := os.Chmod(unreadablePath, 0o000); err != nil {
		t.Fatalf("chmod unreadable selection: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(unreadablePath, 0o644) })
	if os.Geteuid() != 0 {
		if got, err := LoadModelSelection(unreadableDir); err == nil || got != "" || !strings.Contains(err.Error(), ModelSelectionFileName) {
			t.Errorf("LoadModelSelection(unreadable) = (%q, %v), want the named read error naming %s", got, err, ModelSelectionFileName)
		}
	}
}
