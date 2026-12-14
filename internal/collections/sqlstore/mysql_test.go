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

func TestMySQLAdvisoryLockInsideTransaction(t *testing.T) {
	db := testmysql.Open(t)
	testmysql.MigrateAll(t, db)
	ctx := context.Background()
	err := database.NewTransactor(db).Within(ctx, func(tx database.Executor) error {
		txStore := Store{DB: tx, Dialect: database.MySQL}
		release, lockErr := txStore.AdvisoryLock(ctx, "calendar:tenant:type:resource")
		if lockErr != nil {
			return lockErr
		}
		defer release()
		return nil
	})
	if err != nil {
		t.Fatalf("transaction-scoped mysql advisory lock: %v", err)
	}
}
