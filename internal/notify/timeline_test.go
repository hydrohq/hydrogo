package notify

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func TestOutboxTimelineCorrelationRedactionAndRetry(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, "file:notify-timeline?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Exec(`CREATE TABLE notification_outbox (
		id TEXT PRIMARY KEY,
		channel TEXT NOT NULL,
		payload TEXT NOT NULL,
		attempts INTEGER NOT NULL DEFAULT 0,
		next_attempt_at TEXT NOT NULL,
		sent_at TEXT,
		last_error TEXT NOT NULL DEFAULT '',
		tenant_id TEXT NOT NULL DEFAULT '',
		collection_id TEXT NOT NULL DEFAULT '',
		record_id TEXT NOT NULL DEFAULT ''
	)`)
	if err != nil {
		t.Fatal(err)
	}

	store := OutboxStore{Dialect: database.SQLite, RequireTenantScope: true}
	scopeA, _ := tenant.NewScope("tenant-a", "tenant-a")
	scopeB, _ := tenant.NewScope("tenant-b", "tenant-b")
	ctxA := tenant.WithScope(ctx, scopeA)
	ctxB := tenant.WithScope(ctx, scopeB)

	if err := store.enqueueNotification(ctxA, db, NotificationRequest{
		Channel:   ChannelEmail,
		Recipient: "alice@example.com",
		Subject:   "Invoice ready",
		Metadata:  map[string]string{"collection": "customers", "record_id": "cust_1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.enqueueNotification(ctxA, db, NotificationRequest{
		Channel:   ChannelSMS,
		Recipient: "+905551234567",
		Category:  "transactional",
		Metadata:  map[string]string{"collection": "customers", "record_id": "cust_1"},
	}); err != nil {
		t.Fatal(err)
	}

	// Mark email sent and SMS failed with a secret token in error text
	now := time.Now().UTC().Format(time.RFC3339Nano)
	_, err = db.Exec(`UPDATE notification_outbox SET sent_at = ? WHERE channel = 'email'`, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`UPDATE notification_outbox SET attempts = 3, last_error = ? WHERE channel = 'sms'`, "gateway rejected token=supersecret123 at https://sms.example.com/api?key=xyz")
	if err != nil {
		t.Fatal(err)
	}

	// Tenant B must see 0 rows
	itemsB, totalB, err := store.ListByRecord(ctxB, db, "customers", "cust_1", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if totalB != 0 || len(itemsB) != 0 {
		t.Fatalf("tenant B leaked tenant A comms: %+v", itemsB)
	}

	itemsA, totalA, err := store.ListByRecord(ctxA, db, "customers", "cust_1", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if totalA != 2 || len(itemsA) != 2 {
		t.Fatalf("expected 2 items, got %d (%+v)", totalA, itemsA)
	}

	var smsID string
	for _, it := range itemsA {
		switch it.Channel {
		case "email":
			if it.Status != "sent" || it.RecipientMasked != "al***@example.com" || it.CanRetry {
				t.Fatalf("unexpected email item: %+v", it)
			}
		case "sms":
			smsID = it.ID
			if it.Status != "failed" || it.RecipientMasked != "***4567" || !it.CanRetry {
				t.Fatalf("unexpected sms item: %+v", it)
			}
			if strings.Contains(it.LastError, "supersecret123") || strings.Contains(it.LastError, "key=xyz") {
				t.Fatalf("error leaked secret: %q", it.LastError)
			}
		}
	}

	// Retry failed SMS -> becomes queued with attempts=0
	if err := store.RetryByRecord(ctxA, db, "customers", "cust_1", smsID); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	after, _, err := store.ListByRecord(ctxA, db, "customers", "cust_1", 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range after {
		if it.ID == smsID && (it.Status != "queued" || it.Attempts != 0 || it.CanRetry) {
			t.Fatalf("expected retried sms to be queued, got %+v", it)
		}
	}
}
