package baselinegen

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

func TestAlterDropAndRowFormattingHelpers(t *testing.T) {
	// shortName
	if got := shortName(Object{Kind: "index", Table: "users", Name: "users.idx_email"}); got != "idx_email" {
		t.Fatalf("shortName = %q", got)
	}
	if got := shortName(Object{Kind: "table", Name: "public.users"}); got != "public.users" {
		t.Fatalf("table shortName = %q", got)
	}

	// dropStatement matrix across dialects and object kinds
	cases := []struct {
		dialect database.Dialect
		obj     Object
		want    string
	}{
		{database.SQLite, Object{Kind: "index", Name: "idx_a"}, `DROP INDEX IF EXISTS "idx_a";`},
		{database.SQLite, Object{Kind: "trigger", Name: "trg_a"}, `DROP TRIGGER IF EXISTS "trg_a";`},
		{database.SQLite, Object{Kind: "view", Name: "v_a"}, `DROP VIEW IF EXISTS "v_a";`},
		{database.Postgres, Object{Kind: "index", Table: "t", Name: "t.idx_a"}, `DROP INDEX IF EXISTS "idx_a";`},
		{database.Postgres, Object{Kind: "constraint", Table: "t", Name: "t.chk_a"}, `ALTER TABLE "t" DROP CONSTRAINT "chk_a";`},
		{database.Postgres, Object{Kind: "trigger", Table: "t", Name: "t.trg_a"}, `DROP TRIGGER IF EXISTS "trg_a" ON "t";`},
		{database.Postgres, Object{Kind: "policy", Table: "t", Name: "t.pol_a"}, `DROP POLICY IF EXISTS "pol_a" ON "t";`},
		{database.MySQL, Object{Kind: "trigger", Name: "trg_a"}, "DROP TRIGGER IF EXISTS `trg_a`;"},
	}
	for _, tc := range cases {
		got, err := dropStatement(tc.dialect, tc.obj)
		if err != nil || got != tc.want {
			t.Fatalf("dropStatement(%s,%+v) = (%q, %v), want %q", tc.dialect, tc.obj, got, err, tc.want)
		}
	}
	if _, err := dropStatement(database.SQLite, Object{Kind: "policy", Name: "p"}); err == nil {
		t.Fatal("expected unsupported dropStatement error")
	}

	// alterTable add column, reject removed column, reject SQLite constraint, MySQL key drop/add
	below := Object{Kind: "table", Name: "items", SQL: `CREATE TABLE "items" ("id" TEXT PRIMARY KEY)`}
	here := Object{Kind: "table", Name: "items", SQL: `CREATE TABLE "items" ("id" TEXT PRIMARY KEY, "name" TEXT)`}
	stmts, err := alterTable(database.SQLite, below, here)
	if err != nil || len(stmts) != 1 || !strings.Contains(stmts[0], "ADD COLUMN") {
		t.Fatalf("SQLite alterTable add = %v err=%v", stmts, err)
	}
	if _, err := alterTable(database.SQLite, here, below); err == nil {
		t.Fatal("expected removed column error")
	}
	withConstraint := Object{Kind: "table", Name: "items", SQL: `CREATE TABLE "items" ("id" TEXT PRIMARY KEY, CHECK ("id" <> ''))`}
	if _, err := alterTable(database.SQLite, below, withConstraint); err == nil {
		t.Fatal("expected SQLite table constraint error")
	}
	pgStmts, err := alterTable(database.Postgres, below, here)
	if err != nil || len(pgStmts) != 1 {
		t.Fatalf("Postgres alterTable = %v err=%v", pgStmts, err)
	}
	mysqlBelow := Object{Kind: "table", Name: "items", SQL: "CREATE TABLE `items` (`id` varchar(32) NOT NULL, KEY `idx_old` (`id`), CONSTRAINT `fk_old` FOREIGN KEY (`id`) REFERENCES `x` (`id`))"}
	mysqlHere := Object{Kind: "table", Name: "items", SQL: "CREATE TABLE `items` (`id` varchar(32) NOT NULL, `name` varchar(64), KEY `idx_new` (`name`))"}
	myStmts, err := alterTable(database.MySQL, mysqlBelow, mysqlHere)
	if err != nil || len(myStmts) != 4 {
		t.Fatalf("MySQL alterTable = %v err=%v", myStmts, err)
	}
	if firstQuoted("no quotes") != "``" || firstQuoted("KEY `idx_x` (`a`)") != "`idx_x`" {
		t.Fatal("firstQuoted mismatch")
	}
	if _, err := alterTable(database.SQLite, below, below); err == nil {
		t.Fatal("expected identical tables error")
	}

	// formatValue, quoteIdent, quoteString, isBinaryColumn
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	if got := quoteIdent(database.MySQL, "a`b"); got != "`a``b`" {
		t.Fatalf("mysql quoteIdent = %q", got)
	}
	if got := quoteString(database.MySQL, `it's\ok`); got != `'it''s\\ok'` {
		t.Fatalf("mysql quoteString = %q", got)
	}
	for _, tc := range []struct {
		d    database.Dialect
		typ  string
		val  any
		want string
	}{
		{database.SQLite, "TEXT", nil, "NULL"},
		{database.SQLite, "INT", int64(42), "42"},
		{database.SQLite, "REAL", float64(3.5), "3.5"},
		{database.SQLite, "BOOL", true, "TRUE"},
		{database.SQLite, "BOOL", false, "FALSE"},
		{database.SQLite, "TEXT", "hi", "'hi'"},
		{database.SQLite, "TEXT", now, "'" + now.Format(time.RFC3339Nano) + "'"},
		{database.MySQL, "DATETIME", now, "'2026-12-31 10:00:00'"},
		{database.SQLite, "BLOB", []byte{0xab, 0xcd}, "X'abcd'"},
		{database.Postgres, "BYTEA", []byte{0xab}, `'\xab'`},
		{database.MySQL, "LONGBLOB", []byte{0xab}, "0xab"},
		{database.MySQL, "BLOB", []byte{}, "''"},
		{database.Postgres, "TEXT", []byte("txt"), "'txt'"},
	} {
		got, err := formatValue(tc.d, tc.typ, tc.val)
		if err != nil || got != tc.want {
			t.Fatalf("formatValue(%s,%s,%v) = (%q, %v), want %q", tc.d, tc.typ, tc.val, got, err, tc.want)
		}
	}
	if _, err := formatValue(database.SQLite, "TEXT", struct{}{}); err == nil {
		t.Fatal("expected unsupported type error")
	}
}

func TestSnapshotTakeDiffAndVerifyManifest(t *testing.T) {
	if _, err := Take(context.Background(), nil, "oracle"); err == nil {
		t.Fatal("expected unsupported dialect error")
	}
	if Normalize("  SELECT  1 ") == "" {
		t.Fatal("expected non-empty Normalize")
	}
	want := &Snapshot{
		Dialect: database.SQLite,
		Objects: []Object{{Kind: "table", Name: "a", SQL: "CREATE TABLE a (id INT)"}, {Kind: "table", Name: "b", SQL: "CREATE TABLE b (id INT)"}},
		Rows:    map[string][]string{"a": {"(1)"}},
	}
	got := &Snapshot{
		Dialect: database.SQLite,
		Objects: []Object{{Kind: "table", Name: "a", SQL: "CREATE TABLE a (id TEXT)"}, {Kind: "table", Name: "c", SQL: "CREATE TABLE c (id INT)"}},
		Rows:    map[string][]string{"a": {"(2)"}},
	}
	probs := Diff(want, got)
	if len(probs) != 4 {
		t.Fatalf("expected 4 diff problems, got %v", probs)
	}
	if desc := Describe(probs); !strings.Contains(desc, "missing table:b") || !strings.Contains(desc, "unexpected table:c") {
		t.Fatalf("unexpected Describe: %s", desc)
	}

	// VerifyManifest error cases with a valid minimal migration FS
	migFS := fstest.MapFS{
		"0001_core/migration.yaml": {Data: []byte("id: 0001_core\ntransactional:\n  sqlite: true\n  postgres: true\n")},
		"0001_core/sqlite.sql":     {Data: []byte("CREATE TABLE items (id TEXT PRIMARY KEY);\n")},
		"0001_core/postgres.sql":   {Data: []byte("CREATE TABLE items (id TEXT PRIMARY KEY);\n")},
		"0002_news/migration.yaml": {Data: []byte("id: 0002_news\nrequires_modules: [news]\ntransactional:\n  sqlite: true\n  postgres: true\n")},
		"0002_news/sqlite.sql":     {Data: []byte("CREATE TABLE news_items (id TEXT PRIMARY KEY, item_id TEXT REFERENCES items(id));\n")},
		"0002_news/postgres.sql":   {Data: []byte("CREATE TABLE news_items (id TEXT PRIMARY KEY);\n")},
	}
	badBase := fstest.MapFS{
		"manifest.yml":    {Data: []byte("version: 2\ngroups:\n  - id: extra\n    modules: [news]\n    migrations: [\"0002_news\", \"0001_core\"]\n    checksums:\n      sqlite: abc\n  - id: extra\n    modules: [news]\n    migrations: []\n    checksums: {}\n  - id: core\n    modules: []\n    migrations: [\"0001_core\", \"0009_missing\"]\n    checksums:\n      sqlite: bad\n")},
		"core/sqlite.sql": {Data: []byte("SELECT 1;\n")},
	}
	mprobs := VerifyManifest(migFS, badBase)
	if len(mprobs) < 6 {
		t.Fatalf("expected many manifest problems, got %v", mprobs)
	}

	// End-to-end Generate using NewProvider for SQLite on the synthetic migration FS.
	provider, err := NewProvider(database.SQLite, "", "")
	if err != nil {
		t.Fatalf("NewProvider sqlite: %v", err)
	}
	if provider.Dialect() != database.SQLite {
		t.Fatalf("provider dialect = %s", provider.Dialect())
	}
	generated, err := Generate(context.Background(), provider, migFS, nil)
	if err != nil || len(generated) != 2 {
		t.Fatalf("Generate = %d groups err=%v", len(generated), err)
	}
	if generated[0].ID != "core" || !strings.Contains(generated[0].Script, "items") {
		t.Fatalf("unexpected core script: %+v", generated[0])
	}
	if !strings.Contains(generated[1].Script, "news_items") {
		t.Fatalf("unexpected news script: %+v", generated[1])
	}
	// Chain-only prerequisite violation fails clearly.
	if _, err := Generate(context.Background(), provider, migFS, []string{"core"}); err == nil {
		t.Fatal("expected error when prerequisite core is chain-only")
	}
	// MySQL ordering helper.
	objs := []Object{
		{Kind: "table", Name: "child", SQL: "CREATE TABLE `child` (`p` INT, FOREIGN KEY (`p`) REFERENCES `parent` (`id`))"},
		{Kind: "table", Name: "parent", SQL: "CREATE TABLE `parent` (`id` INT PRIMARY KEY)"},
		{Kind: "trigger", Name: "trg", SQL: "CREATE TRIGGER trg ..."},
	}
	ordered, err := orderMySQL(objs)
	if err != nil || ordered[0].Name != "parent" || ordered[1].Name != "child" || ordered[2].Name != "trg" {
		t.Fatalf("unexpected orderMySQL: %+v err=%v", ordered, err)
	}
}
