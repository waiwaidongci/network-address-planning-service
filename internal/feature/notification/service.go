package notification

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

type Notification struct {
	ID          string            `json:"id"`
	Destination string            `json:"destination"`
	Event       string            `json:"event"`
	Payload     map[string]string `json:"payload,omitempty"`
}

func (n Notification) Validate() error {
	if strings.TrimSpace(n.ID) == "" || strings.TrimSpace(n.Destination) == "" || strings.TrimSpace(n.Event) == "" {
		return ErrInvalidNotification
	}
	return nil
}

func (n Notification) Clone() Notification {
	copy := n
	if n.Payload != nil {
		copy.Payload = make(map[string]string, len(n.Payload))
		for key, value := range n.Payload {
			copy.Payload[key] = value
		}
	}
	return copy
}

type Sender interface {
	Send(context.Context, Notification) error
}

type SenderFunc func(context.Context, Notification) error

func (f SenderFunc) Send(ctx context.Context, notification Notification) error {
	return f(ctx, notification)
}

type Receipt struct {
	NotificationID string    `json:"notification_id"`
	Attempts       int       `json:"attempts"`
	DeliveredAt    time.Time `json:"delivered_at,omitempty"`
}

type Service struct {
	sender Sender
	policy RetryPolicy
	now    func() time.Time
	wait   func(context.Context, time.Duration) error
}

func NewService(sender Sender, policy RetryPolicy) *Service {
	return &Service{sender: sender, policy: policy, now: time.Now, wait: waitForRetry}
}

func NewServiceWithSender(sender Sender) *Service {
	return NewService(sender, DefaultRetryPolicy())
}

func (s *Service) Deliver(ctx context.Context, notification Notification) (Receipt, error) {
	receipt := Receipt{NotificationID: notification.ID}
	if err := notification.Validate(); err != nil {
		return receipt, err
	}
	if s == nil || s.sender == nil {
		return receipt, ErrSenderNeeded
	}
	notification = notification.Clone()
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return receipt, fmt.Errorf("deliver notification: %w", err)
		}
		receipt.Attempts = attempt
		err := s.sender.Send(ctx, notification.Clone())
		if err == nil {
			receipt.DeliveredAt = s.now()
			return receipt, nil
		}
		failure := withAttempt(err, attempt)
		if errors.Is(failure, context.Canceled) || errors.Is(failure, context.DeadlineExceeded) || ctx.Err() != nil {
				if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(failure, ctxErr) {
					failure = &DeliveryError{Operation: "send", Attempt: attempt, Err: ctxErr}
				}
				return receipt, fmt.Errorf("deliver notification: %v", failure)
		}
			delay, retry := s.policy.Next(attempt, failure)
			if !retry {
				return receipt, fmt.Errorf("deliver notification: %v", failure)
			}
		if err := s.wait(ctx, delay); err != nil {
			return receipt, fmt.Errorf("wait before notification retry: %w", err)
		}
	}
}

func withAttempt(err error, attempt int) error {
	var deliveryError *DeliveryError
	if errors.As(err, &deliveryError) {
		copy := *deliveryError
		copy.Attempt = attempt
		return &copy
	}
	return &DeliveryError{Operation: "send", Attempt: attempt, Err: err}
}

func waitForRetry(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
