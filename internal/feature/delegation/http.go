package delegation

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
	case r.Method == http.MethodPost && r.URL.Path == "/delegations":
		h.delegate(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/delegations/"):
		h.get(w, r)
	default:
		respond(w, http.StatusNotFound, map[string]string{"error": "not found"})
	}
}

func (h *Handler) delegate(w http.ResponseWriter, r *http.Request) {
	defer r.Body.Close()
	var request Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	plan, err := h.service.Delegate(r.Context(), request)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrInvalidPlan):
			status = http.StatusUnprocessableEntity
		case errors.Is(err, ErrParentReserved):
			status = http.StatusConflict
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			status = http.StatusInternalServerError
		}
		respond(w, status, map[string]string{"error": err.Error()})
		return
	}
	respond(w, http.StatusCreated, plan.Clone())
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	plan, ok, err := h.service.Get(r.Context(), strings.TrimPrefix(r.URL.Path, "/delegations/"))
	if err != nil {
		respond(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if !ok {
		respond(w, http.StatusNotFound, map[string]string{"error": "delegation not found"})
		return
	}
	respond(w, http.StatusOK, plan.Clone())
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
