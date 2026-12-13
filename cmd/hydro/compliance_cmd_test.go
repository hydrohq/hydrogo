package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestComplianceReportCLIAndAdminEndpoint(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hydro.db")
	ctDir := filepath.Join(dir, "content-types")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	schemaYAML := `id: records
label: Records
retention_days: 90
legal_hold: true
fields:
  - {id: national_id, label: National ID, kind: text, encrypted: true, blind_index: true, pii: true}
`
	if err := os.WriteFile(filepath.Join(ctDir, "records.yaml"), []byte(schemaYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgYAML := `database:
  dialect: sqlite
  dsn: ` + dbPath + `
content_types_dir: ` + ctDir + `
residency:
  country_code: TR
  region: tr-west-1
  datacenter: dc-ist-01
  node_id: node-01
security:
  egress:
    mode: airgapped
`
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	store := auditstore.Store{Dialect: database.SQLite}
	if err := store.Record(ctx, db, "evt-comp-1", "system.boot", "node-01"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// 1. JSON CLI export
	var out, errBuf bytes.Buffer
	if err := run([]string{"compliance", "report", "--config", cfgPath, "--format", "json"}, &bytes.Buffer{}, &out, &errBuf); err != nil {
		t.Fatalf("compliance report json failed: %v (%s)", err, errBuf.String())
	}
	var report complianceReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode compliance json: %v", err)
	}
	if report.Residency.CountryCode != "TR" || report.Residency.Region != "tr-west-1" || report.Security.EgressMode != "airgapped" || !report.Audit.Valid || report.Schemas.EncryptedFields != 1 || report.Schemas.LegalHoldCollections != 1 {
		t.Fatalf("unexpected compliance report: %+v", report)
	}

	// 2. HTML CLI export
	out.Reset()
	if err := run([]string{"compliance", "report", "--config", cfgPath, "--format", "html"}, &bytes.Buffer{}, &out, &errBuf); err != nil {
		t.Fatalf("compliance report html failed: %v", err)
	}
	if !strings.Contains(out.String(), "HydroGo Compliance Report") || !strings.Contains(out.String(), "dc-ist-01") {
		t.Fatalf("unexpected compliance HTML output: %s", out.String())
	}

	// 3. Admin /api/v1/admin/system includes residency and /api/v1/admin/compliance works
	cfg, err := config.Load(cfgPath, nil, config.Overrides{SkipDeliverySecrets: true})
	if err != nil {
		t.Fatal(err)
	}
	db2, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()

	app := &serveApp{cfg: cfg, db: db2, modules: map[string]bool{"core": true, "collections": true}}
	user := &auth.User{ID: "admin-1", Role: auth.RoleAdmin, Active: true}

	infoRec := httptest.NewRecorder()
	app.adminSystemInfoHandler(infoRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system", "", user))
	if infoRec.Code != http.StatusOK || !strings.Contains(infoRec.Body.String(), `"country_code":"TR"`) {
		t.Fatalf("expected residency in admin system info, got %d %s", infoRec.Code, infoRec.Body.String())
	}

	compRec := httptest.NewRecorder()
	app.adminComplianceReportHandler(compRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/compliance", "", user))
	if compRec.Code != http.StatusOK || !strings.Contains(compRec.Body.String(), `"egress_mode":"airgapped"`) {
		t.Fatalf("expected compliance report JSON from admin endpoint, got %d %s", compRec.Code, compRec.Body.String())
	}
}
