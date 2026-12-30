package session

import (
	"os"
	"path/filepath"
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
