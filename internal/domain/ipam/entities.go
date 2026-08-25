package ipam

import (
	"fmt"
	"net"
	"strings"
	"time"
)

type SpaceStatus string

const (
	SpaceActive   SpaceStatus = "active"
	SpaceArchived SpaceStatus = "archived"
)

type LeaseStatus string

const (
	LeaseActive   LeaseStatus = "active"
	LeaseReleased LeaseStatus = "released"
	LeaseExpired  LeaseStatus = "expired"
)

type AddressSpace struct {
	ID, Name, Description string
	CIDRs                 []string
	Site                  string
	Status                SpaceStatus
	CreatedAt, UpdatedAt  time.Time
}

func (s AddressSpace) Validate() error {
	if s.ID == "" || s.Name == "" {
		return fmt.Errorf("space id and name required")
	}
	if len(s.CIDRs) == 0 {
		return fmt.Errorf("at least one CIDR required")
	}
	for _, raw := range s.CIDRs {
		if _, n, e := net.ParseCIDR(raw); e != nil {
			return fmt.Errorf("invalid CIDR %q: %w", raw, e)
		} else if n == nil {
			return fmt.Errorf("nil network")
		}
	}
	return nil
}

type Prefix struct {
	ID, SpaceID, CIDR, Description string
	ParentID                       string
	MinPrefix, MaxPrefix           int
	Reserved                       bool
	CreatedAt, UpdatedAt           time.Time
}

func (p Prefix) Validate() error {
	_, n, e := net.ParseCIDR(p.CIDR)
	if e != nil {
		return fmt.Errorf("invalid prefix: %w", e)
	}
	ones, bits := n.Mask.Size()
	if p.MinPrefix > 0 && ones < p.MinPrefix {
		return fmt.Errorf("prefix shorter than minimum")
	}
	if p.MaxPrefix > 0 && ones > p.MaxPrefix {
		return fmt.Errorf("prefix longer than maximum")
	}
	if bits != 32 && bits != 128 {
		return fmt.Errorf("unsupported address family")
	}
	return nil
}

type Lease struct {
	ID, PrefixID, Address, ClientID, Site string
	Status                                LeaseStatus
	ExpiresAt, CreatedAt, UpdatedAt       time.Time
	Version                               int
}

func (l Lease) Validate() error {
	if l.ID == "" || l.PrefixID == "" || l.Address == "" {
		return fmt.Errorf("lease identity required")
	}
	if net.ParseIP(l.Address) == nil {
		return fmt.Errorf("invalid IP address")
	}
	if strings.TrimSpace(l.ClientID) == "" {
		return fmt.Errorf("client id required")
	}
	if l.ExpiresAt.Before(l.CreatedAt) {
		return fmt.Errorf("expiry precedes creation")
	}
	return nil
}
func (l *Lease) Renew(until time.Time) error {
	if l.Status != LeaseActive {
		return fmt.Errorf("lease is %s", l.Status)
	}
	if until.Before(time.Now()) {
		return fmt.Errorf("renewal must be in future")
	}
	l.ExpiresAt = until
	l.UpdatedAt = time.Now()
	l.Version++
	return nil
}
func (l *Lease) Release(now time.Time) error {
	if l.Status != LeaseActive {
		return fmt.Errorf("lease is %s", l.Status)
	}
	l.Status = LeaseReleased
	l.UpdatedAt = now
	l.Version++
	return nil
}

type Reservation struct {
	ID, PrefixID, Address, Reason, Owner string
	CreatedAt, ExpiresAt                 *time.Time
	Active                               bool
}
type ConflictEvent struct {
	ID, PrefixID, Address, ObservedBy, Resolution string
	DetectedAt, ResolvedAt                        *time.Time
}
type Site struct {
	ID, Name, Region string
	Metadata         map[string]string
	CreatedAt        time.Time
}
type ChangeEvent struct {
	ID, EntityType, EntityID, Action, Actor, Summary string
	Before, After                                    map[string]any
	CreatedAt                                        time.Time
}

func Contains(cidr, ip string) bool {
	_, n, e := net.ParseCIDR(cidr)
	return e == nil && n.Contains(net.ParseIP(ip))
}
func Overlaps(a, b string) bool {
	_, x, e1 := net.ParseCIDR(a)
	_, y, e2 := net.ParseCIDR(b)
	return e1 == nil && e2 == nil && (x.Contains(y.IP) || y.Contains(x.IP))
}
func Split(cidr string, newBits int) ([]string, error) {
	ip, n, e := net.ParseCIDR(cidr)
	if e != nil {
		return nil, e
	}
	ones, bits := n.Mask.Size()
	if newBits <= ones || newBits > bits {
		return nil, fmt.Errorf("new prefix must be between %d and %d", ones+1, bits)
	}
	count := 1 << (newBits - ones)
	out := make([]string, 0, count)
	step := uint(bits - newBits)
	for i := 0; i < count; i++ {
		x := ipToBig(ip, bits)
		x += uint64(i) << step
		out = append(out, fmt.Sprintf("%s/%d", bigToIP(x, bits), newBits))
	}
	return out, nil
}
func ipToBig(ip net.IP, bits int) uint64 {
	if bits == 32 {
		return uint64(ip.To4()[0])<<24 | uint64(ip.To4()[1])<<16 | uint64(ip.To4()[2])<<8 | uint64(ip.To4()[3])
	}
	v := uint64(0)
	for _, b := range ip.To16() {
		v = (v<<8 | uint64(b))
	}
	return v
}
func bigToIP(v uint64, bits int) net.IP {
	if bits == 32 {
		return net.IPv4(byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
	}
	b := make(net.IP, 16)
	for i := 15; i >= 0; i-- {
		b[i] = byte(v)
		v >>= 8
	}
	return b
}
