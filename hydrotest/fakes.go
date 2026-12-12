package hydrotest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
)

// ErrRecordNotFound is returned by MemoryRecordStore when a queried record ID does not exist.
var ErrRecordNotFound = errors.New("record not found")

// MemoryRecordStore is a thread-safe in-memory hydrogo.RecordStore fake for unit tests.
type MemoryRecordStore struct {
	mu      sync.RWMutex
	seq     int64
	records map[string]map[string]hydrogo.Record
}

// NewMemoryRecordStore returns an empty in-memory RecordStore.
func NewMemoryRecordStore() *MemoryRecordStore {
	return &MemoryRecordStore{
		records: make(map[string]map[string]hydrogo.Record),
	}
}

// Seed inserts or overwrites a record directly without running hooks.
func (s *MemoryRecordStore) Seed(collection, id string, data map[string]any) hydrogo.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.records[collection] == nil {
		s.records[collection] = make(map[string]hydrogo.Record)
	}
	now := time.Now().UTC()
	cloned := cloneMap(data)
	rec := hydrogo.Record{
		ID:         id,
		Collection: collection,
		Data:       cloned,
		Version:    1,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.records[collection][id] = rec
	return cloneRecord(rec)
}

// Get implements hydrogo.RecordStore.
func (s *MemoryRecordStore) Get(_ context.Context, collection, id string) (hydrogo.Record, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.records[collection][id]
	if !ok {
		return hydrogo.Record{}, fmt.Errorf("%w: %s/%s", ErrRecordNotFound, collection, id)
	}
	return cloneRecord(rec), nil
}

// Create implements hydrogo.RecordStore.
func (s *MemoryRecordStore) Create(_ context.Context, collection string, data map[string]any) (hydrogo.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	id := fmt.Sprintf("rec_%d", s.seq)
	if s.records[collection] == nil {
		s.records[collection] = make(map[string]hydrogo.Record)
	}
	now := time.Now().UTC()
	rec := hydrogo.Record{
		ID:         id,
		Collection: collection,
		Data:       cloneMap(data),
		Version:    1,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.records[collection][id] = rec
	return cloneRecord(rec), nil
}

// Update implements hydrogo.RecordStore.
func (s *MemoryRecordStore) Update(_ context.Context, collection, id string, data map[string]any) (hydrogo.Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.records[collection][id]
	if !ok {
		return hydrogo.Record{}, fmt.Errorf("%w: %s/%s", ErrRecordNotFound, collection, id)
	}
	merged := cloneMap(existing.Data)
	maps.Copy(merged, cloneMap(data))
	existing.Data = merged
	existing.Version++
	existing.UpdatedAt = time.Now().UTC()
	s.records[collection][id] = existing
	return cloneRecord(existing), nil
}

// Delete implements hydrogo.RecordStore.
func (s *MemoryRecordStore) Delete(_ context.Context, collection, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.records[collection][id]; !ok {
		return fmt.Errorf("%w: %s/%s", ErrRecordNotFound, collection, id)
	}
	delete(s.records[collection], id)
	return nil
}

// All returns a snapshot slice of every record currently stored in collection.
func (s *MemoryRecordStore) All(collection string) []hydrogo.Record {
	s.mu.RLock()
	defer s.mu.RUnlock()
	col := s.records[collection]
	out := make([]hydrogo.Record, 0, len(col))
	for _, rec := range col {
		out = append(out, cloneRecord(rec))
	}
	return out
}

// Count returns the number of records stored in collection.
func (s *MemoryRecordStore) Count(collection string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.records[collection])
}

// AssertCount fails t if collection does not currently hold want records.
func (s *MemoryRecordStore) AssertCount(t testing.TB, collection string, want int) {
	t.Helper()
	if got := s.Count(collection); got != want {
		t.Fatalf("record count for %q = %d, want %d", collection, got, want)
	}
}

func cloneRecord(r hydrogo.Record) hydrogo.Record {
	r.Data = cloneMap(r.Data)
	return r
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(in))
	for k, v := range in {
		if sub, ok := v.(map[string]any); ok {
			out[k] = cloneMap(sub)
			continue
		}
		out[k] = v
	}
	return out
}

// TriggeredWorkflow records one call to Runtime.TriggerWorkflow.
type TriggeredWorkflow struct {
	RunID      string
	WorkflowID string
	Payload    map[string]any
	At         time.Time
}

// WorkflowSpy is a thread-safe hydrogo.WorkflowTriggerer spy for unit tests.
type WorkflowSpy struct {
	mu        sync.Mutex
	seq       int64
	calls     []TriggeredWorkflow
	nextError error
}

// NewWorkflowSpy returns a new WorkflowSpy ready for assertions.
func NewWorkflowSpy() *WorkflowSpy {
	return &WorkflowSpy{}
}

// FailNext injects an error returned on the next Trigger call (cleared afterwards).
func (w *WorkflowSpy) FailNext(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.nextError = err
}

// Trigger implements hydrogo.WorkflowTriggerer.
func (w *WorkflowSpy) Trigger(_ context.Context, workflowID string, payload map[string]any) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.nextError != nil {
		err := w.nextError
		w.nextError = nil
		return "", err
	}
	w.seq++
	runID := fmt.Sprintf("wfr_test_%d", w.seq)
	w.calls = append(w.calls, TriggeredWorkflow{
		RunID:      runID,
		WorkflowID: strings.TrimSpace(workflowID),
		Payload:    cloneMap(payload),
		At:         time.Now().UTC(),
	})
	return runID, nil
}

// Triggered returns a copy of all captured Trigger calls in call order.
func (w *WorkflowSpy) Triggered() []TriggeredWorkflow {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]TriggeredWorkflow, len(w.calls))
	for i, c := range w.calls {
		c.Payload = cloneMap(c.Payload)
		out[i] = c
	}
	return out
}

// AssertTriggered fails t if workflowID was not triggered and returns the latest matching call.
func (w *WorkflowSpy) AssertTriggered(t testing.TB, workflowID string) TriggeredWorkflow {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	for i := len(w.calls) - 1; i >= 0; i-- {
		if w.calls[i].WorkflowID == workflowID {
			c := w.calls[i]
			c.Payload = cloneMap(c.Payload)
			return c
		}
	}
	t.Fatalf("expected workflow %q to be triggered (captured=%d)", workflowID, len(w.calls))
	return TriggeredWorkflow{}
}

// PublishedEvent represents a captured Runtime.Publish call.
type PublishedEvent struct {
	Channel string
	Payload any
	At      time.Time
}

// RealtimeSpy implements hydrogo.RealtimePublisher for unit tests.
type RealtimeSpy struct {
	mu     sync.Mutex
	events []PublishedEvent
}

// NewRealtimeSpy constructs an empty RealtimeSpy.
func NewRealtimeSpy() *RealtimeSpy {
	return &RealtimeSpy{}
}

// Publish records an emitted realtime channel event.
func (s *RealtimeSpy) Publish(_ context.Context, channel string, payload any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = append(s.events, PublishedEvent{
		Channel: strings.TrimSpace(channel),
		Payload: payload,
		At:      time.Now().UTC(),
	})
	return nil
}

// Events returns a snapshot slice of captured events in publish order.
func (s *RealtimeSpy) Events() []PublishedEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]PublishedEvent, len(s.events))
	copy(out, s.events)
	return out
}

// Reset clears captured events.
func (s *RealtimeSpy) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.events = nil
}
