package ipam

import (
	"net"
	"sort"
	"time"
)

type InventoryStatistics struct {
	Spaces         int            `json:"spaces"`
	Prefixes       int            `json:"prefixes"`
	ActiveLeases   int            `json:"active_leases"`
	ExpiredLeases  int            `json:"expired_leases"`
	ReleasedLeases int            `json:"released_leases"`
	IPv4Prefixes   int            `json:"ipv4_prefixes"`
	IPv6Prefixes   int            `json:"ipv6_prefixes"`
	BySite         map[string]int `json:"by_site"`
}

func CalculateInventoryStatistics(spaces []AddressSpace, prefixes []Prefix, leases []Lease, now time.Time) InventoryStatistics {
	out := InventoryStatistics{Spaces: len(spaces), Prefixes: len(prefixes), BySite: map[string]int{}}
	spaceSite := map[string]string{}
	for _, s := range spaces {
		spaceSite[s.ID] = s.Site
	}
	for _, p := range prefixes {
		out.BySite[spaceSite[p.SpaceID]]++
		if n, e := ParseNetwork(p.CIDR); e == nil && n.Family() == IPv4 {
			out.IPv4Prefixes++
		} else if e == nil {
			out.IPv6Prefixes++
		}
	}
	for _, l := range leases {
		switch {
		case l.Status == LeaseReleased:
			out.ReleasedLeases++
		case l.Status == LeaseExpired || !l.ExpiresAt.After(now):
			out.ExpiredLeases++
		case l.Status == LeaseActive:
			out.ActiveLeases++
		}
	}
	return out
}

type Fragmentation struct {
	SpaceID        string  `json:"space_id"`
	PrefixCount    int     `json:"prefix_count"`
	MergeablePairs int     `json:"mergeable_pairs"`
	Depth          int     `json:"depth"`
	Score          float64 `json:"score"`
}

func CalculateFragmentation(space string, prefixes []Prefix) Fragmentation {
	var items []Prefix
	for _, p := range prefixes {
		if p.SpaceID == space {
			items = append(items, p)
		}
	}
	result := Fragmentation{SpaceID: space, PrefixCount: len(items)}
	byID := map[string]Prefix{}
	for _, p := range items {
		byID[p.ID] = p
	}
	for _, p := range items {
		depth := 0
		current := p
		seen := map[string]bool{}
		for current.ParentID != "" && !seen[current.ParentID] {
			seen[current.ParentID] = true
			parent, ok := byID[current.ParentID]
			if !ok {
				break
			}
			depth++
			current = parent
		}
		if depth > result.Depth {
			result.Depth = depth
		}
	}
	for i := range items {
		for j := i + 1; j < len(items); j++ {
			if _, ok := CanMerge(items[i].CIDR, items[j].CIDR); ok {
				result.MergeablePairs++
			}
		}
	}
	if result.PrefixCount > 0 {
		result.Score = float64(result.MergeablePairs+result.Depth) / float64(result.PrefixCount)
	}
	return result
}

type AddressObservation struct {
	Address    string    `json:"address"`
	PrefixID   string    `json:"prefix_id"`
	Source     string    `json:"source"`
	ObservedAt time.Time `json:"observed_at"`
	ClientID   string    `json:"client_id"`
}
type ObservationConflict struct {
	Address        string    `json:"address"`
	LeaseID        string    `json:"lease_id"`
	ExpectedClient string    `json:"expected_client"`
	ObservedClient string    `json:"observed_client"`
	ObservedAt     time.Time `json:"observed_at"`
}

func CompareObservations(observations []AddressObservation, leases []Lease, now time.Time) []ObservationConflict {
	active := map[string]Lease{}
	for _, l := range leases {
		if l.Status == LeaseActive && l.ExpiresAt.After(now) {
			active[net.ParseIP(l.Address).String()] = l
		}
	}
	var out []ObservationConflict
	for _, o := range observations {
		key := net.ParseIP(o.Address).String()
		if lease, ok := active[key]; ok && o.ClientID != "" && lease.ClientID != o.ClientID {
			out = append(out, ObservationConflict{Address: key, LeaseID: lease.ID, ExpectedClient: lease.ClientID, ObservedClient: o.ClientID, ObservedAt: o.ObservedAt})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ObservedAt.Before(out[j].ObservedAt) })
	return out
}

type LeaseForecast struct {
	At                time.Time `json:"at"`
	Active            int       `json:"active"`
	Expiring          int       `json:"expiring"`
	AvailableEstimate int       `json:"available_estimate"`
}

func ForecastLeases(leases []Lease, capacity int, now time.Time, horizon time.Duration) LeaseForecast {
	out := LeaseForecast{At: now.Add(horizon)}
	for _, l := range leases {
		if l.Status != LeaseActive || !l.ExpiresAt.After(now) {
			continue
		}
		out.Active++
		if !l.ExpiresAt.After(out.At) {
			out.Expiring++
		}
	}
	out.AvailableEstimate = capacity - (out.Active - out.Expiring)
	if out.AvailableEstimate < 0 {
		out.AvailableEstimate = 0
	}
	return out
}
