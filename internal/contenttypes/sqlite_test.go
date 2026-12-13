package contenttypes

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

// Replaying the whole migration set in every test is the single most expensive
// thing this package does: about 3.5s per test under `-race` (the pure-Go
// SQLite driver spends that time in the race detector's pointer checks), which
// added up to roughly five minutes for the package and sat right at the 300s
// timeout. The migrations are identical for every test, so they run once into a
// template file and each test gets its own copy of the result.
var (
	sqliteTemplateOnce sync.Once
	sqliteTemplateDir  string
	sqliteTemplatePath string
	sqliteTemplateErr  error
)

// TestMain removes the shared migration template once this test binary exits.
func TestMain(m *testing.M) {
	code := m.Run()
	if sqliteTemplateDir != "" {
		_ = os.RemoveAll(sqliteTemplateDir)
	}
	os.Exit(code)
}

// migratedSQLite returns a SQLite database of this test's own, with every
// migration already applied.
func migratedSQLite(t *testing.T) *sql.DB {
	t.Helper()
	template := migratedSQLiteTemplate(t)
	dest := filepath.Join(t.TempDir(), "content.sqlite")
	if err := copyFile(template, dest); err != nil {
		t.Fatalf("copy migrated database template: %v", err)
	}
	db, err := database.Open(context.Background(), database.SQLite, dest)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// migratedSQLiteTemplate builds (once) a single-file database with every
// migration applied. VACUUM INTO writes a standalone copy, so no -wal or -shm
// sidecar has to travel with it.
func migratedSQLiteTemplate(t *testing.T) string {
	t.Helper()
	sqliteTemplateOnce.Do(func() {
		dir, err := os.MkdirTemp("", "hydro-contenttypes-template-")
		if err != nil {
			sqliteTemplateErr = err
			return
		}
		sqliteTemplateDir = dir
		ctx := context.Background()
		work := filepath.Join(dir, "work.sqlite")
		db, err := database.Open(ctx, database.SQLite, work)
		if err != nil {
			sqliteTemplateErr = err
			return
		}
		defer func() { _ = db.Close() }()
		if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
			sqliteTemplateErr = err
			return
		}
		clean := filepath.Join(dir, "template.sqlite")
		if _, err := db.ExecContext(ctx, "VACUUM INTO ?", clean); err != nil { // #nosec G201 -- fixed statement, the path is this test's temp file
			sqliteTemplateErr = err
			return
		}
		sqliteTemplatePath = clean
	})
	if sqliteTemplateErr != nil {
		t.Fatalf("build migrated database template: %v", sqliteTemplateErr)
	}
	return sqliteTemplatePath
}

func copyFile(from, to string) error {
	src, err := os.Open(from) // #nosec G304 -- this package's own temp file
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- this test's temp file
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}
