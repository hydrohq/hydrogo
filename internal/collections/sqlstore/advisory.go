package sqlstore

import (
	"context"
	"database/sql"

	"github.com/hydrohq/hydrogo/internal/database"
)

// AdvisoryLock implements collections.AdvisoryLocker: it takes a
// transaction scoped Postgres advisory lock for the key, so two processes
// writing the same calendar slot serialize on the database rather than racing
// past the overlap re-check.
//
// It is a no-op on stores without advisory locks (SQLite, MySQL, or a plain
// executor that is not inside a transaction), where the in-process mutex and
// the transactional re-check remain the guarantee.
func (s Store) AdvisoryLock(ctx context.Context, key string) (func(), error) {
	if s.Dialect != database.Postgres {
		return func() {}, nil
	}
	executor, ok := s.DB.(interface {
		ExecContext(context.Context, string, ...any) (sql.Result, error)
	})
	if !ok {
		return func() {}, nil
	}
	// Postgres hashes the textual slot key itself, so two processes derive the
	// same lock id without a value conversion here. The transaction scoped lock
	// releases at the end of the transaction.
	if _, err := executor.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1)::bigint)", key); err != nil {
		return func() {}, err
	}
	// The transaction holds the lock until it commits or rolls back.
	return func() {}, nil
}
