package contenttypes

import (
	"encoding/json"
	"sync"
	"testing"
	"time"
)

func TestMemoryIdempotencyPanicDoesNotDeadlock(t *testing.T) {
	m := NewMemoryIdempotency()

	var wg sync.WaitGroup
	wg.Add(1)
	panicSeen := false
	go func() {
		defer wg.Done()
		defer func() {
			if recover() != nil {
				panicSeen = true
			}
		}()
		_, _, _ = m.Do("k-panic", "fp1", func() (json.RawMessage, error) {
			panic("boom")
		})
	}()
	wg.Wait()
	if !panicSeen {
		t.Fatal("expected fn panic to propagate")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		res, replayed, err := m.Do("k-panic", "fp1", func() (json.RawMessage, error) {
			return json.RawMessage(`{"ok":true}`), nil
		})
		if err != nil || replayed || string(res) != `{"ok":true}` {
			t.Errorf("unexpected follow-up result: res=%s replayed=%v err=%v", res, replayed, err)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("MemoryIdempotency deadlocked after panic")
	}
}
