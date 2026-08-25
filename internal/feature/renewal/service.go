package renewal

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Repository interface {
	Get(context.Context, string) (Lease, error)
	CompareAndSwap(context.Context, int64, Lease) error
}

type MemoryRepository struct {
	mu     sync.RWMutex
	leases map[string]Lease
}

func NewMemoryRepository(seed ...Lease) *MemoryRepository {
	r := &MemoryRepository{leases: make(map[string]Lease, len(seed))}
	for _, lease := range seed {
		r.leases[lease.ID] = lease
	}
	return r
}

func (r *MemoryRepository) Get(ctx context.Context, id string) (Lease, error) {
	if err := ctx.Err(); err != nil {
		return Lease{}, &LeaseError{LeaseID: id, Kind: KindRepository, Op: "get", Err: err}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	lease, ok := r.leases[id]
	if !ok {
		return Lease{}, &LeaseError{LeaseID: id, Kind: KindRepository, Op: "get", Err: ErrLeaseNotFound}
	}
	return lease, nil
}

func (r *MemoryRepository) CompareAndSwap(ctx context.Context, expected int64, lease Lease) error {
	if err := ctx.Err(); err != nil {
		return &LeaseError{LeaseID: lease.ID, Kind: KindRepository, Op: "compare-and-swap", Err: err}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, ok := r.leases[lease.ID]
	if !ok {
		return &LeaseError{LeaseID: lease.ID, Kind: KindRepository, Op: "compare-and-swap", Err: ErrLeaseNotFound}
	}
	if current.Version != expected {
		return &LeaseError{LeaseID: lease.ID, Kind: KindRepository, Op: "compare-and-swap", Err: ErrVersionConflict}
	}
	r.leases[lease.ID] = lease
	return nil
}

type Service struct {
	repository Repository
	now        func() time.Time
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository, now: time.Now}
}

func (s *Service) WithClock(clock func() time.Time) *Service {
	copy := *s
	if clock != nil {
		copy.now = clock
	}
	return &copy
}

func (s *Service) Renew(ctx context.Context, request Request) (Lease, error) {
	if request.LeaseID == "" || request.ExpectedVersion < 1 || request.Until.IsZero() {
		return Lease{}, &LeaseError{LeaseID: request.LeaseID, Kind: KindDomain, Op: "validate", Err: ErrInvalidRenewal}
	}
	lease, err := s.repository.Get(ctx, request.LeaseID)
	if err != nil {
		return Lease{}, fmt.Errorf("load lease for renewal: %w", err)
	}
	if lease.Version != request.ExpectedVersion {
		return Lease{}, &LeaseError{LeaseID: request.LeaseID, Kind: KindDomain, Op: "check-version", Err: ErrVersionConflict}
	}
	renewed, err := lease.Renew(s.now(), request.Until)
	if err != nil {
		return Lease{}, &LeaseError{LeaseID: request.LeaseID, Kind: KindDomain, Op: "renew", Err: err}
	}
	if err := s.repository.CompareAndSwap(ctx, request.ExpectedVersion, renewed); err != nil {
		return Lease{}, fmt.Errorf("persist renewed lease: %w", err)
	}
	return renewed, nil
}

func (s *Service) Get(ctx context.Context, id string) (Lease, error) {
	lease, err := s.repository.Get(ctx, id)
	if err != nil {
		return Lease{}, fmt.Errorf("get lease: %w", err)
	}
	return lease, nil
}
