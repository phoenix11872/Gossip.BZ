package handlers

import (
	"context"
	"log"
	"net/http"
	"path/filepath"
	"time"
)

func (h *AppHandler) UploadDocument(w http.ResponseWriter, r *http.Request) {
	const maxUploadSize = 20 << 20 // hard cap on the request body
	const maxMemory = 8 << 20      // above this, parts spill to temp files on disk

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(maxMemory); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or oversized multipart form")
		return
	}
	defer r.MultipartForm.RemoveAll()

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "form field \"file\" is required")
		return
	}
	defer file.Close()

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	result, err := h.ingest.IngestReader(ctx, file, maxUploadSize, filepath.Base(header.Filename))
	if err != nil {
		log.Printf("ingest %q: %v", header.Filename, err)
		writeError(w, http.StatusUnprocessableEntity, "failed to ingest document")
		return
	}
	writeJson(w, http.StatusCreated, result)
}