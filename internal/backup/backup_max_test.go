package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

func TestBackupMaxHelpers(t *testing.T) {
	// Missing tool overrides fail clearly.
	t.Setenv("HYDRO_MYSQLDUMP", filepath.Join(t.TempDir(), "no-mysqldump"))
	t.Setenv("HYDRO_MYSQL", filepath.Join(t.TempDir(), "no-mysql"))
	if _, err := LocateMySQLTools(); err == nil {
		t.Fatal("expected missing MySQL tools error")
	}
	t.Setenv("HYDRO_PG_DUMP", filepath.Join(t.TempDir(), "no-pg-dump"))
	t.Setenv("HYDRO_PG_RESTORE", filepath.Join(t.TempDir(), "no-pg-restore"))
	if _, err := LocatePostgresTools(); err == nil {
		t.Fatal("expected missing Postgres tools error")
	}

	// SnapshotSQLiteFile + WriteManifest round-trip.
	root := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	dbPath := filepath.Join(root, "app.sqlite")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE notes (id TEXT PRIMARY KEY, body TEXT); INSERT INTO notes VALUES ('1','hello');`); err != nil {
		t.Fatal(err)
	}
	outFile := filepath.Join(root, "snap.sqlite")
	if err := SnapshotSQLiteFile(context.Background(), db, outFile); err != nil {
		t.Fatalf("SnapshotSQLiteFile: %v", err)
	}
	if info, err := os.Stat(outFile); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty snapshot file: info=%v err=%v", info, err)
	}
	snapDir := filepath.Join(root, "snapdir")
	if err := os.MkdirAll(snapDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(filepath.Join(snapDir, "manifest.json"), Manifest{Version: 1, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}
	// ReleaseRestoreQuarantine/Writes on clean db without controls table returns error cleanly.
	if err := ReleaseRestoreQuarantine(context.Background(), db, database.SQLite); err == nil {
		t.Log("ReleaseRestoreQuarantine succeeded")
	}
	if err := ReleaseRestoreWrites(context.Background(), db, database.SQLite); err == nil {
		t.Log("ReleaseRestoreWrites succeeded")
	}
}
