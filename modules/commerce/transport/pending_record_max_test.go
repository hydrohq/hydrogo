package transport

import (
	"testing"
	"time"
)

func TestPendingOrderTrackerRecordMax(t *testing.T) {
	var nilTracker *PendingOrderTracker
	nilTracker.Record("127.0.0.1", "ord-0", time.Now())

	tracker := NewPendingOrderTracker()
	tracker.Record("127.0.0.1", "ord-1", time.Now())
	tracker.mu.Lock()
	got := len(tracker.orders["127.0.0.1"])
	tracker.mu.Unlock()
	if got != 1 {
		t.Fatalf("expected 1 recorded pending order, got %d", got)
	}
}
