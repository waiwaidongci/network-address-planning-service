package ipamservice

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/waiwaidongci/network-address-planning-service/internal/domain/ipam"
)

type Inventory struct {
	Spaces      []ipam.AddressSpace `json:"spaces"`
	Prefixes    []ipam.Prefix       `json:"prefixes"`
	Leases      []ipam.Lease        `json:"leases"`
	Utilization []ipam.Utilization  `json:"utilization"`
	GeneratedAt time.Time           `json:"generated_at"`
}

func (s *Service) Inventory(ctx context.Context) (Inventory, error) {
	spaces, e := s.repo.ListSpaces(ctx)
	if e != nil {
		return Inventory{}, fmt.Errorf("list spaces: %w", e)
	}
	prefixes, e := s.repo.ListPrefixes(ctx)
	if e != nil {
		return Inventory{}, fmt.Errorf("list prefixes: %w", e)
	}
	leases, e := s.repo.ListLeases(ctx)
	if e != nil {
		return Inventory{}, fmt.Errorf("list leases: %w", e)
	}
	now := s.now()
	out := Inventory{Spaces: spaces, Prefixes: prefixes, Leases: leases, GeneratedAt: now}
	for _, p := range prefixes {
		u, e := ipam.CalculateUtilization(p, leases, nil, now)
		if e == nil {
			out.Utilization = append(out.Utilization, u)
		}
	}
	sort.Slice(out.Utilization, func(i, j int) bool { return out.Utilization[i].CIDR < out.Utilization[j].CIDR })
	return out, nil
}

type AllocationBatchRequest struct {
	PrefixID string
	Clients  []string
	Site     string
	Duration time.Duration
}
type AllocationBatchResult struct {
	Allocated []ipam.Lease      `json:"allocated"`
	Failed    map[string]string `json:"failed"`
}

func (s *Service) AllocateBatch(ctx context.Context, in AllocationBatchRequest, workers int) AllocationBatchResult {
	if workers < 1 {
		workers = 1
	}
	if workers > 16 {
		workers = 16
	}
	jobs := make(chan string)
	type result struct {
		client string
		lease  ipam.Lease
		err    error
	}
	results := make(chan result, len(in.Clients))
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for client := range jobs {
				lease, e := s.Allocate(ctx, in.PrefixID, client, in.Site, in.Duration)
				results <- result{client, lease, e}
			}
		}()
	}
	go func() {
		for _, client := range in.Clients {
			select {
			case jobs <- client:
			case <-ctx.Done():
				break
			}
		}
		close(jobs)
		wg.Wait()
		close(results)
	}()
	out := AllocationBatchResult{Failed: map[string]string{}}
	for r := range results {
		if r.err != nil {
			out.Failed[r.client] = r.err.Error()
		} else {
			out.Allocated = append(out.Allocated, r.lease)
		}
	}
	return out
}

type ReclaimReport struct {
	Checked  int       `json:"checked"`
	Expired  []string  `json:"expired"`
	Released []string  `json:"released"`
	At       time.Time `json:"at"`
}

func (s *Service) Reclaim(ctx context.Context, idleBefore time.Time) (ReclaimReport, error) {
	leases, e := s.repo.ListLeases(ctx)
	if e != nil {
		return ReclaimReport{}, e
	}
	report := ReclaimReport{Checked: len(leases), At: s.now()}
	for _, l := range leases {
		if l.Status != ipam.LeaseActive {
			continue
		}
		if l.ExpiresAt.Before(s.now()) {
			l.Status = ipam.LeaseExpired
			l.UpdatedAt = s.now()
			if e := s.repo.SaveLease(ctx, l); e == nil {
				report.Expired = append(report.Expired, l.ID)
			}
		} else if !idleBefore.IsZero() && l.UpdatedAt.Before(idleBefore) {
			if _, e := s.Release(ctx, l.ID); e == nil {
				report.Released = append(report.Released, l.ID)
			}
		}
	}
	sort.Strings(report.Expired)
	sort.Strings(report.Released)
	return report, nil
}

type LeaseWorker struct {
	service  *Service
	interval time.Duration
	stop     chan struct{}
	done     chan struct{}
}

func NewLeaseWorker(s *Service, interval time.Duration) *LeaseWorker {
	if interval <= 0 {
		interval = time.Minute
	}
	return &LeaseWorker{service: s, interval: interval, stop: make(chan struct{}), done: make(chan struct{})}
}
func (w *LeaseWorker) Start(ctx context.Context) {
	go func() {
		defer close(w.done)
		ticker := time.NewTicker(w.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.stop:
				return
			case <-ticker.C:
				w.service.Expire(ctx)
			}
		}
	}()
}
func (w *LeaseWorker) Stop() { close(w.stop); <-w.done }
func Backoff(attempt int) time.Duration {
	if attempt < 0 {
		attempt = 0
	}
	if attempt > 8 {
		attempt = 8
	}
	return time.Duration(1<<attempt) * 100 * time.Millisecond
}
func Retryable(err error, attempt int) bool { return err != nil && attempt < 5 }
