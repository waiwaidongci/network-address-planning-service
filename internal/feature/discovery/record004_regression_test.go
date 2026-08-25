package discovery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func discoveryObservation(id, source string, iface *NetworkInterface) Observation {
	return Observation{
		ID: id, Address: "10.20.0.10", Source: source, Interface: iface,
		ObservedAt: time.Unix(1700000000, 0),
	}
}

func discoveryInterface() *NetworkInterface {
	return &NetworkInterface{Name: "eth0", MACAddress: "00:11:22:33:44:55"}
}

func TestNilInterfaceObservationDoesNotPanic(t *testing.T) {
	observation := discoveryObservation("obs-nil", "scanner-a", nil)
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("Normalize panicked for a nil interface: %v", recovered)
		}
	}()
	_, err := observation.Normalize()
	if !errors.Is(err, ErrInvalidObservation) {
		t.Fatalf("expected ErrInvalidObservation, got %v", err)
	}
}

func TestMalformedBatchDoesNotPartiallyCommit(t *testing.T) {
	repository := NewMemoryRepository()
	service := NewService(repository)
	batch := Batch{ID: "batch-partial", Observations: []Observation{
		discoveryObservation("valid", "scanner-a", discoveryInterface()),
		discoveryObservation("invalid", "", discoveryInterface()),
	}}
	result, err := service.Ingest(context.Background(), batch)
	if !errors.Is(err, ErrInvalidBatch) || result.Committed {
		t.Fatalf("malformed batch must be rejected without commit: result=%+v err=%v", result, err)
	}
	items, err := repository.List(context.Background(), batch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("expected no committed observations, got %d", len(items))
	}
}

func TestMissingSourceReturnsStructuredRejection(t *testing.T) {
	batch := Batch{ID: "batch-source", Observations: []Observation{
		discoveryObservation("missing-source", "", discoveryInterface()),
	}}
	_, rejected := batch.Validate()
	if len(rejected) != 1 {
		t.Fatalf("expected one rejection, got %+v", rejected)
	}
	if rejected[0].ObservationID != "missing-source" || rejected[0].Reason == "" {
		t.Fatalf("rejection lost item identity or reason: %+v", rejected[0])
	}
}

func TestDiscoveryHTTPHandlesNullInterface(t *testing.T) {
	service := NewService(NewMemoryRepository())
	handler := NewHandler(service)
	body, err := json.Marshal(Batch{ID: "batch-http", Observations: []Observation{
		discoveryObservation("null-interface", "scanner-a", nil),
	}})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/discovery/batches", bytes.NewReader(body))
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("handler panicked for a null interface: %v", recovered)
		}
	}()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", recorder.Code, recorder.Body.String())
	}
	var result Result
	if err := json.Unmarshal(recorder.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Rejected) != 1 || result.Rejected[0].Reason == "" {
		t.Fatalf("expected structured HTTP rejection, got %+v", result)
	}
}
