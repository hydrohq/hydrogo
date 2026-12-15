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

func TestSQLiteDefinitionStoreContract(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "defs-contract.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	runDefinitionStoreContract(t, sqlstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true})
}

func TestPostgresDefinitionStoreContract(t *testing.T) {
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
	runDefinitionStoreContract(t, sqlstore.Store{DB: db, Dialect: database.Postgres, RequireTenantScope: true})
}

func TestMySQLDefinitionStoreContract(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	runDefinitionStoreContract(t, sqlstore.Store{DB: db, Dialect: database.MySQL, RequireTenantScope: true})
}

func runDefinitionStoreContract(t *testing.T, store sqlstore.Store) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Millisecond)
	suffix := fmt.Sprintf("_%d", now.UnixNano())
	scopeA, _ := tenant.NewScope("def-a"+suffix, "def-a"+suffix)
	scopeB, _ := tenant.NewScope("def-b"+suffix, "def-b"+suffix)
	ctxA := tenant.WithScope(context.Background(), scopeA)
	ctxB := tenant.WithScope(context.Background(), scopeB)
	unscoped := context.Background()

	// Missing tenant scope fails closed.
	if _, err := store.ListDefinitions(unscoped); err == nil {
		t.Fatal("ListDefinitions without tenant scope should fail")
	}
	if _, err := store.CreateDefinition(unscoped, workflows.Definition{ID: "x", Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "1m"}}}, "a", now); err == nil {
		t.Fatal("CreateDefinition without tenant scope should fail")
	}

	draftV1 := workflows.Definition{
		ID:          "lead_followup" + suffix,
		Name:        "Chase Leads",
		Description: "v1 draft",
		Trigger:     workflows.Trigger{Event: "order.paid", Manual: true},
		Steps: []workflows.Step{
			{ID: "wait_step", Action: "delay", Duration: ""}, // invalid duration in initial draft
		},
	}

	created, err := store.CreateDefinition(ctxA, draftV1, "admin@example.com", now)
	if err != nil {
		t.Fatalf("CreateDefinition: %v", err)
	}
	if created.DraftVersion != 1 || created.PublishedVersion != 0 || created.Enabled {
		t.Fatalf("unexpected initial definition metadata: %+v", created)
	}

	// Duplicate ID inside same tenant fails with ErrDefinitionConflict.
	if _, err := store.CreateDefinition(ctxA, draftV1, "admin@example.com", now); !errors.Is(err, workflows.ErrDefinitionConflict) {
		t.Fatalf("expected ErrDefinitionConflict, got %v", err)
	}

	// Cannot enable before publishing.
	if _, err := store.SetEnabled(ctxA, created.ID, true, "admin@example.com", now); !errors.Is(err, workflows.ErrDefinitionNotPublished) {
		t.Fatalf("expected ErrDefinitionNotPublished, got %v", err)
	}

	// Publishing invalid draft fails with *ValidationError.
	if _, _, err := store.PublishDefinition(ctxA, created.ID, 1, "admin@example.com", now); err == nil {
		t.Fatal("expected publish to fail on empty delay duration")
	}

	// UpdateDraft with stale version fails CAS.
	fixed := draftV1
	fixed.Steps = []workflows.Step{
		{ID: "wait_step", Action: "delay", Duration: "10m", Next: "notify"},
		{ID: "notify", Action: "mail.send", To: "ops@example.com", Subject: "Follow up", Text: "hi"},
	}
	if _, err := store.UpdateDraft(ctxA, created.ID, fixed, 99, "admin@example.com", now.Add(time.Second)); !errors.Is(err, workflows.ErrDefinitionVersionConflict) {
		t.Fatalf("expected ErrDefinitionVersionConflict, got %v", err)
	}

	updated, err := store.UpdateDraft(ctxA, created.ID, fixed, 1, "admin@example.com", now.Add(time.Second))
	if err != nil || updated.DraftVersion != 2 {
		t.Fatalf("UpdateDraft failed: updated=%+v err=%v", updated, err)
	}

	// Publish v1.
	pubTime := now.Add(2 * time.Second)
	pubDef, ver1, err := store.PublishDefinition(ctxA, created.ID, 2, "admin@example.com", pubTime)
	if err != nil {
		t.Fatalf("PublishDefinition v1: %v", err)
	}
	if !pubDef.Enabled || pubDef.PublishedVersion != 1 || ver1.Version != 1 {
		t.Fatalf("unexpected publish v1 result: def=%+v ver=%+v", pubDef, ver1)
	}

	// Update draft to v2-draft with different name; published remains v1!
	edited := fixed
	edited.Name = "Chase Leads Edited"
	edited.Steps[0].Duration = "30m"
	draft2, err := store.UpdateDraft(ctxA, created.ID, edited, 2, "admin@example.com", pubTime.Add(time.Second))
	if err != nil || !draft2.HasUnpublishedChanges() {
		t.Fatalf("expected HasUnpublishedChanges=true after editing published workflow, got %+v err=%v", draft2, err)
	}
	live, ok, err := store.GetPublishedDefinition(ctxA, created.ID)
	if err != nil || !ok || live.Name != "Chase Leads" {
		t.Fatalf("live published should stay on v1 while editing draft: ok=%v name=%q err=%v", ok, live.Name, err)
	}

	// Tenant B cannot access or list tenant A's workflow.
	if bList, err := store.ListDefinitions(ctxB); err != nil || len(bList) != 0 {
		t.Fatalf("tenant B should see 0 workflows from A, got len=%d err=%v", len(bList), err)
	}
	if _, err := store.GetDefinition(ctxB, created.ID); !errors.Is(err, workflows.ErrDefinitionNotFound) {
		t.Fatalf("tenant B GetDefinition expected ErrDefinitionNotFound, got %v", err)
	}

	// Publish v2 then RestoreVersion(1) back into draft.
	if _, _, err := store.PublishDefinition(ctxA, created.ID, 3, "admin@example.com", pubTime.Add(2*time.Second)); err != nil {
		t.Fatalf("PublishDefinition v2: %v", err)
	}
	restored, err := store.RestoreVersion(ctxA, created.ID, 1, "admin@example.com", pubTime.Add(3*time.Second))
	if err != nil || restored.Draft.Steps[0].Duration != "10m" || restored.PublishedVersion != 2 {
		t.Fatalf("RestoreVersion(1) failed: %+v err=%v", restored, err)
	}

	vers, err := store.ListVersions(ctxA, created.ID, 10)
	if err != nil || len(vers) != 2 || vers[0].Version != 2 || vers[1].Version != 1 {
		t.Fatalf("unexpected version history: %+v err=%v", vers, err)
	}

	// Toggle off then delete cleanly.
	disabled, err := store.SetEnabled(ctxA, created.ID, false, "admin@example.com", pubTime.Add(4*time.Second))
	if err != nil || disabled.Enabled {
		t.Fatalf("SetEnabled(false) failed: %+v err=%v", disabled, err)
	}
	if err := store.DeleteDefinition(ctxA, created.ID); err != nil {
		t.Fatalf("DeleteDefinition: %v", err)
	}
}
