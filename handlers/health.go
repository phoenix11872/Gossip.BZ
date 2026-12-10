package handlers

import (
	"context"
	"net/http"
	"time"
)

func (h *AppHandler) GetHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	report := h.ingest.Health(ctx)
	statusCode := http.StatusOK
	if report.Status == "unhealthy" {
		statusCode = http.StatusServiceUnavailable
	}
	writeJson(w, statusCode, report)
}
