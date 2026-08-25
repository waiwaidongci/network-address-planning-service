package ipam

import (
	"fmt"
	"math/big"
	"net"
	"sort"
	"time"
)

type Utilization struct {
	PrefixID  string  `json:"prefix_id"`
	CIDR      string  `json:"cidr"`
	Capacity  string  `json:"capacity"`
	Allocated int     `json:"allocated"`
	Reserved  int     `json:"reserved"`
	Available string  `json:"available"`
	Percent   float64 `json:"percent"`
}

func CalculateUtilization(p Prefix, leases []Lease, reservations []Reservation, now time.Time) (Utilization, error) {
	n, e := ParseNetwork(p.CIDR)
	if e != nil {
		return Utilization{}, e
	}
	capacity := n.Size()
	if n.Bits == 32 && n.Prefix <= 30 {
		capacity.Sub(capacity, big.NewInt(2))
	}
	allocated := 0
	for _, l := range leases {
		if l.PrefixID == p.ID && l.Status == LeaseActive && l.ExpiresAt.After(now) {
			allocated++
		}
	}
	reserved := 0
	for _, r := range reservations {
		if r.PrefixID == p.ID && r.Active && (r.ExpiresAt == nil || r.ExpiresAt.After(now)) {
			reserved++
		}
	}
	used := big.NewInt(int64(allocated + reserved))
	available := new(big.Int).Sub(new(big.Int).Set(capacity), used)
	if available.Sign() < 0 {
		available.SetInt64(0)
	}
	percent := 0.0
	if capacity.IsInt64() && capacity.Int64() > 0 {
		percent = float64(allocated+reserved) / float64(capacity.Int64()) * 100
	}
	return Utilization{PrefixID: p.ID, CIDR: p.CIDR, Capacity: capacity.String(), Allocated: allocated, Reserved: reserved, Available: available.String(), Percent: percent}, nil
}

type Overlap struct {
	LeftID    string `json:"left_id"`
	RightID   string `json:"right_id"`
	LeftCIDR  string `json:"left_cidr"`
	RightCIDR string `json:"right_cidr"`
	SpaceID   string `json:"space_id"`
}

func FindOverlaps(prefixes []Prefix) []Overlap {
	var out []Overlap
	for i := range prefixes {
		for j := i + 1; j < len(prefixes); j++ {
			if prefixes[i].SpaceID == prefixes[j].SpaceID && Overlaps(prefixes[i].CIDR, prefixes[j].CIDR) {
				out = append(out, Overlap{LeftID: prefixes[i].ID, RightID: prefixes[j].ID, LeftCIDR: prefixes[i].CIDR, RightCIDR: prefixes[j].CIDR, SpaceID: prefixes[i].SpaceID})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SpaceID != out[j].SpaceID {
			return out[i].SpaceID < out[j].SpaceID
		}
		return out[i].LeftCIDR < out[j].LeftCIDR
	})
	return out
}
func ValidateHierarchy(prefixes []Prefix) []error {
	byID := map[string]Prefix{}
	for _, p := range prefixes {
		byID[p.ID] = p
	}
	var errs []error
	for _, p := range prefixes {
		if p.ParentID == "" {
			continue
		}
		parent, ok := byID[p.ParentID]
		if !ok {
			errs = append(errs, fmt.Errorf("prefix %s parent missing", p.ID))
			continue
		}
		_, n, e := net.ParseCIDR(parent.CIDR)
		if e != nil || !n.Contains(net.ParseIP(stringsBeforeSlash(p.CIDR))) {
			errs = append(errs, fmt.Errorf("prefix %s outside parent", p.ID))
		}
		if parent.SpaceID != p.SpaceID {
			errs = append(errs, fmt.Errorf("prefix %s parent in another space", p.ID))
		}
	}
	return errs
}
func stringsBeforeSlash(s string) string {
	for i, c := range s {
		if c == '/' {
			return s[:i]
		}
	}
	return s
}

type CapacityPlan struct {
	Required     int64  `json:"required"`
	PrefixLength int    `json:"prefix_length"`
	Capacity     string `json:"capacity"`
	Waste        string `json:"waste"`
	Family       Family `json:"family"`
}

func PlanCapacity(required int64, family Family) (CapacityPlan, error) {
	if required < 1 {
		return CapacityPlan{}, fmt.Errorf("required capacity must be positive")
	}
	bits := 32
	if family == IPv6 {
		bits = 128
	}
	extra := int64(0)
	if family == IPv4 {
		extra = 2
	}
	need := big.NewInt(required + extra)
	hostBits := 0
	capacity := big.NewInt(1)
	for capacity.Cmp(need) < 0 {
		capacity.Lsh(capacity, 1)
		hostBits++
	}
	waste := new(big.Int).Sub(new(big.Int).Set(capacity), need)
	return CapacityPlan{Required: required, PrefixLength: bits - hostBits, Capacity: capacity.String(), Waste: waste.String(), Family: family}, nil
}

type SiteSummary struct {
	Site         string
	Spaces       int
	Prefixes     int
	ActiveLeases int
	Conflicts    int
}

func SummarizeSites(spaces []AddressSpace, prefixes []Prefix, leases []Lease, conflicts []ConflictEvent) []SiteSummary {
	by := map[string]*SiteSummary{}
	get := func(site string) *SiteSummary {
		if by[site] == nil {
			by[site] = &SiteSummary{Site: site}
		}
		return by[site]
	}
	prefixSite := map[string]string{}
	for _, s := range spaces {
		get(s.Site).Spaces++
		for _, p := range prefixes {
			if p.SpaceID == s.ID {
				get(s.Site).Prefixes++
				prefixSite[p.ID] = s.Site
			}
		}
	}
	for _, l := range leases {
		if l.Status == LeaseActive {
			get(prefixSite[l.PrefixID]).ActiveLeases++
		}
	}
	for _, c := range conflicts {
		get(prefixSite[c.PrefixID]).Conflicts++
	}
	var out []SiteSummary
	for _, s := range by {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Site < out[j].Site })
	return out
}
