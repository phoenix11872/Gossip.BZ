package handlers

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"Gossipz.BZ/internal/auth"
)

func (h *AppHandler) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(h.cookie.Name)
		if err != nil || strings.TrimSpace(cookie.Value) == "" {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		user, err := h.auth.Authenticate(ctx, cookie.Value)
		cancel()
		if err != nil {
			if errors.Is(err, auth.ErrUnauthorized) {
				h.clearSessionCookie(w)
				writeError(w, http.StatusUnauthorized, "authentication required")
				return
			}
			log.Printf("auth session lookup failed: %v", err)
			writeError(w, http.StatusServiceUnavailable, "authentication service unavailable")
			return
		}

		next(w, r.WithContext(auth.WithUser(r.Context(), user)))
	}
}
