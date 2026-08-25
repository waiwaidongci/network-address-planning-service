package routingtx

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
)

var (
	ErrInvalidIntent = errors.New("invalid routing intent")
	ErrTenantBusy    = errors.New("tenant transaction already active")
	ErrWriteFailed   = errors.New("route write failed")
	ErrNotifyFailed  = errors.New("route notification failed")
)

type Route struct {
	Prefix  string `json:"prefix"`
	NextHop string `json:"next_hop"`
	Metric  int    `json:"metric"`
}

func (r Route) Validate() error {
	if _, err := netip.ParsePrefix(strings.TrimSpace(r.Prefix)); err != nil {
		return fmt.Errorf("%w: prefix", ErrInvalidIntent)
	}
	if _, err := netip.ParseAddr(strings.TrimSpace(r.NextHop)); err != nil {
		return fmt.Errorf("%w: next hop", ErrInvalidIntent)
	}
	if r.Metric < 0 {
		return fmt.Errorf("%w: metric", ErrInvalidIntent)
	}
	return nil
}

type Intent struct {
	ID       string  `json:"id"`
	Tenant   string  `json:"tenant"`
	Routes   []Route `json:"routes"`
	Revision int64   `json:"revision"`
}

func (i Intent) Clone() Intent {
	i.Routes = append([]Route(nil), i.Routes...)
	return i
}

func (i Intent) Validate() error {
	if strings.TrimSpace(i.ID) == "" || strings.TrimSpace(i.Tenant) == "" || i.Revision < 1 || len(i.Routes) == 0 {
		return ErrInvalidIntent
	}
	seen := make(map[string]struct{}, len(i.Routes))
	for _, route := range i.Routes {
		if err := route.Validate(); err != nil {
			return err
		}
		if _, duplicate := seen[route.Prefix]; duplicate {
			return fmt.Errorf("%w: duplicate prefix", ErrInvalidIntent)
		}
		seen[route.Prefix] = struct{}{}
	}
	return nil
}

type TxState string

const (
	StateOpen       TxState = "open"
	StateCommitted  TxState = "committed"
	StateRolledBack TxState = "rolled_back"
)

type Transaction struct {
	ID        string    `json:"id"`
	Tenant    string    `json:"tenant"`
	IntentID  string    `json:"intent_id"`
	State     TxState   `json:"state"`
	StartedAt time.Time `json:"started_at"`
	EndedAt   time.Time `json:"ended_at,omitempty"`
}

func (t *Transaction) Commit(now time.Time) error {
	if t.State != StateOpen {
		return fmt.Errorf("transaction %s is %s", t.ID, t.State)
	}
	t.State = StateCommitted
	t.EndedAt = now
	return nil
}

func (t *Transaction) Rollback(now time.Time) error {
	if t.State == StateCommitted {
		return fmt.Errorf("committed transaction cannot roll back")
	}
	if t.State == StateRolledBack {
		return nil
	}
	t.State = StateRolledBack
	t.EndedAt = now
	return nil
}

type Result struct {
	Transaction Transaction `json:"transaction"`
	Routes      []Route     `json:"routes"`
}
