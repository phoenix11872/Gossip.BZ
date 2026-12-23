package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"Gossipz.BZ/internal/auth"
	"Gossipz.BZ/internal/memory"
)

type userMemoriesResponse struct {
	UserID   string          `json:"userId"`
	Query    string          `json:"query,omitempty"`
	Memories []memory.Record `json:"memories"`
	Count    int             `json:"count"`
}

type createMemoryRequest struct {
	Text       string   `json:"text"`
	MemoryType string   `json:"memoryType,omitempty"`
	Topics     []string `json:"topics,omitempty"`
	Entities   []string `json:"entities,omitempty"`
}

func (h *AppHandler) GetUserMemories(w http.ResponseWriter, r *http.Request) {
	userID := strings.TrimSpace(r.PathValue("userId"))
	if err := memory.ValidateUserID(userID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if user, ok := auth.UserFromContext(r.Context()); ok {
		if !strings.EqualFold(userID, user.Username) {
			writeError(w, http.StatusForbidden, "cannot access memories for another user")
			return
		}
		userID = user.Username
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 0
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 {
			writeError(w, http.StatusBadRequest, "query parameter \"limit\" must be a positive integer")
			return
		}
		limit = parsed
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	records, err := h.ingest.SearchMemories(ctx, userID, query, limit)
	if err != nil {
		log.Printf("search memories failed for user %s: %v", userID, err)
		writeError(w, http.StatusInternalServerError, "failed to load user memories")
		return
	}
	if records == nil {
		records = []memory.Record{}
	}

	writeJson(w, http.StatusOK, userMemoriesResponse{
		UserID:   userID,
		Query:    query,
		Memories: records,
		Count:    len(records),
	})
}

func (h *AppHandler) CreateUserMemory(w http.ResponseWriter, r *http.Request) {
	const maxMemoryBodySize = 32 << 10

	userID := strings.TrimSpace(r.PathValue("userId"))
	if err := memory.ValidateUserID(userID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if user, ok := auth.UserFromContext(r.Context()); ok {
		if !strings.EqualFold(userID, user.Username) {
			writeError(w, http.StatusForbidden, "cannot create memories for another user")
			return
		}
		userID = user.Username
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxMemoryBodySize)
	defer r.Body.Close()

	var req createMemoryRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		writeError(w, http.StatusBadRequest, "field \"text\" is required")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	record, err := h.ingest.AddMemory(ctx, userID, req.Text, req.MemoryType, req.Topics, req.Entities)
	if err != nil {
		log.Printf("add memory failed for user %s: %v", userID, err)
		writeError(w, http.StatusInternalServerError, "failed to store user memory")
		return
	}

	writeJson(w, http.StatusCreated, record)
}

func (h *AppHandler) DeleteMemory(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if err := memory.ValidateMemoryID(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	if err := h.ingest.DeleteMemory(ctx, id); err != nil {
		log.Printf("delete memory failed for %s: %v", id, err)
		writeError(w, http.StatusInternalServerError, "failed to delete memory")
		return
	}

	writeJson(w, http.StatusOK, map[string]any{
		"memoryId": id,
		"deleted":  true,
	})
}
