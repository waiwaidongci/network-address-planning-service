package approval

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Repository interface {
	Create(context.Context, Request) (Request, error)
	Get(context.Context, string) (Request, error)
	Save(context.Context, Request, int64) (Request, error)
}

type MemoryRepository struct {
	mu    sync.RWMutex
	items map[string]Request
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{items: make(map[string]Request)}
}

func (r *MemoryRepository) Create(ctx context.Context, request Request) (Request, error) {
	if err := ctx.Err(); err != nil {
		return Request{}, fmt.Errorf("create approval: %w", err)
	}
	if err := request.Validate(); err != nil {
		return Request{}, fmt.Errorf("create approval: %w", err)
	}
	stored := request.Clone()
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[stored.ID]; exists {
		return Request{}, fmt.Errorf("create approval %s: %w", stored.ID, ErrVersionConflict)
	}
	r.items[stored.ID] = stored
	return stored.Clone(), nil
}

func (r *MemoryRepository) Get(ctx context.Context, id string) (Request, error) {
	if err := ctx.Err(); err != nil {
		return Request{}, fmt.Errorf("get approval: %w", err)
	}
	r.mu.RLock()
	request, ok := r.items[id]
	r.mu.RUnlock()
	if !ok {
		return Request{}, fmt.Errorf("get approval %s: %w", id, ErrNotFound)
	}
	return request.Clone(), nil
}

func (r *MemoryRepository) Save(ctx context.Context, request Request, expectedVersion int64) (Request, error) {
	if err := ctx.Err(); err != nil {
		return Request{}, fmt.Errorf("save approval: %w", err)
	}
	if err := request.Validate(); err != nil {
		return Request{}, fmt.Errorf("save approval: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.items[request.ID]
	if !ok {
		return Request{}, fmt.Errorf("save approval %s: %w", request.ID, ErrNotFound)
	}
	if current.Version != expectedVersion || request.Version != expectedVersion+1 {
		return Request{}, fmt.Errorf("save approval %s at version %d: %w", request.ID, expectedVersion, ErrVersionConflict)
	}
	if err := ctx.Err(); err != nil {
		return Request{}, fmt.Errorf("save approval: %w", err)
	}
	r.items[request.ID] = request.Clone()
	return r.items[request.ID].Clone(), nil
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo, now: time.Now}
}

func (s *Service) WithClock(now func() time.Time) *Service {
	copy := *s
	if now != nil {
		copy.now = now
	}
	return &copy
}

func (s *Service) Create(ctx context.Context, request Request) (Request, error) {
	now := s.now()
	request = request.Clone()
	request.State = StateDraft
	request.Version = 1
	request.CreatedAt = now
	request.UpdatedAt = now
	request.History = nil
	stored, err := s.repo.Create(ctx, request)
	if err != nil {
		return Request{}, fmt.Errorf("create approval request: %w", err)
	}
	return stored.Clone(), nil
}

func (s *Service) Get(ctx context.Context, id string) (Request, error) {
	request, err := s.repo.Get(ctx, id)
	if err != nil {
		return Request{}, fmt.Errorf("load approval request: %w", err)
	}
	return request.Clone(), nil
}

func (s *Service) Apply(ctx context.Context, id string, command Command, actor string) (Request, error) {
	current, err := s.repo.Get(ctx, id)
	if err != nil {
		return Request{}, fmt.Errorf("load approval before transition: %w", err)
	}
	next, err := current.Transition(command, actor, s.now())
	if err != nil {
		failed := current.Clone()
		failed.State = StateRejected
		failed.Version++
		failed.UpdatedAt = s.now()
		failed.History = append(failed.History, TransitionEvent{
			From: current.State, To: failed.State, Command: command,
			Actor: actor, At: failed.UpdatedAt, Version: failed.Version,
		})
		_, _ = s.repo.Save(ctx, failed, current.Version)
		return Request{}, fmt.Errorf("apply approval command: %w", err)
	}
	stored, err := s.repo.Save(ctx, next, current.Version)
	if err != nil {
		return Request{}, fmt.Errorf("persist approval transition: %w", err)
	}
	return stored.Clone(), nil
}
