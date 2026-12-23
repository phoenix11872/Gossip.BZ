package router

import (
	"net/http"
	"os"
	"strings"

	"Gossipz.BZ/handlers"
	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/auth"

	"github.com/rs/cors"
)

type Options struct {
	ClientURL string
	Cookie    handlers.CookieConfig
}

func ServerRoutes(ingest *ingest_service.Service, authSvc *auth.Service, opts Options) (http.Handler, error) {
	h, err := handlers.NewHandler(ingest, authSvc, opts.Cookie)
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()

	// Public endpoints
	mux.HandleFunc("GET /health", h.GetHealth)
	mux.HandleFunc("POST /api/v1/auth/register", h.Register)
	mux.HandleFunc("POST /api/v1/auth/login", h.Login)
	mux.HandleFunc("POST /api/v1/auth/logout", h.Logout)

	// Protected endpoints (require valid signed-in session)
	mux.HandleFunc("GET /api/v1/auth/me", h.RequireAuth(h.Me))
	mux.HandleFunc("POST /api/v1/documents", h.RequireAuth(h.UploadDocument))
	mux.HandleFunc("POST /api/v1/ask", h.RequireAuth(h.AskQuestion))
	mux.HandleFunc("GET /api/v1/sessions/{id}", h.RequireAuth(h.GetSession))
	mux.HandleFunc("DELETE /api/v1/sessions/{id}", h.RequireAuth(h.DeleteSession))
	mux.HandleFunc("GET /api/v1/users/{userId}/memories", h.RequireAuth(h.GetUserMemories))
	mux.HandleFunc("POST /api/v1/users/{userId}/memories", h.RequireAuth(h.CreateUserMemory))
	mux.HandleFunc("DELETE /api/v1/memories/{id}", h.RequireAuth(h.DeleteMemory))
	mux.HandleFunc("GET /metrics", h.RequireAuth(h.GetMetrics))

	clientURL := strings.TrimSpace(opts.ClientURL)
	if clientURL == "" {
		clientURL = strings.TrimSpace(os.Getenv("clientUrl"))
	}
	if clientURL == "" {
		clientURL = "http://localhost:3000"
	}

	c := cors.New(cors.Options{
		AllowedOrigins:   []string{clientURL},
		AllowCredentials: true,
		AllowedMethods:   []string{"GET", "POST", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Content-Type", "Authorization"},
	})
	return c.Handler(mux), nil
}
