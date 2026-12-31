package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/site"
)

func openSiteTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, filepath.Join(t.TempDir(), "site.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestSiteSettingsNavigationRedirectsAndSubmissions(t *testing.T) {
	ctx := context.Background()
	db := openSiteTestDB(t)
	scope, _ := tenant.NewScope("ten-1", "one")
	scoped := tenant.WithScope(ctx, scope)
	store := Store{Dialect: database.SQLite, RequireTenantScope: true}

	// Settings list (public + private) & missing key.
	if err := store.UpsertSetting(scoped, db, site.Setting{Key: "site.name", Value: "Hydro", Public: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSetting(scoped, db, site.Setting{Key: "site.secret", Value: "internal", Public: false}); err != nil {
		t.Fatal(err)
	}
	allSettings, err := store.ListSettings(scoped, db)
	if err != nil || len(allSettings) != 2 {
		t.Fatalf("ListSettings = (%+v, %v)", allSettings, err)
	}
	if _, found, err := store.GetSetting(scoped, db, "nope"); err != nil || found {
		t.Fatalf("missing GetSetting = (%t, %v)", found, err)
	}

	// Navigation hierarchy & cycle/hidden parent filtering.
	items := []site.NavigationItem{
		{ID: "home", Label: "Home", Href: "/", Position: 1, Visible: true},
		{ID: "child", Label: "Child", Href: "/child", ParentID: "home", Position: 2, Visible: true},
		{ID: "hidden-parent", Label: "Hidden", Href: "/hidden", Position: 3, Visible: false},
		{ID: "hidden-child", Label: "Orphan", Href: "/orphan", ParentID: "hidden-parent", Position: 4, Visible: true},
		{ID: "cyc-a", Label: "A", Href: "/a", ParentID: "cyc-b", Position: 5, Visible: true},
		{ID: "cyc-b", Label: "B", Href: "/b", ParentID: "cyc-a", Position: 6, Visible: true},
	}
	if err := store.ReplaceNavigation(scoped, db, "en", items); err != nil {
		t.Fatalf("ReplaceNavigation: %v", err)
	}
	adminNav, err := store.ListAdminNavigation(scoped, db, "en")
	if err != nil || len(adminNav) != 6 {
		t.Fatalf("ListAdminNavigation = (%d, %v)", len(adminNav), err)
	}
	pubNav, err := store.ListNavigation(scoped, db, "en")
	if err != nil || len(pubNav) != 2 {
		t.Fatalf("ListNavigation expected home+child only, got %+v (%v)", pubNav, err)
	}

	// Redirects: put, get, list rules (including legacy), delete rule & legacy.
	if err := store.PutRedirect(scoped, db, site.Redirect{SourcePath: "/old", TargetPath: "/new", Status: 301}); err != nil {
		t.Fatal(err)
	}
	if redir, err := store.GetRedirect(scoped, db, "/old"); err != nil || redir.TargetPath != "/new" {
		t.Fatalf("GetRedirect = (%+v, %v)", redir, err)
	}
	if err := store.UpsertRedirectRule(scoped, db, site.RedirectRule{ID: "r1", Pattern: "/blog/*", Kind: "wildcard", TargetPath: "/news", Status: 301}); err != nil {
		t.Fatal(err)
	}
	rules, err := store.ListRedirectRules(scoped, db, 50)
	if err != nil || len(rules) != 2 {
		t.Fatalf("ListRedirectRules = (%+v, %v)", rules, err)
	}
	if err := store.DeleteRedirectRule(scoped, db, "r1"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteRedirectRule(scoped, db, "legacy:/old"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteRedirectRule(scoped, db, "r1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("delete missing rule err=%v, want ErrNoRows", err)
	}

	// Submissions: create, find idempotency, list, query, get, update lead, notes, status, purge.
	oldTime := time.Now().UTC().Add(-48 * time.Hour)
	sub := site.Submission{
		ID:             "sub1",
		FormKey:        "contact",
		Email:          "alice@example.com",
		Payload:        `{"msg":"hi"}`,
		SourceIPHash:   "hash1",
		IdempotencyKey: "idem1",
		RequestHash:    "req1",
		CreatedAt:      oldTime,
	}
	if err := store.CreateSubmission(scoped, db, sub); err != nil {
		t.Fatalf("CreateSubmission: %v", err)
	}
	if foundSub, ok, err := store.FindSubmissionByIdempotency(scoped, db, "contact", "idem1"); err != nil || !ok || foundSub.ID != "sub1" {
		t.Fatalf("FindSubmissionByIdempotency = (%+v, %t, %v)", foundSub, ok, err)
	}
	if list, err := store.ListSubmissions(scoped, db, "contact", 10); err != nil || len(list) != 1 {
		t.Fatalf("ListSubmissions = (%+v, %v)", list, err)
	}
	if queried, err := store.QuerySubmissions(scoped, db, site.SubmissionFilter{FormKey: "contact", Status: "new", Limit: 10}); err != nil || len(queried) != 1 {
		t.Fatalf("QuerySubmissions = (%+v, %v)", queried, err)
	}
	if got, ok, err := store.GetSubmission(scoped, db, "sub1"); err != nil || !ok || got.Email != "alice@example.com" {
		t.Fatalf("GetSubmission = (%+v, %t, %v)", got, ok, err)
	}
	if err := store.UpdateLead(scoped, db, "sub1", "qualified", "usr1"); err != nil {
		t.Fatalf("UpdateLead: %v", err)
	}
	if err := store.UpdateLead(scoped, db, "missing", "qualified", "usr1"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("UpdateLead missing err=%v", err)
	}
	if err := store.CreateLeadNote(scoped, db, site.LeadNote{ID: "note1", SubmissionID: "sub1", AuthorID: "usr1", Note: "Called"}); err != nil {
		t.Fatalf("CreateLeadNote: %v", err)
	}
	if notes, err := store.ListLeadNotes(scoped, db, "sub1", 20); err != nil || len(notes) != 1 {
		t.Fatalf("ListLeadNotes = (%+v, %v)", notes, err)
	}
	if err := store.UpdateSubmissionStatus(scoped, db, "sub1", "archived"); err != nil {
		t.Fatalf("UpdateSubmissionStatus: %v", err)
	}
	if purged, err := store.PurgeSubmissionsBefore(scoped, db, time.Now().UTC().Add(-24*time.Hour)); err != nil || purged != 1 {
		t.Fatalf("PurgeSubmissionsBefore = (%d, %v)", purged, err)
	}

	// NotFound tracking, invalid limit, and delete.
	if err := store.RecordNotFound(scoped, db, "/missing-a", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordNotFound(scoped, db, "/missing-a", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if misses, err := store.ListNotFound(scoped, db, 10); err != nil || len(misses) != 1 || misses[0].Hits != 2 {
		t.Fatalf("ListNotFound = (%+v, %v)", misses, err)
	}
	if _, err := store.ListNotFound(scoped, db, 0); !errors.Is(err, site.ErrInvalidRedirect) {
		t.Fatalf("ListNotFound invalid limit err=%v", err)
	}
	if err := store.DeleteNotFound(scoped, db, "/missing-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListSettings(ctx, db); !errors.Is(err, tenant.ErrMissingScope) {
		t.Fatalf("missing scope ListSettings err=%v", err)
	}
}
