package delegation

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInvalidPlan       = errors.New("invalid delegation plan")
	ErrParentReserved    = errors.New("parent prefix is reserved")
	ErrInvalidTransition = errors.New("invalid delegation transition")
)

type State string

const (
	StatePlanned   State = "planned"
	StateReserved  State = "reserved"
	StateCommitted State = "committed"
	StateCanceled  State = "canceled"
)

type Request struct {
	ID           string            `json:"id"`
	ParentPrefix string            `json:"parent_prefix"`
	ChildPrefix  string            `json:"child_prefix"`
	Tenant       string            `json:"tenant"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

func (r Request) Validate() error {
	if strings.TrimSpace(r.ID) == "" || strings.TrimSpace(r.ParentPrefix) == "" || strings.TrimSpace(r.ChildPrefix) == "" || strings.TrimSpace(r.Tenant) == "" {
		return ErrInvalidPlan
	}
	return nil
}

func (r Request) Clone() Request {
	r.Metadata = cloneMetadata(r.Metadata)
	return r
}

type Plan struct {
	Request   Request   `json:"request"`
	State     State     `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func NewPlan(request Request, now time.Time) (Plan, error) {
	request = request.Clone()
	if err := request.Validate(); err != nil {
		return Plan{}, err
	}
	return Plan{Request: request, State: StatePlanned, CreatedAt: now, UpdatedAt: now}, nil
}

func (p Plan) Clone() Plan {
	p.Request = p.Request.Clone()
	return p
}

func (p *Plan) Transition(next State, now time.Time) error {
	allowed := (p.State == StatePlanned && next == StateReserved) ||
		(p.State == StateReserved && (next == StateCommitted || next == StateCanceled)) ||
		(p.State == StatePlanned && next == StateCanceled)
	if !allowed {
		return fmt.Errorf("%w: %s to %s", ErrInvalidTransition, p.State, next)
	}
	p.State = next
	p.UpdatedAt = now
	return nil
}

func cloneMetadata(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
