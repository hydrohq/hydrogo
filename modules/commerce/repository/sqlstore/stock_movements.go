package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

// AdjustStock applies a relative delta (+N/-N) atomically and appends an audit
// ledger entry in the same transaction. Duplicate idempotency keys return the
// stored movement without modifying stock twice.
func (s Store) AdjustStock(ctx context.Context, db database.Executor, input commerce.AdjustStockInput) (commerce.Stock, commerce.StockMovement, bool, error) {
	if err := database.RequireExecutor(db); err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	if key := strings.TrimSpace(input.IdempotencyKey); key != "" {
		existing, found, err := s.GetStockMovementByIdempotencyKey(ctx, db, key)
		if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
		if found {
			if existing.VariantID != input.VariantID || existing.Delta != input.Delta || existing.Kind != input.Kind {
				return commerce.Stock{}, commerce.StockMovement{}, false, commerce.ErrIdempotencyConflict
			}
			stock, err := s.GetStock(ctx, db, input.VariantID)
			if err != nil {
				return commerce.Stock{}, commerce.StockMovement{}, false, err
			}
			return stock, existing, true, nil
		}
	}

	if input.Delta > 0 {
		if err := s.ensureZeroStockRow(ctx, db, input.VariantID, tenantID); err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
	}

	filter, args, err := s.scope(ctx, []any{input.Delta, s.dbTime(s.now()), input.VariantID, input.Delta})
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	updateSQL := `UPDATE commerce_stock SET available = available + ` + s.p(1) + `, updated_at = ` + s.p(2) +
		` WHERE variant_id = ` + s.p(3) + ` AND available + ` + s.p(4) + ` >= 0` + filter
	res, err := db.ExecContext(ctx, updateSQL, args...)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	if affected == 0 {
		return commerce.Stock{}, commerce.StockMovement{}, false, commerce.ErrOutOfStock
	}

	stock, err := s.GetStock(ctx, db, input.VariantID)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	before := stock.Available - input.Delta
	mov, err := s.insertStockMovement(ctx, db, tenantID, input.VariantID, input.Delta, before, stock.Available, input.Kind, input.Note, input.ActorID, input.IdempotencyKey)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	return stock, mov, false, nil
}

// SetStockChecked sets available stock (with optional CAS ExpectedAvailable) and
// logs a StockMovementCount entry so physical counts leave an unbroken ledger.
func (s Store) SetStockChecked(ctx context.Context, db database.Executor, input commerce.SetStockInput) (commerce.Stock, commerce.StockMovement, bool, error) {
	if err := database.RequireExecutor(db); err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	if key := strings.TrimSpace(input.IdempotencyKey); key != "" {
		existing, found, err := s.GetStockMovementByIdempotencyKey(ctx, db, key)
		if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
		if found {
			if existing.VariantID != input.VariantID || existing.Kind != commerce.StockMovementCount || existing.AvailableAfter != input.Available {
				return commerce.Stock{}, commerce.StockMovement{}, false, commerce.ErrIdempotencyConflict
			}
			stock, err := s.GetStock(ctx, db, input.VariantID)
			if err != nil {
				return commerce.Stock{}, commerce.StockMovement{}, false, err
			}
			return stock, existing, true, nil
		}
	}

	var before int
	if input.ExpectedAvailable != nil {
		before = *input.ExpectedAvailable
		cur, err := s.GetStock(ctx, db, input.VariantID)
		if errors.Is(err, commerce.ErrItemNotFound) {
			if before != 0 {
				return commerce.Stock{}, commerce.StockMovement{}, false, commerce.StockConflictError{
					Current: commerce.Stock{VariantID: input.VariantID, Available: 0, Reserved: 0},
				}
			}
			if err := s.ensureZeroStockRow(ctx, db, input.VariantID, tenantID); err != nil {
				return commerce.Stock{}, commerce.StockMovement{}, false, err
			}
		} else if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		} else if cur.Available != before {
			return commerce.Stock{}, commerce.StockMovement{}, false, commerce.StockConflictError{Current: cur}
		}

		filter, args, err := s.scope(ctx, []any{input.Available, s.dbTime(s.now()), input.VariantID, before})
		if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
		res, err := db.ExecContext(ctx, `UPDATE commerce_stock SET available = `+s.p(1)+`, updated_at = `+s.p(2)+` WHERE variant_id = `+s.p(3)+` AND available = `+s.p(4)+filter, args...)
		if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
		if affected == 0 {
			live, getErr := s.GetStock(ctx, db, input.VariantID)
			if errors.Is(getErr, commerce.ErrItemNotFound) {
				live = commerce.Stock{VariantID: input.VariantID, Available: 0, Reserved: 0}
			} else if getErr != nil {
				return commerce.Stock{}, commerce.StockMovement{}, false, getErr
			}
			return commerce.Stock{}, commerce.StockMovement{}, false, commerce.StockConflictError{Current: live}
		}
	} else {
		cur, err := s.GetStock(ctx, db, input.VariantID)
		if errors.Is(err, commerce.ErrItemNotFound) {
			before = 0
			if err := s.ensureZeroStockRow(ctx, db, input.VariantID, tenantID); err != nil {
				return commerce.Stock{}, commerce.StockMovement{}, false, err
			}
		} else if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		} else {
			before = cur.Available
		}
		filter, args, err := s.scope(ctx, []any{input.Available, s.dbTime(s.now()), input.VariantID})
		if err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
		if _, err := db.ExecContext(ctx, `UPDATE commerce_stock SET available = `+s.p(1)+`, updated_at = `+s.p(2)+` WHERE variant_id = `+s.p(3)+filter, args...); err != nil {
			return commerce.Stock{}, commerce.StockMovement{}, false, err
		}
	}

	stock, err := s.GetStock(ctx, db, input.VariantID)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	mov, err := s.insertStockMovement(ctx, db, tenantID, input.VariantID, stock.Available-before, before, stock.Available, commerce.StockMovementCount, input.Note, input.ActorID, input.IdempotencyKey)
	if err != nil {
		return commerce.Stock{}, commerce.StockMovement{}, false, err
	}
	return stock, mov, false, nil
}

// GetStockMovementByIdempotencyKey returns an existing movement for key inside the tenant scope.
func (s Store) GetStockMovementByIdempotencyKey(ctx context.Context, db database.Executor, key string) (commerce.StockMovement, bool, error) {
	if err := database.RequireExecutor(db); err != nil {
		return commerce.StockMovement{}, false, err
	}
	filter, args, err := s.scope(ctx, []any{strings.TrimSpace(key)})
	if err != nil {
		return commerce.StockMovement{}, false, err
	}
	query := `SELECT id, variant_id, delta, available_before, available_after, kind, note, actor_id, idempotency_key, created_at FROM commerce_stock_movements WHERE idempotency_key = ` + s.p(1) + filter
	row := db.QueryRowContext(ctx, query, args...)
	mov, err := s.scanStockMovement(row)
	if errors.Is(err, sql.ErrNoRows) {
		return commerce.StockMovement{}, false, nil
	}
	if err != nil {
		return commerce.StockMovement{}, false, err
	}
	return mov, true, nil
}

// ListStockMovements returns recent stock movements for a variant, newest first.
func (s Store) ListStockMovements(ctx context.Context, db database.Executor, variantID string, limit, offset int) ([]commerce.StockMovement, error) {
	if err := database.RequireExecutor(db); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	queryer, ok := db.(interface {
		QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	})
	if !ok {
		return nil, errors.New("database executor does not support row queries")
	}
	filter, args, err := s.scope(ctx, []any{variantID})
	if err != nil {
		return nil, err
	}
	args = append(args, limit, offset)
	query := `SELECT id, variant_id, delta, available_before, available_after, kind, note, actor_id, idempotency_key, created_at FROM commerce_stock_movements WHERE variant_id = ` +
		s.p(1) + filter + ` ORDER BY created_at DESC, id DESC LIMIT ` + s.p(len(args)-1) + ` OFFSET ` + s.p(len(args))
	rows, err := queryer.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	movements := make([]commerce.StockMovement, 0)
	for rows.Next() {
		mov, err := s.scanStockMovement(rows)
		if err != nil {
			return nil, err
		}
		movements = append(movements, mov)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return movements, nil
}

func (s Store) ensureZeroStockRow(ctx context.Context, db database.Executor, variantID, tenantID string) error {
	id, err := newID("stk_")
	if err != nil {
		return err
	}
	now := s.dbTime(s.now())
	rest := `commerce_stock (id, variant_id, available, reserved, created_at, updated_at, tenant_id) VALUES (` +
		s.p(1) + `,` + s.p(2) + `,0,0,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `)`
	_, err = db.ExecContext(ctx, s.insertIgnoreSQL(rest), id, variantID, now, now, tenantID)
	return err
}

func (s Store) insertStockMovement(
	ctx context.Context,
	db database.Executor,
	tenantID, variantID string,
	delta, before, after int,
	kind commerce.StockMovementKind,
	note, actorID, idempotencyKey string,
) (commerce.StockMovement, error) {
	id, err := newID("smv_")
	if err != nil {
		return commerce.StockMovement{}, err
	}
	now := s.now()
	cleanNote := strings.TrimSpace(note)
	cleanActor := strings.TrimSpace(actorID)
	cleanKey := strings.TrimSpace(idempotencyKey)
	query := `INSERT INTO commerce_stock_movements (id, tenant_id, variant_id, delta, available_before, available_after, kind, note, actor_id, idempotency_key, created_at) VALUES (` +
		s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,` + s.p(10) + `,` + s.p(11) + `)`
	_, err = db.ExecContext(ctx, query, id, tenantID, variantID, delta, before, after, string(kind), cleanNote, cleanActor, nullable(cleanKey), s.dbTime(now))
	if err != nil {
		return commerce.StockMovement{}, err
	}
	return commerce.StockMovement{
		ID:              id,
		VariantID:       variantID,
		Delta:           delta,
		AvailableBefore: before,
		AvailableAfter:  after,
		Kind:            kind,
		Note:            cleanNote,
		ActorID:         cleanActor,
		IdempotencyKey:  cleanKey,
		CreatedAt:       now,
	}, nil
}

func (s Store) scanStockMovement(scanner interface{ Scan(...any) error }) (commerce.StockMovement, error) {
	var (
		mov          commerce.StockMovement
		kind         string
		idemNullable sql.NullString
		created      any
	)
	if err := scanner.Scan(
		&mov.ID,
		&mov.VariantID,
		&mov.Delta,
		&mov.AvailableBefore,
		&mov.AvailableAfter,
		&kind,
		&mov.Note,
		&mov.ActorID,
		&idemNullable,
		&created,
	); err != nil {
		return commerce.StockMovement{}, err
	}
	mov.Kind = commerce.StockMovementKind(kind)
	if idemNullable.Valid {
		mov.IdempotencyKey = idemNullable.String
	}
	t, err := s.parseTime(created)
	if err != nil {
		return commerce.StockMovement{}, err
	}
	mov.CreatedAt = t
	return mov, nil
}
