package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodPost && r.URL.Path == "/discovery/batches":
		h.ingest(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/discovery/batches/"):
		h.get(w, r)
	default:
		output(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func (h *Handler) ingest(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var batch Batch
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&batch); err != nil {
		output(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	result, err := h.service.Ingest(r.Context(), batch)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrInvalidBatch), errors.Is(err, ErrInvalidObservation):
			status = http.StatusUnprocessableEntity
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			status = 499
		}
		output(w, status, result)
		return
	}
	output(w, http.StatusCreated, result)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/discovery/batches/")
	items, err := h.service.GetBatch(r.Context(), id)
	if err != nil {
		output(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	output(w, http.StatusOK, map[string]any{"batch_id": id, "items": items})
}

func output(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
