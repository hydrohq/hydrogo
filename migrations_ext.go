package hydrogo

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hydrohq/hydrogo/internal/database"
)

// TxExecutor executes SQL queries inside an active HydroGo database transaction.
type TxExecutor = database.Executor

// MigrationStep defines one dialect-complete schema step for a Go plugin.
type MigrationStep = database.ExtensionMigrationStep

// TxFromContext returns the active transaction executor when running inside a
// transactional HydroGo hook or RunInTransaction callback.
func TxFromContext(ctx context.Context) (TxExecutor, bool) {
	return database.TxFromContext(ctx)
}

// RegisterMigration registers versioned plugin SQL migrations under namespace.
// Every table created in SQLite, PostgreSQL, or MySQL must use the prefix
// `ext_<namespace>_`, and every PostgreSQL table must enable and force RLS.
func (a *App) RegisterMigration(namespace string, steps []MigrationStep) error {
	if a == nil {
		return errors.New("app is required")
	}
	ns := strings.TrimSpace(namespace)
	if err := database.ValidateExtensionMigrations(ns, steps); err != nil {
		return err
	}
	copied := append([]MigrationStep(nil), steps...)

	a.mu.Lock()
	defer a.mu.Unlock()
	if a.migrationNS == nil {
		a.migrationNS = make(map[string]struct{})
	}
	if _, dup := a.migrationNS[ns]; dup {
		return errors.New("extension migration namespace already registered: " + ns)
	}
	a.migrationNS[ns] = struct{}{}
	a.migrations = append(a.migrations, database.RegisteredExtensionMigration{
		Namespace: ns,
		Steps:     copied,
	})
	return nil
}

// RegisteredMigrations returns a snapshot of registered plugin migrations.
func (a *App) RegisteredMigrations() []database.RegisteredExtensionMigration {
	if a == nil {
		return nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]database.RegisteredExtensionMigration, len(a.migrations))
	for i, m := range a.migrations {
		out[i] = database.RegisteredExtensionMigration{
			Namespace: m.Namespace,
			Steps:     append([]database.ExtensionMigrationStep(nil), m.Steps...),
		}
	}
	return out
}

// RunInTransaction runs fn inside a tenant-bound database transaction where
// TxFromContext(txCtx) exposes the active TxExecutor.
func RunInTransaction(ctx context.Context, db *sql.DB, dialect string, requireTenantScope bool, fn func(txCtx context.Context, tx TxExecutor) error) error {
	if fn == nil {
		return errors.New("transaction callback is required")
	}
	t := database.NewTenantTransactor(db, database.Dialect(strings.ToLower(strings.TrimSpace(dialect))), requireTenantScope)
	return t.Within(ctx, func(exec database.Executor) error {
		return fn(database.WithTx(ctx, exec), exec)
	})
}
