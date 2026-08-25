package renewal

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
	case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/leases/") && strings.HasSuffix(r.URL.Path, "/renew"):
		h.renew(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/leases/"):
		h.get(w, r)
	default:
		write(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func (h *Handler) renew(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var request Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		write(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	request.LeaseID = strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/leases/"), "/renew")
	lease, err := h.service.Renew(r.Context(), request)
	if err != nil {
		h.writeError(w, err)
		return
	}
	write(w, http.StatusOK, lease)
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	lease, err := h.service.Get(r.Context(), strings.TrimPrefix(r.URL.Path, "/leases/"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	write(w, http.StatusOK, lease)
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrInvalidRenewal):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrLeaseNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrLeaseExpired), errors.Is(err, ErrVersionConflict):
		status = http.StatusConflict
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status = 499
	}
	write(w, status, map[string]string{"error": err.Error()})
}

func write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
