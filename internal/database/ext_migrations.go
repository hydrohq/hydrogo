package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	ErrInvalidExtensionNamespace = errors.New("invalid extension migration namespace")
	ErrExtensionTablePrefix      = errors.New("extension migration table must use ext_<namespace>_ prefix")
	ErrExtensionMissingRLS       = errors.New("postgres extension migration table must enable and force row level security")
	ErrExtensionChecksumMismatch = errors.New("extension migration checksum mismatch")
)

var (
	extNamespacePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,24}$`)
	extStepIDPattern    = regexp.MustCompile(`^[0-9]{4}_[a-z][a-z0-9_]{1,48}$`)
	createTableRegex    = regexp.MustCompile(`(?is)\bCREATE\s+TABLE\s+(?:IF\s+NOT\s+EXISTS\s+)?([a-zA-Z0-9_."` + "`" + `]+)`)
)

// ExtensionMigrationStep defines one versioned schema step registered by a Go plugin.
type ExtensionMigrationStep struct {
	ID       string
	SQLite   string
	Postgres string
	MySQL    string
}

// RegisteredExtensionMigration binds a plugin namespace to its ordered migration steps.
type RegisteredExtensionMigration struct {
	Namespace string
	Steps     []ExtensionMigrationStep
}

func (s ExtensionMigrationStep) script(dialect Dialect) string {
	switch dialect {
	case SQLite:
		return strings.TrimSpace(s.SQLite)
	case Postgres:
		return strings.TrimSpace(s.Postgres)
	case MySQL:
		return strings.TrimSpace(s.MySQL)
	default:
		return ""
	}
}

func (s ExtensionMigrationStep) checksum(dialect Dialect) string {
	sum := sha256.Sum256([]byte(s.script(dialect)))
	return hex.EncodeToString(sum[:])
}

// ValidateExtensionMigrations enforces ext_<namespace>_ table naming across all dialects
// and fail-closed ENABLE/FORCE ROW LEVEL SECURITY on PostgreSQL tables.
func ValidateExtensionMigrations(namespace string, steps []ExtensionMigrationStep) error {
	ns := strings.TrimSpace(namespace)
	if !extNamespacePattern.MatchString(ns) {
		return fmt.Errorf("%w: %q (must match ^[a-z][a-z0-9_]{1,24}$)", ErrInvalidExtensionNamespace, namespace)
	}
	if len(steps) == 0 {
		return errors.New("at least one extension migration step is required")
	}
	requiredPrefix := "ext_" + ns + "_"
	seenIDs := make(map[string]struct{}, len(steps))

	for _, step := range steps {
		id := strings.TrimSpace(step.ID)
		if !extStepIDPattern.MatchString(id) {
			return fmt.Errorf("invalid extension migration step id %q (must match ^[0-9]{4}_[a-z][a-z0-9_]{1,48}$)", step.ID)
		}
		if _, dup := seenIDs[id]; dup {
			return fmt.Errorf("duplicate extension migration step id %q in namespace %q", id, ns)
		}
		seenIDs[id] = struct{}{}

		for _, dialect := range []Dialect{SQLite, Postgres, MySQL} {
			sqlText := step.script(dialect)
			if sqlText == "" {
				return fmt.Errorf("extension migration %s/%s is missing %s SQL", ns, id, dialect)
			}
			tables := extractCreatedTables(sqlText)
			for _, tbl := range tables {
				if !strings.HasPrefix(tbl, requiredPrefix) {
					return fmt.Errorf("%w: %s/%s (%s) created table %q without prefix %q", ErrExtensionTablePrefix, ns, id, dialect, tbl, requiredPrefix)
				}
				if dialect == Postgres && !postgresTableForcesRLS(sqlText, tbl) {
					return fmt.Errorf("%w: %s/%s table %q missing ENABLE + FORCE ROW LEVEL SECURITY", ErrExtensionMissingRLS, ns, id, tbl)
				}
			}
		}
	}
	return nil
}

func extractCreatedTables(sqlText string) []string {
	matches := createTableRegex.FindAllStringSubmatch(sqlText, -1)
	tables := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		raw := strings.Trim(m[1], "\"`")
		if idx := strings.LastIndexByte(raw, '.'); idx >= 0 {
			raw = raw[idx+1:]
		}
		raw = strings.ToLower(strings.Trim(raw, "\"`"))
		if raw != "" {
			tables = append(tables, raw)
		}
	}
	return tables
}

func postgresTableForcesRLS(sqlText, tableName string) bool {
	enablePat := regexp.MustCompile(`(?is)\bALTER\s+TABLE\s+(?:[a-zA-Z0-9_."]+\.)?"?` + regexp.QuoteMeta(tableName) + `"?\s+ENABLE\s+ROW\s+LEVEL\s+SECURITY\b`)
	forcePat := regexp.MustCompile(`(?is)\bALTER\s+TABLE\s+(?:[a-zA-Z0-9_."]+\.)?"?` + regexp.QuoteMeta(tableName) + `"?\s+FORCE\s+ROW\s+LEVEL\s+SECURITY\b`)
	return enablePat.MatchString(sqlText) && forcePat.MatchString(sqlText)
}

func ensureExtensionMigrationLedger(ctx context.Context, exec Executor, dialect Dialect) error {
	var ddl string
	switch dialect {
	case Postgres:
		ddl = `CREATE TABLE IF NOT EXISTS ext_schema_migrations (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at TIMESTAMPTZ NOT NULL
		)`
	case MySQL:
		ddl = `CREATE TABLE IF NOT EXISTS ext_schema_migrations (
			id VARCHAR(128) PRIMARY KEY,
			namespace VARCHAR(64) NOT NULL,
			checksum VARCHAR(128) NOT NULL,
			applied_at VARCHAR(64) NOT NULL
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`
	default:
		ddl = `CREATE TABLE IF NOT EXISTS ext_schema_migrations (
			id TEXT PRIMARY KEY,
			namespace TEXT NOT NULL,
			checksum TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)`
	}
	_, err := exec.ExecContext(ctx, ddl)
	return err
}

// ApplyExtensionMigrations validates and applies all registered plugin migrations in deterministic order.
func ApplyExtensionMigrations(ctx context.Context, db *sql.DB, dialect Dialect, specs []RegisteredExtensionMigration) error {
	if len(specs) == 0 {
		return nil
	}
	if db == nil {
		return ErrDatabaseRequired
	}
	if err := validateMigrationDialect(dialect); err != nil {
		return err
	}
	ctx = nonNilContext(ctx)
	ordered := append([]RegisteredExtensionMigration(nil), specs...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Namespace < ordered[j].Namespace })
	for _, spec := range ordered {
		if err := ValidateExtensionMigrations(spec.Namespace, spec.Steps); err != nil {
			return err
		}
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("open extension migration connection: %w", err)
	}
	defer conn.Close()

	if err := ensureExtensionMigrationLedger(ctx, conn, dialect); err != nil {
		return fmt.Errorf("ensure ext_schema_migrations: %w", err)
	}

	existing := make(map[string]string)
	rows, err := conn.QueryContext(ctx, "SELECT id, checksum FROM ext_schema_migrations")
	if err != nil {
		return fmt.Errorf("read ext_schema_migrations: %w", err)
	}
	for rows.Next() {
		var id, sum string
		if scanErr := rows.Scan(&id, &sum); scanErr != nil {
			_ = rows.Close() // best effort before returning scan error
			return fmt.Errorf("scan ext_schema_migrations: %w", scanErr)
		}
		existing[id] = sum
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close() // best effort before returning iteration error
		return fmt.Errorf("iterate ext_schema_migrations: %w", err)
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close ext_schema_migrations: %w", err)
	}

	return withinMigrationTransaction(ctx, conn, func(tx Executor) error {
		for _, spec := range ordered {
			for _, step := range spec.Steps {
				fullID := spec.Namespace + "_" + strings.TrimSpace(step.ID)
				sum := step.checksum(dialect)
				if prev, ok := existing[fullID]; ok {
					if !strings.EqualFold(prev, sum) {
						return fmt.Errorf("%w: %s", ErrExtensionChecksumMismatch, fullID)
					}
					continue
				}
				if _, err := tx.ExecContext(ctx, step.script(dialect)); err != nil {
					return fmt.Errorf("apply extension migration %s: %w", fullID, err)
				}
				q := "INSERT INTO ext_schema_migrations (id, namespace, checksum, applied_at) VALUES (?, ?, ?, ?)"
				if dialect == Postgres {
					q = "INSERT INTO ext_schema_migrations (id, namespace, checksum, applied_at) VALUES ($1, $2, $3, $4)"
				}
				if _, err := tx.ExecContext(ctx, q, fullID, spec.Namespace, sum, time.Now().UTC().Format(time.RFC3339)); err != nil {
					return fmt.Errorf("record extension migration %s: %w", fullID, err)
				}
			}
		}
		return nil
	})
}
