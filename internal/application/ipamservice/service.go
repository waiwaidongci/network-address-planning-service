package ipamservice

import (
	"context"
	"fmt"
	"github.com/waiwaidongci/network-address-planning-service/internal/domain/ipam"
	"net"
	"sync"
	"time"
)

type Repository interface {
	SaveSpace(context.Context, ipam.AddressSpace) error
	ListSpaces(context.Context) ([]ipam.AddressSpace, error)
	SavePrefix(context.Context, ipam.Prefix) error
	ListPrefixes(context.Context) ([]ipam.Prefix, error)
	SaveLease(context.Context, ipam.Lease) error
	GetLease(context.Context, string) (ipam.Lease, error)
	ListLeases(context.Context) ([]ipam.Lease, error)
	SaveConflict(context.Context, ipam.ConflictEvent) error
	SaveChange(context.Context, ipam.ChangeEvent) error
}
type Service struct {
	repo Repository
	mu   sync.Mutex
	now  func() time.Time
}

func New(r Repository) *Service { return &Service{repo: r, now: time.Now} }
func (s *Service) CreateSpace(ctx context.Context, x ipam.AddressSpace) (ipam.AddressSpace, error) {
	if x.ID == "" {
		x.ID = fmt.Sprintf("space-%d", s.now().UnixNano())
	}
	if x.CreatedAt.IsZero() {
		x.CreatedAt = s.now()
	}
	x.UpdatedAt = s.now()
	if x.Status == "" {
		x.Status = ipam.SpaceActive
	}
	if e := x.Validate(); e != nil {
		return x, e
	}
	if e := s.repo.SaveSpace(ctx, x); e != nil {
		return x, fmt.Errorf("save space: %w", e)
	}
	return x, s.change(ctx, "space", x.ID, "create", x)
}
func (s *Service) ListSpaces(ctx context.Context) ([]ipam.AddressSpace, error) {
	return s.repo.ListSpaces(ctx)
}
func (s *Service) CreatePrefix(ctx context.Context, x ipam.Prefix) (ipam.Prefix, error) {
	if x.ID == "" {
		x.ID = fmt.Sprintf("prefix-%d", s.now().UnixNano())
	}
	if x.CreatedAt.IsZero() {
		x.CreatedAt = s.now()
	}
	x.UpdatedAt = s.now()
	if e := x.Validate(); e != nil {
		return x, e
	}
	ps, _ := s.repo.ListPrefixes(ctx)
	for _, p := range ps {
		if p.SpaceID == x.SpaceID && ipam.Overlaps(p.CIDR, x.CIDR) {
			return x, fmt.Errorf("prefix overlaps %s", p.CIDR)
		}
	}
	if e := s.repo.SavePrefix(ctx, x); e != nil {
		return x, fmt.Errorf("save prefix: %w", e)
	}
	return x, s.change(ctx, "prefix", x.ID, "create", x)
}
func (s *Service) ListPrefixes(ctx context.Context) ([]ipam.Prefix, error) {
	return s.repo.ListPrefixes(ctx)
}
func (s *Service) Allocate(ctx context.Context, prefixID, client, site string, duration time.Duration) (ipam.Lease, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if duration <= 0 || duration > 7*24*time.Hour {
		return ipam.Lease{}, fmt.Errorf("duration must be 1h to 7d")
	}
	ps, e := s.repo.ListPrefixes(ctx)
	if e != nil {
		return ipam.Lease{}, e
	}
	var p ipam.Prefix
	for _, x := range ps {
		if x.ID == prefixID {
			p = x
			break
		}
	}
	if p.ID == "" {
		return ipam.Lease{}, fmt.Errorf("prefix %s not found", prefixID)
	}
	ls, _ := s.repo.ListLeases(ctx)
	_, network, _ := net.ParseCIDR(p.CIDR)
	for i := 1; i < 1<<16; i++ {
		candidate := nextIP(network.IP, uint64(i))
		if !network.Contains(candidate) {
			break
		}
		used := false
		for _, l := range ls {
			if l.Status == ipam.LeaseActive && l.Address == candidate.String() && l.ExpiresAt.After(s.now()) {
				used = true
				break
			}
		}
		if used {
			continue
		}
		now := s.now()
		l := ipam.Lease{ID: fmt.Sprintf("lease-%d", now.UnixNano()), PrefixID: prefixID, Address: candidate.String(), ClientID: client, Site: site, Status: ipam.LeaseActive, ExpiresAt: now.Add(duration), CreatedAt: now, UpdatedAt: now, Version: 1}
		if e = l.Validate(); e != nil {
			return l, e
		}
		if e = s.repo.SaveLease(ctx, l); e != nil {
			return l, fmt.Errorf("save lease: %w", e)
		}
		_ = s.change(ctx, "lease", l.ID, "allocate", l)
		return l, nil
	}
	return ipam.Lease{}, fmt.Errorf("prefix has no free addresses")
}
func nextIP(ip net.IP, inc uint64) net.IP {
	v := ip.To4()
	if v == nil {
		return ip
	}
	n := uint64(v[0])<<24 | uint64(v[1])<<16 | uint64(v[2])<<8 | uint64(v[3])
	n += inc
	return net.IPv4(byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
}
func (s *Service) ListLeases(ctx context.Context) ([]ipam.Lease, error) {
	return s.repo.ListLeases(ctx)
}
func (s *Service) Renew(ctx context.Context, id string, d time.Duration) (ipam.Lease, error) {
	l, e := s.repo.GetLease(ctx, id)
	if e != nil {
		return l, e
	}
	if e = l.Renew(s.now().Add(d)); e != nil {
		return l, e
	}
	if e = s.repo.SaveLease(ctx, l); e != nil {
		return l, fmt.Errorf("save renewal: %w", e)
	}
	return l, nil
}
func (s *Service) Release(ctx context.Context, id string) (ipam.Lease, error) {
	l, e := s.repo.GetLease(ctx, id)
	if e != nil {
		return l, e
	}
	if e = l.Release(s.now()); e != nil {
		return l, e
	}
	if e = s.repo.SaveLease(ctx, l); e != nil {
		return l, fmt.Errorf("save release: %w", e)
	}
	return l, nil
}
func (s *Service) Expire(ctx context.Context) int {
	ls, _ := s.repo.ListLeases(ctx)
	n := 0
	for _, l := range ls {
		if l.Status == ipam.LeaseActive && l.ExpiresAt.Before(s.now()) {
			l.Status = ipam.LeaseExpired
			l.UpdatedAt = s.now()
			_ = s.repo.SaveLease(ctx, l)
			n++
		}
	}
	return n
}
func (s *Service) Scan(ctx context.Context) ([]ipam.ConflictEvent, error) {
	ps, e := s.repo.ListPrefixes(ctx)
	if e != nil {
		return nil, e
	}
	out := []ipam.ConflictEvent{}
	for i := range ps {
		for j := i + 1; j < len(ps); j++ {
			if ps[i].SpaceID == ps[j].SpaceID && ipam.Overlaps(ps[i].CIDR, ps[j].CIDR) {
				now := s.now()
				x := ipam.ConflictEvent{ID: fmt.Sprintf("conflict-%d", now.UnixNano()), PrefixID: ps[i].ID, Address: ps[j].CIDR, ObservedBy: "scanner", DetectedAt: &now}
				_ = s.repo.SaveConflict(ctx, x)
				out = append(out, x)
			}
		}
	}
	return out, nil
}
func (s *Service) change(ctx context.Context, typ, id, action string, v any) error {
	return s.repo.SaveChange(ctx, ipam.ChangeEvent{ID: fmt.Sprintf("chg-%d", s.now().UnixNano()), EntityType: typ, EntityID: id, Action: action, Actor: "api", After: map[string]any{"value": v}, CreatedAt: s.now()})
}
