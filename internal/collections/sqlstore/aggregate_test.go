package sqlstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/testpostgres"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestAggregateRecordsAndGroupBy(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "aggregate_test.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	service := collections.Service{Repository: Store{DB: db, Dialect: database.SQLite}}
	colID := "orders"
	schema := collections.Schema{
		ID:    colID,
		Label: "Orders",
		Fields: []collections.Field{
			{ID: "category", Label: "Category", Kind: collections.Text},
			{ID: "status", Label: "Status", Kind: collections.Text},
			{ID: "total", Label: "Total", Kind: collections.Number},
			{ID: "rating", Label: "Rating", Kind: collections.Number},
			{ID: "ordered_at", Label: "Ordered At", Kind: collections.DateTime},
		},
	}
	if err := service.CreateSchema(ctx, schema); err != nil {
		t.Fatal(err)
	}

	orders := []map[string]any{
		{"category": "electronics", "status": "completed", "total": 100.1, "rating": 5.0, "ordered_at": "2026-01-15T10:00:00Z"},
		{"category": "electronics", "status": "completed", "total": 200.2, "rating": 3.0, "ordered_at": "2026-01-20T10:00:00Z"},
		{"category": "electronics", "status": "pending", "total": 50.0, "rating": 4.0, "ordered_at": "2026-02-05T10:00:00Z"},
		{"category": "clothing", "status": "completed", "total": 80.0, "rating": 4.0, "ordered_at": "2026-02-10T10:00:00Z"},
		{"category": "clothing", "status": "pending", "total": 20.0, "rating": 2.0, "ordered_at": "2026-02-11T10:00:00Z"},
	}
	for _, o := range orders {
		if _, err := service.CreateRecord(ctx, colID, o); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Total aggregation without group by (exact decimal: 100.1 + 200.2 + 50 + 80 + 20 = 450.3)
	totAgg := collections.AggregateQuery{
		Aggregates: []collections.AggregateSpec{
			{Func: collections.AggCount, Alias: "count"},
			{Func: collections.AggSum, Field: "total", Alias: "sum_total"},
			{Func: collections.AggAvg, Field: "rating", Alias: "avg_rating"},
			{Func: collections.AggMin, Field: "total", Alias: "min_total"},
			{Func: collections.AggMax, Field: "total", Alias: "max_total"},
		},
	}
	res, err := service.AggregateRecords(ctx, colID, totAgg)
	if err != nil {
		t.Fatalf("AggregateRecords total: %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("expected 1 result, got %d", len(res))
	}
	row := res[0]
	if count, ok := row["count"].(int64); !ok || count != 5 {
		t.Errorf("expected count 5, got %v (%T)", row["count"], row["count"])
	}
	if sum, ok := row["sum_total"].(string); !ok || sum != "450.3" {
		t.Errorf("expected exact sum_total \"450.3\", got %v (%T)", row["sum_total"], row["sum_total"])
	}
	if avg, ok := row["avg_rating"].(string); !ok || avg != "3.6" {
		t.Errorf("expected avg_rating \"3.6\", got %v (%T)", row["avg_rating"], row["avg_rating"])
	}
	if min, ok := row["min_total"].(string); !ok || min != "20" {
		t.Errorf("expected min_total \"20\", got %v (%T)", row["min_total"], row["min_total"])
	}
	if max, ok := row["max_total"].(string); !ok || max != "200.2" {
		t.Errorf("expected max_total \"200.2\", got %v (%T)", row["max_total"], row["max_total"])
	}

	// 2. Group by category + date_trunc(month, ordered_at)
	grpAgg := collections.AggregateQuery{
		Aggregates: []collections.AggregateSpec{
			{Func: collections.AggCount, Alias: "count"},
			{Func: collections.AggSum, Field: "total", Alias: "sum_total"},
		},
		GroupBySpecs: []collections.GroupBySpec{
			{Field: "category", Alias: "category"},
			{Field: "ordered_at", DateTrunc: collections.TruncMonth, Alias: "ordered_at"},
		},
	}
	resGrp, err := service.AggregateRecords(ctx, colID, grpAgg)
	if err != nil {
		t.Fatalf("AggregateRecords group_by: %v", err)
	}
	if len(resGrp) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(resGrp))
	}
	cloth := resGrp[0]
	grpCloth, _ := cloth["group"].(map[string]any)
	if grpCloth["category"] != "clothing" || grpCloth["ordered_at"] != "2026-02-01" {
		t.Errorf("expected clothing / 2026-02-01 first, got %+v", grpCloth)
	}
	if count, _ := cloth["count"].(int64); count != 2 {
		t.Errorf("clothing count want 2, got %v", count)
	}
	if sum, _ := cloth["sum_total"].(string); sum != "100" {
		t.Errorf("clothing sum want \"100\", got %v", sum)
	}

	// 3. Filtered aggregate (status = 'completed')
	fltAgg := collections.AggregateQuery{
		Where: []collections.Condition{
			{Field: "status", Op: collections.Equals, Typed: "completed"},
		},
		Aggregates: []collections.AggregateSpec{
			{Func: collections.AggCount, Alias: "count"},
			{Func: collections.AggSum, Field: "total", Alias: "sum_total"},
		},
	}
	resFlt, err := service.AggregateRecords(ctx, colID, fltAgg)
	if err != nil {
		t.Fatalf("AggregateRecords filtered: %v", err)
	}
	if len(resFlt) != 1 {
		t.Fatalf("expected 1 result, got %d", len(resFlt))
	}
	if count, _ := resFlt[0]["count"].(int64); count != 3 {
		t.Errorf("completed count want 3, got %v", count)
	}
	if sum, _ := resFlt[0]["sum_total"].(string); sum != "380.3" {
		t.Errorf("completed sum want \"380.3\", got %v", sum)
	}
}

func TestAggregateTenantIsolationSQLite(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "agg_tenant.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	svc := collections.Service{Repository: store}

	scopeA, err := tenant.NewScope("tenant_a", "a")
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope("tenant_b", "b")
	if err != nil {
		t.Fatal(err)
	}
	ctxA := tenant.WithScope(ctx, scopeA)
	ctxB := tenant.WithScope(ctx, scopeB)
	schema := collections.Schema{
		ID:    "invoices",
		Label: "Invoices",
		Fields: []collections.Field{
			{ID: "status", Label: "Status", Kind: collections.Text},
			{ID: "amount", Label: "Amount", Kind: collections.Number},
		},
	}
	for _, c := range []context.Context{ctxA, ctxB} {
		if err := svc.CreateSchema(c, schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateRecord(ctxA, "invoices", map[string]any{"status": "paid", "amount": 0.1}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctxA, "invoices", map[string]any{"status": "paid", "amount": 0.2}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctxB, "invoices", map[string]any{"status": "paid", "amount": 999.99}); err != nil {
		t.Fatal(err)
	}

	resA, err := svc.AggregateRecords(ctxA, "invoices", collections.AggregateQuery{
		Aggregates: []collections.AggregateSpec{
			{Func: collections.AggCount, Alias: "count"},
			{Func: collections.AggSum, Field: "amount", Alias: "sum_amount"},
		},
	})
	if err != nil {
		t.Fatalf("tenant A aggregate: %v", err)
	}
	if len(resA) != 1 || resA[0]["count"].(int64) != 2 || resA[0]["sum_amount"] != "0.3" {
		t.Fatalf("tenant A leaked or miscalculated: %+v", resA)
	}
}

func TestAggregatePostgresRLS(t *testing.T) {
	ctx := context.Background()
	db := testpostgres.Open(t)
	if err := database.ApplyMigrations(ctx, db, database.Postgres, migrations.FS); err != nil {
		t.Fatal(err)
	}

	store := Store{DB: db, Dialect: database.Postgres, RequireTenantScope: true}
	svc := collections.Service{Repository: store}

	scopeA, err := tenant.NewScope("pg_tenant_a", "a")
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope("pg_tenant_b", "b")
	if err != nil {
		t.Fatal(err)
	}
	ctxA := tenant.WithScope(ctx, scopeA)
	ctxB := tenant.WithScope(ctx, scopeB)
	schema := collections.Schema{
		ID:    "deals",
		Label: "Deals",
		Fields: []collections.Field{
			{ID: "stage", Label: "Stage", Kind: collections.Text},
			{ID: "amount", Label: "Amount", Kind: collections.Number},
		},
	}
	for _, c := range []context.Context{ctxA, ctxB} {
		if err := svc.CreateSchema(c, schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.CreateRecord(ctxA, "deals", map[string]any{"stage": "won", "amount": 0.1}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctxA, "deals", map[string]any{"stage": "won", "amount": 0.2}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateRecord(ctxB, "deals", map[string]any{"stage": "won", "amount": 5000.0}); err != nil {
		t.Fatal(err)
	}

	resA, err := svc.AggregateRecords(ctxA, "deals", collections.AggregateQuery{
		Aggregates: []collections.AggregateSpec{
			{Func: collections.AggCount, Alias: "count"},
			{Func: collections.AggSum, Field: "amount", Alias: "sum_amount"},
		},
		GroupBySpecs: []collections.GroupBySpec{{Field: "stage", Alias: "stage"}},
	})
	if err != nil {
		t.Fatalf("PG RLS aggregate: %v", err)
	}
	if len(resA) != 1 {
		t.Fatalf("expected 1 group for tenant A, got %d: %+v", len(resA), resA)
	}
	if resA[0]["count"] != int64(2) || resA[0]["sum_amount"] != "0.3" {
		t.Fatalf("PG RLS cross-tenant leak or precision error: %+v", resA[0])
	}
}
