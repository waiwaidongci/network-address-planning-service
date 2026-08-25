package routingtx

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
	case r.Method == http.MethodPost && r.URL.Path == "/routing/intents":
		h.apply(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/routing/tenants/"):
		h.list(w, r)
	default:
		encode(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func (h *Handler) apply(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var intent Intent
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&intent); err != nil {
		encode(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	result, err := h.service.Apply(r.Context(), intent)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrInvalidIntent):
			status = http.StatusUnprocessableEntity
		case errors.Is(err, ErrTenantBusy):
			status = http.StatusConflict
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			status = 499
		case errors.Is(err, ErrWriteFailed):
			status = http.StatusAccepted
		}
		encode(w, status, map[string]string{"error": err.Error()})
		return
	}
	encode(w, http.StatusCreated, result)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	tenant := strings.TrimPrefix(r.URL.Path, "/routing/tenants/")
	routes, err := h.service.List(r.Context(), tenant)
	if err != nil {
		encode(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	encode(w, http.StatusOK, map[string]any{"tenant": tenant, "routes": routes})
}

func encode(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
