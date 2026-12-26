package cache

import (
	"fmt"
	"testing"
	"time"
)

func TestMemoryStoreIncrRespectsMaxEntries(t *testing.T) {
	store := NewMemoryStore(MemoryStoreOptions{MaxEntries: 10})
	defer store.Close()

	for i := range 50 {
		if _, err := store.Incr(fmt.Sprintf("k-%d", i), 1, time.Minute); err != nil {
			t.Fatalf("Incr %d: %v", i, err)
		}
	}
	store.mu.RLock()
	n := len(store.items)
	store.mu.RUnlock()
	if n > 10 {
		t.Fatalf("expected Incr to stay bounded by maxEntries=10, got %d", n)
	}
}
