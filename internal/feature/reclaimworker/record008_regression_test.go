package reclaimworker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"
)

type blockedReclaim struct {
	started chan struct{}
	release chan struct{}
}

func newBlockedReclaim() *blockedReclaim {
	return &blockedReclaim{started: make(chan struct{}), release: make(chan struct{})}
}

func (r *blockedReclaim) Reclaim(context.Context) (Result, error) {
	select {
	case <-r.started:
	default:
		close(r.started)
	}
	<-r.release
	return Result{RunID: "run-blocked", Checked: 1, Reclaimed: []string{"10.60.0.1"}, CompletedAt: time.Now()}, nil
}

func waitForWorkerState(t *testing.T, worker *Worker, state RunState) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if worker.Snapshot().State == state {
			return
		}
		runtime.Gosched()
	}
	t.Fatalf("worker did not reach state %s; snapshot=%+v", state, worker.Snapshot())
}

func TestConcurrentStopIsIdempotent(t *testing.T) {
	reclaimer := newBlockedReclaim()
	worker := NewWorker(reclaimer, 0)
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	go worker.Trigger(context.Background())
	<-reclaimer.started
	firstDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		firstDone <- worker.Stop(ctx)
	}()
	waitForWorkerState(t, worker, StateStopping)
	secondDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		secondDone <- worker.Stop(ctx)
	}()
	select {
	case err := <-secondDone:
		t.Fatalf("second Stop returned before shutdown completed: %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	close(reclaimer.release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
}

func TestCanceledWorkerDoesNotPublishResult(t *testing.T) {
	reclaimer := newBlockedReclaim()
	worker := NewWorker(reclaimer, 0)
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	triggerDone := make(chan error, 1)
	go func() { _, err := worker.Trigger(context.Background()); triggerDone <- err }()
	<-reclaimer.started
	stopDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		stopDone <- worker.Stop(ctx)
	}()
	waitForWorkerState(t, worker, StateStopping)
	close(reclaimer.release)
	if err := <-stopDone; err != nil {
		t.Fatal(err)
	}
	<-triggerDone
	if snapshot := worker.Snapshot(); snapshot.LastResult != nil {
		t.Fatalf("canceled run was published: %+v", snapshot.LastResult)
	}
}

func TestTriggerDoesNotLeakAfterShutdown(t *testing.T) {
	reclaimer := newBlockedReclaim()
	worker := NewWorker(reclaimer, 0)
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	triggerDone := make(chan struct{})
	go func() {
		defer close(triggerDone)
		_, _ = worker.Trigger(context.Background())
	}()
	<-reclaimer.started
	stopDone := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		stopDone <- worker.Stop(ctx)
	}()
	waitForWorkerState(t, worker, StateStopping)
	close(reclaimer.release)
	select {
	case err := <-stopDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("Stop leaked while an in-flight trigger was leaving")
	}
	select {
	case <-triggerDone:
	case <-time.After(time.Second):
		t.Fatal("Trigger did not return after shutdown")
	}
}

func TestReclaimHTTPReportsStoppedState(t *testing.T) {
	worker := NewWorker(ReclaimFunc(func(context.Context) (Result, error) { return Result{}, nil }), 0)
	if err := worker.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	NewHandler(worker).ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/reclaim-worker/stop", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("unexpected stop status %d: %s", recorder.Code, recorder.Body.String())
	}
	var snapshot Snapshot
	if err := json.Unmarshal(recorder.Body.Bytes(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.State != StateStopped || worker.Snapshot().State != StateStopped {
		t.Fatalf("HTTP or worker state is not stopped: response=%+v worker=%+v", snapshot, worker.Snapshot())
	}
}
