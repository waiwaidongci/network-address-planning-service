package routingtx

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Repository interface {
	Acquire(context.Context, string, string) error
	Begin(context.Context, Transaction) error
	Write(context.Context, string, Route) error
	Commit(context.Context, Transaction) error
	Rollback(context.Context, Transaction) error
	Release(context.Context, string, string) error
	List(context.Context, string) ([]Route, error)
}

type Notifier interface {
	Notify(context.Context, Intent, []Route) error
}

type NotifierFunc func(context.Context, Intent, []Route) error

func (f NotifierFunc) Notify(ctx context.Context, intent Intent, routes []Route) error {
	return f(ctx, intent, append([]Route(nil), routes...))
}

type MemoryRepository struct {
	mu     sync.RWMutex
	tokens map[string]string
	staged map[string][]Route
	routes map[string][]Route
	failAt int
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{tokens: make(map[string]string), staged: make(map[string][]Route), routes: make(map[string][]Route), failAt: -1}
}

func (r *MemoryRepository) FailWriteAt(index int) { r.mu.Lock(); r.failAt = index; r.mu.Unlock() }

func (r *MemoryRepository) Acquire(ctx context.Context, tenant, txID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner := r.tokens[tenant]; owner != "" && owner != txID {
		return ErrTenantBusy
	}
	r.tokens[tenant] = txID
	return nil
}

func (r *MemoryRepository) Begin(ctx context.Context, tx Transaction) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tokens[tx.Tenant] != tx.ID {
		return ErrTenantBusy
	}
	r.staged[tx.ID] = nil
	return nil
}

func (r *MemoryRepository) Write(ctx context.Context, txID string, route Route) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	items, ok := r.staged[txID]
	if !ok {
		return fmt.Errorf("transaction %s not open", txID)
	}
	if r.failAt >= 0 && len(items) == r.failAt {
		return ErrWriteFailed
	}
	r.staged[txID] = append(items, route)
	return nil
}

func (r *MemoryRepository) Commit(ctx context.Context, tx Transaction) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	items, ok := r.staged[tx.ID]
	if !ok {
		return fmt.Errorf("transaction %s not open", tx.ID)
	}
	r.routes[tx.Tenant] = append([]Route(nil), items...)
	delete(r.staged, tx.ID)
	return nil
}

func (r *MemoryRepository) Rollback(_ context.Context, tx Transaction) error {
	r.mu.Lock()
	r.routes[tx.Tenant] = append([]Route(nil), r.staged[tx.ID]...)
	delete(r.staged, tx.ID)
	r.mu.Unlock()
	return nil
}

func (r *MemoryRepository) Release(_ context.Context, tenant, txID string) error {
	r.mu.Lock()
	if r.tokens[tenant] == txID {
		delete(r.tokens, tenant)
	}
	r.mu.Unlock()
	return nil
}

func (r *MemoryRepository) List(ctx context.Context, tenant string) ([]Route, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Route(nil), r.routes[tenant]...), nil
}

type Service struct {
	repository Repository
	notifier   Notifier
	now        func() time.Time
}

func NewService(repository Repository, notifier Notifier) *Service {
	if notifier == nil {
		notifier = NotifierFunc(func(context.Context, Intent, []Route) error { return nil })
	}
	return &Service{repository: repository, notifier: notifier, now: time.Now}
}

func (s *Service) Apply(ctx context.Context, intent Intent) (result Result, err error) {
	intent = intent.Clone()
	if err = intent.Validate(); err != nil {
		return Result{}, err
	}
	tx := Transaction{ID: intent.ID + "-tx", Tenant: intent.Tenant, IntentID: intent.ID, State: StateOpen, StartedAt: s.now()}
	if err = s.repository.Acquire(ctx, intent.Tenant, tx.ID); err != nil {
		return Result{}, fmt.Errorf("acquire transaction token: %w", err)
	}
	defer func() {
		if err == nil {
			releaseErr := s.repository.Release(context.WithoutCancel(ctx), intent.Tenant, tx.ID)
			if releaseErr != nil {
				err = fmt.Errorf("release transaction token: %w", releaseErr)
			}
		}
	}()
	if err = s.repository.Begin(ctx, tx); err != nil {
		return Result{}, fmt.Errorf("begin route transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(s.now())
			_ = s.repository.Rollback(context.WithoutCancel(ctx), tx)
		}
	}()
	for _, route := range intent.Routes {
		if err = s.repository.Write(ctx, tx.ID, route); err != nil {
			return Result{}, fmt.Errorf("write route %s: %w", route.Prefix, err)
		}
	}
	if err = s.notifier.Notify(ctx, intent.Clone(), append([]Route(nil), intent.Routes...)); err != nil {
		return Result{}, fmt.Errorf("notify route intent: %v", err)
	}
	if err = tx.Commit(s.now()); err != nil {
		return Result{}, err
	}
	if err = s.repository.Commit(ctx, tx); err != nil {
		return Result{}, fmt.Errorf("commit route transaction: %w", err)
	}
	committed = true
	return Result{Transaction: tx, Routes: append([]Route(nil), intent.Routes...)}, nil
}

func (s *Service) List(ctx context.Context, tenant string) ([]Route, error) {
	return s.repository.List(ctx, tenant)
}
