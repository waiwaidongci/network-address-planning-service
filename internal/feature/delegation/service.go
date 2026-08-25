package delegation

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Validator interface {
	Validate(context.Context, Request) error
}

type ValidatorFunc func(context.Context, Request) error

func (f ValidatorFunc) Validate(ctx context.Context, request Request) error { return f(ctx, request) }

type Repository interface {
	Reserve(context.Context, Plan) error
	Commit(context.Context, Plan) error
	Release(context.Context, string) error
	Get(context.Context, string) (Plan, bool, error)
}

type MemoryRepository struct {
	mu           sync.RWMutex
	plans        map[string]Plan
	parentOwners map[string]string
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{plans: make(map[string]Plan), parentOwners: make(map[string]string)}
}

func (r *MemoryRepository) Reserve(ctx context.Context, plan Plan) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if owner, exists := r.parentOwners[plan.Request.ParentPrefix]; exists && owner != plan.Request.ID {
		return ErrParentReserved
	}
	r.parentOwners[plan.Request.ParentPrefix] = plan.Request.ID
	r.plans[plan.Request.ID] = plan.Clone()
	return nil
}

func (r *MemoryRepository) Commit(ctx context.Context, plan Plan) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.parentOwners[plan.Request.ParentPrefix] != plan.Request.ID {
		return ErrParentReserved
	}
	r.plans[plan.Request.ID] = plan.Clone()
	delete(r.parentOwners, plan.Request.ParentPrefix)
	return nil
}

func (r *MemoryRepository) Release(_ context.Context, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	plan, ok := r.plans[id]
	if ok {
		delete(r.parentOwners, plan.Request.ParentPrefix)
		if plan.State == StateReserved {
			plan.State = StateCanceled
			plan.UpdatedAt = time.Now()
			r.plans[id] = plan.Clone()
		}
	}
	return nil
}

func (r *MemoryRepository) Get(ctx context.Context, id string) (Plan, bool, error) {
	if err := ctx.Err(); err != nil {
		return Plan{}, false, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	plan, ok := r.plans[id]
	return plan.Clone(), ok, nil
}

type Service struct {
	repository Repository
	validator  Validator
	now        func() time.Time
}

func NewService(repository Repository, validator Validator) *Service {
	if validator == nil {
		validator = ValidatorFunc(func(context.Context, Request) error { return nil })
	}
	return &Service{repository: repository, validator: validator, now: time.Now}
}

func (s *Service) Delegate(ctx context.Context, request Request) (result Plan, err error) {
	plan, err := NewPlan(request, s.now())
	if err != nil {
		return Plan{}, err
	}
	if err = s.validator.Validate(ctx, plan.Request.Clone()); err != nil {
		return Plan{}, fmt.Errorf("validate delegation: %w", err)
	}
	if err = ctx.Err(); err != nil {
		return Plan{}, err
	}
	if err = plan.Transition(StateReserved, s.now()); err != nil {
		return Plan{}, err
	}
	if err = s.repository.Reserve(ctx, plan.Clone()); err != nil {
		return Plan{}, fmt.Errorf("reserve parent prefix: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = s.releaseReservation(context.WithoutCancel(ctx), plan.Request.ID)
		}
	}()
	if err = ctx.Err(); err != nil {
		return Plan{}, err
	}
	if err = plan.Transition(StateCommitted, s.now()); err != nil {
		return Plan{}, err
	}
	if err = s.repository.Commit(ctx, plan.Clone()); err != nil {
		return Plan{}, fmt.Errorf("commit delegation: %w", err)
	}
	committed = true
	return plan.Clone(), nil
}

func (s *Service) releaseReservation(ctx context.Context, id string) error {
	if err := s.repository.Release(ctx, id); err != nil {
		return fmt.Errorf("release reservation: %w", err)
	}
	return nil
}

func (s *Service) Get(ctx context.Context, id string) (Plan, bool, error) {
	return s.repository.Get(ctx, id)
}
