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
	SessionID string            `json:"sessionId"`
	Messages  []session.Message `json:"messages"`
	Count     int               `json:"count"`
}

func (h *AppHandler) GetSession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := session.ValidateSessionID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	messages, err := h.ingest.GetSessionHistory(ctx, id)
	if err != nil {
		log.Printf("get session history failed for %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "failed to load session history")
		return
	}
	if messages == nil {
		messages = []session.Message{}
	}

	writeJson(w, http.StatusOK, sessionHistoryResponse{
		SessionID: id,
		Messages:  messages,
		Count:     len(messages),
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
