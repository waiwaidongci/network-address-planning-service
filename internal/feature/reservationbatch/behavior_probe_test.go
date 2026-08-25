package reservationbatch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type cancelRepository struct {
	mu     sync.Mutex
	saves  []Reservation
	cancel context.CancelFunc
}

func (r *cancelRepository) Save(_ context.Context, reservation Reservation) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.saves = append(r.saves, reservation)
	if len(r.saves) == 1 {
		r.cancel()
	}
	return nil
}

func TestBehaviorProbeReservationCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repository := &cancelRepository{cancel: cancel}
	result, err := NewService(repository, 1).Reserve(ctx, BatchRequest{BatchID: "batch", RequestedBy: "operator", Addresses: []string{"a", "b", "c"}})
	if !errors.Is(err, context.Canceled) || result.Status != BatchCanceled || result.Completed != 1 || result.Unstarted != 2 || len(repository.saves) != 1 {
		t.Fatalf("unexpected cancellation result: result=%+v saves=%d err=%v", result, len(repository.saves), err)
	}
}

func TestBehaviorProbeReservationHTTP(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	repository := &cancelRepository{cancel: cancel}
	body, _ := json.Marshal(BatchRequest{BatchID: "batch", RequestedBy: "operator", Addresses: []string{"a", "b"}})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/reservations/batch", bytes.NewReader(body)).WithContext(ctx)
	response := httptest.NewRecorder()
	NewHandler(NewService(repository, 1)).ServeHTTP(response, request)
	if response.Code != 499 || response.Header().Get("X-Batch-Status") != "canceled" {
		t.Fatalf("status=%d headers=%v body=%s", response.Code, response.Header(), response.Body.String())
	}
}
