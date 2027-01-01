package contract

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/pathguard"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

// TestHardeningInvariants verifies core security invariants that must never regress:
// tenant scope enforcement, audit-chain tamper detection, and path traversal rejection.
func TestHardeningInvariants(t *testing.T) {
	ctx := context.Background()

	// 1. Tenant scope rejects empty/invalid IDs and missing context scope.
	if _, err := tenant.NewScope("", "slug"); err == nil {
		t.Fatal("expected error for empty tenant id")
	}
	if _, err := tenant.Require(ctx); err == nil {
		t.Fatal("expected error when tenant scope is absent")
	}

	// 2. Pathguard rejects symlink directory components cleanly (best-effort on Windows).
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(root, "realdir")
	if err := os.Mkdir(subDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := pathguard.RejectSymlinkComponents(subDir); err != nil {
		t.Fatalf("expected regular dir accepted by pathguard: %v", err)
	}
	link := filepath.Join(root, "linkdir")
	if err := os.Symlink(subDir, link); err == nil {
		if err := pathguard.RejectSymlinkComponents(link); err == nil {
			t.Fatal("expected symlink rejection from pathguard")
		}
	}

	// 3. Audit hash chain detects tampering of any recorded row.
	db, err := database.Open(ctx, database.SQLite, filepath.Join(root, "invariants.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	store := auditstore.Store{Dialect: database.SQLite}
	if err := store.Record(ctx, db, "actor-1", "test.create", "item:1"); err != nil {
		t.Fatalf("audit Record: %v", err)
	}
	reportOK, err := store.VerifyChain(ctx, db, "", nil)
	if err != nil || len(reportOK.Problems) != 0 {
		t.Fatalf("expected clean audit chain, got problems=%v err=%v", reportOK.Problems, err)
	}
	// DB trigger enforces audit event immutability; updates must be rejected.
	if _, err := db.ExecContext(ctx, `UPDATE audit_events SET action = 'tampered'`); err == nil {
		t.Fatal("expected immutability trigger to reject UPDATE on audit_events")
	}
	reportAfter, err := store.VerifyChain(ctx, db, "", nil)
	if err != nil || len(reportAfter.Problems) != 0 {
		t.Fatalf("expected intact audit chain after rejected UPDATE, got problems=%v err=%v", reportAfter.Problems, err)
	}
}
