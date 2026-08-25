package ipam

import (
	"fmt"
	"math/big"
	"net"
	"sort"
	"strings"
	"time"
)

type AllocationStrategy string

const (
	FirstAvailable AllocationStrategy = "first_available"
	LastAvailable  AllocationStrategy = "last_available"
	StableHash     AllocationStrategy = "stable_hash"
)

type AllocationRequest struct {
	Prefix       Prefix
	ClientID     string
	Site         string
	Duration     time.Duration
	Strategy     AllocationStrategy
	RequestedIP  string
	Reservations []Reservation
	Leases       []Lease
	Now          time.Time
}
type AllocationDecision struct {
	Address  string
	Strategy AllocationStrategy
	Examined int
	Reason   string
}

func SelectAddress(req AllocationRequest) (AllocationDecision, error) {
	network, err := ParseNetwork(req.Prefix.CIDR)
	if err != nil {
		return AllocationDecision{}, err
	}
	if req.ClientID == "" {
		return AllocationDecision{}, fmt.Errorf("client id required")
	}
	if req.Now.IsZero() {
		req.Now = time.Now()
	}
	blocked := blockedAddresses(req.Leases, req.Reservations, req.Now)
	if req.RequestedIP != "" {
		ip := net.ParseIP(req.RequestedIP)
		if ip == nil || !network.Contains(ip) {
			return AllocationDecision{}, fmt.Errorf("requested address outside prefix")
		}
		if blocked[ip.String()] {
			return AllocationDecision{}, fmt.Errorf("requested address unavailable")
		}
		return AllocationDecision{Address: ip.String(), Strategy: req.Strategy, Examined: 1, Reason: "requested address available"}, nil
	}
	strategy := req.Strategy
	if strategy == "" {
		strategy = FirstAvailable
	}
	first, last := network.UsableFirst(), network.UsableLast()
	size := new(big.Int).Sub(ipToInt(last, network.Bits), ipToInt(first, network.Bits))
	size.Add(size, big.NewInt(1))
	if size.Cmp(big.NewInt(1_000_000)) > 0 {
		size = big.NewInt(1_000_000)
	}
	count := size.Int64()
	start, step := int64(0), int64(1)
	if strategy == LastAvailable {
		start = count - 1
		step = -1
	} else if strategy == StableHash {
		start = int64(hashString(req.ClientID) % uint64(count))
	}
	for checked := int64(0); checked < count; checked++ {
		offset := (start + checked*step) % count
		if offset < 0 {
			offset += count
		}
		ip := AddIP(first, offset)
		if !blocked[ip.String()] {
			return AllocationDecision{Address: ip.String(), Strategy: strategy, Examined: int(checked + 1), Reason: "first unblocked candidate"}, nil
		}
	}
	return AllocationDecision{}, fmt.Errorf("no free addresses")
}
func blockedAddresses(leases []Lease, reservations []Reservation, now time.Time) map[string]bool {
	out := map[string]bool{}
	for _, l := range leases {
		if l.Status == LeaseActive && l.ExpiresAt.After(now) {
			out[net.ParseIP(l.Address).String()] = true
		}
	}
	for _, r := range reservations {
		if !r.Active {
			continue
		}
		if r.ExpiresAt != nil && r.ExpiresAt.Before(now) {
			continue
		}
		ip := net.ParseIP(r.Address)
		if ip != nil {
			out[ip.String()] = true
		}
	}
	return out
}
func hashString(s string) uint64 {
	var h uint64 = 1469598103934665603
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}
func ValidateReservation(r Reservation, p Prefix) error {
	if r.ID == "" || r.PrefixID == "" || r.Address == "" {
		return fmt.Errorf("reservation identity required")
	}
	if r.PrefixID != p.ID {
		return fmt.Errorf("reservation prefix mismatch")
	}
	if !Contains(p.CIDR, r.Address) {
		return fmt.Errorf("reserved address outside prefix")
	}
	if strings.TrimSpace(r.Reason) == "" {
		return fmt.Errorf("reservation reason required")
	}
	if r.CreatedAt != nil && r.ExpiresAt != nil && r.ExpiresAt.Before(*r.CreatedAt) {
		return fmt.Errorf("reservation expiry precedes creation")
	}
	return nil
}
func ActiveReservations(items []Reservation, now time.Time) []Reservation {
	var out []Reservation
	for _, r := range items {
		if r.Active && (r.ExpiresAt == nil || r.ExpiresAt.After(now)) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return CompareIP(net.ParseIP(out[i].Address), net.ParseIP(out[j].Address)) < 0 })
	return out
}
func LeaseForClient(items []Lease, prefix, client string, now time.Time) (Lease, bool) {
	for _, l := range items {
		if l.PrefixID == prefix && l.ClientID == client && l.Status == LeaseActive && l.ExpiresAt.After(now) {
			return l, true
		}
	}
	return Lease{}, false
}
func ValidateLeaseTransition(from, to LeaseStatus) bool {
	switch from {
	case LeaseActive:
		return to == LeaseReleased || to == LeaseExpired
	case LeaseReleased:
		return false
	case LeaseExpired:
		return false
	}
	return false
}
func LeaseRemaining(l Lease, now time.Time) time.Duration {
	if l.Status != LeaseActive || !l.ExpiresAt.After(now) {
		return 0
	}
	return l.ExpiresAt.Sub(now)
}
func SortLeases(items []Lease) []Lease {
	out := append([]Lease(nil), items...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].PrefixID != out[j].PrefixID {
			return out[i].PrefixID < out[j].PrefixID
		}
		return CompareIP(net.ParseIP(out[i].Address), net.ParseIP(out[j].Address)) < 0
	})
	return out
}
