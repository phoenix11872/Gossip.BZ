package handlers

import (
	"context"
	"log"
	"net/http"
	"time"
)

func (h *AppHandler) GetMetrics(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	snapshot, err := h.ingest.Metrics(ctx)
	if err != nil {
		log.Printf("fetch cache metrics failed: %v", err)
		writeError(w, http.StatusInternalServerError, "failed to load metrics")
		return
	}

	writeJson(w, http.StatusOK, snapshot)
}
