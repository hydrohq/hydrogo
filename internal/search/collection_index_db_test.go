package search_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/search"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/testmysql"
	"github.com/hydrohq/hydrogo/internal/testpostgres"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestSQLIndexDriverPostgresSearchAndRLS(t *testing.T) {
	db := testpostgres.Open(t)
	ctx := context.Background()
	if err := database.ApplyMigrations(ctx, db, database.Postgres, migrations.FS); err != nil {
		t.Fatalf("ApplyMigrations postgres: %v", err)
	}

	driver := search.SQLIndexDriver{
		DB:                 db,
		Dialect:            database.Postgres,
		RequireTenantScope: true,
	}

	suffix := fmt.Sprintf("_%d", time.Now().UnixNano())
	tenantA := "search_a" + suffix
	tenantB := "search_b" + suffix
	scopeA, err := tenant.NewScope(tenantA, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope(tenantB, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	ctxA := tenant.WithScope(ctx, scopeA)
	ctxB := tenant.WithScope(ctx, scopeB)

	// Missing tenant scope must fail closed when RequireTenantScope is true.
	if _, err := driver.Search(ctx, search.CollectionQuery{
		CollectionIDs: []string{"products"},
		Text:          "titanium",
	}); err == nil {
		t.Fatal("expected Search without tenant scope to fail closed")
	}

	now := time.Now().UTC()
	if err := driver.Upsert(ctxA,
		search.IndexDocument{TenantID: tenantA, CollectionID: "products", RecordID: "p1", Locale: "en", Status: "published", Title: "Titanium Bottle", Body: "Insulated hiking bottle", WeightTitle: 8, UpdatedAt: now},
		search.IndexDocument{TenantID: tenantA, CollectionID: "products", RecordID: "p2", Locale: "en", Status: "published", Title: "Camp Cap", Body: "Replacement lid with titanium seal", WeightTitle: 2, UpdatedAt: now},
		search.IndexDocument{TenantID: tenantA, CollectionID: "products", RecordID: "p3", Locale: "en", Status: "draft", Title: "Titanium Draft", Body: "Internal prototype bottle", WeightTitle: 5, UpdatedAt: now},
	); err != nil {
		t.Fatalf("Upsert tenant A: %v", err)
	}
	if err := driver.Upsert(ctxB,
		search.IndexDocument{TenantID: tenantB, CollectionID: "products", RecordID: "p9", Locale: "en", Status: "published", Title: "Foreign Titanium", Body: "Belongs to tenant B", WeightTitle: 6, UpdatedAt: now},
	); err != nil {
		t.Fatalf("Upsert tenant B: %v", err)
	}

	// Tenant A published search ranks weighted title first and hides drafts and tenant B.
	resA, err := driver.Search(ctxA, search.CollectionQuery{
		TenantID:      tenantA,
		CollectionIDs: []string{"products"},
		Text:          "titanium",
		Locale:        "en",
	})
	if err != nil {
		t.Fatalf("Search tenant A: %v", err)
	}
	if resA.Total != 2 || len(resA.Items) != 2 {
		t.Fatalf("expected 2 published hits in tenant A, got total=%d items=%+v", resA.Total, resA.Items)
	}
	if resA.Items[0].RecordID != "p1" || resA.Items[1].RecordID != "p2" {
		t.Fatalf("expected p1 before p2 in weighted ranking, got %+v", resA.Items)
	}

	// IncludeDrafts exposes draft p3 only in tenant A.
	withDrafts, err := driver.Search(ctxA, search.CollectionQuery{
		TenantID:      tenantA,
		CollectionIDs: []string{"products"},
		Text:          "prototype",
		IncludeDrafts: true,
	})
	if err != nil || withDrafts.Total != 1 || withDrafts.Items[0].RecordID != "p3" {
		t.Fatalf("expected draft p3 with IncludeDrafts=true, err=%v res=%+v", err, withDrafts)
	}

	// Resetting tenant A collection leaves tenant B completely intact.
	if err := driver.ResetCollection(ctxA, tenantA, "products"); err != nil {
		t.Fatalf("ResetCollection tenant A: %v", err)
	}
	afterResetA, err := driver.Search(ctxA, search.CollectionQuery{TenantID: tenantA, CollectionIDs: []string{"products"}, Text: "titanium"})
	if err != nil || afterResetA.Total != 0 {
		t.Fatalf("expected tenant A empty after reset, err=%v res=%+v", err, afterResetA)
	}
	resB, err := driver.Search(ctxB, search.CollectionQuery{TenantID: tenantB, CollectionIDs: []string{"products"}, Text: "titanium"})
	if err != nil || resB.Total != 1 || resB.Items[0].RecordID != "p9" {
		t.Fatalf("expected tenant B unaffected, err=%v res=%+v", err, resB)
	}
}

func TestSQLIndexDriverMySQLSearch(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	ctx := context.Background()

	driver := search.SQLIndexDriver{
		DB:      db,
		Dialect: database.MySQL,
	}
	now := time.Now().UTC()
	if err := driver.Upsert(ctx,
		search.IndexDocument{TenantID: "t_mysql", CollectionID: "articles", RecordID: "a1", Locale: "en", Status: "published", Title: "Titanium Guide", Body: "How to choose titanium bottles", WeightTitle: 7, UpdatedAt: now},
		search.IndexDocument{TenantID: "t_mysql", CollectionID: "articles", RecordID: "a2", Locale: "en", Status: "draft", Title: "Titanium Draft", Body: "Unpublished titanium notes", WeightTitle: 3, UpdatedAt: now},
	); err != nil {
		t.Fatalf("Upsert mysql: %v", err)
	}

	res, err := driver.Search(ctx, search.CollectionQuery{
		TenantID:      "t_mysql",
		CollectionIDs: []string{"articles"},
		Text:          "titanium",
		Locale:        "en",
	})
	if err != nil {
		t.Fatalf("Search mysql: %v", err)
	}
	if res.Total != 1 || len(res.Items) != 1 || res.Items[0].RecordID != "a1" {
		t.Fatalf("expected 1 published mysql hit a1, got %+v", res)
	}
	if err := driver.Delete(ctx, "t_mysql", "articles", "a1"); err != nil {
		t.Fatalf("Delete mysql: %v", err)
	}
	afterDelete, err := driver.Search(ctx, search.CollectionQuery{TenantID: "t_mysql", CollectionIDs: []string{"articles"}, Text: "titanium"})
	if err != nil || afterDelete.Total != 0 {
		t.Fatalf("expected 0 hits after delete, err=%v res=%+v", err, afterDelete)
	}
}
