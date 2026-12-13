package transport

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/site"
	sitesql "github.com/hydrohq/hydrogo/modules/site/repository/sqlstore"
)

// TestConfigPinsOnPostgres mirrors the pin behaviour on a real PostgreSQL
// connection in a throw-away schema: a locked key is refused with 409 and keeps
// its pinned value, an unlocked key still saves, and the stored row is what the
// public endpoint serves. Needs HYDRO_TEST_POSTGRES_URL, as the other contract
// tests do.
func TestConfigPinsOnPostgres(t *testing.T) {
	dsn := os.Getenv("HYDRO_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("SKIP: real PostgreSQL pin contract; set HYDRO_TEST_POSTGRES_URL to run it. CI runs this in the PostgreSQL contract matrix job.")
	}
	ctx := context.Background()
	admin, err := database.Open(ctx, database.Postgres, dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	defer admin.Close()

	schema := fmt.Sprintf("hydro_site_pins_%d", time.Now().UnixNano())
	if _, err := admin.ExecContext(ctx, `CREATE SCHEMA "`+schema+`"`); err != nil {
		t.Fatalf("create isolated schema: %v", err)
	}
	defer func() {
		if _, err := admin.ExecContext(context.Background(), `DROP SCHEMA "`+schema+`" CASCADE`); err != nil {
			t.Errorf("drop isolated schema: %v", err)
		}
	}()

	parsed, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := parsed.Query()
	query.Set("options", "-csearch_path="+schema)
	parsed.RawQuery = query.Encode()
	db, err := database.OpenWithOptions(ctx, database.Postgres, parsed.String(), database.OpenOptions{MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatalf("open isolated db: %v", err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.Postgres, migrations.FS); err != nil {
		t.Fatalf("postgres migrations failed: %v", err)
	}

	store := sitesql.Store{Dialect: database.Postgres}
	handler := Handler{DB: db, Store: store, Service: &site.Service{Transactions: database.NewTransactor(db), Store: store}, Redirects: &site.RedirectRegistry{}}
	mux := adminMux(t, handler, siteAdmin)

	// Without a pin the write lands.
	if response := call(t, mux, http.MethodPut, "/api/v1/admin/site/settings", `{"settings":[{"key":"site.name","value":"From Database"}]}`); response.Code != http.StatusOK {
		t.Fatalf("unpinned PUT = %d (%s)", response.Code, response.Body.String())
	}

	handler.ConfigPinnedSettings = map[string]PinnedSetting{
		"site.name": {Value: "Pinned In Config", Source: "env"},
	}
	pinnedMux := adminMux(t, handler, siteAdmin)

	var rows []struct {
		Key            string `json:"key"`
		Value          string `json:"value"`
		LockedByConfig bool   `json:"locked_by_config"`
		LockedBy       string `json:"locked_by"`
	}
	decodeData(t, call(t, pinnedMux, http.MethodGet, "/api/v1/admin/site/settings", ""), &rows)
	var nameRow *struct {
		Key            string `json:"key"`
		Value          string `json:"value"`
		LockedByConfig bool   `json:"locked_by_config"`
		LockedBy       string `json:"locked_by"`
	}
	for i := range rows {
		if rows[i].Key == "site.name" {
			nameRow = &rows[i]
		}
	}
	if nameRow == nil || !nameRow.LockedByConfig || nameRow.LockedBy != "env" || nameRow.Value != "Pinned In Config" {
		t.Fatalf("postgres pinned row = %+v, want Pinned In Config marked env", nameRow)
	}

	conflict := call(t, pinnedMux, http.MethodPut, "/api/v1/admin/site/settings", `{"settings":[{"key":"site.name","value":"Ignored"}]}`)
	if conflict.Code != http.StatusConflict || !strings.Contains(conflict.Body.String(), "locked by config") {
		t.Fatalf("postgres pinned PUT = %d (%s), want 409 with a reason", conflict.Code, conflict.Body.String())
	}
	if ok := call(t, pinnedMux, http.MethodPut, "/api/v1/admin/site/settings", `{"settings":[{"key":"site.title","value":"Saved On Postgres"}]}`); ok.Code != http.StatusOK {
		t.Fatalf("postgres unpinned PUT = %d (%s)", ok.Code, ok.Body.String())
	}

	stored, _, err := handler.Service.GetSetting(ctx, "site.title")
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if stored.Value != "Saved On Postgres" {
		t.Fatalf("postgres stored site.title = %q, want Saved On Postgres", stored.Value)
	}
	if _, _, err := handler.Service.GetSetting(ctx, "site.name"); err != nil {
		t.Fatalf("pinned row lookup: %v", err)
	}

	// The public read serves the pin, not the database value.
	var public map[string]string
	publicMux := adminMux(t, handler, &auth.User{Role: auth.RoleAdmin, Active: true})
	decodeData(t, call(t, publicMux, http.MethodGet, "/api/v1/site/settings", ""), &public)
	if public["site.name"] != "Pinned In Config" {
		t.Fatalf("postgres public site.name = %q, want the pinned value", public["site.name"])
	}
}
