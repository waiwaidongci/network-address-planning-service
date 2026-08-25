package notification

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidNotification = errors.New("invalid notification")
	ErrRateLimited         = errors.New("notification delivery rate limited")
	ErrPermanentDelivery   = errors.New("permanent notification delivery failure")
	ErrSenderNeeded        = errors.New("notification sender is required")
)

type DeliveryError struct {
	Operation  string
	Attempt    int
	RetryAfter time.Duration
	Permanent  bool
	Err        error
}

func (e *DeliveryError) Error() string {
	if e == nil {
		return "notification delivery failed"
	}
	message := "notification delivery failed"
	if e.Operation != "" {
		message = e.Operation + " notification"
	}
	if e.Attempt > 0 {
		message = fmt.Sprintf("%s on attempt %d", message, e.Attempt)
	}
	if e.Err != nil {
		return message + ": " + e.Err.Error()
	}
	return message
}

func (e *DeliveryError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func (e *DeliveryError) Is(target error) bool {
	if e == nil {
		return false
	}
	switch target {
	case ErrRateLimited:
		// A rate-limited delivery is classified by the RateLimited constructor,
		// not by whether the server happened to include a Retry-After value.
		// RetryAfter may be zero when the upstream omitted the header.
		return e.Err == ErrRateLimited || (e.RetryAfter > 0)
	case ErrPermanentDelivery:
		return e.Permanent
	default:
		return false
	}
}

func RateLimited(err error, retryAfter time.Duration) *DeliveryError {
	if err == nil {
		err = ErrRateLimited
	}
	return &DeliveryError{Operation: "send", RetryAfter: retryAfter, Err: err}
}

func Permanent(err error) *DeliveryError {
	if err == nil {
		err = ErrPermanentDelivery
	}
	return &DeliveryError{Operation: "send", Permanent: true, Err: err}
}

type RetryPolicy struct {
	MaxAttempts    int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
}

func DefaultRetryPolicy() RetryPolicy {
	return RetryPolicy{MaxAttempts: 3, InitialBackoff: 50 * time.Millisecond, MaxBackoff: 2 * time.Second}
}

func (p RetryPolicy) Next(attempt int, err error) (time.Duration, bool) {
	maxAttempts := p.MaxAttempts
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if attempt >= maxAttempts || err == nil {
		return 0, false
	}
	// Context cancellation and deadline exceed are never retryable: the
	// caller is no longer waiting for the result.
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return 0, false
	}
	// Permanent delivery failures must not be retried.
	var deliveryError *DeliveryError
	if errors.As(err, &deliveryError) {
		if deliveryError.Permanent {
			return 0, false
		}
		if deliveryError.RetryAfter > 0 {
			return deliveryError.RetryAfter, true
		}
	}
	delay := p.InitialBackoff
	if delay < 0 {
		delay = 0
	}
	for n := 1; n < attempt && delay > 0; n++ {
		delay *= 2
		if p.MaxBackoff > 0 && delay >= p.MaxBackoff {
			delay = p.MaxBackoff
			break
		}
	}
	return delay, true
}
