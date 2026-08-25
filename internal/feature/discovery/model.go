package discovery

import (
	"errors"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidBatch       = errors.New("invalid discovery batch")
	ErrInvalidObservation = errors.New("invalid discovery observation")
)

type NetworkInterface struct {
	Name       string            `json:"name"`
	MACAddress string            `json:"mac_address"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

func (n *NetworkInterface) Clone() *NetworkInterface {
	if n == nil {
		return nil
	}
	copy := *n
	copy.Attributes = cloneMap(n.Attributes)
	return &copy
}

type Observation struct {
	ID         string            `json:"id"`
	Address    string            `json:"address"`
	Source     string            `json:"source"`
	Interface  *NetworkInterface `json:"interface"`
	Metadata   map[string]string `json:"metadata,omitempty"`
	ObservedAt time.Time         `json:"observed_at"`
}

func (o Observation) Clone() Observation {
	o.Interface = o.Interface.Clone()
	o.Metadata = cloneMap(o.Metadata)
	return o
}

func (o Observation) Normalize() (Observation, error) {
	o = o.Clone()
	o.ID = strings.TrimSpace(o.ID)
	o.Source = strings.TrimSpace(o.Source)
	o.Address = strings.TrimSpace(o.Address)
	if o.ID == "" || o.Source == "" || o.Interface == nil || strings.TrimSpace(o.Interface.Name) == "" {
		return Observation{}, ErrInvalidObservation
	}
	address, err := netip.ParseAddr(o.Address)
	if err != nil {
		return Observation{}, fmt.Errorf("%w: address: %v", ErrInvalidObservation, err)
	}
	o.Address = address.Unmap().String()
	o.Interface.Name = strings.TrimSpace(o.Interface.Name)
	o.Interface.MACAddress = strings.ToLower(strings.TrimSpace(o.Interface.MACAddress))
	return o, nil
}

type Batch struct {
	ID           string        `json:"id"`
	Observations []Observation `json:"observations"`
	ReceivedAt   time.Time     `json:"received_at"`
}

type Rejection struct {
	Index         int    `json:"index"`
	ObservationID string `json:"observation_id,omitempty"`
	Reason        string `json:"reason"`
}

func (b Batch) Validate() ([]Observation, []Rejection) {
	if strings.TrimSpace(b.ID) == "" || len(b.Observations) == 0 {
		return nil, []Rejection{{Index: -1, Reason: ErrInvalidBatch.Error()}}
	}
	normalized := make([]Observation, 0, len(b.Observations))
	rejected := make([]Rejection, 0)
	seen := make(map[string]struct{}, len(b.Observations))
	for index, observation := range b.Observations {
		item, err := observation.Normalize()
		if err != nil {
			rejected = append(rejected, Rejection{Index: index, ObservationID: observation.ID, Reason: err.Error()})
			continue
		}
		if _, duplicate := seen[item.ID]; duplicate {
			rejected = append(rejected, Rejection{Index: index, ObservationID: item.ID, Reason: "duplicate observation id"})
			continue
		}
		seen[item.ID] = struct{}{}
		normalized = append(normalized, item)
	}
	sort.Slice(rejected, func(i, j int) bool { return rejected[i].Index < rejected[j].Index })
	return normalized, rejected
}

func cloneMap(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
