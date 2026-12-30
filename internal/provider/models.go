package provider

// Model catalogue listing over the documented omlx-client CLI surface:
// `omlx-client models --json` prints the live array of models the local
// server serves (id, model_type, max_model_len, owned_by). The listing is
// fail-closed: a missing/failing binary, a non-zero exit, empty output or an
// unparseable document is a named error — never a silent default list.
// Models are projected to the pinned serve shape (id, type, maxModelLen,
// ownedBy) and the chat-capable filter drops the explicitly non-chat
// model_type values (embedding, reranker, audio_tts, audio_stt).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// ModelInfo is one model of the live catalogue, in the pinned serve shape.
type ModelInfo struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	MaxModelLen int    `json:"maxModelLen"`
	OwnedBy     string `json:"ownedBy"`
}

// maxModelsBytes bounds the omlx-client models --json output PIP ingests.
const maxModelsBytes = 4 << 20

// nonChatModelTypes are the model_type values the chat-capable filter drops.
var nonChatModelTypes = map[string]bool{
	"embedding": true,
	"reranker":  true,
	"audio_tts": true,
	"audio_stt": true,
}

// normalizeModelType strips and lowercases a model_type value; a blank or
// unusable value normalizes to the empty string (kept — cannot be classified
// positively, matching the upstream chat filter's historical behavior).
func normalizeModelType(v string) string { return strings.ToLower(strings.TrimSpace(v)) }

// IsChatCapable reports whether a catalogue entry is chat-capable: only the
// explicitly non-chat model_type values are dropped.
func IsChatCapable(m ModelInfo) bool {
	return !nonChatModelTypes[normalizeModelType(m.Type)]
}

// ChatCapable filters the catalogue down to its chat-capable entries,
// preserving order. The result is always a non-nil slice (an empty array on
// the wire, never null).
func ChatCapable(models []ModelInfo) []ModelInfo {
	out := make([]ModelInfo, 0, len(models))
	for _, m := range models {
		if IsChatCapable(m) {
			out = append(out, m)
		}
	}
	return out
}

// ParseModels parses the `omlx-client models --json` array document into the
// pinned projection, fail-closed: empty output, a non-array document, a
// malformed entry or an entry without an id is a named error — never a
// silent empty/default catalogue.
func ParseModels(data []byte) ([]ModelInfo, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("empty catalogue output")
	}
	if trimmed[0] != '[' {
		return nil, errors.New("expected a JSON array")
	}
	var raw []map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(raw))
	for i, entry := range raw {
		var id string
		rawID, ok := entry["id"]
		if !ok || json.Unmarshal(rawID, &id) != nil || strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("entry %d: missing or invalid id", i)
		}
		modelType := ""
		if rawType, ok := entry["model_type"]; ok {
			var s string
			if json.Unmarshal(rawType, &s) == nil {
				modelType = normalizeModelType(s)
			} else {
				// null/number/other unclassifiable type: kept as untyped.
				modelType = ""
			}
		}
		maxModelLen := 0
		if rawLen, ok := entry["max_model_len"]; ok {
			var n int
			if json.Unmarshal(rawLen, &n) == nil {
				maxModelLen = n
			} else {
				var f float64
				if json.Unmarshal(rawLen, &f) == nil {
					maxModelLen = int(f)
				}
			}
		}
		ownedBy := ""
		if rawOwned, ok := entry["owned_by"]; ok {
			_ = json.Unmarshal(rawOwned, &ownedBy)
		}
		out = append(out, ModelInfo{
			ID:          id,
			Type:        modelType,
			MaxModelLen: maxModelLen,
			OwnedBy:     ownedBy,
		})
	}
	return out, nil
}

// resolveOmlxBinary resolves the omlx-client binary path, failing with an
// error naming the transport when it cannot be found.
func resolveOmlxBinary(bin string) (string, error) {
	if bin != "" {
		return bin, nil
	}
	path, err := exec.LookPath("omlx-client")
	if err != nil {
		return "", fmt.Errorf("jai_inference: omlx-client transport unavailable: %w", err)
	}
	return path, nil
}

// ListModels runs `omlx-client models --json` against bin (empty resolves
// omlx-client from PATH at call time) and returns the parsed live catalogue.
// Every failure names the transport/catalogue call; fail closed.
func ListModels(ctx context.Context, bin string) ([]ModelInfo, error) {
	resolved, err := resolveOmlxBinary(bin)
	if err != nil {
		return nil, err
	}
	return listModelsWithBin(ctx, resolved)
}

// ListModels implements the catalogue listing for the adapter using its
// configured binary path.
func (p *JaiInferenceProvider) ListModels(ctx context.Context) ([]ModelInfo, error) {
	bin, err := p.binary()
	if err != nil {
		return nil, err
	}
	return listModelsWithBin(ctx, bin)
}

func listModelsWithBin(ctx context.Context, bin string) ([]ModelInfo, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, omlxCallTimeout)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, bin, "models", "--json")
	var stdout limitedBuffer
	stdout.limit = maxModelsBytes
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("jai_inference: omlx-client models: %w", ctx.Err())
	}
	if stdout.over {
		return nil, fmt.Errorf("jai_inference: omlx-client models: catalogue exceeded the %d-byte ingestion bound", maxModelsBytes)
	}
	var exitErr *exec.ExitError
	if runErr != nil && !errors.As(runErr, &exitErr) {
		return nil, fmt.Errorf("jai_inference: cannot run omlx-client binary %q: %w", bin, runErr)
	}
	if exitErr != nil {
		reason := strings.TrimSpace(stderr.String())
		if reason == "" {
			reason = "no stderr"
		}
		return nil, fmt.Errorf("jai_inference: omlx-client models failed (exit %d): %s", exitErr.ExitCode(), reason)
	}
	models, err := ParseModels(stdout.buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("jai_inference: omlx-client models: malformed catalogue: %v", err)
	}
	return models, nil
}
