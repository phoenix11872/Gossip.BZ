package handlers

import (
	"context"
	"net/http"
	"time"

	ingest_service "Gossipz.BZ/internal/Service"
)

func (h *AppHandler) GetHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	report := h.ingest.Health(ctx)
	if report.Components == nil {
		report.Components = make(map[string]ingest_service.ComponentHealth)
	}

	if h.auth != nil {
		authCtx, cancelAuth := context.WithTimeout(ctx, 2*time.Second)
		authErr := h.auth.Ping(authCtx)
		cancelAuth()
		if authErr != nil {
			report.Status = "unhealthy"
			report.Components["authDatabase"] = ingest_service.ComponentHealth{
				Status:    "unhealthy",
				Essential: true,
				Message:   authErr.Error(),
			}
		} else {
			report.Components["authDatabase"] = ingest_service.ComponentHealth{
				Status:    "ok",
				Essential: true,
			}
		}
	}

	statusCode := http.StatusOK
	if report.Status == "unhealthy" {
		statusCode = http.StatusServiceUnavailable
	}
	writeJson(w, statusCode, report)
}
