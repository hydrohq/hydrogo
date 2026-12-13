// Package testdb gives tests a SQLite database with the project's schema
// already in place.
//
// Replaying the whole migration chain in every test is the most expensive thing
// the suite does: about 3.5s per test under `-race`, because the pure-Go SQLite
// driver spends that time inside the race detector's pointer checks. A package
// with a few dozen tests therefore sat at the five-minute `-timeout` the race
// job uses. The chain is identical for every test, so it runs once per process
// into a template file and each test gets its own copy of the result.
//
// Only tests use this package; production code opens its own database.
package testdb

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

// template caches one migrated database file per migration set.
type template struct {
	once sync.Once
	path string
	err  error
}

var (
	templatesMu sync.Mutex
	templates   = map[string]*template{}
)

// SQLite returns a fresh SQLite database with every migration applied. The
// file lives in the test's temporary directory and is removed with it.
func SQLite(t *testing.T) *sql.DB {
	t.Helper()
	return SQLiteAt(t, filepath.Join(t.TempDir(), "test.sqlite"))
}

// SQLiteAt fills path with a migrated database and opens it, for tests that
// need the database to live at a known path.
func SQLiteAt(t *testing.T, path string) *sql.DB {
	t.Helper()
	Copy(t, path)
	db, err := database.Open(context.Background(), database.SQLite, path)
	if err != nil {
		t.Fatalf("open migrated sqlite at %s: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// SQLiteWithModules is SQLite for a filtered migration set: only the core and
// the named modules are applied, exactly as ApplyMigrationsForModules would.
func SQLiteWithModules(t *testing.T, enabled map[string]bool) *sql.DB {
	t.Helper()
	return SQLiteWithModulesAt(t, filepath.Join(t.TempDir(), "test.sqlite"), enabled)
}

// SQLiteWithModulesAt is SQLiteWithModules for a known path.
func SQLiteWithModulesAt(t *testing.T, path string, enabled map[string]bool) *sql.DB {
	t.Helper()
	copyTemplate(t, path, templatePath(t, enabled))
	db, err := database.Open(context.Background(), database.SQLite, path)
	if err != nil {
		t.Fatalf("open migrated sqlite at %s: %v", path, err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Copy writes a migrated database to path. Use it when the test opens the
// database itself (a custom DSN, a connection pool size, a backup source).
func Copy(t *testing.T, path string) {
	t.Helper()
	copyTemplate(t, path, templatePath(t, nil))
}

// CopyWithModules is Copy for a filtered migration set.
func CopyWithModules(t *testing.T, path string, enabled map[string]bool) {
	t.Helper()
	copyTemplate(t, path, templatePath(t, enabled))
}

func templatePath(t *testing.T, enabled map[string]bool) string {
	t.Helper()
	key := templateKey(enabled)
	templatesMu.Lock()
	entry, ok := templates[key]
	if !ok {
		entry = &template{}
		templates[key] = entry
	}
	templatesMu.Unlock()
	entry.once.Do(func() { entry.path, entry.err = buildTemplate(enabled) })
	if entry.err != nil {
		t.Fatalf("build migrated database template: %v", entry.err)
	}
	return entry.path
}

// templateKey identifies a migration set. A nil set means "every migration",
// which is what ApplyMigrations does.
func templateKey(enabled map[string]bool) string {
	if enabled == nil {
		return "*"
	}
	names := make([]string, 0, len(enabled))
	for name, on := range enabled {
		if on {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// buildTemplate migrates an empty database once and keeps a single-file copy.
// VACUUM INTO writes a standalone database, so no -wal or -shm sidecar has to
// travel with it when a test copies the file.
func buildTemplate(enabled map[string]bool) (string, error) {
	dir, err := os.MkdirTemp("", "hydro-testdb-")
	if err != nil {
		return "", err
	}
	ctx := context.Background()
	work := filepath.Join(dir, "work.sqlite")
	db, err := database.Open(ctx, database.SQLite, work)
	if err != nil {
		return "", err
	}
	defer func() { _ = db.Close() }()
	if err := database.ApplyMigrationsForModules(ctx, db, database.SQLite, migrations.FS, enabled); err != nil {
		return "", err
	}
	clean := filepath.Join(dir, "template.sqlite")
	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", clean); err != nil { // #nosec G201 -- fixed statement, the path is this package's own temp file
		return "", err
	}
	return clean, nil
}

func copyTemplate(t *testing.T, dest, template string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dest), 0o750); err != nil {
		t.Fatalf("prepare database directory: %v", err)
	}
	src, err := os.Open(template) // #nosec G304 -- this package's own template file
	if err != nil {
		t.Fatalf("open database template: %v", err)
	}
	defer src.Close()
	dst, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- the test's own temporary path
	if err != nil {
		t.Fatalf("create database file: %v", err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatalf("copy database template: %v", err)
	}
	if err := dst.Close(); err != nil {
		t.Fatalf("close database file: %v", err)
	}
}
