package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestFreshSQLiteDatabase(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "hydro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	fresh, err := freshSQLiteDatabase(ctx, db)
	if err != nil || !fresh {
		t.Fatalf("empty database: fresh=%v err=%v, want true", fresh, err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE notes (body TEXT)`); err != nil {
		t.Fatal(err)
	}
	fresh, err = freshSQLiteDatabase(ctx, db)
	if err != nil || fresh {
		t.Fatalf("database with tables: fresh=%v err=%v, want false", fresh, err)
	}
}
