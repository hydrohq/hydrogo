package sqlstore

import (
	"context"
	"errors"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func TestAnalyticsTenantScopeHelpersMax(t *testing.T) {
	ctx := context.Background()
	s := Store{Dialect: database.SQLite}
	if err := s.bindTenant(ctx, nil, "t1"); err != nil {
		t.Fatalf("sqlite bindTenant: %v", err)
	}
	pg := Store{Dialect: database.Postgres}
	if err := pg.withTenant(ctx, "t1", func(database.Executor) error { return nil }); err == nil {
		t.Fatal("expected postgres missing transaction beginner error")
	}
	called := false
	if err := s.withTenant(ctx, "t1", func(database.Executor) error { called = true; return nil }); err != nil || !called {
		t.Fatalf("sqlite withTenant: called=%v err=%v", called, err)
	}

	// retentionTenants deduplicates defaults, context tenant, and callback IDs.
	scope, err := tenant.NewScope("acme", "acme")
	if err != nil {
		t.Fatal(err)
	}
	s.TenantIDs = func(context.Context) ([]string, error) {
		return []string{"default", "acme", "beta"}, nil
	}
	ids, err := s.retentionTenants(tenant.WithScope(ctx, scope))
	if err != nil {
		t.Fatalf("retentionTenants: %v", err)
	}
	want := map[string]bool{"": true, "default": true, "acme": true, "beta": true}
	if len(ids) != len(want) {
		t.Fatalf("expected %d unique tenants, got %v", len(want), ids)
	}
	for _, id := range ids {
		if !want[id] {
			t.Fatalf("unexpected tenant id %q", id)
		}
	}

	boom := errors.New("tenant list failed")
	s.TenantIDs = func(context.Context) ([]string, error) { return nil, boom }
	if _, err := s.retentionTenants(ctx); !errors.Is(err, boom) {
		t.Fatalf("expected error %v, got %v", boom, err)
	}
}
