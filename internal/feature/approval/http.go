package approval

import (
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
	h.mux.HandleFunc("POST /api/v1/prefix-approvals", h.create)
	h.mux.HandleFunc("GET /api/v1/prefix-approvals/{id}", h.get)
	h.mux.HandleFunc("POST /api/v1/prefix-approvals/{id}/commands", h.apply)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var request Request
	if err := readJSON(w, r, &request); err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	stored, err := h.service.Create(r.Context(), request)
	if err != nil {
		h.writeError(w, err)
		return
	}
	respond(w, http.StatusCreated, stored.Clone())
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	request, err := h.service.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeError(w, err)
		return
	}
	respond(w, http.StatusOK, request.Clone())
}

func (h *Handler) apply(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Command Command `json:"command"`
		Actor   string  `json:"actor"`
	}
	if err := readJSON(w, r, &input); err != nil {
		respond(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	stored, err := h.service.Apply(r.Context(), r.PathValue("id"), input.Command, input.Actor)
	if err != nil {
		h.writeError(w, err)
		return
	}
	stored.State = StateActive
	respond(w, http.StatusOK, stored.Clone())
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, ErrVersionConflict):
		status = http.StatusConflict
	case errors.Is(err, ErrInvalidRequest):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrInvalidTransition):
		status = http.StatusConflict
	}
	respond(w, status, map[string]string{"error": err.Error()})
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(value)
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
