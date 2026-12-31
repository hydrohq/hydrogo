package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	storagesqlite "github.com/hydrohq/hydrogo/internal/storage/sqlite"
)

func TestCheckMigrationsValidAndFailuresMax(t *testing.T) {
	// Real repository migrations pass completely.
	count, failures, err := checkMigrations(filepath.Join("..", "..", "migrations"))
	if err != nil {
		t.Fatalf("checkMigrations(repo): %v", err)
	}
	if count == 0 || len(failures) != 0 {
		t.Fatalf("expected repo migrations clean (count=%d), got failures=%v", count, failures)
	}

	// Missing root returns error.
	if _, _, err := checkMigrations(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected error for missing migration root")
	}

	// Synthetic invalid cases cover every guard branch.
	dir := t.TempDir()
	mustMkdir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o750); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mustMkdir("001_missing_yaml")
	if err := os.WriteFile(filepath.Join(mustMkdir("002_bad_yaml"), "migration.yaml"), []byte(":::bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	m3 := mustMkdir("003_violations")
	if err := os.WriteFile(filepath.Join(m3, "mysql.sql"), []byte("SELECT 1;"), 0o600); err != nil {
		t.Fatal(err)
	}
	yamlBody := `id: wrong_id
module: ""
dependencies: ["999_missing"]
checksum_sha256: {}
transactional:
  sqlite: true
sqlite_shadow:
  table: items
  create_sql: "CREATE TABLE items (id TEXT)"
  columns:
    - name: id
  batch_size: 10
  checksum_sha256: "deadbeef"
`
	if err := os.WriteFile(filepath.Join(m3, "migration.yaml"), []byte(yamlBody), 0o600); err != nil {
		t.Fatal(err)
	}

	gotCount, gotFailures, err := checkMigrations(dir)
	if err != nil {
		t.Fatalf("checkMigrations(synthetic): %v", err)
	}
	if gotCount != 3 {
		t.Fatalf("expected 3 migrations, got %d", gotCount)
	}
	joined := strings.Join(gotFailures, "\n")
	for _, want := range []string{
		"001_missing_yaml: metadata:",
		"002_bad_yaml: invalid yaml:",
		"003_violations: id=",
		"003_violations: module is required",
		"003_violations: sqlite/postgres checksums are required",
		"003_violations: SQLite shadow descriptor checksum mismatch",
		"003_violations: SQLite shadow migration must be nontransactional",
		"003_violations: transactional.postgres is required",
		"003_violations: mysql checksum is required",
		"003_violations: transactional.mysql is required",
		"003_violations: unknown dependency",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing expected failure %q in:\n%s", want, joined)
		}
	}

	// Exercise CLI run() wrapper on valid, failing, missing, and bad-flag inputs.
	var out, errBuf bytes.Buffer
	if code := run([]string{"-root", filepath.Join("..", "..", "migrations")}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "OK") {
		t.Fatalf("run(repo) code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-root", dir}, &out, &errBuf); code != 1 || errBuf.Len() == 0 {
		t.Fatalf("run(invalid) code=%d err=%q", code, errBuf.String())
	}
	errBuf.Reset()
	if code := run([]string{"-root", filepath.Join(t.TempDir(), "missing")}, &out, &errBuf); code != 1 {
		t.Fatalf("run(missing) code=%d", code)
	}
	errBuf.Reset()
	if code := run([]string{"-unknown-flag"}, &out, &errBuf); code != 1 {
		t.Fatalf("run(bad-flag) code=%d", code)
	}

	// Valid shadowMetadata spec().
	sm := shadowMetadata{
		Table:     "items",
		CreateSQL: "CREATE TABLE items (id TEXT)",
		Columns:   []storagesqlite.ShadowColumn{{Name: "id"}},
		BatchSize: 50,
	}
	if _, err := storagesqlite.Checksum(sm.spec()); err != nil {
		t.Fatalf("Checksum: %v", err)
	}
}
