package main

import (
	"context"
	"database/sql"

	"github.com/hydrohq/hydrogo/internal/tenant"
)

// mediaStorageQuotaHook lets a hosted platform apply its own storage
// enforcement before the generic per-tenant quota check. The open core leaves
// it unset; a platform build sets it at startup. It returns nil when the
// upload may proceed.
var mediaStorageQuotaHook func(ctx context.Context, db *sql.DB, dialect, tenantID string, incomingBytes int64) error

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
