package router

import (
	"net/http"
	"os"

	"Gossipz.BZ/handlers"
	ingest_service "Gossipz.BZ/internal/Service"
	
	"github.com/rs/cors"

)
func ServerRoutes(ingest *ingest_service.Service) (http.Handler, error) {
	h, err := handlers.NewHandler(ingest)
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/documents", h.UploadDocument)
	mux.HandleFunc("POST /api/v1/ask", h.AskQuestion)
	mux.HandleFunc("GET /api/v1/sessions/{id}", h.GetSession)
	mux.HandleFunc("DELETE /api/v1/sessions/{id}", h.DeleteSession)
	mux.HandleFunc("GET /api/v1/users/{userId}/memories", h.GetUserMemories)
	mux.HandleFunc("POST /api/v1/users/{userId}/memories", h.CreateUserMemory)
	mux.HandleFunc("DELETE /api/v1/memories/{id}", h.DeleteMemory)
	mux.HandleFunc("GET /metrics", h.GetMetrics)
	// mux.HandleFunc("GET /api/v1/search", h.SearchDocuments)

	c := cors.New(cors.Options{
		AllowedOrigins:   []string{os.Getenv("clientUrl")},
		AllowCredentials: true,
		AllowedMethods:   []string{"GET", "POST", "DELETE"},
		AllowedHeaders:   []string{"Content-Type", "Authorization"},
	})
	return c.Handler(mux), nil
}