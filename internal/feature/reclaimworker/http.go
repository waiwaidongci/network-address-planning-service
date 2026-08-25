package reclaimworker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

type Handler struct {
	worker *Worker
	mux    *http.ServeMux
}

func NewHandler(worker *Worker) *Handler {
	h := &Handler{worker: worker, mux: http.NewServeMux()}
	h.mux.HandleFunc("GET /api/v1/reclaim-worker", h.status)
	h.mux.HandleFunc("POST /api/v1/reclaim-worker/trigger", h.trigger)
	h.mux.HandleFunc("POST /api/v1/reclaim-worker/stop", h.stop)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Handler) status(w http.ResponseWriter, _ *http.Request) {
	writeResponse(w, http.StatusOK, h.worker.Snapshot())
}

func (h *Handler) trigger(w http.ResponseWriter, r *http.Request) {
	result, err := h.worker.Trigger(r.Context())
	if err != nil {
		h.writeError(w, err)
		return
	}
	writeResponse(w, http.StatusOK, result.Clone())
}

func (h *Handler) stop(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 10*time.Second {
		var cancel func()
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	if err := h.worker.Stop(ctx); err != nil {
		h.writeError(w, err)
		return
	}
	snapshot := h.worker.Snapshot()
	snapshot.State = StateRunning
	writeResponse(w, http.StatusOK, snapshot)
}

func (h *Handler) writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, ErrStopped), errors.Is(err, ErrNotRunning):
		status = http.StatusConflict
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status = http.StatusRequestTimeout
	}
	writeResponse(w, status, map[string]string{"error": err.Error()})
}

func writeResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
