package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemoryStoreTwoTierAndRedisGuardsMax(t *testing.T) {
	store := NewMemoryStore(MemoryStoreOptions{})
	defer store.Close()

	store.Set("i64", int64(7), time.Minute)
	store.Set("i", 8, time.Minute)
	store.Set("u64", uint64(9), time.Minute)
	store.Set("f64", float64(10.5), time.Minute)
	store.Set("s", "hello", time.Minute)
	store.Set("b", true, time.Minute)

	for _, key := range []string{"i64", "i", "u64", "f64"} {
		if _, ok := store.GetInt64(key); !ok {
			t.Fatalf("expected GetInt64(%s) ok", key)
		}
	}
	if _, ok := store.GetInt64("s"); ok {
		t.Fatal("expected string GetInt64 to fail")
	}
	if v, ok := store.GetBool("b"); !ok || !v {
		t.Fatalf("expected GetBool(b) true, got %v %v", v, ok)
	}
	if _, ok := store.GetBool("s"); ok {
		t.Fatal("expected string GetBool to fail")
	}
	if v, ok := store.GetString("s"); !ok || v != "hello" {
		t.Fatalf("GetString = %q %v", v, ok)
	}
	if !store.Has("s") || !store.Delete("s") || store.Has("s") {
		t.Fatal("Has/Delete mismatch")
	}

	// RateLimiter AllowContext respects canceled context.
	rl := NewMemoryRateLimiter(store, "rl:", 2, time.Minute)
	if !rl.AllowContext(context.Background(), "k1") {
		t.Fatal("expected first AllowContext to pass")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if rl.AllowContext(ctx, "k1") {
		t.Fatal("expected canceled AllowContext to deny")
	}

	// Clear flushes store.
	store.Clear()
	if store.Has("b") {
		t.Fatal("expected Clear to remove entries")
	}

	// TwoTier GetOrLoadAtGeneration, Clear, Stats.
	var nilTT *TwoTier[string]
	if _, err := nilTT.GetOrLoadAtGeneration("k", 1, func() (string, error) { return "x", nil }); !errors.Is(err, ErrTwoTierUnavailable) {
		t.Fatalf("expected ErrTwoTierUnavailable, got %v", err)
	}
	nilTT.Clear()
	_ = nilTT.Stats()

	local := New[string](4, time.Minute)
	tt, err := NewTwoTier[string](local, nil)
	if err != nil {
		t.Fatal(err)
	}
	gen := local.Generation()
	v, err := tt.GetOrLoadAtGeneration("k", gen, func() (string, error) { return "val", nil })
	if err != nil || v != "val" {
		t.Fatalf("GetOrLoadAtGeneration = %q err=%v", v, err)
	}
	if v2, err := tt.GetOrLoadAtGeneration("k", gen, func() (string, error) { return "other", nil }); err != nil || v2 != "val" {
		t.Fatalf("expected cached val, got %q err=%v", v2, err)
	}
	_ = tt.Stats()
	tt.Clear()
}
