package reservationbatch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

type Handler struct {
	service *Service
	mux     *http.ServeMux
}

func NewHandler(service *Service) *Handler {
	h := &Handler{service: service, mux: http.NewServeMux()}
	h.mux.HandleFunc("POST /api/v1/reservations/batch", h.reserve)
	h.mux.HandleFunc("POST /reservations/batch", h.reserve)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

type batchResponse struct {
	Status BatchStatus  `json:"status"`
	Result *BatchResult `json:"result"`
	Error  string       `json:"error,omitempty"`
}

func (h *Handler) reserve(w http.ResponseWriter, r *http.Request) {
	var request BatchRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"status": "rejected", "error": err.Error()})
		return
	}
	if h.service == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "failed", "error": "reservation service is required"})
		return
	}
	result, err := h.service.Reserve(r.Context(), request)
	if err == nil {
		writeJSON(w, http.StatusOK, batchResponse{Status: result.Status, Result: result})
		return
	}

	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrInvalidBatch):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, context.Canceled):
		status = 499
		w.Header().Set("X-Batch-Status", string(BatchCanceled))
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusRequestTimeout
		w.Header().Set("X-Batch-Status", string(BatchCanceled))
	}
	writeJSON(w, status, batchResponse{Status: result.Status, Result: result, Error: err.Error()})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) error {
	defer r.Body.Close()
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
