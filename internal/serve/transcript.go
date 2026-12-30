package serve

// Transcript surface (S1): GET /api/transcript?session=<id> renders the
// session's conversation from the existing durable record store
// (internal/session): the record's persisted messages as the pinned
// {"role","text"} entries. A session with no record yet answers 200 with an
// empty messages array; a malformed session id answers 400 exitCode 1.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/Javi3Code/jai_pip/internal/session"
)

// transcriptMessage is one rendered conversation turn: {"role","text"}.
type transcriptMessage struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

// transcriptResponse is the GET /api/transcript envelope: success
// {"ok":true,"session":"<id>","messages":[...]} (messages always an array)
// plus the additive optional "cards" array of the whole session's honest
// turn cards (wave 6, S1/S2) — pointer-omitempty so it never appears as
// null and stays absent when the session has no cards (the frozen body is
// byte-identical without it); failure {"ok":false,"error":"...",
// "exitCode":<n>}.
type transcriptResponse struct {
	OK       bool                 `json:"ok"`
	Session  string               `json:"session,omitempty"`
	Messages *[]transcriptMessage `json:"messages,omitempty"`
	Cards    *[]turnCard          `json:"cards,omitempty"`
	Error    string               `json:"error,omitempty"`
	ExitCode int                  `json:"exitCode,omitempty"`
}

func writeTranscript(w http.ResponseWriter, status int, body transcriptResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func (s *Server) handleTranscript(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("session")
	if !session.IsValid(id) {
		writeTranscript(w, http.StatusBadRequest, transcriptResponse{
			Error:    fmt.Errorf("transcript request: %w %q", session.ErrInvalidSessionID, id).Error(),
			ExitCode: 1,
		})
		return
	}
	messages := []transcriptMessage{}
	cards := []session.Card(nil)
	st := s.store()
	rec, err := st.Load(id)
	if err != nil {
		// A session with no record yet (or a disabled store) is the honest
		// empty transcript: 200 with messages: [].
		if !errors.Is(err, session.ErrUnknownSession) && !errors.Is(err, session.ErrStoreDisabled) {
			writeTranscript(w, http.StatusInternalServerError, transcriptResponse{
				Error:    err.Error(),
				ExitCode: 2,
			})
			return
		}
	} else {
		for _, m := range rec.Messages {
			messages = append(messages, transcriptMessage{Role: m.Role, Text: m.Text})
		}
		// The whole session's honest turn cards, persisted in the record
		// (wave 6, S1/S2): served after a restart, additive (absent when
		// the session has no cards — never cards:null).
		cards = rec.Cards
	}
	writeTranscript(w, http.StatusOK, transcriptResponse{OK: true, Session: id, Messages: &messages, Cards: turnCardsFromRecord(cards)})
}
