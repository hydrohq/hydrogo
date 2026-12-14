package database

import (
	"context"
	"path/filepath"
	"testing"
)

func TestOpenSQLiteAutoCreatesParentDir(t *testing.T) {
	ctx := context.Background()
	target := filepath.Join(t.TempDir(), "nested", "data", "qa.db")
	db, err := Open(ctx, SQLite, target)
	if err != nil {
		t.Fatalf("Open nested SQLite path failed: %v", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		t.Fatalf("PingContext failed: %v", err)
	}
}
