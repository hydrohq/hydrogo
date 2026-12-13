package contenttypes

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
)

// IdempotencyStore remembers successful write results by key so a retried
// request returns the record it already produced instead of writing again.
//
// Entries are bounded: the least recently used entry is evicted when the store
// is full, so an attacker cannot grow it without limit. It is process local
// memory; a restart forgets the keys (a retry then writes again, which the
// record's own version does not stop for creates).
type IdempotencyStore struct {
	mu      sync.Mutex
	entries map[string]*list.Element
	order   *list.List
	max     int
}

type idempotencyEntry struct {
	key         string
	fingerprint string
	record      map[string]any
	status      int
}

// DefaultIdempotencyEntries bounds the shared store the admin API uses when
// AdminAPI.Idempotency is nil.
const DefaultIdempotencyEntries = 1024

// MaxIdempotencyKeyBytes bounds an Idempotency-Key, which is stored and later
// compared, so a huge value cannot be used to exhaust memory.
const MaxIdempotencyKeyBytes = 200

var defaultIdempotency = NewIdempotencyStore(DefaultIdempotencyEntries)

// NewIdempotencyStore returns a store that keeps at most max entries.
func NewIdempotencyStore(max int) *IdempotencyStore {
	if max < 1 {
		max = DefaultIdempotencyEntries
	}
	return &IdempotencyStore{entries: make(map[string]*list.Element), order: list.New(), max: max}
}

func idempotencyStoreKey(tenantID, typeID, key string) string {
	return tenantID + "\x00" + typeID + "\x00" + key
}

// Get returns the stored result and request fingerprint for tenantID/typeID/key.
func (s *IdempotencyStore) Get(tenantID, typeID, key string) (map[string]any, int, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	element, ok := s.entries[idempotencyStoreKey(tenantID, typeID, key)]
	if !ok {
		return nil, 0, "", false
	}
	s.order.MoveToFront(element)
	entry := element.Value.(*idempotencyEntry)
	return copyRecord(entry.record), entry.status, entry.fingerprint, true
}

// Put remembers one successful result with the fingerprint of the request that
// produced it, replacing an earlier entry for the key.
func (s *IdempotencyStore) Put(tenantID, typeID, key, fingerprint string, record map[string]any, status int) {
	internal := idempotencyStoreKey(tenantID, typeID, key)
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := &idempotencyEntry{key: internal, fingerprint: fingerprint, record: copyRecord(record), status: status}
	if element, ok := s.entries[internal]; ok {
		element.Value = entry
		s.order.MoveToFront(element)
		return
	}
	s.entries[internal] = s.order.PushFront(entry)
	for s.order.Len() > s.max {
		oldest := s.order.Back()
		if oldest == nil {
			break
		}
		s.order.Remove(oldest)
		delete(s.entries, oldest.Value.(*idempotencyEntry).key)
	}
}

// Len reports the number of stored entries (for tests).
func (s *IdempotencyStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

func copyRecord(record map[string]any) map[string]any {
	result := make(map[string]any, len(record))
	for key, value := range record {
		result[key] = value
	}
	return result
}

// idempotencyKey reads the key of a write from the Idempotency-Key header or
// the payload's idempotency_key. An empty result means the request is not
// idempotent; an error means the key is unusable.
func idempotencyKey(r *http.Request, payload map[string]any) (string, error) {
	raw := payload["idempotency_key"]
	if raw != nil {
		if _, ok := raw.(string); !ok {
			return "", errIdempotencyKey
		}
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		if text, ok := raw.(string); ok {
			key = strings.TrimSpace(text)
		}
	}
	if key == "" {
		// A key that is present but blank is a mistake, not an absent key.
		if _, present := payload["idempotency_key"]; present || len(r.Header.Values("Idempotency-Key")) > 0 {
			return "", errIdempotencyKey
		}
		return "", nil
	}
	if len(key) > MaxIdempotencyKeyBytes || strings.ContainsAny(key, "\x00\r\n") {
		return "", errIdempotencyKey
	}
	return key, nil
}

var errIdempotencyKey = errors.New("invalid idempotency key")

// idempotencyFingerprint identifies the request behind a key: the target record
// (empty for a create) and the payload without the key itself. The same key
// with a different fingerprint is a conflict, never a replay.
func idempotencyFingerprint(id string, payload map[string]any) string {
	clone := make(map[string]any, len(payload))
	for field, value := range payload {
		if field == "idempotency_key" {
			continue
		}
		clone[field] = value
	}
	encoded, err := json.Marshal(clone)
	if err != nil {
		// A payload that cannot be encoded was already rejected by validation.
		return ""
	}
	hash := sha256.New()
	hash.Write([]byte(id))
	hash.Write([]byte{0})
	hash.Write(encoded)
	return hex.EncodeToString(hash.Sum(nil))
}
