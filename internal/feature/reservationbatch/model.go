package reservationbatch

import (
	"errors"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidBatch     = errors.New("invalid reservation batch")
	ErrAddressReserved  = errors.New("address already reserved")
	ErrRepositoryNeeded = errors.New("reservation repository is required")
)

type BatchRequest struct {
	BatchID     string   `json:"batch_id"`
	RequestedBy string   `json:"requested_by"`
	Addresses   []string `json:"addresses"`
}

func (r BatchRequest) Validate() error {
	if strings.TrimSpace(r.BatchID) == "" || strings.TrimSpace(r.RequestedBy) == "" || len(r.Addresses) == 0 {
		return ErrInvalidBatch
	}
	seen := make(map[string]struct{}, len(r.Addresses))
	for _, address := range r.Addresses {
		address = strings.TrimSpace(address)
		if address == "" {
			return ErrInvalidBatch
		}
		if _, exists := seen[address]; exists {
			return ErrInvalidBatch
		}
		seen[address] = struct{}{}
	}
	return nil
}

type Reservation struct {
	ID          string    `json:"id"`
	BatchID     string    `json:"batch_id"`
	Address     string    `json:"address"`
	RequestedBy string    `json:"requested_by"`
	CreatedAt   time.Time `json:"created_at"`
}

type ItemStatus string

const (
	ItemCompleted ItemStatus = "completed"
	ItemFailed    ItemStatus = "failed"
)

type ItemResult struct {
	Index       int          `json:"index"`
	Address     string       `json:"address"`
	Status      ItemStatus   `json:"status"`
	Reservation *Reservation `json:"reservation,omitempty"`
	Error       string       `json:"error,omitempty"`
}

type BatchStatus string

const (
	BatchCompleted BatchStatus = "completed"
	BatchPartial   BatchStatus = "partial"
	BatchCanceled  BatchStatus = "canceled"
)

type BatchResult struct {
	mu         sync.Mutex
	BatchID    string       `json:"batch_id"`
	Status     BatchStatus  `json:"status"`
	Requested  int          `json:"requested"`
	Completed  int          `json:"completed"`
	Failed     int          `json:"failed"`
	Unstarted  int          `json:"unstarted"`
	Items      []ItemResult `json:"items"`
	CanceledAt *time.Time   `json:"canceled_at,omitempty"`
}

func NewBatchResult(batchID string, requested int) *BatchResult {
	return &BatchResult{BatchID: batchID, Status: BatchCompleted, Requested: requested}
}

func (r *BatchResult) Add(item ItemResult) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if item.Reservation != nil {
		copy := *item.Reservation
		item.Reservation = &copy
	}
	r.Items = append(r.Items, item)
	if item.Status == ItemCompleted {
		r.Completed++
	} else {
		r.Failed++
		r.Status = BatchPartial
	}
}

func (r *BatchResult) Cancel(at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.Status = BatchCanceled
	r.Items = nil
	r.Completed = 0
	r.Unstarted = r.Requested - r.Completed - r.Failed
	if r.Unstarted < 0 {
		r.Unstarted = 0
	}
	r.CanceledAt = &at
}

func (r *BatchResult) Snapshot() *BatchResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	copy := BatchResult{BatchID: r.BatchID, Status: r.Status, Requested: r.Requested, Completed: r.Completed, Failed: r.Failed, Unstarted: r.Unstarted}
	copy.Items = append([]ItemResult(nil), r.Items...)
	for i := range copy.Items {
		if copy.Items[i].Reservation != nil {
			reservation := *copy.Items[i].Reservation
			copy.Items[i].Reservation = &reservation
		}
	}
	if r.CanceledAt != nil {
		at := *r.CanceledAt
		copy.CanceledAt = &at
	}
	return &copy
}
