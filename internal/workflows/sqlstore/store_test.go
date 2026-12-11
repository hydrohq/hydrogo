package sqlstore_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/testmysql"
	"github.com/hydrohq/hydrogo/internal/workflows"
	"github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestSQLiteWorkflowStoreTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "wf-tenant.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	runWorkflowStoreContract(t, sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true})
}

func TestPostgresWorkflowStoreTenantIsolation(t *testing.T) {
	dsn := os.Getenv("HYDRO_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("HYDRO_TEST_POSTGRES_URL is not set")
	}
	ctx := context.Background()
	db, err := database.Open(ctx, database.Postgres, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.Postgres, migrations.FS); err != nil {
		t.Fatal(err)
	}
	runWorkflowStoreContract(t, sqlstore.Store{DB: db, Dialect: database.Postgres, RequireTenantScope: true})
}

func TestMySQLWorkflowStoreTenantIsolation(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	runWorkflowStoreContract(t, sqlstore.Store{DB: db, Dialect: database.MySQL, RequireTenantScope: true})
}

func runWorkflowStoreContract(t *testing.T, store sqlstore.Store) {
	t.Helper()
	now := time.Now().UTC()
	suffix := fmt.Sprintf("_%d", now.UnixNano())
	tenantA := "tenant-a" + suffix
	tenantB := "tenant-b" + suffix
	sharedEvt := "evt-shared" + suffix

	scopeA, err := tenant.NewScope(tenantA, tenantA)
	if err != nil {
		t.Fatal(err)
	}
	scopeB, err := tenant.NewScope(tenantB, tenantB)
	if err != nil {
		t.Fatal(err)
	}
	ctxA := tenant.WithScope(context.Background(), scopeA)
	ctxB := tenant.WithScope(context.Background(), scopeB)

	// Missing tenant context must fail closed.
	if _, _, err := store.CreateRun(context.Background(), workflows.Run{
		ID: "wfr_fail" + suffix, WorkflowID: "wf", Status: workflows.StatusPending, PayloadJSON: "{}", StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	}); err == nil {
		t.Fatal("expected error without tenant context")
	}

	runA, created, err := store.CreateRun(ctxA, workflows.Run{
		ID: "wfr_a1" + suffix, WorkflowID: "welcome", TriggerEventID: sharedEvt, Status: workflows.StatusPending,
		PayloadJSON: `{"a":1}`, StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || !created {
		t.Fatalf("CreateRun A created=%v err=%v", created, err)
	}

	// Tenant B with same trigger_event_id gets its own isolated run.
	runB, created, err := store.CreateRun(ctxB, workflows.Run{
		ID: "wfr_b1" + suffix, WorkflowID: "welcome", TriggerEventID: sharedEvt, Status: workflows.StatusPending,
		PayloadJSON: `{"b":1}`, StateJSON: "{}", NextRunAt: now, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil || !created {
		t.Fatalf("CreateRun B created=%v err=%v", created, err)
	}

	// Cross-tenant read must return ErrRunNotFound.
	if _, err := store.GetRun(ctxB, runA.ID); !errors.Is(err, workflows.ErrRunNotFound) {
		t.Fatalf("expected ErrRunNotFound for cross-tenant GetRun, got %v", err)
	}
	listA, err := store.ListRuns(ctxA, workflows.ListRunsFilter{})
	if err != nil || len(listA) != 1 || listA[0].ID != runA.ID {
		t.Fatalf("ListRuns A = %+v err=%v", listA, err)
	}
	listB, err := store.ListRuns(ctxB, workflows.ListRunsFilter{})
	if err != nil || len(listB) != 1 || listB[0].ID != runB.ID {
		t.Fatalf("ListRuns B = %+v err=%v", listB, err)
	}
}
