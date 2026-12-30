package session

// Tests for the persisted turn cards (wave 6, S1/S2): the session record
// carries the structured cards of the session's turns so GET
// /api/transcript can serve the whole session's cards after a restart. The
// field is additive: a record without cards keeps its exact JSON shape.

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestRecordCardsRoundTripAndShape(t *testing.T) {
	dir := t.TempDir()
	st := NewStore(dir)
	zero, three := 0, 3
	cards := []Card{
		{Command: "echo hi", Phase: "executed", Verified: true, ExitCode: &zero, Output: "hi\n"},
		{Command: "rm -rf /", Phase: "denied", Verified: false, Reason: "deny_paths[0]: this path is denied"},
		{Command: "false", Phase: "failed", Verified: false, ExitCode: &three, Output: "boom", Reason: "exit 3"},
		{Command: "echo later", Phase: "proposed", Verified: false, Reason: "bounded"},
	}
	rec := Record{SessionID: "sess-cards", Prompt: "p", Status: StatusCompleted, Cards: cards}
	if err := st.Save(rec); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := st.Load("sess-cards")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got.Cards, cards) {
		t.Errorf("Cards round trip = %+v, want %+v", got.Cards, cards)
	}

	data, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	for _, key := range []string{`"cards"`, `"command"`, `"phase"`, `"verified"`, `"exitCode"`, `"output"`, `"reason"`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("record JSON lacks %s: %s", key, data)
		}
	}

	// Additive: a record without cards keeps its exact JSON shape — no
	// "cards" key at all (never cards:null).
	bare, err := json.Marshal(Record{SessionID: "sess-bare", Status: StatusCompleted})
	if err != nil {
		t.Fatalf("Marshal bare: %v", err)
	}
	if strings.Contains(string(bare), `"cards"`) {
		t.Errorf("record without cards carries a cards key: %s", bare)
	}
	if strings.Contains(string(bare), `"cards":null`) {
		t.Errorf("record carries cards:null: %s", bare)
	}
}
