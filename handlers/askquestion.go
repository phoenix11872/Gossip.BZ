package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"time"

	"Gossipz.BZ/internal/session"
)

type askRequest struct {
	SessionID string `json:"sessionId,omitempty"`
	Question  string `json:"question"`
	TopK      int    `json:"topK,omitempty"`
}

func (h *AppHandler) AskQuestion(w http.ResponseWriter, r *http.Request) {
	const maxAskBodySize = 64 << 10 // 64 KB cap on question payload

	r.Body = http.MaxBytesReader(w, r.Body, maxAskBodySize)
	defer r.Body.Close()

	var req askRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	req.Question = strings.TrimSpace(req.Question)
	if req.Question == "" {
		writeError(w, http.StatusBadRequest, "field \"question\" is required")
		return
	}

	req.SessionID = strings.TrimSpace(req.SessionID)
	if req.SessionID != "" {
		if err := session.ValidateSessionID(req.SessionID); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	result, err := h.ingest.Ask(ctx, req.SessionID, req.Question, req.TopK)
	if err != nil {
		log.Printf("ask question failed: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to answer question")
		return
	}

	writeJson(w, http.StatusOK, result)
}