package blueprints

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestEnsureArchetypeAndBoutiqueSchemasMax(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "blueprints.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	scope, err := tenant.NewScope("bp-tenant", "bp-tenant")
	if err != nil {
		t.Fatal(err)
	}
	colSvc := collections.Service{
		Repository: collectionstore.Store{DB: db, Dialect: database.SQLite},
	}

	if err := EnsureBoutiqueSchemas(ctx, colSvc, scope); err != nil {
		t.Fatalf("EnsureBoutiqueSchemas: %v", err)
	}
	// Idempotent re-apply.
	if err := EnsureBoutiqueSchemas(ctx, colSvc, scope); err != nil {
		t.Fatalf("EnsureBoutiqueSchemas second call: %v", err)
	}

	for _, arch := range []string{ArchetypeSaaS, ArchetypePortfolio, ArchetypeNews, ArchetypeCorporate, ArchetypeRestaurant, "unknown-fallback"} {
		if err := EnsureArchetypeSchemas(ctx, colSvc, scope, arch); err != nil {
			t.Fatalf("EnsureArchetypeSchemas(%q): %v", arch, err)
		}
	}
}
