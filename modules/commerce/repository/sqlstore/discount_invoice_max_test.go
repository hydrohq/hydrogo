package sqlstore

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

func TestDiscountAndInvoiceStoreMax(t *testing.T) {
	if got := trimRunes("abcdef", 3); got != "abc" {
		t.Fatalf("trimRunes = %q", got)
	}
	if got := trimRunes("abc", 10); got != "abc" {
		t.Fatalf("trimRunes short = %q", got)
	}
	if got := trimRunes("şğıöüç", 2); got != "şğ" {
		t.Fatalf("trimRunes utf8 = %q", got)
	}

	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "comm_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := Store{Dialect: database.SQLite}
	now := time.Now().UTC()
	dc := commerce.DiscountCode{
		ID:            "dc-max-1",
		Code:          "MAX10",
		Kind:          commerce.DiscountPercent,
		Value:         10,
		Active:        true,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := store.CreateDiscountCode(ctx, db, dc); err != nil {
		t.Fatalf("CreateDiscountCode: %v", err)
	}
	list, err := store.ListDiscountCodes(ctx, db, 10, 0)
	if err != nil || len(list) != 1 || list[0].Code != "MAX10" {
		t.Fatalf("ListDiscountCodes: %+v err=%v", list, err)
	}
	ok, err := store.SetDiscountCodeActive(ctx, db, "dc-max-1", false)
	if err != nil || !ok {
		t.Fatalf("SetDiscountCodeActive: ok=%v err=%v", ok, err)
	}
	ok, err = store.SetDiscountCodeActive(ctx, db, "missing", true)
	if err != nil || ok {
		t.Fatalf("SetDiscountCodeActive missing: ok=%v err=%v", ok, err)
	}
	if err := store.ReleaseDiscountCode(ctx, db, "MAX10"); err != nil {
		t.Fatalf("ReleaseDiscountCode: %v", err)
	}

	due, err := store.ListOrdersDueForAutoInvoice(ctx, db, now, 10)
	if err != nil || len(due) != 0 {
		t.Fatalf("ListOrdersDueForAutoInvoice: len=%d err=%v", len(due), err)
	}
	expired, err := store.ListExpiredPendingOrders(ctx, db, now, now, now, 10)
	if err != nil || len(expired) != 0 {
		t.Fatalf("ListExpiredPendingOrders: len=%d err=%v", len(expired), err)
	}
}
