package ipam

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

type ChangeRecord struct {
	Sequence     int64       `json:"sequence"`
	Event        ChangeEvent `json:"event"`
	PreviousHash string      `json:"previous_hash"`
	Hash         string      `json:"hash"`
}

func (c ChangeRecord) ComputeHash() string {
	x := c
	x.Hash = ""
	b, _ := json.Marshal(x)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func AppendChange(chain []ChangeRecord, event ChangeEvent) ([]ChangeRecord, error) {
	if event.ID == "" || event.EntityID == "" || event.Action == "" {
		return chain, fmt.Errorf("change identity required")
	}
	record := ChangeRecord{Sequence: int64(len(chain) + 1), Event: event}
	if len(chain) > 0 {
		last := chain[len(chain)-1]
		if last.Hash != last.ComputeHash() {
			return chain, fmt.Errorf("change chain corrupt")
		}
		record.PreviousHash = last.Hash
	}
	record.Hash = record.ComputeHash()
	return append(chain, record), nil
}
func VerifyChanges(chain []ChangeRecord) error {
	previous := ""
	for i, r := range chain {
		if r.Sequence != int64(i+1) {
			return fmt.Errorf("sequence gap at %d", i)
		}
		if r.PreviousHash != previous {
			return fmt.Errorf("previous hash mismatch at %d", i)
		}
		if r.Hash != r.ComputeHash() {
			return fmt.Errorf("hash mismatch at %d", i)
		}
		previous = r.Hash
	}
	return nil
}
func FilterChanges(items []ChangeEvent, entity, action string, since time.Time) []ChangeEvent {
	var out []ChangeEvent
	for _, e := range items {
		if entity != "" && e.EntityID != entity {
			continue
		}
		if action != "" && e.Action != action {
			continue
		}
		if !since.IsZero() && e.CreatedAt.Before(since) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

type ConflictResolution struct {
	ConflictID string
	Resolution string
	Actor      string
	ResolvedAt time.Time
}

func ResolveConflict(event ConflictEvent, resolution, actor string, now time.Time) (ConflictEvent, error) {
	if event.ResolvedAt != nil {
		return event, fmt.Errorf("conflict already resolved")
	}
	if resolution != "accepted" && resolution != "false_positive" && resolution != "remediated" {
		return event, fmt.Errorf("invalid resolution")
	}
	if actor == "" {
		return event, fmt.Errorf("actor required")
	}
	event.Resolution = resolution
	event.ResolvedAt = &now
	return event, nil
}
func OpenConflicts(items []ConflictEvent) []ConflictEvent {
	var out []ConflictEvent
	for _, e := range items {
		if e.ResolvedAt == nil {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DetectedAt.Before(*out[j].DetectedAt) })
	return out
}
