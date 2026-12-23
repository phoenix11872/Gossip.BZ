package handlers

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"Gossipz.BZ/internal/session"
)

type sessionHistoryResponse struct {
	SessionID           string            `json:"sessionId"`
	Summary             string            `json:"summary,omitempty"`
	Messages            []session.Message `json:"messages"`
	Count               int               `json:"count"`
	TTLSeconds          int64             `json:"ttlSeconds"`
	RemainingTTLSeconds int64             `json:"remainingTtlSeconds"`
	ExpiresAt           *time.Time        `json:"expiresAt,omitempty"`
}

func (h *AppHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := session.ValidateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	state, err := h.ingest.GetSessionState(ctx, id)
	if err != nil {
		log.Printf("get session state failed for %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "failed to load session history")
		return
	}
	if state.Messages == nil {
		state.Messages = []session.Message{}
	}

	writeJson(w, http.StatusOK, sessionHistoryResponse{
		SessionID:           id,
		Summary:             state.Summary,
		Messages:            state.Messages,
		Count:               len(state.Messages),
		TTLSeconds:          state.TTLSeconds,
		RemainingTTLSeconds: state.RemainingTTLSeconds,
		ExpiresAt:           state.ExpiresAt,
	})
}

func (h *AppHandler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := session.ValidateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	if err := h.ingest.ClearSession(ctx, id); err != nil {
		log.Printf("clear session failed for %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "failed to clear session")
		return
	}

	writeJson(w, http.StatusOK, map[string]any{
		"sessionId": id,
		"cleared":   true,
	})
}
