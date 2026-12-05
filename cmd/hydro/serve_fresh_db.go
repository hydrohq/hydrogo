package main

import (
	"context"
	"database/sql"
	"fmt"
)

// freshSQLiteDatabase reports whether a SQLite database has never been
// been used: it holds no tables, as a database from `hydro new` starts.
func freshSQLiteDatabase(ctx context.Context, db *sql.DB) (bool, error) {
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table'`).Scan(&count); err != nil {
		return false, fmt.Errorf("inspect SQLite database: %w", err)
	}
	return count == 0, nil
}
