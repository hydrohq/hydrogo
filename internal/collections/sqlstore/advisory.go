package sqlstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"

	"github.com/hydrohq/hydrogo/internal/database"
)

// AdvisoryLock implements collections.AdvisoryLocker: Postgres takes a
// transaction scoped advisory lock for the key and MySQL takes a session
// GET_LOCK (released explicitly before the transaction ends), so two processes
// writing the same calendar slot serialize on the database rather than racing
// past the overlap re-check.
//
// SQLite has no cross-process advisory lock; the in-process mutex and the
// transactional re-check remain the guarantee there.
func (s Store) AdvisoryLock(ctx context.Context, key string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	switch s.Dialect {
	case database.Postgres:
		if err := database.RequireExecutor(s.DB); err != nil {
			return func() {}, err
		}
		// Postgres hashes the textual slot key itself, so two processes derive the
		// same lock id without a value conversion here. The transaction scoped lock
		// releases at the end of the transaction.
		if _, err := s.DB.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext($1)::bigint)", key); err != nil {
			return func() {}, err
		}
		// The transaction holds the lock until it commits or rolls back.
		return func() {}, nil
	case database.MySQL:
		if err := database.RequireExecutor(s.DB); err != nil {
			return func() {}, err
		}
		name := mysqlAdvisoryLockName(key)
		// A plain *sql.DB has no pinned connection: keep the lock on a dedicated
		// connection so release runs on the same session.
		if pool, ok := s.DB.(*sql.DB); ok {
			conn, err := pool.Conn(ctx)
			if err != nil {
				return func() {}, err
			}
			release, err := acquireMySQLAdvisoryLock(ctx, conn, name, key)
			if err != nil {
				_ = conn.Close()
				return func() {}, err
			}
			return func() {
				release()
				_ = conn.Close()
			}, nil
		}
		// Inside a transaction s.DB is the pinned *sql.Tx connection.
		return acquireMySQLAdvisoryLock(ctx, s.DB, name, key)
	default:
		return func() {}, nil
	}
}

func mysqlAdvisoryLockName(key string) string {
	sum := sha256.Sum256([]byte(key))
	// MySQL user-level lock names are limited to 64 characters.
	return "hydro:adv:" + hex.EncodeToString(sum[:])[:54]
}

func acquireMySQLAdvisoryLock(ctx context.Context, exec database.Executor, name, key string) (func(), error) {
	var acquired sql.NullInt64
	if err := exec.QueryRowContext(ctx, "SELECT GET_LOCK(?, 10)", name).Scan(&acquired); err != nil {
		return func() {}, err
	}
	if !acquired.Valid || acquired.Int64 != 1 {
		return func() {}, fmt.Errorf("mysql advisory lock timeout for %s", key)
	}
	released := false
	return func() {
		if released {
			return
		}
		released = true
		_, _ = exec.ExecContext(context.WithoutCancel(ctx), "DO RELEASE_LOCK(?)", name)
	}, nil
}
