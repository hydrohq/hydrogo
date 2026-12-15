package sqlstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sync"

	"github.com/hydrohq/hydrogo/internal/database"
)

// lockReleases collects session locks acquired while an outer transaction is
// active and releases them once that transaction has committed or rolled back.
type lockReleases struct {
	mu   sync.Mutex
	fns  []func()
	held map[string]bool
}

func (l *lockReleases) add(fn func()) {
	l.mu.Lock()
	l.fns = append(l.fns, fn)
	l.mu.Unlock()
}

// claim records that the transaction already holds the named session lock. It
// reports false when a previous call in the same transaction holds it, so the
// caller reuses that lock instead of opening a second pool connection and
// waiting for a GET_LOCK it can never get until the transaction ends.
func (l *lockReleases) claim(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held == nil {
		l.held = make(map[string]bool)
	}
	if l.held[name] {
		return false
	}
	l.held[name] = true
	return true
}

// unclaim forgets a claim whose GET_LOCK failed, so a later attempt in the same
// transaction can try again.
func (l *lockReleases) unclaim(name string) {
	l.mu.Lock()
	delete(l.held, name)
	l.mu.Unlock()
}

func (l *lockReleases) releaseAll() {
	l.mu.Lock()
	fns := l.fns
	l.fns = nil
	l.held = nil
	l.mu.Unlock()
	for i := len(fns) - 1; i >= 0; i-- {
		fns[i]()
	}
}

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
		// A MySQL GET_LOCK is session scoped. Inside a transaction it uses a
		// dedicated connection from the root pool and is released by within
		// only after that outer transaction commits or rolls back.
		release, _, err := s.AdvisoryLockSession(ctx, key)
		return release, err
	default:
		return func() {}, nil
	}
}

// AdvisoryLockSession pins a dedicated MySQL connection and holds GET_LOCK on
// it until the returned release runs. Calendar/amend call it before opening
// the transaction and release it after the commit or rollback, so the next
// writer cannot enter the slot check before the previous write is durable.
// Other dialects return held=false and use their transaction-scoped path.
func (s Store) AdvisoryLockSession(ctx context.Context, key string) (release func(), held bool, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if s.Dialect != database.MySQL {
		return func() {}, false, nil
	}
	if err := database.RequireExecutor(s.DB); err != nil {
		return func() {}, true, err
	}
	pool, poolIsDB := s.DB.(*sql.DB)
	inTx := !poolIsDB
	if inTx {
		pool = s.Pool
	}
	if pool == nil {
		return func() {}, true, fmt.Errorf("mysql session advisory lock for %s requires a database pool outside the transaction", key)
	}
	name := mysqlAdvisoryLockName(key)
	// Batch, CSV import and copyLines write several rows to the same calendar
	// source inside one outer transaction. Re-acquiring the same key would open
	// a second connection and block on GET_LOCK until the 10s timeout, so the
	// second and later calls reuse the lock the transaction already holds.
	if inTx && s.releases != nil && !s.releases.claim(name) {
		return func() {}, true, nil
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		if inTx && s.releases != nil {
			s.releases.unclaim(name)
		}
		return func() {}, true, err
	}
	releaseLock, err := acquireMySQLAdvisoryLock(ctx, conn, name, key)
	if err != nil {
		_ = conn.Close()
		if inTx && s.releases != nil {
			s.releases.unclaim(name)
		}
		return func() {}, true, err
	}
	releaseSession := func() {
		releaseLock()
		_ = conn.Close()
	}
	if inTx && s.releases != nil {
		// Keep the lock until the outer transaction commit/rollback finished.
		s.releases.add(func() {
			releaseSession()
			s.releases.unclaim(name)
		})
		return func() {}, true, nil
	}
	return releaseSession, true, nil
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
