package sqlstore

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestRecordChangeStampsProvenanceIntoAuditChain(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, "file:audit-provenance?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	prevChain := ChainEnabled()
	SetChain(true)
	t.Cleanup(func() { SetChain(prevChain) })

	store := Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	scope, err := tenant.NewScope("default", "default")
	if err != nil {
		t.Fatal(err)
	}
	scopedCtx := tenant.WithScope(ctx, scope)
	scopedCtx = requestmeta.WithProvenance(scopedCtx, requestmeta.Provenance{
		IP:      "203.0.113.10",
		Country: "TR",
		Node:    "vps-01",
		Region:  "eu-central-1",
	})

	if err := store.RecordChange(scopedCtx, db, "evt-prov-1", "content.update", "doc-1", []byte(`{"status":"draft"}`), []byte(`{"status":"published"}`)); err != nil {
		t.Fatalf("RecordChange failed: %v", err)
	}

	var afterRaw string
	if err := db.QueryRowContext(ctx, `SELECT after_json FROM audit_events WHERE id = ?`, "evt-prov-1").Scan(&afterRaw); err != nil {
		t.Fatalf("query audit_events: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(afterRaw), &payload); err != nil {
		t.Fatalf("unmarshal after_json: %v", err)
	}
	origin, ok := payload["_origin"].(map[string]any)
	if !ok {
		t.Fatalf("expected _origin provenance object in after_json, got %q", afterRaw)
	}
	if origin["ip"] != "203.0.113.10" || origin["country"] != "TR" || origin["node"] != "vps-01" || origin["region"] != "eu-central-1" {
		t.Fatalf("unexpected _origin payload: %#v", origin)
	}
	if payload["status"] != "published" {
		t.Fatalf("expected original after_json field preserved, got %#v", payload)
	}

	report, err := store.VerifyChain(ctx, db, "default", nil)
	if err != nil {
		t.Fatalf("VerifyChain failed: %v", err)
	}
	if len(report.Problems) != 0 {
		t.Fatalf("expected valid hash chain, got problems: %v", report.Problems)
	}
}
