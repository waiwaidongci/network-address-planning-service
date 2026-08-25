package approval

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidRequest    = errors.New("invalid approval request")
	ErrInvalidTransition = errors.New("invalid approval transition")
	ErrNotFound          = errors.New("approval request not found")
	ErrVersionConflict   = errors.New("approval version conflict")
)

type State string

const (
	StateDraft     State = "draft"
	StateReview    State = "review"
	StateApproved  State = "approved"
	StateActive    State = "active"
	StateRejected  State = "rejected"
	StateCancelled State = "cancelled"
)

type Command string

const (
	CommandSubmit   Command = "submit"
	CommandApprove  Command = "approve"
	CommandReject   Command = "reject"
	CommandActivate Command = "activate"
	CommandCancel   Command = "cancel"
)

type TransitionEvent struct {
	From    State     `json:"from"`
	To      State     `json:"to"`
	Command Command   `json:"command"`
	Actor   string    `json:"actor"`
	At      time.Time `json:"at"`
	Version int64     `json:"version"`
}

type Request struct {
	ID        string            `json:"id"`
	Prefix    string            `json:"prefix"`
	Requester string            `json:"requester"`
	State     State             `json:"state"`
	Version   int64             `json:"version"`
	Metadata  map[string]string `json:"metadata,omitempty"`
	History   []TransitionEvent `json:"history,omitempty"`
	CreatedAt time.Time         `json:"created_at"`
	UpdatedAt time.Time         `json:"updated_at"`
}

func (r Request) Clone() Request {
	out := r
	if r.Metadata != nil {
		out.Metadata = make(map[string]string, len(r.Metadata))
		for k, v := range r.Metadata {
			out.Metadata[k] = v
		}
	}
	out.History = append([]TransitionEvent(nil), r.History...)
	return out
}

func (r Request) Validate() error {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.Prefix) == "" || strings.TrimSpace(r.Requester) == "" {
		return ErrInvalidRequest
	}
	if r.State == "" || r.Version < 1 || r.CreatedAt.IsZero() {
		return ErrInvalidRequest
	}
	return nil
}

func (r Request) Transition(command Command, actor string, at time.Time) (Request, error) {
	if strings.TrimSpace(actor) == "" || at.IsZero() {
		return r.Clone(), fmt.Errorf("transition approval %s: %w", r.ID, ErrInvalidRequest)
	}
	next, ok := nextState(r.State, command)
	if !ok {
		return r.Clone(), fmt.Errorf("transition approval %s from %s using %s: %w", r.ID, r.State, command, ErrInvalidTransition)
	}
	out := r.Clone()
	from := out.State
	out.State = next
	out.Version++
	out.UpdatedAt = at
	out.History = append(out.History, TransitionEvent{From: from, To: next, Command: command, Actor: actor, At: at, Version: out.Version})
	return out, nil
}

func nextState(from State, command Command) (State, bool) {
	switch from {
	case StateDraft:
		if command == CommandSubmit {
			return StateReview, true
		}
		if command == CommandActivate {
			return StateActive, true
		}
		if command == CommandCancel {
			return StateCancelled, true
		}
	case StateReview:
		if command == CommandApprove {
			return StateApproved, true
		}
		if command == CommandReject {
			return StateRejected, true
		}
		if command == CommandCancel {
			return StateCancelled, true
		}
	case StateApproved:
		if command == CommandActivate {
			return StateActive, true
		}
		if command == CommandCancel {
			return StateCancelled, true
		}
	case StateRejected:
		if command == CommandApprove {
			return StateApproved, true
		}
	}
	return "", false
}
