package handlers

import (
	"fmt"
	"strings"

	ingest_service "Gossipz.BZ/internal/Service"
	"Gossipz.BZ/internal/auth"
)

const defaultAuthCookieName = "gossipz_session"

type CookieConfig struct {
	Name   string
	Secure bool
}

type AppHandler struct {
	ingest *ingest_service.Service
	auth   *auth.Service
	cookie CookieConfig
}

func NewHandler(ingest *ingest_service.Service, authSvc *auth.Service, cookie CookieConfig) (*AppHandler, error) {
	if ingest == nil {
		return nil, fmt.Errorf("ingest service is required")
	}
	if authSvc == nil {
		return nil, fmt.Errorf("auth service is required")
	}
	cookie.Name = strings.TrimSpace(cookie.Name)
	if cookie.Name == "" {
		cookie.Name = defaultAuthCookieName
	}
	return &AppHandler{
		ingest: ingest,
		auth:   authSvc,
		cookie: cookie,
	}, nil
}
