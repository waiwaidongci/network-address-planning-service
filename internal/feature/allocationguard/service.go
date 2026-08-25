package allocationguard

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

type Store interface {
	Get(context.Context, string) (Allocation, bool, error)
	PutIfAbsent(context.Context, Allocation) (Allocation, bool, error)
}

type AddressAllocator interface {
	Reserve(context.Context, string, string) (string, error)
	Release(context.Context, string) error
}

type MemoryStore struct {
	mu      sync.RWMutex
	records map[string]Allocation
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{records: make(map[string]Allocation)} }

func (s *MemoryStore) Get(ctx context.Context, key string) (Allocation, bool, error) {
	if err := ctx.Err(); err != nil {
		return Allocation{}, false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[key]
	return record.Clone(), ok, nil
}

func (s *MemoryStore) PutIfAbsent(ctx context.Context, record Allocation) (Allocation, bool, error) {
	if err := ctx.Err(); err != nil {
		return Allocation{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if current, ok := s.records[record.IdempotencyKey]; ok {
		return current.Clone(), false, nil
	}
	s.records[record.IdempotencyKey] = record.Clone()
	return record.Clone(), true, nil
}

type SequentialAllocator struct {
	mu        sync.Mutex
	available map[string][]string
	owners    map[string]string
	byOwner   map[string]string
}

func NewSequentialAllocator(pools map[string][]string) *SequentialAllocator {
	copied := make(map[string][]string, len(pools))
	for prefix, addresses := range pools {
		copied[prefix] = append([]string(nil), addresses...)
	}
	return &SequentialAllocator{available: copied, owners: make(map[string]string), byOwner: make(map[string]string)}
}

func (a *SequentialAllocator) Reserve(ctx context.Context, prefix, owner string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if address := a.byOwner[owner]; address != "" {
		return address, nil
	}
	for _, address := range a.available[prefix] {
		if _, used := a.owners[address]; !used {
			a.owners[address] = owner
			a.byOwner[owner] = address
			return address, nil
		}
	}
	return "", ErrPoolExhausted
}

func (a *SequentialAllocator) Release(_ context.Context, address string) error {
	a.mu.Lock()
	delete(a.byOwner, a.owners[address])
	delete(a.owners, address)
	a.mu.Unlock()
	return nil
}

type Service struct {
	store     Store
	allocator AddressAllocator
	now       func() time.Time
}

func NewService(store Store, allocator AddressAllocator) *Service {
	return &Service{store: store, allocator: allocator, now: time.Now}
}

func (s *Service) Allocate(ctx context.Context, request Request) (Allocation, error) {
	request = request.Clone()
	if err := request.Validate(); err != nil {
		return Allocation{}, err
	}
	fingerprint := request.Fingerprint()
	if existing, ok, err := s.store.Get(ctx, request.IdempotencyKey); err != nil {
		return Allocation{}, fmt.Errorf("read idempotency record: %w", err)
	} else if ok {
		if existing.Fingerprint != fingerprint {
			return Allocation{}, ErrIdempotencyConflict
		}
		return existing.Clone(), nil
	}
	address, err := s.allocator.Reserve(ctx, request.PrefixID, request.IdempotencyKey)
	if err != nil {
		return Allocation{}, fmt.Errorf("reserve address: %w", err)
	}
	record := Allocation{ID: request.IdempotencyKey, Address: address, PrefixID: request.PrefixID, ClientID: request.ClientID, IdempotencyKey: request.IdempotencyKey, Fingerprint: fingerprint, Labels: cloneStrings(request.Labels), CreatedAt: s.now()}
	stored, inserted, err := s.store.PutIfAbsent(ctx, record)
	if err != nil {
		_ = s.allocator.Release(context.WithoutCancel(ctx), address)
		return Allocation{}, fmt.Errorf("commit allocation: %w", err)
	}
	if !inserted {
		if stored.Address != address {
			_ = s.allocator.Release(context.WithoutCancel(ctx), address)
		}
		if stored.Fingerprint != fingerprint {
			return Allocation{}, ErrIdempotencyConflict
		}
	}
	if stored.Address == "" {
		return Allocation{}, errors.New("store returned empty allocation")
	}
	return stored.Clone(), nil
}
