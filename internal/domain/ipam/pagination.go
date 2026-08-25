package ipam

import (
	"net"
	"sort"
	"strings"
	"time"
)

type LeaseFilter struct {
	PrefixID      string
	ClientID      string
	Site          string
	Status        LeaseStatus
	ExpiresBefore time.Time
}

func FilterLeases(items []Lease, filter LeaseFilter) []Lease {
	var out []Lease
	for _, l := range items {
		if filter.PrefixID != "" && l.PrefixID != filter.PrefixID {
			continue
		}
		if filter.ClientID != "" && !strings.EqualFold(l.ClientID, filter.ClientID) {
			continue
		}
		if filter.Site != "" && !strings.EqualFold(l.Site, filter.Site) {
			continue
		}
		if filter.Status != "" && l.Status != filter.Status {
			continue
		}
		if !filter.ExpiresBefore.IsZero() && !l.ExpiresAt.Before(filter.ExpiresBefore) {
			continue
		}
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return CompareIP(net.ParseIP(out[i].Address), net.ParseIP(out[j].Address)) < 0 })
	return out
}
func PageLeases(items []Lease, offset, limit int) ([]Lease, int) {
	total := len(items)
	if offset < 0 {
		offset = 0
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	if offset >= total {
		return []Lease{}, total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return append([]Lease(nil), items[offset:end]...), total
}
func LeaseByAddress(items []Lease, address string) (Lease, bool) {
	ip := net.ParseIP(address)
	if ip == nil {
		return Lease{}, false
	}
	for _, l := range items {
		if net.ParseIP(l.Address).Equal(ip) {
			return l, true
		}
	}
	return Lease{}, false
}
func PrefixesForSpace(items []Prefix, space string) []Prefix {
	var out []Prefix
	for _, p := range items {
		if p.SpaceID == space {
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CIDR < out[j].CIDR })
	return out
}
