package audittrail

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidEvent = errors.New("invalid audit event")
	ErrEventExists  = errors.New("audit event already exists")
	ErrEventMissing = errors.New("audit event not found")
)

// Event is an immutable audit fact once accepted by a Store.
type Event struct {
	ID         string              `json:"id"`
	Kind       string              `json:"kind"`
	Actor      string              `json:"actor"`
	EntityID   string              `json:"entity_id"`
	Labels     []string            `json:"labels,omitempty"`
	Addresses  []string            `json:"addresses,omitempty"`
	Attributes map[string][]string `json:"attributes,omitempty"`
	Metadata   map[string]string   `json:"metadata,omitempty"`
	OccurredAt time.Time           `json:"occurred_at"`
}

func (e Event) Clone() Event {
	out := e
	out.Labels = append([]string(nil), e.Labels...)
	out.Addresses = append([]string(nil), e.Addresses...)
	if e.Attributes != nil {
		out.Attributes = make(map[string][]string, len(e.Attributes))
		for key, values := range e.Attributes {
			out.Attributes[key] = append([]string(nil), values...)
		}
	}
	if e.Metadata != nil {
		out.Metadata = make(map[string]string, len(e.Metadata))
		for key, value := range e.Metadata {
			out.Metadata[key] = value
		}
	}
	return out
}

func (e Event) Validate() error {
	if strings.TrimSpace(e.ID) == "" || strings.TrimSpace(e.Kind) == "" {
		return ErrInvalidEvent
	}
	if strings.TrimSpace(e.Actor) == "" || strings.TrimSpace(e.EntityID) == "" {
		return ErrInvalidEvent
	}
	if e.OccurredAt.IsZero() {
		return ErrInvalidEvent
	}
	return nil
}

type Filter struct {
	Kind     string
	Actor    string
	EntityID string
	Since    time.Time
	Limit    int
}

func (f Filter) Matches(e Event) bool {
	if f.Kind != "" && e.Kind != f.Kind {
		return false
	}
	if f.Actor != "" && e.Actor != f.Actor {
		return false
	}
	if f.EntityID != "" && e.EntityID != f.EntityID {
		return false
	}
	return f.Since.IsZero() || !e.OccurredAt.Before(f.Since)
}
