package delegation

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type gateValidator struct {
	entered chan struct{}
	release chan struct{}
}

func (v *gateValidator) Validate(ctx context.Context, _ Request) error {
	close(v.entered)
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-v.release:
		return nil
	}
}

func request(id string) Request {
	return Request{ID: id, ParentPrefix: "10.20.0.0/16", ChildPrefix: "10.20.1.0/24", Tenant: "edge"}
}

func TestCanceledDelegationDoesNotCommit(t *testing.T) {
	repository := NewMemoryRepository()
	ctx, cancel := context.WithCancel(context.Background())
	validator := ValidatorFunc(func(context.Context, Request) error {
		cancel()
		return nil
	})
	service := NewService(repository, validator)
	if _, err := service.Delegate(ctx, request("cancel-commit")); !errors.Is(err, context.Canceled) {
		t.Fatalf("delegate error = %v", err)
	}
	if plan, ok, _ := repository.Get(context.Background(), "cancel-commit"); ok && plan.State == StateCommitted {
		t.Fatalf("canceled delegation committed: %+v", plan)
	}
}

type cancelOnReserveRepository struct {
	*MemoryRepository
	cancel context.CancelFunc
}

func (r *cancelOnReserveRepository) Reserve(ctx context.Context, plan Plan) error {
	if err := r.MemoryRepository.Reserve(ctx, plan); err != nil {
		return err
	}
	r.cancel()
	return nil
}

func TestCanceledDelegationReleasesReservation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repository := &cancelOnReserveRepository{MemoryRepository: NewMemoryRepository(), cancel: cancel}
	_, err := NewService(repository, nil).Delegate(ctx, request("release-me"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("delegate error = %v", err)
	}
	plan, ok, _ := repository.Get(context.Background(), "release-me")
	if !ok || plan.State != StateCanceled {
		t.Fatalf("released plan = %+v, ok=%v", plan, ok)
	}
}

func TestCompetingDelegationProceedsAfterCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repository := &cancelOnReserveRepository{MemoryRepository: NewMemoryRepository(), cancel: cancel}
	if _, err := NewService(repository, nil).Delegate(ctx, request("first")); !errors.Is(err, context.Canceled) {
		t.Fatalf("first delegation should be canceled, got %v", err)
	}
	second := request("second")
	second.ChildPrefix = "10.20.2.0/24"
	plan, err := NewService(repository.MemoryRepository, nil).Delegate(context.Background(), second)
	if err != nil || plan.State != StateCommitted {
		t.Fatalf("second delegation = %+v, err=%v", plan, err)
	}
}

func TestDelegationHTTPReturnsContextError(t *testing.T) {
	validator := &gateValidator{entered: make(chan struct{}), release: make(chan struct{})}
	handler := NewHandler(NewService(NewMemoryRepository(), validator))
	ctx, cancel := context.WithCancel(context.Background())
	recorder := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/delegations", bytes.NewBufferString(`{"id":"http-cancel","parent_prefix":"10.30.0.0/16","child_prefix":"10.30.1.0/24","tenant":"edge"}`)).WithContext(ctx))
		close(done)
	}()
	<-validator.entered
	cancel()
	<-done
	if recorder.Code != 499 {
		t.Fatalf("status = %d, body=%s", recorder.Code, recorder.Body.String())
	}
}
