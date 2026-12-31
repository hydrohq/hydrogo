package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/jobs"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestQueueAdapterAndDeadLetterLifecycleMax(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "jobs_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := Store{Dialect: database.SQLite, MaxEntries: 100}
	q := Queue{Store: store, DB: db}
	now := time.Now().UTC()

	// Exercise JobSummaryOf.
	summary := JobSummaryOf(jobs.Job{ID: "s1", Type: "mail", Payload: "{}", AvailableAt: now, CreatedAt: now, Attempts: 2, DeadLettered: true, LastError: "boom"})
	if summary.ID != "s1" || !summary.DeadLettered || summary.LastError != "boom" {
		t.Fatalf("unexpected JobSummaryOf: %+v", summary)
	}

	// Enqueue -> Claim -> Nack -> Claim -> NackWithError -> Claim -> Ack.
	if err := q.Enqueue(ctx, jobs.Job{ID: "j-ack", Type: "email", Payload: `{"to":"a@b.c"}`, AvailableAt: now, CreatedAt: now}); err != nil {
		t.Fatalf("Queue.Enqueue: %v", err)
	}
	got, tok, ok, err := q.Claim(ctx, "w1", now, time.Minute)
	if err != nil || !ok || got.ID != "j-ack" {
		t.Fatalf("Queue.Claim: ok=%v got=%+v err=%v", ok, got, err)
	}
	if err := q.Nack(ctx, got.ID, "w1", tok, now); err != nil {
		t.Fatalf("Queue.Nack: %v", err)
	}
	got2, tok2, ok, err := q.Claim(ctx, "w2", now, time.Minute)
	if err != nil || !ok || got2.ID != "j-ack" {
		t.Fatalf("Queue.Claim 2: ok=%v err=%v", ok, err)
	}
	if err := q.NackWithError(ctx, got2.ID, "w2", tok2, now, "transient"); err != nil {
		t.Fatalf("Queue.NackWithError: %v", err)
	}
	got3, tok3, ok, err := q.Claim(ctx, "w3", now, time.Minute)
	if err != nil || !ok || got3.LastError != "transient" {
		t.Fatalf("Queue.Claim 3: ok=%v lastErr=%q err=%v", ok, got3.LastError, err)
	}
	if err := q.Ack(ctx, got3.ID, "w3", tok3); err != nil {
		t.Fatalf("Queue.Ack: %v", err)
	}

	// DeadLetter -> ListDeadLetters -> RequeueDeadLetter -> Claim -> DeadLetter -> PurgeDeadLetters.
	if err := q.Enqueue(ctx, jobs.Job{ID: "j-dlq", Type: "email", Payload: `{}`, AvailableAt: now, CreatedAt: now}); err != nil {
		t.Fatalf("Queue.Enqueue dlq: %v", err)
	}
	dlqJob, dlqTok, ok, err := q.Claim(ctx, "w1", now, time.Minute)
	if err != nil || !ok || dlqJob.ID != "j-dlq" {
		t.Fatalf("Claim dlq: ok=%v err=%v", ok, err)
	}
	if err := q.DeadLetter(ctx, dlqJob.ID, "w1", dlqTok, "permanent"); err != nil {
		t.Fatalf("Queue.DeadLetter: %v", err)
	}
	dead, err := store.ListDeadLetters(ctx, db, 10)
	if err != nil || len(dead) != 1 || dead[0].ID != "j-dlq" {
		t.Fatalf("ListDeadLetters: len=%d err=%v", len(dead), err)
	}
	if err := store.RequeueDeadLetter(ctx, db, "j-dlq", now); err != nil {
		t.Fatalf("RequeueDeadLetter: %v", err)
	}
	reJob, reTok, ok, err := q.Claim(ctx, "w2", now, time.Minute)
	if err != nil || !ok || reJob.ID != "j-dlq" {
		t.Fatalf("re-Claim dlq: ok=%v err=%v", ok, err)
	}
	if err := q.DeadLetter(ctx, reJob.ID, "w2", reTok, "again"); err != nil {
		t.Fatalf("DeadLetter 2: %v", err)
	}
	purged, err := store.PurgeDeadLetters(ctx, db, now.Add(time.Hour), 10)
	if err != nil || purged != 1 {
		t.Fatalf("PurgeDeadLetters: purged=%d err=%v", purged, err)
	}

	// Non-SQLite helper formatting branches.
	pgStore := Store{Dialect: database.Postgres}
	if pgStore.p(2) != "$2" {
		t.Fatalf("unexpected postgres placeholder: %q", pgStore.p(2))
	}
	myStore := Store{Dialect: database.MySQL}
	if _, ok := myStore.dbTime(now).(time.Time); !ok {
		t.Fatal("expected time.Time for MySQL dbTime")
	}
	if _, err := parseTime(now); err != nil {
		t.Fatalf("parseTime(time.Time): %v", err)
	}
	if _, err := parseTime([]byte(now.Format(time.RFC3339Nano))); err != nil {
		t.Fatalf("parseTime([]byte): %v", err)
	}
	if _, err := parseTime(123); err == nil {
		t.Fatal("expected error for invalid parseTime type")
	}
}
