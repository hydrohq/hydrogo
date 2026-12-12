package contenttypes

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"sort"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo/internal/tenant"
)

const (
	defaultIdempotencyTTL = 15 * time.Minute
	maxIdempotencyEntries = 1024
)

var (
	errInvalidDryRunToken  = errors.New("dry_run_token is invalid or expired")
	errIdempotencyConflict = errors.New("idempotency key or dry_run_token does not match payload")
)

// ImportIdempotencyStore tracks dry-run tokens and idempotency keys for
// content-type imports with tenant isolation and concurrency coordination.
type ImportIdempotencyStore struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	entries map[string]*importIdempotencyEntry
}

type importIdempotencyEntry struct {
	key         string
	kind        string // "token" or "idem"
	payloadHash string
	payloads    []map[string]any
	state       string // "ready", "in_progress", "completed"
	done        chan struct{}
	status      int
	body        map[string]any
	createdAt   time.Time
	expiresAt   time.Time
}

// NewImportStore constructs a bounded, tenant-isolated idempotency store for
// dry-run tokens and Idempotency-Key headers.
func NewImportStore() *ImportIdempotencyStore {
	return &ImportIdempotencyStore{
		ttl:     defaultIdempotencyTTL,
		now:     time.Now,
		entries: make(map[string]*importIdempotencyEntry),
	}
}

func importTenantID(ctx context.Context) string {
	if scope, err := tenant.FromContext(ctx); err == nil && scope.TenantID != "" {
		return scope.TenantID
	}
	return "default"
}

func importStoreKey(ctx context.Context, typeID, kind, rawKey string) string {
	return importTenantID(ctx) + "\x00" + typeID + "\x00" + kind + "\x00" + rawKey
}

func computeImportHash(typeID string, columns []Field, rows [][]string) string {
	h := sha256.New()
	_, _ = h.Write([]byte(typeID))
	_, _ = h.Write([]byte{0})
	for _, col := range columns {
		_, _ = h.Write([]byte(col.ID))
		_, _ = h.Write([]byte{1})
	}
	_, _ = h.Write([]byte{0})
	for _, row := range rows {
		for _, cell := range row {
			_, _ = h.Write([]byte(cell))
			_, _ = h.Write([]byte{2})
		}
		_, _ = h.Write([]byte{3})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func computePayloadsHash(typeID string, payloads []map[string]any) string {
	encoded, _ := json.Marshal(payloads)
	sum := sha256.Sum256(append([]byte(typeID+"\x00"), encoded...))
	return hex.EncodeToString(sum[:])
}

func (s *ImportIdempotencyStore) evictLocked(now time.Time) {
	for k, entry := range s.entries {
		if entry.state != "in_progress" && now.After(entry.expiresAt) {
			delete(s.entries, k)
		}
	}
	if len(s.entries) < maxIdempotencyEntries {
		return
	}
	type aged struct {
		key       string
		createdAt time.Time
	}
	candidates := make([]aged, 0, len(s.entries))
	for k, entry := range s.entries {
		if entry.state != "in_progress" {
			candidates = append(candidates, aged{key: k, createdAt: entry.createdAt})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].createdAt.Before(candidates[j].createdAt)
	})
	for len(s.entries) >= maxIdempotencyEntries && len(candidates) > 0 {
		delete(s.entries, candidates[0].key)
		candidates = candidates[1:]
	}
}

func (s *ImportIdempotencyStore) registerDryRun(ctx context.Context, typeID, payloadHash string, payloads []map[string]any) (string, time.Time) {
	var raw [24]byte
	_, _ = rand.Read(raw[:])
	token := hex.EncodeToString(raw[:])

	now := s.now().UTC()
	expiresAt := now.Add(s.ttl)
	storeKey := importStoreKey(ctx, typeID, "token", token)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.evictLocked(now)
	s.entries[storeKey] = &importIdempotencyEntry{
		key:         storeKey,
		kind:        "token",
		payloadHash: payloadHash,
		payloads:    clonePayloads(payloads),
		state:       "ready",
		createdAt:   now,
		expiresAt:   expiresAt,
	}
	return token, expiresAt
}

type commitLease struct {
	store    *ImportIdempotencyStore
	entry    *importIdempotencyEntry
	replay   bool
	status   int
	body     map[string]any
	payloads []map[string]any
}

func (l *commitLease) finish(status int, body map[string]any, ok bool) {
	if l == nil || l.replay {
		return
	}
	l.store.mu.Lock()
	defer l.store.mu.Unlock()
	if ok {
		l.entry.state = "completed"
		l.entry.status = status
		l.entry.body = maps.Clone(body)
	} else if l.entry.kind == "token" {
		l.entry.state = "ready"
	} else {
		delete(l.store.entries, l.entry.key)
	}
	if l.entry.done != nil {
		close(l.entry.done)
		l.entry.done = nil
	}
}

func (s *ImportIdempotencyStore) acquireCommit(ctx context.Context, typeID, kind, rawKey, payloadHash string) (*commitLease, error) {
	storeKey := importStoreKey(ctx, typeID, kind, rawKey)
	for {
		now := s.now().UTC()
		s.mu.Lock()
		s.evictLocked(now)
		entry, exists := s.entries[storeKey]
		if !exists {
			if kind == "token" {
				s.mu.Unlock()
				return nil, errInvalidDryRunToken
			}
			entry = &importIdempotencyEntry{
				key:         storeKey,
				kind:        kind,
				payloadHash: payloadHash,
				state:       "in_progress",
				done:        make(chan struct{}),
				createdAt:   now,
				expiresAt:   now.Add(s.ttl),
			}
			s.entries[storeKey] = entry
			s.mu.Unlock()
			return &commitLease{store: s, entry: entry}, nil
		}

		if payloadHash != "" && entry.payloadHash != "" && entry.payloadHash != payloadHash {
			s.mu.Unlock()
			return nil, errIdempotencyConflict
		}

		switch entry.state {
		case "completed":
			replayed := maps.Clone(entry.body)
			replayed["idempotent_replay"] = true
			status := entry.status
			s.mu.Unlock()
			return &commitLease{replay: true, status: status, body: replayed}, nil
		case "in_progress":
			done := entry.done
			s.mu.Unlock()
			if done == nil {
				continue
			}
			select {
			case <-done:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case "ready":
			entry.state = "in_progress"
			entry.done = make(chan struct{})
			payloads := clonePayloads(entry.payloads)
			s.mu.Unlock()
			return &commitLease{store: s, entry: entry, payloads: payloads}, nil
		default:
			s.mu.Unlock()
			return nil, errInvalidDryRunToken
		}
	}
}

func clonePayloads(src []map[string]any) []map[string]any {
	out := make([]map[string]any, len(src))
	for i, item := range src {
		out[i] = maps.Clone(item)
	}
	return out
}
