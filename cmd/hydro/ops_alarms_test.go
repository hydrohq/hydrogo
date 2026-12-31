package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/notify"
)

type recordingNotifySender struct {
	mu   sync.Mutex
	msgs []notify.Message
}

func (s *recordingNotifySender) Send(_ context.Context, msg notify.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.msgs = append(s.msgs, msg)
	return nil
}

func (s *recordingNotifySender) snapshot() []notify.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]notify.Message(nil), s.msgs...)
}

func TestOperationalAlarmWatcherDedupAndRecovery(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var mu sync.Mutex
	readyErr := errors.New("db unreachable")
	ready := func(context.Context) error {
		mu.Lock()
		defer mu.Unlock()
		return readyErr
	}

	app := &serveApp{}
	sender := &recordingNotifySender{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.runOperationalAlarmWatcher(ctx, sender, 15*time.Millisecond, ready)
	}()

	// Wait for at least 3 ticks while failing: must send only ONE alert.
	time.Sleep(85 * time.Millisecond)
	msgs := sender.snapshot()
	if len(msgs) != 1 || !strings.Contains(msgs[0].Body, "readiness_failed") {
		t.Fatalf("expected 1 deduplicated critical alert, got %#v", msgs)
	}

	// Recover readiness and wait for recovery message.
	mu.Lock()
	readyErr = nil
	mu.Unlock()
	time.Sleep(60 * time.Millisecond)
	cancel()
	<-done

	msgs = sender.snapshot()
	if len(msgs) != 2 || !strings.Contains(strings.ToLower(msgs[1].Title), "recovered") {
		t.Fatalf("expected alert + recovery (2 messages), got %#v", msgs)
	}
}
