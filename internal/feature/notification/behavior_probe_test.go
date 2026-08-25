package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestBehaviorProbeDeliveryClassification(t *testing.T) {
	attempts := 0
	service := NewService(SenderFunc(func(context.Context, Notification) error {
		attempts++
		return RateLimited(errors.New("busy"), 1500*time.Millisecond)
	}), RetryPolicy{MaxAttempts: 1})
	_, err := service.Deliver(context.Background(), Notification{ID: "n", Destination: "hook", Event: "changed"})
	var deliveryError *DeliveryError
	if attempts != 1 || !errors.Is(err, ErrRateLimited) || !errors.As(err, &deliveryError) || deliveryError.RetryAfter != 1500*time.Millisecond {
		t.Fatalf("attempts=%d delivery=%+v err=%v", attempts, deliveryError, err)
	}

	attempts = 0
	service = NewService(SenderFunc(func(context.Context, Notification) error {
		attempts++
		return Permanent(errors.New("rejected"))
	}), RetryPolicy{MaxAttempts: 5})
	_, err = service.Deliver(context.Background(), Notification{ID: "n", Destination: "hook", Event: "changed"})
	if attempts != 1 || !errors.Is(err, ErrPermanentDelivery) {
		t.Fatalf("permanent delivery retried: attempts=%d err=%v", attempts, err)
	}
}

func TestBehaviorProbeCanceledAndHTTP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	service := NewService(SenderFunc(func(ctx context.Context, _ Notification) error {
		attempts++
		cancel()
		return ctx.Err()
	}), RetryPolicy{MaxAttempts: 5})
	_, err := service.Deliver(ctx, Notification{ID: "n", Destination: "hook", Event: "changed"})
	if attempts != 1 || !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled delivery retried: attempts=%d err=%v", attempts, err)
	}

	service = NewService(SenderFunc(func(context.Context, Notification) error {
		return RateLimited(errors.New("busy"), 1500*time.Millisecond)
	}), RetryPolicy{MaxAttempts: 1})
	body, _ := json.Marshal(Notification{ID: "n", Destination: "hook", Event: "changed"})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/notifications/deliver", bytes.NewReader(body))
	response := httptest.NewRecorder()
	NewHandler(service).ServeHTTP(response, request)
	if response.Code != http.StatusTooManyRequests || response.Header().Get("Retry-After") != "2" {
		t.Fatalf("status=%d retry-after=%q body=%s", response.Code, response.Header().Get("Retry-After"), response.Body.String())
	}
}
