package database

import (
	"net/url"
	"strings"
	"testing"
)

func TestSQLiteDSNEscapesURIDelimiters(t *testing.T) {
	dsn := SQLiteDSN("/tmp/proj#1/100%data?v=2/app.sqlite")
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("url.Parse(%q): %v", dsn, err)
	}
	if u.Fragment != "" {
		t.Fatalf("expected empty fragment, got %q in %q", u.Fragment, dsn)
	}
	if got := u.Query().Get("_busy_timeout"); got != "5000" {
		t.Fatalf("_busy_timeout = %q, want 5000 (dsn=%q)", got, dsn)
	}
	if !strings.Contains(u.EscapedPath(), "%23") || !strings.Contains(u.EscapedPath(), "%25") || !strings.Contains(u.EscapedPath(), "%3F") {
		t.Fatalf("expected delimiters escaped in path, got %q (dsn=%q)", u.EscapedPath(), dsn)
	}
}

func TestIsSQLiteWriteQuery(t *testing.T) {
	for _, tc := range []struct {
		query string
		want  bool
	}{
		{"SELECT 1", false},
		{"  -- comment\nSELECT * FROM users", false},
		{"/* block */ EXPLAIN QUERY PLAN SELECT 1", false},
		{"PRAGMA data_version", false},
		{"PRAGMA foreign_keys = ON", true},
		{"INSERT INTO items VALUES (1) RETURNING id", true},
		{"UPDATE items SET x = 1 RETURNING x", true},
		{"DELETE FROM items WHERE id = 1 RETURNING id", true},
		{"WITH cte AS (SELECT 1) INSERT INTO t SELECT * FROM cte", true},
		{"WITH cte AS (SELECT 1) SELECT * FROM cte", false},
	} {
		if got := isSQLiteWriteQuery(tc.query); got != tc.want {
			t.Errorf("isSQLiteWriteQuery(%q) = %v, want %v", tc.query, got, tc.want)
		}
	}
}
