package sqlstore

import (
	"context"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/testmysql"
)

func TestMySQLStaticStoreSupportsQueriesRevisionsAndTranslations(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	runStaticStoreContract(t, db, database.MySQL)
	runQueryContract(t, db, database.MySQL)
	runReferenceContract(t, db, database.MySQL)
	runRevisionContract(t, db, database.MySQL)
	runTranslationContract(t, db, database.MySQL)
	runFilterContract(t, db, database.MySQL)
	runSequenceContract(t, db, database.MySQL)
	runRulesContract(t, db, database.MySQL)
	runRollupContract(t, db, database.MySQL)
	runRollupConcurrencyContract(t, db, database.MySQL)
}

func TestMySQLAdvisoryLockSerializesSameKey(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	ctx := context.Background()
	store := Store{DB: db, Dialect: database.MySQL}
	first, err := store.AdvisoryLock(ctx, "calendar:tenant:type:resource")
	if err != nil {
		t.Fatalf("first advisory lock: %v", err)
	}
	acquired := make(chan error, 1)
	go func() {
		atomicStore := Store{DB: db, Dialect: database.MySQL}
		release, lockErr := atomicStore.AdvisoryLock(ctx, "calendar:tenant:type:resource")
		if lockErr == nil {
			release()
		}
		acquired <- lockErr
	}()
	<-time.After(150 * time.Millisecond)
	select {
	case err := <-acquired:
		t.Fatalf("second lock acquired while first was held: %v", err)
	default:
	}
	first()
	if err := <-acquired; err != nil {
		t.Fatalf("second lock after release: %v", err)
	}
	if name := mysqlAdvisoryLockName("calendar:tenant:type:resource"); len(name) > 64 {
		t.Fatalf("mysql lock name too long: %d", len(name))
	}
}

func TestMySQLAdvisoryLockInsideTransactionIsRefused(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	ctx := context.Background()
	err := database.NewTransactor(db).Within(ctx, func(tx database.Executor) error {
		txStore := Store{DB: tx, Dialect: database.MySQL}
		_, lockErr := txStore.AdvisoryLock(ctx, "calendar:tenant:type:resource")
		return lockErr
	})
	if err == nil {
		t.Fatal("mysql advisory lock inside a transaction must be refused; use AdvisoryLockSession before the transaction")
	}
}

func TestMySQLAdvisoryLockSessionIsHeldUntilAfterCommit(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	ctx := context.Background()
	const key = "calendar:tenant:type:commit-order"
	store := Store{DB: db, Dialect: database.MySQL}
	releaseFirst, held, err := store.AdvisoryLockSession(ctx, key)
	if err != nil || !held {
		t.Fatalf("first session lock: held=%v err=%v", held, err)
	}

	txStarted := make(chan struct{})
	allowCommit := make(chan struct{})
	committed := make(chan error, 1)
	go func() {
		err := database.NewTransactor(db).Within(ctx, func(tx database.Executor) error {
			if err := database.RequireExecutor(tx); err != nil {
				return err
			}
			close(txStarted)
			<-allowCommit
			return nil
		})
		committed <- err
	}()
	<-txStarted

	type lockResult struct {
		release func()
		held    bool
		err     error
	}
	second := make(chan lockResult, 1)
	go func() {
		other := Store{DB: db, Dialect: database.MySQL}
		release, held, err := other.AdvisoryLockSession(ctx, key)
		second <- lockResult{release: release, held: held, err: err}
	}()
	select {
	case got := <-second:
		t.Fatalf("second session acquired the lock before the first transaction committed: %+v", got)
	case <-time.After(150 * time.Millisecond):
	}

	close(allowCommit)
	if err := <-committed; err != nil {
		t.Fatalf("transaction commit: %v", err)
	}
	// The commit finished, but the session lock is still held until its
	// deferred release runs after InTransaction returns.
	select {
	case got := <-second:
		t.Fatalf("second session acquired the lock before release after commit: %+v", got)
	case <-time.After(100 * time.Millisecond):
	}

	releaseFirst()
	select {
	case got := <-second:
		if got.err != nil || !got.held {
			t.Fatalf("second session after commit+release: held=%v err=%v", got.held, got.err)
		}
		got.release()
	case <-time.After(5 * time.Second):
		t.Fatal("second session did not acquire the lock after commit and release")
	}
}
