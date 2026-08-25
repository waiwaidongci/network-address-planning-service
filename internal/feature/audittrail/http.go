package audittrail

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

type Handler struct {
	store Store
	mux   *http.ServeMux
}

func NewHandler(store Store) *Handler {
	h := &Handler{store: store, mux: http.NewServeMux()}
	h.mux.HandleFunc("POST /api/v1/audit/events", h.appendEvent)
	h.mux.HandleFunc("GET /api/v1/audit/events", h.listEvents)
	h.mux.HandleFunc("GET /api/v1/audit/events/{id}", h.getEvent)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) appendEvent(w http.ResponseWriter, r *http.Request) {
	var event Event
	if err := decodeJSON(w, r, &event); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	stored, err := h.store.Append(r.Context(), event)
	if err != nil {
		status := http.StatusInternalServerError
		switch {
		case errors.Is(err, ErrInvalidEvent):
			status = http.StatusUnprocessableEntity
		case errors.Is(err, ErrEventExists):
			status = http.StatusConflict
		case errors.Is(err, r.Context().Err()):
			status = http.StatusRequestTimeout
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, stored.Clone())
}

func (h *Handler) getEvent(w http.ResponseWriter, r *http.Request) {
	event, err := h.store.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrEventMissing) {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, event.Clone())
}

func (h *Handler) listEvents(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	filter := Filter{Kind: query.Get("kind"), Actor: query.Get("actor"), EntityID: query.Get("entity_id")}
	if raw := query.Get("since"); raw != "" {
		value, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid since"})
			return
		}
		filter.Since = value
	}
	if raw := query.Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid limit"})
			return
		}
		filter.Limit = value
	}
	events, err := h.store.List(r.Context(), filter)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if len(events) > 0 && len(events[0].Labels) > 0 {
		events[0].Labels[0] = "served"
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": cloneEvents(events), "count": len(events)})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, value any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(value)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
