package audittrail

import (
	"context"
	"fmt"
	"sort"
	"sync"
)

type Store interface {
	Append(context.Context, Event) (Event, error)
	Get(context.Context, string) (Event, error)
	List(context.Context, Filter) ([]Event, error)
}

type MemoryStore struct {
	mu     sync.RWMutex
	byID   map[string]Event
	serial []string
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{byID: make(map[string]Event)}
}

func (s *MemoryStore) Append(ctx context.Context, event Event) (Event, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, fmt.Errorf("append audit event: %w", err)
	}
	if err := event.Validate(); err != nil {
		return Event{}, fmt.Errorf("append audit event: %w", err)
	}
	stored := event.Clone()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.byID[stored.ID]; exists {
		return Event{}, fmt.Errorf("append audit event %s: %w", stored.ID, ErrEventExists)
	}
	if err := ctx.Err(); err != nil {
		return Event{}, fmt.Errorf("append audit event: %w", err)
	}
	s.byID[stored.ID] = stored
	s.serial = append(s.serial, stored.ID)
	return stored.Clone(), nil
}

func (s *MemoryStore) Get(ctx context.Context, id string) (Event, error) {
	if err := ctx.Err(); err != nil {
		return Event{}, fmt.Errorf("get audit event: %w", err)
	}
	s.mu.RLock()
	event, ok := s.byID[id]
	s.mu.RUnlock()
	if !ok {
		return Event{}, fmt.Errorf("get audit event %s: %w", id, ErrEventMissing)
	}
	return event.Clone(), nil
}

func (s *MemoryStore) List(ctx context.Context, filter Filter) ([]Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}
	s.mu.RLock()
	out := make([]Event, 0, len(s.serial))
	for _, id := range s.serial {
		event := s.byID[id]
		if filter.Matches(event) {
			out = append(out, event.Clone())
		}
	}
	s.mu.RUnlock()
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].OccurredAt.Equal(out[j].OccurredAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].OccurredAt.Before(out[j].OccurredAt)
	})
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = append([]Event(nil), out[len(out)-filter.Limit:]...)
	}
	return cloneEvents(out), nil
}

func cloneEvents(events []Event) []Event {
	if events == nil {
		return nil
	}
	out := make([]Event, len(events))
	for i := range events {
		out[i] = events[i].Clone()
	}
	return out
}
