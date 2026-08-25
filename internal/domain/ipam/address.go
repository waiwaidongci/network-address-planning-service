package ipam

import (
	"encoding/binary"
	"fmt"
	"math/big"
	"net"
	"sort"
	"strings"
)

type Family int

const (
	IPv4 Family = 4
	IPv6 Family = 6
)

type Network struct {
	IP     net.IP
	Prefix int
	Bits   int
}

func ParseNetwork(raw string) (Network, error) {
	ip, n, err := net.ParseCIDR(strings.TrimSpace(raw))
	if err != nil {
		return Network{}, fmt.Errorf("parse CIDR %q: %w", raw, err)
	}
	ones, bits := n.Mask.Size()
	return Network{IP: ip.Mask(n.Mask), Prefix: ones, Bits: bits}, nil
}
func (n Network) String() string { return fmt.Sprintf("%s/%d", n.IP, n.Prefix) }
func (n Network) Family() Family {
	if n.Bits == 32 {
		return IPv4
	}
	return IPv6
}
func (n Network) Contains(ip net.IP) bool {
	return (&net.IPNet{IP: n.IP, Mask: net.CIDRMask(n.Prefix, n.Bits)}).Contains(ip)
}
func (n Network) Size() *big.Int { return new(big.Int).Lsh(big.NewInt(1), uint(n.Bits-n.Prefix)) }
func (n Network) First() net.IP  { return append(net.IP(nil), n.IP...) }
func (n Network) Last() net.IP {
	x := ipToInt(n.IP, n.Bits)
	x.Add(x, new(big.Int).Sub(n.Size(), big.NewInt(1)))
	return intToIP(x, n.Bits)
}
func (n Network) UsableFirst() net.IP {
	if n.Bits == 32 && n.Prefix <= 30 {
		return AddIP(n.IP, 1)
	}
	return n.First()
}
func (n Network) UsableLast() net.IP {
	if n.Bits == 32 && n.Prefix <= 30 {
		return AddIP(n.Last(), -1)
	}
	return n.Last()
}

func AddIP(ip net.IP, delta int64) net.IP {
	bits := 128
	if ip.To4() != nil {
		ip = ip.To4()
		bits = 32
	}
	x := ipToInt(ip, bits)
	x.Add(x, big.NewInt(delta))
	return intToIP(x, bits)
}
func CompareIP(a, b net.IP) int {
	aa := a.To16()
	bb := b.To16()
	for i := 0; i < 16; i++ {
		if aa[i] < bb[i] {
			return -1
		}
		if aa[i] > bb[i] {
			return 1
		}
	}
	return 0
}
func Distance(a, b net.IP) *big.Int {
	bits := 128
	if a.To4() != nil && b.To4() != nil {
		bits = 32
	}
	x := ipToInt(a, bits)
	y := ipToInt(b, bits)
	x.Sub(x, y)
	return x.Abs(x)
}
func ipToInt(ip net.IP, bits int) *big.Int {
	if bits == 32 {
		ip = ip.To4()
	} else {
		ip = ip.To16()
	}
	return new(big.Int).SetBytes(ip)
}
func intToIP(x *big.Int, bits int) net.IP {
	size := bits / 8
	b := x.Bytes()
	out := make([]byte, size)
	if len(b) > size {
		b = b[len(b)-size:]
	}
	copy(out[size-len(b):], b)
	return net.IP(out)
}

func Subnets(raw string, newPrefix int) ([]string, error) {
	n, err := ParseNetwork(raw)
	if err != nil {
		return nil, err
	}
	if newPrefix <= n.Prefix || newPrefix > n.Bits {
		return nil, fmt.Errorf("new prefix must be in (%d,%d]", n.Prefix, n.Bits)
	}
	count := new(big.Int).Lsh(big.NewInt(1), uint(newPrefix-n.Prefix))
	if !count.IsInt64() || count.Int64() > 65536 {
		return nil, fmt.Errorf("split would create too many subnets")
	}
	step := new(big.Int).Lsh(big.NewInt(1), uint(n.Bits-newPrefix))
	base := ipToInt(n.IP, n.Bits)
	out := make([]string, 0, count.Int64())
	for i := int64(0); i < count.Int64(); i++ {
		x := new(big.Int).Mul(big.NewInt(i), step)
		x.Add(x, base)
		out = append(out, fmt.Sprintf("%s/%d", intToIP(x, n.Bits), newPrefix))
	}
	return out, nil
}
func CanMerge(a, b string) (string, bool) {
	x, e1 := ParseNetwork(a)
	y, e2 := ParseNetwork(b)
	if e1 != nil || e2 != nil || x.Bits != y.Bits || x.Prefix != y.Prefix || x.Prefix == 0 {
		return "", false
	}
	parentPrefix := x.Prefix - 1
	parentMask := net.CIDRMask(parentPrefix, x.Bits)
	px := x.IP.Mask(parentMask)
	py := y.IP.Mask(parentMask)
	if !px.Equal(py) || x.IP.Equal(y.IP) {
		return "", false
	}
	return fmt.Sprintf("%s/%d", px, parentPrefix), true
}
func SortCIDRs(items []string) []string {
	out := append([]string(nil), items...)
	sort.Slice(out, func(i, j int) bool {
		a, e1 := ParseNetwork(out[i])
		b, e2 := ParseNetwork(out[j])
		if e1 != nil {
			return false
		}
		if e2 != nil {
			return true
		}
		if c := CompareIP(a.IP, b.IP); c != 0 {
			return c < 0
		}
		return a.Prefix < b.Prefix
	})
	return out
}
func EncodeIPv4(ip net.IP) uint32 { return binary.BigEndian.Uint32(ip.To4()) }
func DecodeIPv4(v uint32) net.IP {
	b := make([]byte, 4)
	binary.BigEndian.PutUint32(b, v)
	return net.IP(b)
}
func AddressFamily(raw string) (Family, error) {
	ip := net.ParseIP(raw)
	if ip == nil {
		return 0, fmt.Errorf("invalid IP")
	}
	if ip.To4() != nil {
		return IPv4, nil
	}
	return IPv6, nil
}
