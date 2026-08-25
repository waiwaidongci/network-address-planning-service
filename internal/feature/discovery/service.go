package discovery

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Repository interface {
	CommitBatch(context.Context, string, []Observation) error
	List(context.Context, string) ([]Observation, error)
}

type MemoryRepository struct {
	mu      sync.RWMutex
	batches map[string][]Observation
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{batches: make(map[string][]Observation)}
}

func (r *MemoryRepository) CommitBatch(ctx context.Context, batchID string, observations []Observation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	snapshot := cloneObservations(observations)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := r.batches[batchID]; exists {
		return fmt.Errorf("batch %s already committed", batchID)
	}
	r.batches[batchID] = snapshot
	return nil
}

func (r *MemoryRepository) List(ctx context.Context, batchID string) ([]Observation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return cloneObservations(r.batches[batchID]), nil
}

type Result struct {
	BatchID   string        `json:"batch_id"`
	Accepted  []Observation `json:"accepted"`
	Rejected  []Rejection   `json:"rejected"`
	Committed bool          `json:"committed"`
}

type Service struct {
	repository Repository
	now        func() time.Time
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository, now: time.Now}
}

func (s *Service) Ingest(ctx context.Context, batch Batch) (Result, error) {
	if batch.ReceivedAt.IsZero() {
		batch.ReceivedAt = s.now()
	}
	normalized, rejected := batch.Validate()
	result := Result{BatchID: batch.ID, Rejected: append([]Rejection(nil), rejected...)}
	if len(normalized) > 0 {
		if err := s.repository.CommitBatch(ctx, batch.ID, normalized); err != nil {
			return result, fmt.Errorf("commit discovery batch: %w", err)
		}
		result.Accepted = cloneObservations(normalized)
		result.Committed = true
	}
	if len(rejected) > 0 {
		return result, fmt.Errorf("%w: %d rejected items", ErrInvalidBatch, len(rejected))
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, nil
}

func (s *Service) GetBatch(ctx context.Context, id string) ([]Observation, error) {
	items, err := s.repository.List(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("list discovery batch: %w", err)
	}
	return cloneObservations(items), nil
}

func (r Result) IsRejected() bool { return len(r.Rejected) > 0 }

func cloneObservations(src []Observation) []Observation {
	if src == nil {
		return nil
	}
	dst := make([]Observation, len(src))
	for index := range src {
		dst[index] = src[index].Clone()
	}
	return dst
}
