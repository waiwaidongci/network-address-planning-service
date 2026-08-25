package allocationguard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidRequest      = errors.New("invalid allocation request")
	ErrPoolExhausted       = errors.New("address pool exhausted")
	ErrIdempotencyConflict = errors.New("idempotency key reused with different request")
)

type Request struct {
	IdempotencyKey string            `json:"idempotency_key"`
	PrefixID       string            `json:"prefix_id"`
	ClientID       string            `json:"client_id"`
	Labels         map[string]string `json:"labels,omitempty"`
}

func (r Request) Clone() Request {
	r.Labels = cloneStrings(r.Labels)
	return r
}

func (r Request) Validate() error {
	if strings.TrimSpace(r.IdempotencyKey) == "" || strings.TrimSpace(r.PrefixID) == "" || strings.TrimSpace(r.ClientID) == "" {
		return ErrInvalidRequest
	}
	return nil
}

func (r Request) Fingerprint() string {
	keys := make([]string, 0, len(r.Labels))
	for key := range r.Labels {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	type label struct{ Key, Value string }
	labels := make([]label, 0, len(keys))
	for _, key := range keys {
		labels = append(labels, label{key, r.Labels[key]})
	}
	b, _ := json.Marshal(struct {
		PrefixID string
		ClientID string
		Labels   []label
	}{r.PrefixID, r.ClientID, labels})
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type Allocation struct {
	ID             string            `json:"id"`
	Address        string            `json:"address"`
	PrefixID       string            `json:"prefix_id"`
	ClientID       string            `json:"client_id"`
	IdempotencyKey string            `json:"idempotency_key"`
	Fingerprint    string            `json:"fingerprint"`
	Labels         map[string]string `json:"labels,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
}

func (a Allocation) Clone() Allocation {
	a.Labels = cloneStrings(a.Labels)
	return a
}

func cloneStrings(src map[string]string) map[string]string {
	if src == nil {
		return nil
	}
	dst := make(map[string]string, len(src))
	for key, value := range src {
		dst[key] = value
	}
	return dst
}
