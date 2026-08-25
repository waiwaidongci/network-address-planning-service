package notification

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"
)

type Handler struct {
	service *Service
	mux     *http.ServeMux
}

func NewHandler(service *Service) *Handler {
	h := &Handler{service: service, mux: http.NewServeMux()}
	h.mux.HandleFunc("POST /api/v1/notifications/deliver", h.deliver)
	h.mux.HandleFunc("POST /notifications/deliver", h.deliver)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

type deliveryResponse struct {
	Status  string  `json:"status"`
	Receipt Receipt `json:"receipt"`
	Error   string  `json:"error,omitempty"`
}

func (h *Handler) deliver(w http.ResponseWriter, r *http.Request) {
	var notification Notification
	if err := decodeJSON(w, r, &notification); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"status": "rejected", "error": err.Error()})
		return
	}
	if h.service == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"status": "failed", "error": "notification service is required"})
		return
	}
	receipt, err := h.service.Deliver(r.Context(), notification)
	if err == nil {
		writeJSON(w, http.StatusAccepted, deliveryResponse{Status: "delivered", Receipt: receipt})
		return
	}

	status := http.StatusBadGateway
	switch {
	case errors.Is(err, context.Canceled):
		status = 499
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusRequestTimeout
	case errors.Is(err, ErrInvalidNotification):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, ErrRateLimited):
		status = http.StatusTooManyRequests
		if retryAfter := retryAfterFrom(err); retryAfter > 0 {
			seconds := int64((retryAfter + time.Second - 1) / time.Second)
			w.Header().Set("Retry-After", strconv.FormatInt(seconds, 10))
		}
	case errors.Is(err, ErrPermanentDelivery):
		status = http.StatusBadGateway
	}
	writeJSON(w, status, deliveryResponse{Status: "failed", Receipt: receipt, Error: err.Error()})
}

func retryAfterFrom(err error) time.Duration {
	var deliveryError *DeliveryError
	if errors.As(err, &deliveryError) {
		return deliveryError.RetryAfter
	}
	return 0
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
