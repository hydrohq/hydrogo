package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/mailer"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func TestSpoolPruneValidationAndTenantEdges(t *testing.T) {
	store, tx := newSpool(t, true)
	scopeA, _ := tenant.NewScope("ta", "alpha")
	scopeB, _ := tenant.NewScope("tb", "beta")
	ctxA := tenant.WithScope(context.Background(), scopeA)
	ctxB := tenant.WithScope(context.Background(), scopeB)
	_ = ctxB
	// Also verify unscoped spool enforces tenant scope error when RequireTenantScope is true.
	if err := tx.Within(context.Background(), func(exec database.Executor) error {
		return store.Enqueue(context.Background(), exec, mailer.EmailNotification{EventKey: "u0", To: "u@example.test", Subject: "S", Body: "B"})
	}); err == nil {
		t.Fatal("expected missing tenant scope error")
	}

	// Invalid status and zero cutoff errors.
	if _, err := store.List(ctxA, "invalid", 10); err == nil {
		t.Fatal("expected invalid status error")
	}
	if _, err := store.PruneDelivered(ctxA, time.Time{}, 10); err == nil {
		t.Fatal("expected zero cutoff error")
	}
	if n, err := store.PruneDelivered(ctxA, time.Now(), 0); err != nil || n != 0 {
		t.Fatalf("limit=0 prune = (%d, %v)", n, err)
	}

	// Enqueue invalid messages fail closed.
	for _, bad := range []mailer.EmailNotification{
		{EventKey: "", To: "a@b.test", Subject: "hi"},
		{EventKey: "k", To: "not-an-email", Subject: "hi"},
		{EventKey: "k", To: "a@b.test", Subject: "bad\nline"},
	} {
		if err := tx.Within(ctxA, func(exec database.Executor) error { return store.Enqueue(ctxA, exec, bad) }); !errors.Is(err, mailer.ErrInvalidMessage) {
			t.Fatalf("Enqueue(%+v) = %v, want ErrInvalidMessage", bad, err)
		}
	}

	// Enqueue, conflict check, MaxPending=4 enforcement.
	base := mailer.EmailNotification{EventKey: "k1", To: "u@example.test", Subject: "Hello", Body: "Body1"}
	if err := tx.Within(ctxA, func(exec database.Executor) error { return store.Enqueue(ctxA, exec, base) }); err != nil {
		t.Fatal(err)
	}
	conflict := base
	conflict.Body = "Different"
	if err := tx.Within(ctxA, func(exec database.Executor) error { return store.Enqueue(ctxA, exec, conflict) }); !errors.Is(err, ErrSpoolRecord) {
		t.Fatalf("conflict enqueue = %v, want ErrSpoolRecord", err)
	}
	for _, key := range []string{"k2", "k3", "k4"} {
		msg := mailer.EmailNotification{EventKey: key, To: "u@example.test", Subject: "S", Body: "B"}
		if err := tx.Within(ctxA, func(exec database.Executor) error { return store.Enqueue(ctxA, exec, msg) }); err != nil {
			t.Fatal(err)
		}
	}
	overflow := mailer.EmailNotification{EventKey: "k5", To: "u@example.test", Subject: "S", Body: "B"}
	if err := tx.Within(ctxA, func(exec database.Executor) error { return store.Enqueue(ctxA, exec, overflow) }); !errors.Is(err, ErrSpoolFull) {
		t.Fatalf("overflow enqueue = %v, want ErrSpoolFull", err)
	}

	// Invalid worker/lease returns false cleanly.
	if _, _, ok, err := store.Claim(ctxA, "", time.Now(), time.Minute); err != nil || ok {
		t.Fatalf("empty worker claim = (%v, %v)", ok, err)
	}
	// Tenant B cannot see tenant A rows.
	if list, err := store.List(ctxB, "", 50); err != nil || len(list) != 0 {
		t.Fatalf("tenant B list = %v err=%v", list, err)
	}

	// Claim, Retry, Reclaim, FailPermanent, RetryNow, Reclaim, Delivered, PruneDelivered.
	now := time.Now().UTC().Add(-2 * time.Hour)
	// Backdate k1..k4 next_attempt_at so Claim picks immediately.
	if _, err := store.DB.ExecContext(ctxA, `UPDATE mail_spool SET next_attempt_at = ?`, spoolTime(database.SQLite, now)); err != nil {
		t.Fatal(err)
	}
	entry, tok, ok, err := store.Claim(ctxA, "w1", now.Add(time.Minute), time.Minute)
	if err != nil || !ok {
		t.Fatalf("Claim: ok=%v err=%v", ok, err)
	}
	if err := store.FailPermanent(ctxA, entry.ID, "w1", "wrong-tok", "bad"); !errors.Is(err, mailer.ErrSpoolLeaseInvalid) {
		t.Fatalf("wrong tok FailPermanent = %v", err)
	}
	if err := store.FailPermanent(ctxA, entry.ID, "w1", tok, "bounced"); err != nil {
		t.Fatal(err)
	}
	if err := store.RetryNow(ctxA, entry.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RetryNow(ctxA, "nonexistent"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("RetryNow nonexistent = %v, want ErrNoRows", err)
	}
	// Make entry the earliest row so Claim deterministically picks it.
	if _, err := store.DB.ExecContext(ctxA, `UPDATE mail_spool SET next_attempt_at = ? WHERE id = ?`, spoolTime(database.SQLite, now.Add(-time.Hour)), entry.ID); err != nil {
		t.Fatal(err)
	}
	entry2, tok2, ok, err := store.Claim(ctxA, "w1", time.Now().UTC().Add(time.Minute), time.Minute)
	if err != nil || !ok || entry2.ID != entry.ID {
		t.Fatalf("reclaim after RetryNow: ok=%v err=%v", ok, err)
	}
	deliveredAt := time.Now().UTC().Add(-48 * time.Hour)
	if err := store.Delivered(ctxA, entry2.ID, "w1", tok2, deliveredAt); err != nil {
		t.Fatal(err)
	}
	pruned, err := store.PruneDelivered(ctxA, time.Now().UTC().Add(-24*time.Hour), 200)
	if err != nil || pruned != 1 {
		t.Fatalf("PruneDelivered = (%d, %v), want (1, nil)", pruned, err)
	}

	// Helpers check.
	if (Spool{Dialect: database.Postgres}).p(2) != "$2" {
		t.Fatal("postgres placeholder mismatch")
	}
	if scanTime(time.Now().UTC()).IsZero() || !scanTime(123).IsZero() {
		t.Fatal("scanTime edge mismatch")
	}
	if scanTime([]byte(time.Now().UTC().Format(time.RFC3339Nano))).IsZero() {
		t.Fatal("scanTime bytes failed")
	}
}
