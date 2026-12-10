package main

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/media"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

// mediaStorageQuotaHook lets a hosted platform apply its own storage
// enforcement before the generic per-tenant quota check. The open core leaves
// it unset; a platform build sets it at startup. It returns nil when the
// upload may proceed.
var mediaStorageQuotaHook func(ctx context.Context, db *sql.DB, dialect, tenantID string, incomingBytes int64) error

// mediaStorageReserveHook lets a hosted platform make the quota decision inside
// the asset transaction. It must serialize per tenant, account for bytes
// already counted by a pending row, and reject before the asset row commits.
var mediaStorageReserveHook func(ctx context.Context, tx database.QueryExecutor, db *sql.DB, dialect, tenantID string, reservation media.QuotaReservation) error

// mediaStorageRejectHook persists enforcement state after a rejected upload
// transaction has rolled back. It runs in its own transaction so warning and
// read-only transitions are not lost with the failed asset row.
var mediaStorageRejectHook func(ctx context.Context, db *sql.DB, dialect, tenantID string, incomingBytes int64, cause error)

// mediaStoragePrepareHook initializes platform quota schema before the upload
// transaction opens, so a first-use DDL write cannot deadlock against it.
var mediaStoragePrepareHook func(ctx context.Context, db *sql.DB, dialect string) error

// mediaQuotaChecker enforces a tenant's storage quota on media uploads.
type mediaQuotaChecker struct {
	db      *sql.DB
	dialect string
}

func (c mediaQuotaChecker) CheckStorageQuota(ctx context.Context, incomingBytes int64) error {
	scope, err := tenant.FromContext(ctx)
	if err != nil {
		return nil
	}
	if mediaStorageQuotaHook != nil {
		if err := mediaStorageQuotaHook(ctx, c.db, c.dialect, scope.TenantID, incomingBytes); err != nil {
			return err
		}
	}
	return tenant.CheckStorageQuota(ctx, c.db, c.dialect, scope.TenantID, incomingBytes)
}

// ReserveStorage applies the quota decision in the same transaction as the
// asset row write. Without a platform hook it still recomputes usage from the
// transaction so two concurrent uploads cannot both pass.
func (c mediaQuotaChecker) ReserveStorage(ctx context.Context, tx database.QueryExecutor, reservation media.QuotaReservation) error {
	scope, err := tenant.FromContext(ctx)
	if err != nil {
		return nil
	}
	if mediaStorageReserveHook != nil {
		return mediaStorageReserveHook(ctx, tx, c.db, c.dialect, scope.TenantID, reservation)
	}
	usage, err := tenant.GetTenantUsage(ctx, tx, c.dialect, scope.TenantID)
	if err != nil {
		return err
	}
	counted := reservation.CountedBytes
	if counted < 0 {
		counted = 0
	}
	projected := usage.StorageBytes - counted + reservation.IncomingBytes
	if projected < 0 {
		projected = 0
	}
	if usage.MaxStorageBytes > 0 && projected > usage.MaxStorageBytes {
		return &tenant.QuotaError{
			Code:      "tenant_storage_quota_exceeded",
			Message:   fmt.Sprintf("storage quota exceeded for tenant %s: current %d bytes + upload %d bytes exceeds limit %d bytes", scope.TenantID, usage.StorageBytes-counted, reservation.IncomingBytes, usage.MaxStorageBytes),
			TenantID:  scope.TenantID,
			Current:   usage.StorageBytes - counted,
			Limit:     usage.MaxStorageBytes,
			Requested: reservation.IncomingBytes,
		}
	}
	return nil
}

// PrepareQuota runs before the asset transaction so the platform guard schema
// exists on the first upload of a process.
func (c mediaQuotaChecker) PrepareQuota(ctx context.Context) error {
	if mediaStoragePrepareHook == nil {
		return nil
	}
	return mediaStoragePrepareHook(ctx, c.db, c.dialect)
}

// RecordQuotaRejection runs after a rejected reservation was rolled back. It
// re-evaluates the tenant in its own transaction so a warning or read-only
// transition survives the rejected upload.
func (c mediaQuotaChecker) RecordQuotaRejection(ctx context.Context, cause error, _ string, incomingBytes int64) {
	if mediaStorageRejectHook == nil {
		return
	}
	scope, err := tenant.FromContext(ctx)
	if err != nil {
		return
	}
	mediaStorageRejectHook(ctx, c.db, c.dialect, scope.TenantID, incomingBytes, cause)
}
