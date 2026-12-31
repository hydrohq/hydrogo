//go:build !hydrocloud

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
)

func TestBackupHelpersAndCloudStubsMax(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "valid.sqlite")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE t (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := validateSQLiteFile(dbPath); err != nil {
		t.Fatalf("validateSQLiteFile valid: %v", err)
	}
	if err := validateSQLiteFile(filepath.Join(dir, "missing.sqlite")); err == nil {
		t.Fatal("expected error for missing sqlite file")
	}
	if err := validateSQLiteFile(dir); err == nil {
		t.Fatal("expected error for directory sqlite path")
	}

	dst := filepath.Join(dir, "copy.sqlite")
	if err := copyRegularFile(dbPath, dst); err != nil {
		t.Fatalf("copyRegularFile: %v", err)
	}
	if err := copyRegularFile(dbPath, dst); err == nil {
		t.Fatal("expected error overwriting existing destination")
	}
	if err := copyRegularFile(dir, filepath.Join(dir, "copy2")); err == nil {
		t.Fatal("expected error copying directory")
	}

	// Verify cloud stubs fail closed with 404/false/nil when built without hydrocloud tag.
	app := &serveApp{}
	if app.superadminRoutes() != nil || app.billingRoutes() != nil || isOnboardEnabled() {
		t.Fatal("expected cloud stubs disabled")
	}
	if app.isOrchestratorRequest(httptest.NewRequest(http.MethodGet, "/", nil)) || app.isStorefrontTenant(httptest.NewRequest(http.MethodGet, "/", nil)) {
		t.Fatal("expected cloud request predicates false")
	}
	for _, fn := range []http.HandlerFunc{
		app.adminTenantUsageHandler,
		app.adminAIGenerateSiteHandler,
		app.adminOrchestratorListHandler,
		app.adminOrchestratorProvisionHandler,
		app.adminOrchestratorGetHandler,
		app.adminOrchestratorUpdateHandler,
		app.adminOrchestratorImpersonateHandler,
		app.adminOrchestratorArchiveHandler,
		app.systemDomainCheckHandler,
		app.internalAIProxyHandler,
		app.showcasePageHandler,
		app.renderPlatformShowcase,
		app.storefrontLLMsHandler,
	} {
		rec := httptest.NewRecorder()
		fn(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 from cloud stub, got %d", rec.Code)
		}
	}

	// Check empty backup snapshot directory listing.
	if err := os.MkdirAll(filepath.Join(dir, "snaps"), 0o750); err != nil {
		t.Fatal(err)
	}
	snaps := listLocalBackupSnapshots(filepath.Join(dir, "snaps"), 10)
	if len(snaps) != 0 {
		t.Fatalf("expected 0 snaps, got %+v", snaps)
	}
}
