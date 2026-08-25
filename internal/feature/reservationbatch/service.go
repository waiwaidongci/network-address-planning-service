package reservationbatch

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

type Repository interface {
	Save(context.Context, Reservation) error
}

type MemoryRepository struct {
	mu      sync.RWMutex
	records map[string]Reservation
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{records: make(map[string]Reservation)}
}

func (r *MemoryRepository) Save(ctx context.Context, reservation Reservation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, exists := r.records[reservation.Address]; exists {
		return ErrAddressReserved
	}
	r.records[reservation.Address] = reservation
	return nil
}

func (r *MemoryRepository) List() []Reservation {
	r.mu.RLock()
	defer r.mu.RUnlock()
	items := make([]Reservation, 0, len(r.records))
	for _, item := range r.records {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

type Service struct {
	repository  Repository
	parallelism int
	now         func() time.Time
}

func NewService(repository Repository, parallelism ...int) *Service {
	workers := 4
	if len(parallelism) > 0 && parallelism[0] > 0 {
		workers = parallelism[0]
	}
	return &Service{repository: repository, parallelism: workers, now: time.Now}
}

type batchJob struct {
	index   int
	address string
}

func (s *Service) Reserve(ctx context.Context, request BatchRequest) (*BatchResult, error) {
	result := NewBatchResult(request.BatchID, len(request.Addresses))
	if err := request.Validate(); err != nil {
		return result.Snapshot(), err
	}
	if s == nil || s.repository == nil {
		return result.Snapshot(), ErrRepositoryNeeded
	}
	if err := ctx.Err(); err != nil {
		result.Cancel(s.now())
		return result.Snapshot(), err
	}

	jobs := make(chan batchJob)
	var workers sync.WaitGroup
	workerCount := s.parallelism
	if workerCount > len(request.Addresses) {
		workerCount = len(request.Addresses)
	}
	workers.Add(workerCount)
	for i := 0; i < workerCount; i++ {
		go func() {
			defer workers.Done()
			s.runWorker(ctx, request, jobs, result)
		}()
	}

	produceDone := make(chan struct{})
	go func() {
		defer close(produceDone)
		defer close(jobs)
		for index, address := range request.Addresses {
			select {
			case <-ctx.Done():
				return
			case jobs <- batchJob{index: index, address: address}:
			}
		}
	}()

	<-produceDone
	workers.Wait()
	snapshot := result.Snapshot()
	if snapshot.Completed+snapshot.Failed == snapshot.Requested {
		return snapshot, nil
	}
	if err := ctx.Err(); err != nil {
		result.Cancel(s.now())
		return result.Snapshot(), err
	}
	return snapshot, nil
}

func (s *Service) runWorker(ctx context.Context, request BatchRequest, jobs <-chan batchJob, result *BatchResult) {
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-jobs:
			if !ok {
				return
			}
			if err := ctx.Err(); err != nil {
				return
			}
			reservation := Reservation{ID: fmt.Sprintf("%s-%04d", request.BatchID, job.index+1), BatchID: request.BatchID, Address: job.address, RequestedBy: request.RequestedBy, CreatedAt: s.now()}
			err := s.repository.Save(ctx, reservation)
			if err != nil {
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil {
					return
				}
				result.Add(ItemResult{Index: job.index, Address: job.address, Status: ItemFailed, Error: err.Error()})
				continue
			}
			result.Add(ItemResult{Index: job.index, Address: job.address, Status: ItemCompleted, Reservation: &reservation})
		}
	}
}
