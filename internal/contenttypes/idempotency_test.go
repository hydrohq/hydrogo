package contenttypes

import "testing"

func TestIdempotencyStoreEvictsLeastRecentlyUsed(t *testing.T) {
	store := NewIdempotencyStore(2)
	store.Put("t", "ty", "a", "fp-a", map[string]any{"id": "1"}, 201)
	store.Put("t", "ty", "b", "fp-b", map[string]any{"id": "2"}, 201)
	// Touching "a" makes "b" the least recently used.
	if _, _, _, ok := store.Get("t", "ty", "a"); !ok {
		t.Fatal("a was not stored")
	}
	store.Put("t", "ty", "c", "fp-c", map[string]any{"id": "3"}, 201)
	if store.Len() != 2 {
		t.Fatalf("store size %d", store.Len())
	}
	if _, _, _, ok := store.Get("t", "ty", "b"); ok {
		t.Fatal("least recently used entry survived")
	}
	if record, status, fingerprint, ok := store.Get("t", "ty", "c"); !ok || status != 201 || record["id"] != "3" || fingerprint != "fp-c" {
		t.Fatalf("newest entry missing: %v %d %v", record, status, ok)
	}
	// Keys are scoped per tenant and type.
	if _, _, _, ok := store.Get("other", "ty", "c"); ok {
		t.Fatal("key leaked across tenants")
	}
}
