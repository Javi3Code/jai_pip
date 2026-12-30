package session

// Model selection persistence (S2): <session-dir>/model-selection.json =
// {"model":"<id>"}. The file is reserved in the session state directory —
// it is not a session record and is never listed or loaded as one. The
// write is atomic (temp file + rename in the session directory) and happens
// only after the serve boundary validates the id against the live catalogue.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ModelSelectionFileName is the reserved file name of the persisted model
// selection inside the session state directory.
const ModelSelectionFileName = "model-selection.json"

// modelSelectionID is the reserved session id that would name the selection
// file: it cannot be used as a session record id (the store's guard).
const modelSelectionID = "model-selection"

type modelSelection struct {
	Model string `json:"model"`
}

// LoadModelSelection reads the persisted model selection from dir. An absent
// file (or an empty dir) is the honest none state (""); an unreadable or
// malformed file is a named error — never an invented selection.
func LoadModelSelection(dir string) (string, error) {
	if dir == "" {
		return "", nil
	}
	data, err := os.ReadFile(filepath.Join(dir, ModelSelectionFileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("load model selection: read %s: %w", filepath.Join(dir, ModelSelectionFileName), err)
	}
	var sel modelSelection
	if err := json.Unmarshal(data, &sel); err != nil {
		return "", fmt.Errorf("load model selection: parse %s: %w", filepath.Join(dir, ModelSelectionFileName), err)
	}
	return strings.TrimSpace(sel.Model), nil
}

// SaveModelSelection writes the persisted model selection to dir atomically
// (temp file + rename): <dir>/model-selection.json = {"model":"<id>"}.
func SaveModelSelection(dir, model string) error {
	if dir == "" {
		return errors.New("save model selection: session directory is not declared")
	}
	data, err := json.Marshal(modelSelection{Model: model})
	if err != nil {
		return fmt.Errorf("save model selection: marshal: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("save model selection: mkdir %s: %w", dir, err)
	}
	tmp, err := os.CreateTemp(dir, ".pip-model-selection-*.tmp")
	if err != nil {
		return fmt.Errorf("save model selection: create temp in %s: %w", dir, err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return fmt.Errorf("save model selection: write temp %s: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("save model selection: close temp %s: %w", tmpName, err)
	}
	if err := os.Rename(tmpName, filepath.Join(dir, ModelSelectionFileName)); err != nil {
		os.Remove(tmpName)
		return fmt.Errorf("save model selection: rename into %s: %w", dir, err)
	}
	return nil
}
