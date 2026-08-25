package ipammemory

import (
	"context"
	"fmt"
	"github.com/waiwaidongci/network-address-planning-service/internal/domain/ipam"
	"sync"
)

type Store struct {
	mu        sync.RWMutex
	spaces    map[string]ipam.AddressSpace
	prefixes  map[string]ipam.Prefix
	leases    map[string]ipam.Lease
	conflicts map[string]ipam.ConflictEvent
	changes   []ipam.ChangeEvent
}

func New() *Store {
	return &Store{spaces: map[string]ipam.AddressSpace{}, prefixes: map[string]ipam.Prefix{}, leases: map[string]ipam.Lease{}, conflicts: map[string]ipam.ConflictEvent{}}
}
func (s *Store) SaveSpace(_ context.Context, x ipam.AddressSpace) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spaces[x.ID] = x
	return nil
}
func (s *Store) ListSpaces(_ context.Context) ([]ipam.AddressSpace, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o := []ipam.AddressSpace{}
	for _, x := range s.spaces {
		o = append(o, x)
	}
	return o, nil
}
func (s *Store) SavePrefix(_ context.Context, x ipam.Prefix) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.prefixes[x.ID] = x
	return nil
}
func (s *Store) ListPrefixes(_ context.Context) ([]ipam.Prefix, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o := []ipam.Prefix{}
	for _, x := range s.prefixes {
		o = append(o, x)
	}
	return o, nil
}
func (s *Store) SaveLease(_ context.Context, x ipam.Lease) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leases[x.ID] = x
	return nil
}
func (s *Store) GetLease(_ context.Context, id string) (ipam.Lease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	x, ok := s.leases[id]
	if !ok {
		return x, fmt.Errorf("lease %s not found", id)
	}
	return x, nil
}
func (s *Store) ListLeases(_ context.Context) ([]ipam.Lease, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o := []ipam.Lease{}
	for _, x := range s.leases {
		o = append(o, x)
	}
	return o, nil
}
func (s *Store) SaveConflict(_ context.Context, x ipam.ConflictEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conflicts[x.ID] = x
	return nil
}
func (s *Store) SaveChange(_ context.Context, x ipam.ChangeEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.changes = append(s.changes, x)
	return nil
}
