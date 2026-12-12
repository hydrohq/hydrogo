package sqlstore

import (
	"context"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/database"
)

// InTransaction implements collections.Transactional. Inside an open
// transaction it simply runs fn, so calls nest.
func (s Store) InTransaction(ctx context.Context, fn func(collections.Repository) error) error {
	return s.within(ctx, func(tx Store) error { return fn(tx) })
}

// BindTxContext attaches the active Store DB/Tx to ctx so extension hooks
// share the exact same database transaction.
func (s Store) BindTxContext(ctx context.Context) context.Context {
	return database.WithTx(ctx, s.DB)
}
