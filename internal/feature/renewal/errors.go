package renewal

import (
	"errors"
	"fmt"
	"time"
)

var (
	ErrLeaseNotFound   = errors.New("lease not found")
	ErrLeaseExpired    = errors.New("lease expired")
	ErrVersionConflict = errors.New("lease version conflict")
	ErrInvalidRenewal  = errors.New("invalid renewal")
)

type ErrorKind string

const (
	KindDomain     ErrorKind = "domain"
	KindRepository ErrorKind = "repository"
	KindTransport  ErrorKind = "transport"
)

type LeaseError struct {
	LeaseID string
	Kind    ErrorKind
	Op      string
	Err     error
}

func (e *LeaseError) Error() string {
	return fmt.Sprintf("renewal %s for lease %s: %v", e.Op, e.LeaseID, e.Err)
}

func (e *LeaseError) Unwrap() error {
	if e.Kind == KindRepository {
		return nil
	}
	return e.Err
}

type Lease struct {
	ID        string    `json:"id"`
	ExpiresAt time.Time `json:"expires_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Version   int64     `json:"version"`
}

func (l Lease) Renew(now, until time.Time) (Lease, error) {
	if l.ID == "" || !until.After(now) {
		return Lease{}, ErrInvalidRenewal
	}
	if !l.ExpiresAt.After(now) {
		return Lease{}, ErrLeaseExpired
	}
	l.ExpiresAt = until
	l.UpdatedAt = now
	l.Version++
	return l, nil
}

type Request struct {
	LeaseID         string    `json:"lease_id"`
	ExpectedVersion int64     `json:"expected_version"`
	Until           time.Time `json:"until"`
}
