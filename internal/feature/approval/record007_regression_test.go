package approval

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func createApproval(t *testing.T, service *Service, id string) Request {
	t.Helper()
	request, err := service.Create(context.Background(), Request{ID: id, Prefix: "10.50.0.0/24", Requester: "operator-a"})
	if err != nil {
		t.Fatal(err)
	}
	return request
}

func TestRejectedApprovalCannotBecomeActive(t *testing.T) {
	service := NewService(NewMemoryRepository())
	createApproval(t, service, "approval-rejected")
	if _, err := service.Apply(context.Background(), "approval-rejected", CommandSubmit, "reviewer-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Apply(context.Background(), "approval-rejected", CommandReject, "reviewer-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Apply(context.Background(), "approval-rejected", CommandApprove, "reviewer-b"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("rejected request accepted approval: %v", err)
	}
	stored, err := service.Get(context.Background(), "approval-rejected")
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != StateRejected {
		t.Fatalf("rejected terminal state changed to %s", stored.State)
	}
}

func TestDraftCannotSkipReview(t *testing.T) {
	service := NewService(NewMemoryRepository())
	createApproval(t, service, "approval-draft")
	if _, err := service.Apply(context.Background(), "approval-draft", CommandActivate, "operator-a"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("draft request skipped review: %v", err)
	}
	stored, err := service.Get(context.Background(), "approval-draft")
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != StateDraft || stored.Version != 1 {
		t.Fatalf("draft changed after invalid activation: %+v", stored)
	}
}

func TestInvalidTransitionDoesNotPersist(t *testing.T) {
	service := NewService(NewMemoryRepository())
	before := createApproval(t, service, "approval-invalid")
	if _, err := service.Apply(context.Background(), before.ID, CommandReject, "reviewer-a"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("expected invalid transition, got %v", err)
	}
	after, err := service.Get(context.Background(), before.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != before.State || after.Version != before.Version || len(after.History) != 0 {
		t.Fatalf("failed transition was persisted: before=%+v after=%+v", before, after)
	}
}

func TestApprovalHTTPReturnsStoredState(t *testing.T) {
	repository := NewMemoryRepository()
	handler := NewHandler(NewService(repository))
	createBody := bytes.NewBufferString(`{"id":"approval-http","prefix":"10.51.0.0/24","requester":"operator-a"}`)
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, httptest.NewRequest(http.MethodPost, "/api/v1/prefix-approvals", createBody))
	if created.Code != http.StatusCreated {
		t.Fatalf("create failed: %d %s", created.Code, created.Body.String())
	}
	commandBody := bytes.NewBufferString(`{"command":"submit","actor":"operator-a"}`)
	transitioned := httptest.NewRecorder()
	handler.ServeHTTP(transitioned, httptest.NewRequest(http.MethodPost, "/api/v1/prefix-approvals/approval-http/commands", commandBody))
	if transitioned.Code != http.StatusOK {
		t.Fatalf("transition failed: %d %s", transitioned.Code, transitioned.Body.String())
	}
	var response Request
	if err := json.Unmarshal(transitioned.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	loaded := httptest.NewRecorder()
	handler.ServeHTTP(loaded, httptest.NewRequest(http.MethodGet, "/api/v1/prefix-approvals/approval-http", nil))
	var stored Request
	if err := json.Unmarshal(loaded.Body.Bytes(), &stored); err != nil {
		t.Fatal(err)
	}
	if response.State != StateReview || stored.State != StateReview || response.Version != stored.Version {
		t.Fatalf("response and stored state diverged: response=%+v stored=%+v", response, stored)
	}
}
