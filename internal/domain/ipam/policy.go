package ipam

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"time"
)

type PrefixPolicy struct {
	Family        Family
	Minimum       int
	Maximum       int
	Forbidden     []string
	RequireParent bool
	AllowedSites  []string
}

func (p PrefixPolicy) Validate(prefix Prefix, space AddressSpace, all []Prefix) error {
	n, err := ParseNetwork(prefix.CIDR)
	if err != nil {
		return err
	}
	if p.Family != 0 && n.Family() != p.Family {
		return fmt.Errorf("address family not allowed")
	}
	if p.Minimum > 0 && n.Prefix < p.Minimum {
		return fmt.Errorf("prefix shorter than policy minimum")
	}
	if p.Maximum > 0 && n.Prefix > p.Maximum {
		return fmt.Errorf("prefix longer than policy maximum")
	}
	if p.RequireParent && prefix.ParentID == "" {
		return fmt.Errorf("parent prefix required")
	}
	if len(p.AllowedSites) > 0 && !stringIn(p.AllowedSites, space.Site) {
		return fmt.Errorf("site %s not allowed", space.Site)
	}
	for _, raw := range p.Forbidden {
		if Overlaps(raw, prefix.CIDR) {
			return fmt.Errorf("prefix overlaps forbidden range %s", raw)
		}
	}
	for _, existing := range all {
		if existing.ID != prefix.ID && existing.SpaceID == prefix.SpaceID && Overlaps(existing.CIDR, prefix.CIDR) {
			return fmt.Errorf("prefix overlaps %s", existing.ID)
		}
	}
	return nil
}
func stringIn(items []string, wanted string) bool {
	for _, x := range items {
		if strings.EqualFold(x, wanted) {
			return true
		}
	}
	return false
}

type LeasePolicy struct {
	Minimum          time.Duration
	Maximum          time.Duration
	AllowedSites     []string
	MaximumPerClient int
	RequireSite      bool
}

func (p LeasePolicy) Validate(client, site string, duration time.Duration, leases []Lease, now time.Time) error {
	if strings.TrimSpace(client) == "" {
		return fmt.Errorf("client required")
	}
	if p.RequireSite && site == "" {
		return fmt.Errorf("site required")
	}
	if p.Minimum > 0 && duration < p.Minimum {
		return fmt.Errorf("lease duration below minimum")
	}
	if p.Maximum > 0 && duration > p.Maximum {
		return fmt.Errorf("lease duration above maximum")
	}
	if len(p.AllowedSites) > 0 && !stringIn(p.AllowedSites, site) {
		return fmt.Errorf("site not allowed")
	}
	active := 0
	for _, l := range leases {
		if l.ClientID == client && l.Status == LeaseActive && l.ExpiresAt.After(now) {
			active++
		}
	}
	if p.MaximumPerClient > 0 && active >= p.MaximumPerClient {
		return fmt.Errorf("client active lease limit reached")
	}
	return nil
}

type ReservationPolicy struct {
	MaximumAge   time.Duration
	RequireOwner bool
	Protected    []string
}

func (p ReservationPolicy) Validate(r Reservation, prefix Prefix, now time.Time) error {
	if err := ValidateReservation(r, prefix); err != nil {
		return err
	}
	if p.RequireOwner && strings.TrimSpace(r.Owner) == "" {
		return fmt.Errorf("reservation owner required")
	}
	if p.MaximumAge > 0 && r.ExpiresAt != nil && r.ExpiresAt.After(now.Add(p.MaximumAge)) {
		return fmt.Errorf("reservation expiry exceeds maximum")
	}
	for _, raw := range p.Protected {
		if net.ParseIP(r.Address).Equal(net.ParseIP(raw)) {
			return fmt.Errorf("protected address cannot be reserved")
		}
	}
	return nil
}

type PolicySet struct {
	Prefix      PrefixPolicy
	Lease       LeasePolicy
	Reservation ReservationPolicy
	Version     int
	PublishedAt time.Time
}

func (p PolicySet) Validate() error {
	if p.Version < 1 {
		return fmt.Errorf("policy version must be positive")
	}
	if p.Prefix.Minimum > p.Prefix.Maximum && p.Prefix.Maximum > 0 {
		return fmt.Errorf("invalid prefix bounds")
	}
	if p.Lease.Minimum > p.Lease.Maximum && p.Lease.Maximum > 0 {
		return fmt.Errorf("invalid lease duration bounds")
	}
	return nil
}

type PolicyDifference struct {
	Field    string
	Before   string
	After    string
	Breaking bool
}

func DiffPolicies(a, b PolicySet) []PolicyDifference {
	var out []PolicyDifference
	if a.Prefix.Minimum != b.Prefix.Minimum {
		out = append(out, PolicyDifference{"prefix.minimum", fmt.Sprint(a.Prefix.Minimum), fmt.Sprint(b.Prefix.Minimum), b.Prefix.Minimum > a.Prefix.Minimum})
	}
	if a.Prefix.Maximum != b.Prefix.Maximum {
		out = append(out, PolicyDifference{"prefix.maximum", fmt.Sprint(a.Prefix.Maximum), fmt.Sprint(b.Prefix.Maximum), b.Prefix.Maximum < a.Prefix.Maximum})
	}
	if a.Lease.Maximum != b.Lease.Maximum {
		out = append(out, PolicyDifference{"lease.maximum", a.Lease.Maximum.String(), b.Lease.Maximum.String(), b.Lease.Maximum < a.Lease.Maximum})
	}
	if a.Lease.MaximumPerClient != b.Lease.MaximumPerClient {
		out = append(out, PolicyDifference{"lease.maximum_per_client", fmt.Sprint(a.Lease.MaximumPerClient), fmt.Sprint(b.Lease.MaximumPerClient), b.Lease.MaximumPerClient < a.Lease.MaximumPerClient})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Field < out[j].Field })
	return out
}
func PolicyBreaking(d []PolicyDifference) bool {
	for _, x := range d {
		if x.Breaking {
			return true
		}
	}
	return false
}
