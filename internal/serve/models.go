package serve

// Model selection surface (S2): GET /api/models lists the chat-capable
// models the local endpoint really serves (omlx-client models --json,
// fail-closed), and POST /api/model validates a switch against that live
// catalogue and persists it in <session-dir>/model-selection.json. The
// effective model id resolves by precedence: -model flag > persisted file >
// "" (the server default decides), and is passed to the transport as
// `--model <ID>`.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/Javi3Code/jai_pip/internal/agent"
	"github.com/Javi3Code/jai_pip/internal/provider"
	"github.com/Javi3Code/jai_pip/internal/session"
)

// modelsResponse is the GET /api/models envelope: success
// {"ok":true,"active":"...","models":[...]} (active always present, even
// when "" — the server default decides), failure
// {"ok":false,"error":"...","exitCode":2}.
type modelsResponse struct {
	OK       bool                  `json:"ok"`
	Active   *string               `json:"active,omitempty"`
	Models   *[]provider.ModelInfo `json:"models,omitempty"`
	Error    string                `json:"error,omitempty"`
	ExitCode int                   `json:"exitCode,omitempty"`
}

func writeModels(w http.ResponseWriter, status int, body modelsResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// ActiveModel returns the effective model id (empty means the server default
// decides).
func (s *Server) ActiveModel() string {
	s.modelMu.RLock()
	defer s.modelMu.RUnlock()
	return s.activeModel
}

func (s *Server) setActiveModel(model string) {
	s.modelMu.Lock()
	s.activeModel = model
	s.modelMu.Unlock()
}

// modelSelectionDir resolves the session directory holding the persisted
// model selection: the declared SessionDir option wins over env
// PIP_SESSION_DIR; with neither declared there is no persistence.
func (s *Server) modelSelectionDir() string {
	if s.opts.SessionDir != "" {
		return s.opts.SessionDir
	}
	return os.Getenv("PIP_SESSION_DIR")
}

// applyProviderModel wires the effective model selection into the provider's
// injectable seam; connectors without a model seam stay inert.
func applyProviderModel(p agent.Provider, model string) {
	if ms, ok := p.(interface{ SetModel(string) }); ok {
		ms.SetModel(model)
	}
}

// listModels lists the live catalogue through the configured omlx-client
// binary (Options.ModelBin, else the JaiInferenceProvider binary, else
// omlx-client from PATH). Failures surface honestly (502 / exitCode 2).
func (s *Server) listModels(ctx context.Context) ([]provider.ModelInfo, error) {
	bin := s.opts.ModelBin
	if bin == "" {
		if l, ok := s.opts.Provider.(interface {
			ListModels(context.Context) ([]provider.ModelInfo, error)
		}); ok {
			return l.ListModels(ctx)
		}
	}
	return provider.ListModels(ctx, bin)
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	all, err := s.listModels(r.Context())
	if err != nil {
		writeModels(w, http.StatusBadGateway, modelsResponse{Error: err.Error(), ExitCode: 2})
		return
	}
	chat := provider.ChatCapable(all)
	active := s.ActiveModel()
	writeModels(w, http.StatusOK, modelsResponse{OK: true, Active: &active, Models: &chat})
}

// modelRequest is the POST /api/model body: {"model":"<id>"}.
type modelRequest struct {
	Model string `json:"model"`
}

// modelResponse is the POST /api/model envelope: success
// {"ok":true,"active":"<id>"}, failure {"ok":false,"error":"...",
// "exitCode":<n>}.
type modelResponse struct {
	OK       bool    `json:"ok"`
	Active   *string `json:"active,omitempty"`
	Error    string  `json:"error,omitempty"`
	ExitCode int     `json:"exitCode,omitempty"`
}

func writeModel(w http.ResponseWriter, status int, body modelResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) handleModel(w http.ResponseWriter, r *http.Request) {
	var req modelRequest
	if tooLarge, err := decodeJSONBody(w, r, &req); err != nil {
		msg := "model request: malformed JSON body: " + err.Error()
		if tooLarge {
			msg = fmt.Sprintf("model request: request body exceeds the %d byte limit", maxJSONBodyBytes)
		}
		writeModel(w, http.StatusBadRequest, modelResponse{
			Error:    msg,
			ExitCode: 1,
		})
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		writeModel(w, http.StatusBadRequest, modelResponse{
			Error:    "model request: model is empty",
			ExitCode: 1,
		})
		return
	}
	// Fail-closed live-catalogue validation: empty/unknown/not chat-capable
	// is 400 exitCode 1; an unreadable catalogue is 502 exitCode 2. Nothing
	// is written until the id is validated.
	all, err := s.listModels(r.Context())
	if err != nil {
		writeModel(w, http.StatusBadGateway, modelResponse{Error: err.Error(), ExitCode: 2})
		return
	}
	found, chatCapable := false, false
	for _, m := range all {
		if m.ID == req.Model {
			found = true
			chatCapable = provider.IsChatCapable(m)
			break
		}
	}
	if !found {
		writeModel(w, http.StatusBadRequest, modelResponse{
			Error:    fmt.Sprintf("model request: unknown model %q", req.Model),
			ExitCode: 1,
		})
		return
	}
	if !chatCapable {
		writeModel(w, http.StatusBadRequest, modelResponse{
			Error:    fmt.Sprintf("model request: model %q is not chat-capable", req.Model),
			ExitCode: 1,
		})
		return
	}
	// Persist only after live-catalogue validation.
	if dir := s.modelSelectionDir(); dir != "" {
		if err := session.SaveModelSelection(dir, req.Model); err != nil {
			writeModel(w, http.StatusInternalServerError, modelResponse{Error: err.Error(), ExitCode: 2})
			return
		}
	}
	s.setActiveModel(req.Model)
	applyProviderModel(s.opts.Provider, req.Model)
	active := req.Model
	writeModel(w, http.StatusOK, modelResponse{OK: true, Active: &active})
}
