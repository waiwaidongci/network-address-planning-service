package reclaimworker

import (
	"context"
	"fmt"
	"sync"
	"time"
)

type Reclaimer interface {
	Reclaim(context.Context) (Result, error)
}

type ReclaimFunc func(context.Context) (Result, error)

func (f ReclaimFunc) Reclaim(ctx context.Context) (Result, error) { return f(ctx) }

type triggerRequest struct {
	ctx   context.Context
	reply chan triggerResult
}

type triggerResult struct {
	result Result
	err    error
}

type Worker struct {
	mu        sync.Mutex
	reclaimer Reclaimer
	interval  time.Duration
	state     RunState
	ctx       context.Context
	cancel    context.CancelFunc
	triggers  chan triggerRequest
	done      chan struct{}
	last      *Result
}

func NewWorker(reclaimer Reclaimer, interval time.Duration) *Worker {
	return &Worker{reclaimer: reclaimer, interval: interval, state: StateNew}
}

func (w *Worker) Start(parent context.Context) error {
	if parent == nil {
		parent = context.Background()
	}
	w.mu.Lock()
	switch w.state {
	case StateRunning:
		w.mu.Unlock()
		return nil
	case StateStopping, StateStopped:
		w.mu.Unlock()
		return ErrStopped
	}
	if w.reclaimer == nil {
		w.mu.Unlock()
		return fmt.Errorf("start reclaim worker: missing reclaimer")
	}
	state, err := w.state.Transition(StateRunning)
	if err != nil {
		w.mu.Unlock()
		return err
	}
	w.state = state
	w.ctx, w.cancel = context.WithCancel(parent)
	w.triggers = make(chan triggerRequest)
	w.done = make(chan struct{})
	ctx, triggers, done := w.ctx, w.triggers, w.done
	w.mu.Unlock()
	go w.loop(ctx, triggers, done)
	return nil
}

func (w *Worker) Trigger(ctx context.Context) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	w.mu.Lock()
	state, workerCtx, triggers := w.state, w.ctx, w.triggers
	w.mu.Unlock()
	if state != StateRunning {
		if state == StateStopping || state == StateStopped {
			return Result{}, ErrStopped
		}
		return Result{}, ErrNotRunning
	}
	request := triggerRequest{ctx: ctx, reply: make(chan triggerResult, 1)}
	select {
	case triggers <- request:
	case <-ctx.Done():
		return Result{}, fmt.Errorf("trigger reclaim: %w", ctx.Err())
	case <-workerCtx.Done():
		return Result{}, ErrStopped
	}
	select {
	case response := <-request.reply:
		return response.result.Clone(), response.err
	case <-ctx.Done():
		return Result{}, fmt.Errorf("wait for reclaim: %w", ctx.Err())
	case <-workerCtx.Done():
		return Result{}, ErrStopped
	}
}

func (w *Worker) Stop(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	w.mu.Lock()
	switch w.state {
	case StateNew:
		w.state, _ = w.state.Transition(StateStopped)
		w.mu.Unlock()
		return nil
	case StateStopped:
		w.mu.Unlock()
		return nil
	case StateRunning:
		w.state, _ = w.state.Transition(StateStopping)
		w.cancel()
	}
	done := w.done
	w.mu.Unlock()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("stop reclaim worker: %w", ctx.Err())
	}
}

func (w *Worker) Snapshot() Snapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := Snapshot{State: w.state}
	if w.last != nil {
		copy := w.last.Clone()
		out.LastResult = &copy
	}
	return out
}

func (w *Worker) loop(ctx context.Context, triggers <-chan triggerRequest, done chan struct{}) {
	defer func() {
		w.mu.Lock()
		if w.state == StateRunning {
			w.state, _ = w.state.Transition(StateStopping)
		}
		if w.state == StateStopping {
			w.state, _ = w.state.Transition(StateStopped)
		}
		w.mu.Unlock()
		close(done)
	}()
	var ticker *time.Ticker
	var ticks <-chan time.Time
	if w.interval > 0 {
		ticker = time.NewTicker(w.interval)
		ticks = ticker.C
		defer ticker.Stop()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-triggers:
			w.execute(ctx, request)
		case <-ticks:
			w.execute(ctx, triggerRequest{ctx: ctx, reply: make(chan triggerResult, 1)})
		}
	}
}

func (w *Worker) execute(workerCtx context.Context, request triggerRequest) {
	runCtx, cancel := context.WithCancel(request.ctx)
	stop := context.AfterFunc(workerCtx, cancel)
	result, err := w.reclaimer.Reclaim(runCtx)
	runErr := runCtx.Err()
	stop()
	cancel()
	if err == nil {
		if runErr != nil {
			err = runErr
		}
	}
	if err == nil {
		w.mu.Lock()
		if workerCtx.Err() == nil && request.ctx.Err() == nil && w.state == StateRunning {
			copy := result.Clone()
			w.last = &copy
		} else {
			err = context.Canceled
		}
		w.mu.Unlock()
	}
	request.reply <- triggerResult{result: result.Clone(), err: err}
}
