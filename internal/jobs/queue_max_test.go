package jobs

import (
	"errors"
	"testing"
	"time"
)

func TestQueueNackAndGuardsMax(t *testing.T) {
	var nilQueue *Queue
	if err := nilQueue.Enqueue(Job{ID: "1", Type: "t"}); !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable, got %v", err)
	}
	if _, _, ok := nilQueue.Claim("w1", time.Now(), time.Minute); ok {
		t.Fatal("expected nil queue Claim to return false")
	}
	if err := nilQueue.Ack("1", "w1", "tok"); !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable on Ack, got %v", err)
	}
	if err := nilQueue.Nack("1", "w1", "tok", time.Now()); !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable on Nack, got %v", err)
	}
	if err := nilQueue.DeadLetter("1", "w1", "tok", "boom"); !errors.Is(err, ErrQueueUnavailable) {
		t.Fatalf("expected ErrQueueUnavailable on DeadLetter, got %v", err)
	}

	q := NewQueue(0) // clamps to 1
	if err := q.Enqueue(Job{}); !errors.Is(err, ErrJobConflict) {
		t.Fatalf("expected ErrJobConflict for empty job, got %v", err)
	}
	now := time.Now().UTC()
	if err := q.Enqueue(Job{ID: "j1", Type: "email", Payload: "a", CreatedAt: now}); err != nil {
		t.Fatalf("Enqueue j1: %v", err)
	}
	// Idempotent duplicate succeeds.
	if err := q.Enqueue(Job{ID: "j1", Type: "email", Payload: "a"}); err != nil {
		t.Fatalf("duplicate Enqueue j1: %v", err)
	}
	// Conflicting duplicate fails.
	if err := q.Enqueue(Job{ID: "j1", Type: "email", Payload: "b"}); !errors.Is(err, ErrJobConflict) {
		t.Fatalf("expected ErrJobConflict, got %v", err)
	}
	// Capacity enforced.
	if err := q.Enqueue(Job{ID: "j2", Type: "email", Payload: "c"}); !errors.Is(err, ErrQueueFull) {
		t.Fatalf("expected ErrQueueFull, got %v", err)
	}
	if _, _, ok := q.Claim("", now, time.Minute); ok {
		t.Fatal("expected empty worker Claim to fail")
	}
	if _, _, ok := q.Claim("w1", now, 0); ok {
		t.Fatal("expected zero duration Claim to fail")
	}

	job, tok, ok := q.Claim("w1", now, time.Minute)
	if !ok || job.ID != "j1" {
		t.Fatalf("Claim failed: ok=%v job=%+v", ok, job)
	}
	if err := q.NackWithError("j1", "wrong", tok, now, "err"); !errors.Is(err, ErrLeaseInvalid) {
		t.Fatalf("expected ErrLeaseInvalid, got %v", err)
	}
	retryAt := now.Add(30 * time.Second)
	if err := q.Nack("j1", "w1", tok, retryAt); err != nil {
		t.Fatalf("Nack failed: %v", err)
	}
	if _, _, ok := q.Claim("w1", now, time.Minute); ok {
		t.Fatal("expected job not yet available before retryAt")
	}
	job2, tok2, ok := q.Claim("w2", retryAt, time.Minute)
	if !ok || job2.ID != "j1" {
		t.Fatalf("re-Claim failed: ok=%v", ok)
	}
	if err := q.NackWithError("j1", "w2", tok2, retryAt, "temporary error"); err != nil {
		t.Fatalf("NackWithError failed: %v", err)
	}
	job3, tok3, ok := q.Claim("w3", retryAt, time.Minute)
	if !ok || job3.LastError != "temporary error" {
		t.Fatalf("expected LastError preserved, got ok=%v err=%q", ok, job3.LastError)
	}
	if err := q.Ack("j1", "w3", tok3); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}
}
