package notification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func notificationRequest(id string) Notification {
	return Notification{ID: id, Destination: "allocator-events", Event: "prefix.changed", Payload: map[string]string{"prefix": "10.80.0.0/24"}}
}

func noWaitService(sender Sender, policy RetryPolicy) *Service {
	service := NewService(sender, policy)
	service.wait = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return service
}

func TestRateLimitErrorPreservesRetryAfter(t *testing.T) {
	retryAfter := 3 * time.Second
	sender := SenderFunc(func(context.Context, Notification) error {
		return RateLimited(errors.New("provider throttle"), retryAfter)
	})
	_, err := noWaitService(sender, RetryPolicy{MaxAttempts: 1}).Deliver(context.Background(), notificationRequest("notification-rate"))
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("rate-limit identity was lost: %v", err)
	}
	var deliveryError *DeliveryError
	if !errors.As(err, &deliveryError) || deliveryError.RetryAfter != retryAfter || deliveryError.Attempt != 1 {
		t.Fatalf("rate-limit metadata was lost: %+v err=%v", deliveryError, err)
	}
}

func TestPermanentDeliveryStopsRetries(t *testing.T) {
	var calls atomic.Int32
	sender := SenderFunc(func(context.Context, Notification) error {
		calls.Add(1)
		return Permanent(errors.New("destination rejected"))
	})
	_, err := noWaitService(sender, RetryPolicy{MaxAttempts: 4}).Deliver(context.Background(), notificationRequest("notification-permanent"))
	if !errors.Is(err, ErrPermanentDelivery) {
		t.Fatalf("permanent delivery identity was lost: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("permanent failure was retried %d times", calls.Load())
	}
}

func TestCanceledDeliveryIsNotRetried(t *testing.T) {
	var calls atomic.Int32
	sender := SenderFunc(func(context.Context, Notification) error {
		calls.Add(1)
		return context.Canceled
	})
	receipt, err := noWaitService(sender, RetryPolicy{MaxAttempts: 4}).Deliver(context.Background(), notificationRequest("notification-canceled"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation identity was lost: %v", err)
	}
	if calls.Load() != 1 || receipt.Attempts != 1 {
		t.Fatalf("canceled delivery retried: calls=%d receipt=%+v", calls.Load(), receipt)
	}
}

func TestNotificationHTTPMapsWrappedFailure(t *testing.T) {
	retryAfter := 2500 * time.Millisecond
	sender := SenderFunc(func(context.Context, Notification) error {
		return RateLimited(errors.New("provider throttle"), retryAfter)
	})
	handler := NewHandler(noWaitService(sender, RetryPolicy{MaxAttempts: 1}))
	body, _ := json.Marshal(notificationRequest("notification-http"))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/notifications/deliver", bytes.NewReader(body)))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", recorder.Code, recorder.Body.String())
	}
	expectedRetryAfter := strconv.FormatInt(int64((retryAfter+time.Second-1)/time.Second), 10)
	if recorder.Header().Get("Retry-After") != expectedRetryAfter {
		t.Fatalf("expected Retry-After %s, got %q", expectedRetryAfter, recorder.Header().Get("Retry-After"))
	}
}
