package handlers

import (
	"fmt"

	ingest_service "Gossipz.BZ/internal/Service"

)
type AppHandler struct{
	ingest *ingest_service.Service
}

func NewHandler(ingest *ingest_service.Service) (*AppHandler, error) {
	if ingest == nil {
		return nil, fmt.Errorf("ingest service is required")
	}
	return &AppHandler{ingest: ingest}, nil
}
