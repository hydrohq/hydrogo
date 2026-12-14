package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

func TestFieldEncryptionKeyProviderRuntimeAndBlindIndexLookup(t *testing.T) {
	t.Setenv("HYDRO_FIELD_ENCRYPTION_KEY", "test-field-encryption-secret-0123456789")
	t.Setenv("HYDRO_FIELD_ENCRYPTION_KEY_ID", "v1")

	root := t.TempDir()
	ctDir := filepath.Join(root, "content-types")
	if err := os.MkdirAll(ctDir, 0o755); err != nil {
		t.Fatal(err)
	}
	schemaYAML := `id: clients
label: Clients
fields:
  - {id: name, label: Name, kind: text, required: true}
  - {id: tax_id, label: Tax ID, kind: text, encrypted: true, blind_index: true, filterable: true}
`
	if err := os.WriteFile(filepath.Join(ctDir, "clients.yaml"), []byte(schemaYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cfg := config.Config{
		Profile:         "compact",
		HTTP:            config.HTTP{Address: "127.0.0.1:0"},
		Database:        config.Database{Dialect: database.SQLite, DSN: filepath.Join(root, "enc.sqlite")},
		Media:           config.Media{Dir: filepath.Join(root, "media")},
		ContentTypesDir: ctDir,
		Modules:         []string{"auth", "collections"},
		I18N:            config.I18N{Enabled: true, DefaultLocale: "en", Locales: []string{"en"}},
	}
	app := &serveApp{
		ctx:     ctx,
		stop:    cancel,
		cfg:     cfg,
		devMode: true,
		modules: enabledModuleSet(cfg.Modules),
		logger:  newServeLogger(nil),
		extApp:  hydrogo.New(),
	}
	t.Cleanup(func() { _ = app.close() })
	testdb.Copy(t, cfg.Database.DSN)
	if err := app.openDatabase(); err != nil {
		t.Fatalf("openDatabase: %v", err)
	}
	if err := app.initAuth(); err != nil {
		t.Fatalf("initAuth: %v", err)
	}
	if err := app.initOptionalModules(); err != nil {
		t.Fatalf("initOptionalModules: %v", err)
	}
	if err := app.initMedia(); err != nil {
		t.Fatalf("initMedia: %v", err)
	}
	if err := app.initAdminStudio(); err != nil {
		t.Fatalf("initAdminStudio: %v", err)
	}
	routes, err := app.routes()
	if err != nil {
		t.Fatalf("routes: %v", err)
	}
	sc, err := app.serverConfig(routes)
	if err != nil {
		t.Fatalf("serverConfig: %v", err)
	}
	ts := httptest.NewServer(server.NewHandler(sc))
	defer ts.Close()
	client := ts.Client()

	admin, err := app.authSvc.CreateUser(context.Background(), "enc-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	adminTok, _, err := app.authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	createResp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/content/clients", adminTok, `{"name":"Acme","tax_id":"12345678901"}`)
	defer createResp.Body.Close()
	if createResp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 creating encrypted record, got %d", createResp.StatusCode)
	}

	// Verify exact-match filter on blind index returns decrypted value.
	listResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/content/clients?filter%5Btax_id%5D=12345678901", adminTok, "")
	defer listResp.Body.Close()
	if listResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 blind index filter, got %d", listResp.StatusCode)
	}
	var listed struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.NewDecoder(listResp.Body).Decode(&listed); err != nil {
		t.Fatal(err)
	}
	if len(listed.Data) != 1 || listed.Data[0]["tax_id"] != "12345678901" {
		t.Fatalf("expected decrypted match via blind index, got %+v", listed.Data)
	}

	// Raw DB JSON must contain ciphertext prefix rather than plaintext.
	var rawData string
	if err := app.db.QueryRow(`SELECT data_json FROM hydro_collection_records WHERE collection_id = 'clients' LIMIT 1`).Scan(&rawData); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(rawData, "12345678901") {
		t.Fatalf("plaintext tax_id leaked in stored data_json: %s", rawData)
	}
}
