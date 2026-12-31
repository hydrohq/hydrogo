package sqlstore

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/hydrohq/hydrogo/extension/v1"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/news"
)

func openNewsTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "news.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestNewsStoreLifecycleSchedulingAndFiltering(t *testing.T) {
	ctx := context.Background()
	db := openNewsTestDB(t)
	store := Store{Dialect: database.SQLite}

	future := time.Now().UTC().Add(24 * time.Hour)
	item := news.Item{
		ID:             "n1",
		Locale:         "en",
		Slug:           "launch-day",
		Title:          "Launch Day",
		Body:           "<p>Hello world</p>",
		Category:       "Engineering",
		AuthorName:     "Ada",
		Featured:       true,
		Tags:           "go,cms",
		SEOTitle:       "Launch",
		SEODescription: "Summary",
		ExpiresAt:      &future,
	}
	if err := store.CreateDraft(ctx, db, item); err != nil {
		t.Fatalf("CreateDraft: %v", err)
	}

	got, err := store.Get(ctx, db, "n1")
	if err != nil || got.Title != "Launch Day" || !got.Featured || got.Status != news.StatusDraft {
		t.Fatalf("Get = (%+v, %v)", got, err)
	}

	// UpdateDraft + stale version conflict.
	item.Title = "Launch Day v2"
	if err := store.UpdateDraft(ctx, db, item, 99); err != news.ErrConflict {
		t.Fatalf("stale UpdateDraft err=%v, want ErrConflict", err)
	}
	if err := store.UpdateDraft(ctx, db, item, 1); err != nil {
		t.Fatalf("UpdateDraft: %v", err)
	}

	// Schedule -> ListScheduled -> PublishScheduled (stale gen + valid gen).
	schedAt := time.Now().UTC().Add(-time.Minute)
	gen, err := store.Schedule(ctx, db, "n1", 2, schedAt)
	if err != nil || gen != 1 {
		t.Fatalf("Schedule = (%d, %v)", gen, err)
	}
	due, err := store.ListScheduled(ctx, db, time.Now().UTC())
	if err != nil || len(due) != 1 || due[0].ID != "n1" {
		t.Fatalf("ListScheduled = (%+v, %v)", due, err)
	}
	if err := store.PublishScheduled(ctx, db, "n1", 99, time.Now().UTC()); err != news.ErrScheduleStale {
		t.Fatalf("stale PublishScheduled err=%v, want ErrScheduleStale", err)
	}
	if err := store.PublishScheduled(ctx, db, "n1", gen, time.Now().UTC()); err != nil {
		t.Fatalf("PublishScheduled: %v", err)
	}

	// Category filter (case-insensitive) + empty category delegates to ListPublished.
	catItems, err := store.ListPublishedFiltered(ctx, db, "en", "engineering", 10)
	if err != nil || len(catItems) != 1 || catItems[0].ID != "n1" {
		t.Fatalf("ListPublishedFiltered = (%+v, %v)", catItems, err)
	}
	if all, err := store.ListPublishedFiltered(ctx, db, "en", "", 10); err != nil || len(all) != 1 {
		t.Fatalf("ListPublishedFiltered empty = (%+v, %v)", all, err)
	}
	if _, err := store.ListPublishedFiltered(ctx, db, "en", "engineering", 0); err != ErrInvalidListLimit {
		t.Fatalf("ListPublishedFiltered bad limit = %v", err)
	}

	// Retract -> PublishNow.
	if err := store.Retract(ctx, db, "n1", 99); err != news.ErrConflict {
		t.Fatalf("stale Retract err=%v, want ErrConflict", err)
	}
	if err := store.Retract(ctx, db, "n1", 4); err != nil {
		t.Fatalf("Retract: %v", err)
	}
	if err := store.PublishNow(ctx, db, "n1", 5); err != nil {
		t.Fatalf("PublishNow: %v", err)
	}
	if _, err := store.GetPublishedByRoute(ctx, db, "en", "launch-day"); err != nil {
		t.Fatalf("GetPublishedByRoute after PublishNow: %v", err)
	}

	// Related published items via shared taxonomy term.
	second := news.Item{ID: "n2", Locale: "en", Slug: "follow-up", Title: "Follow Up", Body: "body", Category: "Engineering"}
	if err := store.CreateDraft(ctx, db, second); err != nil {
		t.Fatal(err)
	}
	if err := store.PublishNow(ctx, db, "n2", 1); err != nil {
		t.Fatal(err)
	}
	term := v1.TaxonomyTerm{ID: "t1", Kind: "category", Slug: "eng", Labels: map[string]string{"en": "Eng"}}
	if err := store.UpsertTaxonomyTerm(ctx, db, term); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceTaxonomy(ctx, db, "n1", []v1.TaxonomyTerm{term}); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceTaxonomy(ctx, db, "n2", []v1.TaxonomyTerm{term}); err != nil {
		t.Fatal(err)
	}
	if listed, err := store.ListTaxonomy(ctx, db, "n1"); err != nil || len(listed) != 1 {
		t.Fatalf("ListTaxonomy = (%+v, %v)", listed, err)
	}
	if catalog, err := store.ListTaxonomyTerms(ctx, db); err != nil || len(catalog) != 1 {
		t.Fatalf("ListTaxonomyTerms = (%+v, %v)", catalog, err)
	}
	related, err := store.ListRelatedPublished(ctx, db, "n1", "en", 5)
	if err != nil || len(related) != 1 || related[0].ID != "n2" {
		t.Fatalf("ListRelatedPublished = (%+v, %v)", related, err)
	}
	if _, err := store.ListRelatedPublished(ctx, db, "n1", "en", 0); err != ErrInvalidListLimit {
		t.Fatalf("ListRelatedPublished bad limit = %v", err)
	}
}
