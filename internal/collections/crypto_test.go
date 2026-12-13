package collections_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestEncryptedFieldCiphertextBlindIndexAndRotation(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, "file:collections-crypto?mode=memory&cache=shared")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	k1Provider, err := collections.NewStaticKeyProvider("k1", map[string]string{
		"k1": "first-secret-key-material-2026",
	})
	if err != nil {
		t.Fatal(err)
	}

	schema := collections.Schema{
		ID:    "clients",
		Label: "Clients",
		Fields: []collections.Field{
			{ID: "name", Label: "Name", Kind: collections.Text, Required: true},
			{ID: "national_id", Label: "National ID", Kind: collections.Text, Encrypted: true, BlindIndex: true},
			{ID: "notes", Label: "Notes", Kind: collections.Text, Encrypted: true},
		},
	}
	store := sqlstore.Store{DB: db, Dialect: database.SQLite}
	svc := collections.Service{Repository: store, KeyProvider: k1Provider}
	if err := svc.CreateSchema(ctx, schema); err != nil {
		t.Fatalf("CreateSchema: %v", err)
	}

	// Missing KeyProvider must fail closed on write
	unconfiguredSvc := collections.Service{Repository: store}
	if _, err := unconfiguredSvc.CreateRecord(ctx, "clients", map[string]any{"name": "A", "national_id": "12345678901"}); !errors.Is(err, collections.ErrEncryptionKeyMissing) {
		t.Fatalf("expected ErrEncryptionKeyMissing, got %v", err)
	}

	saved, err := svc.CreateRecord(ctx, "clients", map[string]any{
		"name":        "Jane Doe",
		"national_id": "10020030040",
		"notes":       "confidential intake note",
	})
	if err != nil {
		t.Fatalf("CreateRecord: %v", err)
	}
	if saved.Data["national_id"] != "10020030040" || saved.Data["notes"] != "confidential intake note" {
		t.Fatalf("expected decrypted plaintext on return, got %+v", saved.Data)
	}
	if _, leakedShadow := saved.Data["_bidx_national_id"]; leakedShadow {
		t.Fatalf("shadow _bidx_national_id must be stripped before returning to caller: %+v", saved.Data)
	}

	// Verify DB dump contains ONLY ciphertext and no plaintext secret values
	var rawDump string
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_records WHERE id = ?`, saved.ID).Scan(&rawDump); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawDump, "10020030040") || strings.Contains(rawDump, "confidential intake note") {
		t.Fatalf("raw DB dump leaked plaintext: %s", rawDump)
	}
	if !strings.Contains(rawDump, `"v1:k1:`) {
		t.Fatalf("expected v1:k1 ciphertext prefix in DB, got: %s", rawDump)
	}

	// Domain-separated blind index isolation across tenant/field/key
	_, _, bk1, _ := k1Provider.ActiveKey()
	dTenantA := collections.ComputeBlindIndex(bk1, "tenant-a", "clients", "national_id", "k1", "10020030040")
	dTenantB := collections.ComputeBlindIndex(bk1, "tenant-b", "clients", "national_id", "k1", "10020030040")
	dOtherKey := collections.ComputeBlindIndex(bk1, "tenant-a", "clients", "national_id", "k2", "10020030040")
	if dTenantA == dTenantB || dTenantA == dOtherKey {
		t.Fatalf("expected domain-separated blind indexes to differ: %s vs %s vs %s", dTenantA, dTenantB, dOtherKey)
	}

	// QueryRecords exact-match lookup via blind index succeeds
	hits, err := svc.QueryRecords(ctx, "clients", collections.Query{
		Limit: 10,
		Where: []collections.Condition{{Field: "national_id", Op: collections.Equals, Value: "10020030040"}},
	})
	if err != nil || len(hits) != 1 || hits[0].ID != saved.ID {
		t.Fatalf("expected exact-match blind-index query to return record, got len=%d err=%v", len(hits), err)
	}

	// Sorting and non-OpEquals on encrypted fields must fail closed
	if _, err := svc.QueryRecords(ctx, "clients", collections.Query{
		Limit: 10,
		Sort:  &collections.Sort{Field: "national_id"},
	}); !errors.Is(err, collections.ErrInvalidQuery) {
		t.Fatalf("expected sort on encrypted field to fail, got %v", err)
	}
	if _, err := svc.QueryRecords(ctx, "clients", collections.Query{
		Limit: 10,
		Where: []collections.Condition{{Field: "national_id", Op: collections.Contains, Value: "100"}},
	}); !errors.Is(err, collections.ErrInvalidQuery) {
		t.Fatalf("expected contains on encrypted field to fail, got %v", err)
	}
	if _, err := svc.QueryRecords(ctx, "clients", collections.Query{
		Limit: 10,
		Where: []collections.Condition{{Field: "notes", Op: collections.Equals, Value: "confidential intake note"}},
	}); !errors.Is(err, collections.ErrInvalidQuery) {
		t.Fatalf("expected filter on non-blind-indexed encrypted field to fail, got %v", err)
	}

	// Rotate keys k1 -> k2 and verify DB updates + exact query continues working under k2
	k2Provider, err := collections.NewStaticKeyProvider("k2", map[string]string{
		"k1": "first-secret-key-material-2026",
		"k2": "second-rotated-key-material-2027",
	})
	if err != nil {
		t.Fatal(err)
	}
	report, err := collections.RotateCollectionKeys(ctx, db, database.SQLite, "", schema, k2Provider)
	if err != nil || report.Rotated != 1 {
		t.Fatalf("RotateCollectionKeys failed: report=%+v err=%v", report, err)
	}
	var rotatedDump string
	if err := db.QueryRowContext(ctx, `SELECT data_json FROM hydro_collection_records WHERE id = ?`, saved.ID).Scan(&rotatedDump); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rotatedDump, `"v1:k2:`) {
		t.Fatalf("expected v1:k2 ciphertext after rotation, got: %s", rotatedDump)
	}
	svcV2 := collections.Service{Repository: store, KeyProvider: k2Provider}
	hitsV2, err := svcV2.QueryRecords(ctx, "clients", collections.Query{
		Limit: 10,
		Where: []collections.Condition{{Field: "national_id", Op: collections.Equals, Value: "10020030040"}},
	})
	if err != nil || len(hitsV2) != 1 || hitsV2[0].Data["national_id"] != "10020030040" {
		t.Fatalf("expected exact-match query under rotated key k2 to succeed, got len=%d err=%v", len(hitsV2), err)
	}
}

func TestContentTypesEncryptedAdminMetadata(t *testing.T) {
	t.Parallel()

	def := contenttypes.Definition{
		ID:    "members_meta",
		Label: "Members Meta",
		Fields: []contenttypes.Field{
			{ID: "name", Label: "Name", Kind: "text", Required: true},
			{ID: "national_id", Label: "National ID", Kind: "text", Encrypted: true, BlindIndex: true, Filterable: true},
		},
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("valid encrypted definition failed: %v", err)
	}
	adminCol := def.AdminCollection()
	if len(adminCol.Fields) != 2 || !adminCol.Fields[1].Encrypted || !adminCol.Fields[1].NonSortable || !adminCol.Fields[1].ExactMatchOnly {
		t.Fatalf("unexpected admin field flags for encrypted field: %+v", adminCol.Fields)
	}

	badSearch := def
	badSearch.Fields = append([]contenttypes.Field(nil), def.Fields...)
	badSearch.Fields[1].Searchable = true
	if err := badSearch.Validate(); err == nil {
		t.Fatal("expected searchable encrypted field to fail validation")
	}
}
