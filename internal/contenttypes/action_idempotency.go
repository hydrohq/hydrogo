package contenttypes

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// defaultIdempotencyEntries bounds the in-memory action results so a busy
// server cannot grow without limit.
const defaultIdempotencyEntries = 4096

// MemoryIdempotency is a bounded, process-local ActionIdempotency store. It
// serves one server process; a restart forgets the keys, so a deployment that
// needs idempotency across restarts plugs in a durable implementation.
type MemoryIdempotency struct {
	mu      sync.Mutex
	entries map[string]IdempotencyRecord
	order   []string
	running map[string]*idempotencyCall
	max     int
	now     func() time.Time
}

type idempotencyCall struct {
	done        chan struct{}
	fingerprint string
	record      IdempotencyRecord
	err         error
}

// NewMemoryIdempotency returns an empty store holding at most 4096 results.
func NewMemoryIdempotency() *MemoryIdempotency {
	return &MemoryIdempotency{
		entries: map[string]IdempotencyRecord{},
		running: map[string]*idempotencyCall{},
		max:     defaultIdempotencyEntries,
		now:     time.Now,
	}
}

// Do runs fn once per key. See ActionIdempotency.
func (m *MemoryIdempotency) Do(key, fingerprint string, fn func() (json.RawMessage, error)) (json.RawMessage, bool, error) {
	m.mu.Lock()
	if record, ok := m.lookupLocked(key); ok {
		if record.Fingerprint != fingerprint {
			m.mu.Unlock()
			return nil, false, ErrActionIdempotencyMismatch
		}
		m.mu.Unlock()
		return record.Result, true, nil
	}
	if call, running := m.running[key]; running {
		m.mu.Unlock()
		<-call.done
		if call.err != nil {
			return nil, false, call.err
		}
		if call.fingerprint != fingerprint {
			return nil, false, ErrActionIdempotencyMismatch
		}
		return call.record.Result, true, nil
	}
	call := &idempotencyCall{done: make(chan struct{}), fingerprint: fingerprint}
	m.running[key] = call
	m.mu.Unlock()

	var result json.RawMessage
	var err error
	panicked := true
	defer func() {
		var panicVal any
		if panicked {
			panicVal = recover()
			err = fmt.Errorf("%w: %v", errors.New("action panicked"), panicVal)
		}
		m.mu.Lock()
		call.err = err
		if err == nil {
			call.record = IdempotencyRecord{Fingerprint: fingerprint, Result: result, ExpiresAt: m.now().Add(idempotencyTTL)}
			m.storeLocked(key, call.record)
		}
		delete(m.running, key)
		m.mu.Unlock()
		close(call.done)
		if panicked {
			panic(panicVal)
		}
	}()

	result, err = fn()
	panicked = false
	return result, false, err
}

// lookupLocked returns a live result and drops an expired one.
func (m *MemoryIdempotency) lookupLocked(key string) (IdempotencyRecord, bool) {
	record, found := m.entries[key]
	if !found {
		return IdempotencyRecord{}, false
	}
	if !record.ExpiresAt.After(m.now()) {
		delete(m.entries, key)
		return IdempotencyRecord{}, false
	}
	return record, true
}

// storeLocked saves a result, evicting the oldest entries when full.
func (m *MemoryIdempotency) storeLocked(key string, record IdempotencyRecord) {
	if _, exists := m.entries[key]; !exists {
		m.order = append(m.order, key)
	}
	m.entries[key] = record
	for len(m.entries) > m.max && len(m.order) > 0 {
		oldest := m.order[0]
		m.order = m.order[1:]
		if _, exists := m.entries[oldest]; exists && oldest != key {
			delete(m.entries, oldest)
		}
	}
	if len(m.order) > 2*m.max {
		compacted := make([]string, 0, len(m.entries))
		seen := make(map[string]struct{}, len(m.entries))
		for _, k := range m.order {
			if _, ok := m.entries[k]; !ok {
				continue
			}
			if _, dup := seen[k]; dup {
				continue
			}
			seen[k] = struct{}{}
			compacted = append(compacted, k)
		}
		m.order = compacted
	}
}
