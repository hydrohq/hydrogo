package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/updater"
)

func TestUpgradeStatusApplyAndRollbackCLI(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	newBin := []byte("hydro-new-binary-v9.9.9")
	sum := sha256.Sum256(newBin)
	sumHex := hex.EncodeToString(sum[:])
	platformKey := runtime.GOOS + "/" + runtime.GOARCH

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/manifest.json" {
			manifest := updater.UpdateManifest{
				FormatVersion: 1,
				Version:       "v9.9.9",
				Edition:       "core",
				Assets: map[string]updater.Asset{
					platformKey: {
						URL:    srv.URL + "/hydro-v9.9.9",
						SHA256: sumHex,
						Size:   int64(len(newBin)),
					},
				},
			}
			raw, _ := json.Marshal(manifest)
			sig := ed25519.Sign(priv, raw)
			_ = json.NewEncoder(w).Encode(updater.SignedUpdateManifest{
				Manifest:  raw,
				PublicKey: pubB64,
				Signature: base64.StdEncoding.EncodeToString(sig),
			})
			return
		}
		_, _ = w.Write(newBin)
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	err = run([]string{
		"upgrade", "status",
		"--manifest-url", srv.URL + "/manifest.json",
		"--public-key", pubB64,
		"--json",
	}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("upgrade status failed: %v (%s)", err, stderr.String())
	}
	var st updater.UpdateStatus
	if err := json.Unmarshal(stdout.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if !st.UpdateAvailable || st.LatestVersion != "v9.9.9" {
		t.Fatalf("unexpected update status: %+v", st)
	}

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(dir, "hydro")
	if err := os.WriteFile(exePath, []byte("hydro-old-binary"), 0o755); err != nil {
		t.Fatal(err)
	}

	stdout.Reset()
	stderr.Reset()
	err = run([]string{
		"upgrade", "apply",
		"--manifest-url", srv.URL + "/manifest.json",
		"--public-key", pubB64,
		"--executable", exePath,
		"--yes",
	}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("upgrade apply failed: %v (%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "upgrade-applied version=v9.9.9") {
		t.Fatalf("unexpected apply output: %s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	err = run([]string{
		"upgrade", "rollback",
		"--executable", exePath,
		"--yes",
	}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("upgrade rollback failed: %v (%s)", err, stderr.String())
	}
	got, err := os.ReadFile(exePath)
	if err != nil || string(got) != "hydro-old-binary" {
		t.Fatalf("rollback content=%q err=%v", string(got), err)
	}
}

func TestAdminSystemUpdatesHandler(t *testing.T) {
	t.Setenv("HYDRO_UPDATE_CHECK", "0")
	app := &serveApp{}

	// Non-admin is forbidden
	editorRec := httptest.NewRecorder()
	app.adminSystemUpdatesHandler(editorRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system/updates", "", &auth.User{ID: "e1", Role: auth.RoleEditor, Active: true}))
	if editorRec.Code != http.StatusForbidden {
		t.Fatalf("editor status=%d, want 403", editorRec.Code)
	}

	// Admin receives runtime mode & current version
	adminRec := httptest.NewRecorder()
	app.adminSystemUpdatesHandler(adminRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system/updates", "", &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if adminRec.Code != http.StatusOK {
		t.Fatalf("admin status=%d, want 200", adminRec.Code)
	}
	if !strings.Contains(adminRec.Body.String(), `"runtime_mode"`) {
		t.Fatalf("missing runtime_mode in response: %s", adminRec.Body.String())
	}
}

func TestAdminSystemUpdatesHandlerWithManifest(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	platformKey := runtime.GOOS + "/" + runtime.GOARCH

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manifest := updater.UpdateManifest{
			FormatVersion: 1,
			Version:       "9.9.9",
			Edition:       edition,
			Notes:         "### Added\n- Release changelog in admin panel",
			Assets: map[string]updater.Asset{
				platformKey: {
					URL:    srv.URL + "/hydro",
					SHA256: strings.Repeat("a", 64),
					Size:   123,
				},
			},
		}
		raw, _ := json.Marshal(manifest)
		sig := ed25519.Sign(priv, raw)
		_ = json.NewEncoder(w).Encode(updater.SignedUpdateManifest{
			Manifest:  raw,
			PublicKey: pubB64,
			Signature: base64.StdEncoding.EncodeToString(sig),
		})
	}))
	defer srv.Close()

	t.Setenv("HYDRO_UPDATE_MANIFEST_URL", srv.URL)
	t.Setenv("HYDRO_UPDATE_PUBLIC_KEY", pubB64)

	app := &serveApp{}
	rec := httptest.NewRecorder()
	app.adminSystemUpdatesHandler(rec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system/updates", "", &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d, want 200 (%s)", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Data updater.UpdateStatus `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.Data.UpdateAvailable || envelope.Data.LatestVersion != "9.9.9" {
		t.Fatalf("unexpected update status: %+v", envelope.Data)
	}
	if envelope.Data.Notes != "### Added\n- Release changelog in admin panel" {
		t.Fatalf("unexpected changelog notes: %q", envelope.Data.Notes)
	}
}

func TestAdminSystemTelemetryHandlers(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")

	var deleted atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted.Store(true)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	t.Setenv("HYDRO_TELEMETRY_URL", srv.URL)

	app := &serveApp{}
	app.cfg.Media.Dir = filepath.Join(t.TempDir(), "media")

	// GET reports the opt-out default (enabled) + live JSON preview
	getRec := httptest.NewRecorder()
	app.adminSystemTelemetryHandler(getRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system/telemetry", "", &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"state":"enabled"`) || !strings.Contains(getRec.Body.String(), `"mem_bucket"`) {
		t.Fatalf("unexpected GET telemetry response (%d): %s", getRec.Code, getRec.Body.String())
	}

	// POST opt-out keeps the past record until an explicit delete is requested
	offRec := httptest.NewRecorder()
	app.adminSystemTelemetrySetHandler(offRec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/telemetry", `{"enabled":false}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if offRec.Code != http.StatusOK || !strings.Contains(offRec.Body.String(), `"state":"disabled"`) || deleted.Load() {
		t.Fatalf("unexpected POST opt-out response (%d deleted=%v): %s", offRec.Code, deleted.Load(), offRec.Body.String())
	}

	// POST enables consent
	enRec := httptest.NewRecorder()
	app.adminSystemTelemetrySetHandler(enRec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/telemetry", `{"enabled":true}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if enRec.Code != http.StatusOK || !strings.Contains(enRec.Body.String(), `"state":"enabled"`) {
		t.Fatalf("unexpected POST enable response (%d): %s", enRec.Code, enRec.Body.String())
	}

	// POST disables + deletes past telemetry
	delRec := httptest.NewRecorder()
	app.adminSystemTelemetrySetHandler(delRec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/telemetry", `{"enabled":false,"delete_past":true}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if delRec.Code != http.StatusOK || !strings.Contains(delRec.Body.String(), `"deleted_past":true`) || !deleted.Load() {
		t.Fatalf("unexpected POST delete response (%d deleted=%v): %s", delRec.Code, deleted.Load(), delRec.Body.String())
	}
}

func TestAdminSystemUpdatesPolicyHandlers(t *testing.T) {
	t.Setenv("HYDRO_AUTO_UPDATE", "")
	app := &serveApp{}
	app.cfg.Media.Dir = filepath.Join(t.TempDir(), "media")

	// Non-admin is forbidden
	edRec := httptest.NewRecorder()
	app.adminSystemUpdatesPolicyHandler(edRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system/updates/policy", "", &auth.User{ID: "e1", Role: auth.RoleEditor, Active: true}))
	if edRec.Code != http.StatusForbidden {
		t.Fatalf("editor status=%d, want 403", edRec.Code)
	}

	// Default policy is off (03:00-05:00)
	getRec := httptest.NewRecorder()
	app.adminSystemUpdatesPolicyHandler(getRec, adminAPIRequest(http.MethodGet, "/api/v1/admin/system/updates/policy", "", &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if getRec.Code != http.StatusOK || !strings.Contains(getRec.Body.String(), `"channel":"off"`) {
		t.Fatalf("unexpected GET policy (%d): %s", getRec.Code, getRec.Body.String())
	}

	// Save patch channel + custom window
	postRec := httptest.NewRecorder()
	app.adminSystemUpdatesPolicySetHandler(postRec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/updates/policy", `{"channel":"patch","window_start_hour":2,"window_end_hour":4}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if postRec.Code != http.StatusOK || !strings.Contains(postRec.Body.String(), `"channel":"patch"`) || !strings.Contains(postRec.Body.String(), `"window_start_hour":2`) {
		t.Fatalf("unexpected POST policy (%d): %s", postRec.Code, postRec.Body.String())
	}

	// Invalid channel rejected
	badRec := httptest.NewRecorder()
	app.adminSystemUpdatesPolicySetHandler(badRec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/updates/policy", `{"channel":"major"}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid channel status=%d, want 422 (%s)", badRec.Code, badRec.Body.String())
	}

	// Env lock returns 409 Conflict
	t.Setenv("HYDRO_AUTO_UPDATE", "off")
	lockRec := httptest.NewRecorder()
	app.adminSystemUpdatesPolicySetHandler(lockRec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/updates/policy", `{"channel":"patch"}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if lockRec.Code != http.StatusConflict {
		t.Fatalf("env lock status=%d, want 409 (%s)", lockRec.Code, lockRec.Body.String())
	}
}

func TestResolveUpdateSiteHostPrecedence(t *testing.T) {
	t.Setenv("HYDRO_SITE_HOST", "env.example.com")
	if got := resolveUpdateSiteHost("", "https://configured.example.com", "fallback.example.com"); got != "https://configured.example.com" {
		t.Fatalf("resolveUpdateSiteHost returned %q, want configured candidate before HYDRO_SITE_HOST", got)
	}
	if got := resolveUpdateSiteHost("", "   "); got != "env.example.com" {
		t.Fatalf("resolveUpdateSiteHost returned %q, want HYDRO_SITE_HOST fallback", got)
	}
	t.Setenv("HYDRO_SITE_HOST", "")
	if got := resolveUpdateSiteHost("", "  "); got != "" {
		t.Fatalf("resolveUpdateSiteHost returned %q, want empty", got)
	}
}

func TestBuildUpdateMigrateCommand(t *testing.T) {
	ctx := context.Background()
	strPtr := func(s string) *string { return &s }

	t.Run("env DSN with config omits --database-dsn and succeeds", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "env.db")
		cfgPath := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(cfgPath, []byte("profile: standard\nmodules:\n  - core\n  - commerce\ndatabase:\n  dialect: sqlite\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HYDRO_DATABASE_DSN", dbPath)

		app := &serveApp{
			opts: serveOptions{
				runtime: runtimeFlags{configPath: strPtr(cfgPath)},
			},
		}
		app.cfg.Profile = capacity.Standard
		app.cfg.Database.Dialect = database.SQLite
		app.cfg.Database.DSN = dbPath

		cmd := app.buildUpdateMigrateCommand(ctx, "/tmp/hydro")
		if !slices.Contains(cmd.Args, "--config") || !slices.Contains(cmd.Args, cfgPath) {
			t.Fatalf("expected --config %q in args, got %v", cfgPath, cmd.Args)
		}
		if slices.Contains(cmd.Args, "--database-dsn") {
			t.Fatalf("must not pass --database-dsn when HYDRO_DATABASE_DSN is set: %v", cmd.Args)
		}

		var stderr bytes.Buffer
		if err := migrate(cmd.Args[2:], &stderr); err != nil {
			t.Fatalf("migrate(%v) failed: %v (%s)", cmd.Args[2:], err, stderr.String())
		}
	})

	t.Run("config YAML DSN omits --database-dsn and succeeds", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "yaml.db")
		cfgPath := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(cfgPath, []byte("profile: compact\nmodules:\n  - core\ndatabase:\n  dialect: sqlite\n  dsn: "+dbPath+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HYDRO_DATABASE_DSN", "")

		app := &serveApp{
			opts: serveOptions{
				runtime: runtimeFlags{configPath: strPtr(cfgPath)},
			},
		}
		app.cfg.Profile = capacity.Compact
		app.cfg.Database.Dialect = database.SQLite
		app.cfg.Database.DSN = dbPath

		cmd := app.buildUpdateMigrateCommand(ctx, "/tmp/hydro")
		if !slices.Contains(cmd.Args, "--config") || slices.Contains(cmd.Args, "--database-dsn") {
			t.Fatalf("unexpected args for YAML DSN case: %v", cmd.Args)
		}

		var stderr bytes.Buffer
		if err := migrate(cmd.Args[2:], &stderr); err != nil {
			t.Fatalf("migrate(%v) failed: %v (%s)", cmd.Args[2:], err, stderr.String())
		}
	})

	t.Run("explicit --database-dsn flag forwards --config and --database-dsn", func(t *testing.T) {
		dir := t.TempDir()
		dbPath := filepath.Join(dir, "flag.db")
		cfgPath := filepath.Join(dir, "config.yaml")
		if err := os.WriteFile(cfgPath, []byte("modules:\n  - core\ndatabase:\n  dialect: sqlite\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("HYDRO_DATABASE_DSN", "")

		app := &serveApp{
			opts: serveOptions{
				runtime: runtimeFlags{
					configPath:  strPtr(cfgPath),
					databaseDSN: strPtr(dbPath),
				},
			},
		}
		app.cfg.Database.Dialect = database.SQLite
		app.cfg.Database.DSN = dbPath

		cmd := app.buildUpdateMigrateCommand(ctx, "/tmp/hydro")
		if !slices.Contains(cmd.Args, "--config") || !slices.Contains(cmd.Args, "--database-dsn") {
			t.Fatalf("expected --config and --database-dsn in args, got %v", cmd.Args)
		}

		var stderr bytes.Buffer
		if err := migrate(cmd.Args[2:], &stderr); err != nil {
			t.Fatalf("migrate(%v) failed: %v (%s)", cmd.Args[2:], err, stderr.String())
		}
	})

	t.Run("zero-config mode forwards --database-dsn", func(t *testing.T) {
		t.Setenv("HYDRO_DATABASE_DSN", "")
		app := &serveApp{
			opts: serveOptions{
				zeroConfig: true,
			},
		}
		app.cfg.Database.Dialect = database.SQLite
		app.cfg.Database.DSN = "file:hydro_data/hydro.db"

		cmd := app.buildUpdateMigrateCommand(ctx, "/tmp/hydro")
		if slices.Contains(cmd.Args, "--config") {
			t.Fatalf("did not expect --config in zero-config args: %v", cmd.Args)
		}
		if !slices.Contains(cmd.Args, "--database-dsn") {
			t.Fatalf("expected --database-dsn in zero-config args: %v", cmd.Args)
		}
	})
}

func TestApplySignedUpdateConfigPreflightAndReleaseTrackPolicy(t *testing.T) {
	badCfgPath := filepath.Join(t.TempDir(), "broken.yaml")
	if err := os.WriteFile(badCfgPath, []byte("http:\n  port: [invalid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	app := &serveApp{
		opts: serveOptions{
			runtime: runtimeFlags{configPath: &badCfgPath},
		},
	}
	if err := app.validateUpgradeConfigPreflight(); err == nil || !strings.Contains(err.Error(), "config preflight failed") {
		t.Fatalf("expected config preflight error, got %v", err)
	}

	dataDir := t.TempDir()
	app2 := &serveApp{}
	app2.cfg.Media.Dir = filepath.Join(dataDir, "media")
	rec := httptest.NewRecorder()
	app2.adminSystemUpdatesPolicySetHandler(rec, adminAPIRequest(http.MethodPost, "/api/v1/admin/system/updates/policy", `{"channel":"patch","release_track":"beta","window_start_hour":2,"window_end_hour":4}`, &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}))
	if rec.Code != http.StatusOK {
		t.Fatalf("policy set status=%d (%s)", rec.Code, rec.Body.String())
	}
	loaded := updater.LoadPolicy(dataDir)
	if loaded.ReleaseTrack != updater.ReleaseTrackBeta || loaded.Channel != updater.AutoUpdatePatch {
		t.Fatalf("unexpected saved policy: %+v", loaded)
	}
}
