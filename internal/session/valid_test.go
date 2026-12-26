package session

// Tests for the exported path-traversal guard (Slice E, E1-a): IsValid
// is the store's validSessionID guard, exported for the serve boundary —
// a client-supplied session id is validated before the run registers, so
// an invalid id never "succeeds" with a silent persistence no-op. The
// exported guard agrees with what the store enforces: Save, Load and
// Discard reject exactly what IsValid rejects.

import (
	"errors"
	"testing"
)

func TestIsValid(t *testing.T) {
	valid := []string{
		"sess-1",
		"pip-abc123def456",
		"a",
		"UPPER",
		"with-dash_and.dot",
		"0",
	}
	for _, id := range valid {
		if !IsValid(id) {
			t.Errorf("IsValid(%q) = false, want true", id)
		}
	}
	invalid := []string{
		"",
		".",
		"..",
		"a/b",
		"/absolute",
		"a/",
		"sub/dir",
		"../escape",
	}
	for _, id := range invalid {
		if IsValid(id) {
			t.Errorf("IsValid(%q) = true, want false", id)
		}
	}
}

// TestIsValidAgreesWithStoreGuard pins the guard equivalence: every id
// IsValid rejects is rejected by the store's own operations with the
// named ErrInvalidSessionID — the boundary guard and the store guard are
// one guard, never two that can drift.
func TestIsValidAgreesWithStoreGuard(t *testing.T) {
	st := NewStore(t.TempDir())
	for _, id := range []string{"", ".", "..", "a/b", "/absolute", "../escape"} {
		if err := st.Save(Record{SessionID: id}); !errors.Is(err, ErrInvalidSessionID) {
			t.Errorf("Save(%q) error = %v, want ErrInvalidSessionID", id, err)
		}
		if _, err := st.Load(id); !errors.Is(err, ErrInvalidSessionID) {
			t.Errorf("Load(%q) error = %v, want ErrInvalidSessionID", id, err)
		}
		if err := st.Discard(id); !errors.Is(err, ErrInvalidSessionID) {
			t.Errorf("Discard(%q) error = %v, want ErrInvalidSessionID", id, err)
		}
	}
}
