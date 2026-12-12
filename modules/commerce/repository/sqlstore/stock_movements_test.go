package sqlstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

func openTestStockDB(t *testing.T) (database.Executor, database.Transactor, Store) {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "stock-movements.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db, database.NewTransactor(db), Store{Dialect: database.SQLite}
}

func TestAdjustStockConcurrentWithReserveStockPreservesInvariant(t *testing.T) {
	_, transactions, store := openTestStockDB(t)
	ctx := context.Background()

	svc := commerce.Service{Transactions: transactions, Repository: store}
	if _, err := svc.SetStock(ctx, "var-race", 25); err != nil {
		t.Fatal(err)
	}

	const reserverCount = 15
	const restockPerWorker = 10
	const restockWorkers = 3

	var (
		wg          sync.WaitGroup
		reserveOK   atomic.Int64
		restockDone atomic.Int64
		errs        = make(chan error, reserverCount+restockWorkers)
	)

	for range reserverCount {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := transactions.Within(ctx, func(tx database.Executor) error {
				ok, err := store.ReserveStock(ctx, tx, "var-race", 1)
				if err != nil {
					return err
				}
				if ok {
					reserveOK.Add(1)
				}
				return nil
			})
			if err != nil {
				errs <- err
			}
		}()
	}

	for i := range restockWorkers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
				VariantID:      "var-race",
				Delta:          restockPerWorker,
				Kind:           commerce.StockMovementRestock,
				Note:           fmt.Sprintf("batch-%d", idx),
				ActorID:        "staff-1",
				IdempotencyKey: fmt.Sprintf("race-restock-%d", idx),
			})
			if err != nil {
				errs <- err
				return
			}
			if !res.Duplicate {
				restockDone.Add(1)
			}
		}(i)
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent stock op error: %v", err)
	}

	finalStock, err := svc.Stock(ctx, "var-race")
	if err != nil {
		t.Fatal(err)
	}
	wantAvailable := 25 + int(restockDone.Load())*restockPerWorker - int(reserveOK.Load())
	if finalStock.Available != wantAvailable {
		t.Fatalf("available = %d, want %d (restocked=%d, reserved=%d)", finalStock.Available, wantAvailable, restockDone.Load()*restockPerWorker, reserveOK.Load())
	}
	if finalStock.Reserved != int(reserveOK.Load()) {
		t.Fatalf("reserved = %d, want %d", finalStock.Reserved, reserveOK.Load())
	}
}

func TestAdjustStockIdempotencyUnderflowAndList(t *testing.T) {
	_, transactions, store := openTestStockDB(t)
	ctx := context.Background()
	svc := commerce.Service{Transactions: transactions, Repository: store}

	// First positive adjustment creates the stock row when missing.
	res1, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID:      "var-new",
		Delta:          50,
		Kind:           commerce.StockMovementRestock,
		Note:           "delivery #1",
		ActorID:        "admin-1",
		IdempotencyKey: "key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res1.Duplicate || res1.Stock.Available != 50 || res1.Movement.AvailableBefore != 0 || res1.Movement.AvailableAfter != 50 {
		t.Fatalf("unexpected first adjust result: %+v", res1)
	}

	// Retrying the exact same idempotency key does NOT double-add.
	resDup, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID:      "var-new",
		Delta:          50,
		Kind:           commerce.StockMovementRestock,
		Note:           "delivery #1",
		ActorID:        "admin-1",
		IdempotencyKey: "key-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !resDup.Duplicate || resDup.Stock.Available != 50 || resDup.Movement.ID != res1.Movement.ID {
		t.Fatalf("expected duplicate no-op returning %s, got %+v", res1.Movement.ID, resDup)
	}

	// Reusing the same idempotency key with different parameters returns ErrIdempotencyConflict.
	if _, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID:      "var-new",
		Delta:          10,
		Kind:           commerce.StockMovementRestock,
		IdempotencyKey: "key-1",
	}); !errors.Is(err, commerce.ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// Negative delta beyond available rejects with ErrOutOfStock and leaves balance + ledger untouched.
	if _, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID:      "var-new",
		Delta:          -51,
		Kind:           commerce.StockMovementDamage,
		IdempotencyKey: "key-underflow",
	}); !errors.Is(err, commerce.ErrOutOfStock) {
		t.Fatalf("expected ErrOutOfStock, got %v", err)
	}

	// Valid negative delta decrements stock and records movement.
	resNeg, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID:      "var-new",
		Delta:          -5,
		Kind:           commerce.StockMovementDamage,
		Note:           "broken jar",
		ActorID:        "admin-1",
		IdempotencyKey: "key-2",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resNeg.Stock.Available != 45 || resNeg.Movement.Delta != -5 || resNeg.Movement.AvailableBefore != 50 || resNeg.Movement.AvailableAfter != 45 {
		t.Fatalf("unexpected negative adjust result: %+v", resNeg)
	}

	// Empty idempotency keys are allowed repeatedly without triggering unique constraint collisions.
	if _, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID: "var-new",
		Delta:     2,
		Kind:      commerce.StockMovementReturn,
	}); err != nil {
		t.Fatalf("first nil-idempotency adjust failed: %v", err)
	}
	if _, err := svc.AdjustStock(ctx, commerce.AdjustStockInput{
		VariantID: "var-new",
		Delta:     3,
		Kind:      commerce.StockMovementReturn,
	}); err != nil {
		t.Fatalf("second nil-idempotency adjust failed: %v", err)
	}

	movements, err := svc.ListStockMovements(ctx, "var-new", 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(movements) != 4 {
		t.Fatalf("movements len = %d, want 4", len(movements))
	}
	netDelta := 0
	for _, m := range movements {
		netDelta += m.Delta
	}
	if netDelta != 50 {
		t.Fatalf("sum of movement deltas = %d, want 50 (%+v)", netDelta, movements)
	}
}

func TestSetStockCheckedCASAndCountLedger(t *testing.T) {
	_, transactions, store := openTestStockDB(t)
	ctx := context.Background()
	svc := commerce.Service{Transactions: transactions, Repository: store}

	if _, err := svc.SetStock(ctx, "var-cas", 10); err != nil {
		t.Fatal(err)
	}
	// Simulate concurrent checkout decrement: 10 -> 7 available, 3 reserved.
	if err := transactions.Within(ctx, func(tx database.Executor) error {
		ok, err := store.ReserveStock(ctx, tx, "var-cas", 3)
		if err != nil || !ok {
			t.Fatalf("reserve failed: ok=%v err=%v", ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// Operator sends stale expected_available=10 -> must fail with StockConflictError carrying live 7/3.
	staleExpected := 10
	if _, _, _, err := svc.SetStockChecked(ctx, commerce.SetStockInput{
		VariantID:         "var-cas",
		Available:         12,
		ExpectedAvailable: &staleExpected,
		Note:              "shelf recount",
		IdempotencyKey:    "cas-stale",
	}); err == nil {
		t.Fatal("expected StockConflictError for stale expected_available")
	} else {
		var conflict commerce.StockConflictError
		if !errors.As(err, &conflict) || conflict.Current.Available != 7 || conflict.Current.Reserved != 3 {
			t.Fatalf("unexpected conflict error: %v (%+v)", err, conflict)
		}
	}

	// Retry with fresh expected_available=7 -> succeeds and logs kind="count", delta=+5 (7 -> 12).
	freshExpected := 7
	stock, mov, dup, err := svc.SetStockChecked(ctx, commerce.SetStockInput{
		VariantID:         "var-cas",
		Available:         12,
		ExpectedAvailable: &freshExpected,
		Note:              "shelf recount verified",
		ActorID:           "admin-2",
		IdempotencyKey:    "cas-fresh",
	})
	if err != nil {
		t.Fatal(err)
	}
	if dup || stock.Available != 12 || stock.Reserved != 3 {
		t.Fatalf("unexpected updated stock: dup=%v stock=%+v", dup, stock)
	}
	if mov.Kind != commerce.StockMovementCount || mov.Delta != 5 || mov.AvailableBefore != 7 || mov.AvailableAfter != 12 {
		t.Fatalf("unexpected count ledger entry: %+v", mov)
	}
}
