package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/assetintegrity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/router"
)

const scheduleJS = "export function mount() {}"

func integrityTestApp(t *testing.T, policy config.AdminExtensionIntegrity) http.Handler {
	t.Helper()
	extApp := hydrogo.New()
	if err := extApp.RegisterAdminExtension(hydrogo.AdminExtension{
		ID:   "erp-suite",
		Name: "ERP Suite",
		Assets: fstest.MapFS{
			"views/schedule.js": &fstest.MapFile{Data: []byte(scheduleJS)},
			"views/finance.js":  &fstest.MapFile{Data: []byte("export function other() {}")},
		},
	}); err != nil {
		t.Fatal(err)
	}
	app := &serveApp{extApp: extApp, modules: map[string]bool{}, cfg: config.Config{AdminExtensionIntegrity: policy}}
	h, err := router.New(app.adminExtensionAssetRoutes(), func(r *http.Request) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func getAsset(h http.Handler, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func TestExtensionAssetIntegrityMatchingHashServes(t *testing.T) {
	h := integrityTestApp(t, config.AdminExtensionIntegrity{
		Enabled: true,
		Hashes:  map[string]string{"erp-suite/views/schedule.js": "sha256:" + assetintegrity.Digest([]byte(scheduleJS))},
	})
	rec := getAsset(h, "/admin/ext/erp-suite/views/schedule.js")
	if rec.Code != http.StatusOK || rec.Body.String() != scheduleJS {
		t.Fatalf("pinned asset status=%d body=%q", rec.Code, rec.Body.String())
	}
}

func TestExtensionAssetIntegrityWrongHashIsRefused(t *testing.T) {
	h := integrityTestApp(t, config.AdminExtensionIntegrity{
		Enabled: true,
		Hashes:  map[string]string{"erp-suite/views/schedule.js": "sha256:" + strings.Repeat("a", 64)},
	})
	rec := getAsset(h, "/admin/ext/erp-suite/views/schedule.js")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("tampered asset status=%d, want 403", rec.Code)
	}
	if strings.Contains(rec.Body.String(), scheduleJS) {
		t.Fatalf("refused response leaked the asset body")
	}
}

func TestExtensionAssetIntegrityOffKeepsCurrentBehaviour(t *testing.T) {
	h := integrityTestApp(t, config.AdminExtensionIntegrity{})
	rec := getAsset(h, "/admin/ext/erp-suite/views/schedule.js")
	if rec.Code != http.StatusOK || rec.Body.String() != scheduleJS {
		t.Fatalf("default (disabled) status=%d body=%q", rec.Code, rec.Body.String())
	}
	// A mismatching hash configured while disabled must not change anything.
	off := integrityTestApp(t, config.AdminExtensionIntegrity{
		Hashes: map[string]string{"erp-suite/views/schedule.js": "sha256:" + strings.Repeat("a", 64)},
	})
	if rec := getAsset(off, "/admin/ext/erp-suite/views/schedule.js"); rec.Code != http.StatusOK {
		t.Fatalf("disabled policy refused an asset: %d", rec.Code)
	}
}

func TestExtensionAssetIntegrityUnpinnedFile(t *testing.T) {
	policy := config.AdminExtensionIntegrity{
		Enabled: true,
		Hashes:  map[string]string{"erp-suite/views/schedule.js": "sha256:" + assetintegrity.Digest([]byte(scheduleJS))},
	}
	if rec := getAsset(integrityTestApp(t, policy), "/admin/ext/erp-suite/views/finance.js"); rec.Code != http.StatusOK {
		t.Fatalf("unpinned asset status=%d, want 200 while strict is off", rec.Code)
	}
	policy.Strict = true
	if rec := getAsset(integrityTestApp(t, policy), "/admin/ext/erp-suite/views/finance.js"); rec.Code != http.StatusForbidden {
		t.Fatalf("unpinned asset status=%d, want 403 in strict mode", rec.Code)
	}
}

func TestVerifyExtensionAssetReasons(t *testing.T) {
	app := &serveApp{cfg: config.Config{AdminExtensionIntegrity: config.AdminExtensionIntegrity{
		Enabled: true,
		Strict:  true,
		Hashes:  map[string]string{"erp-suite/a.js": "sha256:" + assetintegrity.Digest([]byte("a"))},
	}}}
	if rejected, _ := app.verifyExtensionAsset("erp-suite", "a.js", []byte("a")); rejected {
		t.Fatal("matching asset was refused")
	}
	rejected, reason := app.verifyExtensionAsset("erp-suite", "a.js", []byte("b"))
	if !rejected || !strings.Contains(reason, "does not match") {
		t.Fatalf("tampered asset rejected=%v reason=%q", rejected, reason)
	}
	if rejected, reason := app.verifyExtensionAsset("erp-suite", "missing.js", nil); !rejected || !strings.Contains(reason, "no sha256 hash") {
		t.Fatalf("unpinned asset in strict mode rejected=%v reason=%q", rejected, reason)
	}
	if rejected, _ := (&serveApp{}).verifyExtensionAsset("erp-suite", "a.js", nil); rejected {
		t.Fatal("an app without a policy must not refuse assets")
	}
}
