package transport

import (
	"sync/atomic"
	"testing"
	"time"
)

// A panicking notifier must not crash the process: the goroutine outlives the
// handler, so net/http's own recovery does not cover it.
func TestGoNotificationRecoversPanic(t *testing.T) {
	var after atomic.Bool
	goNotification(nil, func() { panic("notifier adapter bug") })
	goNotification(nil, func() { after.Store(true) })
	WaitNotifications()
	if !after.Load() {
		t.Fatal("notification after a panic did not run")
	}
	if len(notificationSem) != 0 {
		t.Fatalf("expected all notification semaphore slots released after WaitNotifications, got %d in use", len(notificationSem))
	}
}

func TestWaitNotificationsTimeoutAndBoundedConcurrency(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, maxConcurrentNotifications)
	for i := 0; i < maxConcurrentNotifications; i++ {
		goNotification(nil, func() {
			started <- struct{}{}
			<-release
		})
	}
	for i := 0; i < maxConcurrentNotifications; i++ {
		select {
		case <-started:
		case <-time.After(time.Second):
			t.Fatalf("only %d notification workers started", i)
		}
	}

	// Extra notification while saturated must drop without blocking or launching.
	var droppedRan atomic.Bool
	goNotification(nil, func() { droppedRan.Store(true) })

	if WaitNotificationsTimeout(25 * time.Millisecond) {
		t.Fatal("expected WaitNotificationsTimeout to return false while workers are blocked")
	}

	close(release)
	if !WaitNotificationsTimeout(2 * time.Second) {
		t.Fatal("expected WaitNotificationsTimeout to return true after release")
	}
	if droppedRan.Load() {
		t.Fatal("expected saturated notification to be dropped")
	}
}
