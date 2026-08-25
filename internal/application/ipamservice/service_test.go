package ipamservice

import (
	"context"
	"testing"
	"time"

	"github.com/waiwaidongci/network-address-planning-service/internal/domain/ipam"
	"github.com/waiwaidongci/network-address-planning-service/internal/infrastructure/ipammemory"
)

func TestPrefixOverlapAndLeaseLifecycle(t *testing.T) {
	ctx := context.Background()
	svc := New(ipammemory.New())
	space, e := svc.CreateSpace(ctx, ipam.AddressSpace{Name: "dc", CIDRs: []string{"10.0.0.0/8"}})
	if e != nil {
		t.Fatal(e)
	}
	prefix, e := svc.CreatePrefix(ctx, ipam.Prefix{SpaceID: space.ID, CIDR: "10.1.0.0/24"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = svc.CreatePrefix(ctx, ipam.Prefix{SpaceID: space.ID, CIDR: "10.1.0.0/25"}); e == nil {
		t.Fatal("overlap must be rejected")
	}
	lease, e := svc.Allocate(ctx, prefix.ID, "client", "dc", time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	lease, e = svc.Renew(ctx, lease.ID, 2*time.Hour)
	if e != nil || lease.Version != 2 {
		t.Fatalf("renew=%+v err=%v", lease, e)
	}
	lease, e = svc.Release(ctx, lease.ID)
	if e != nil || lease.Status != ipam.LeaseReleased {
		t.Fatalf("release=%+v err=%v", lease, e)
	}
}
