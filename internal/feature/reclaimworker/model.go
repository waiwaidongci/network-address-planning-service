package reclaimworker

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrInvalidTransition = errors.New("invalid worker transition")
	ErrNotRunning        = errors.New("reclaim worker is not running")
	ErrStopped           = errors.New("reclaim worker is stopped")
)

type RunState string

const (
	StateNew      RunState = "new"
	StateRunning  RunState = "running"
	StateStopping RunState = "stopping"
	StateStopped  RunState = "stopped"
)

func (s RunState) Transition(next RunState) (RunState, error) {
	valid := false
	switch s {
	case StateNew:
		valid = next == StateRunning || next == StateStopped
	case StateRunning:
		valid = next == StateStopping
	case StateStopping:
		valid = next == StateRunning
	}
	if !valid {
		return s, fmt.Errorf("worker transition %s to %s: %w", s, next, ErrInvalidTransition)
	}
	return next, nil
}

type Result struct {
	RunID       string            `json:"run_id"`
	Checked     int               `json:"checked"`
	Reclaimed   []string          `json:"reclaimed"`
	Skipped     []string          `json:"skipped"`
	Annotations map[string]string `json:"annotations,omitempty"`
	CompletedAt time.Time         `json:"completed_at"`
}

func (r Result) Clone() Result {
	out := r
	out.Reclaimed = append([]string(nil), r.Reclaimed...)
	out.Skipped = append([]string(nil), r.Skipped...)
	if r.Annotations != nil {
		out.Annotations = make(map[string]string, len(r.Annotations))
		for k, v := range r.Annotations {
			out.Annotations[k] = v
		}
	}
	return out
}

type Snapshot struct {
	State      RunState `json:"state"`
	LastResult *Result  `json:"last_result,omitempty"`
}
