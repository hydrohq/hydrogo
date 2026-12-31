package transport

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	adminstudiosql "github.com/hydrohq/hydrogo/internal/adminstudio/sqlstore"
	"github.com/hydrohq/hydrogo/internal/ai"
	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/modules/pages"
)

type stubProvider struct {
	mu  sync.Mutex
	res ai.Suggestion
	err error
}

func (s *stubProvider) Suggest(context.Context, ai.Request) (ai.Suggestion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.res, s.err
}

func (s *stubProvider) setErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.err = err
}

func TestPagesNotificationsPresenceAndAIAssist(t *testing.T) {
	base, _ := newTestHandler(t)
	notif := &adminstudiosql.Store{Dialect: database.SQLite}
	pres := &realtime.Presence{}
	prov := &stubProvider{res: ai.Suggestion{Title: "Better", Body: "<p>Better</p>"}}
	base.Notifications = notif
	base.WeeklyDigestEnabled = true
	base.Presence = pres
	base.Assistant = ai.Assistant{Enabled: true, Provider: prov}
	base.AIAudit = auditstore.Store{Dialect: database.SQLite}
	base.SupportedLocales = []string{"tr", "en"}

	mux := http.NewServeMux()
	for _, rt := range base.Routes() {
		mux.Handle(rt.Pattern, rt.Handler)
	}

	editor := editorContext(auth.RoleEditor)
	viewer := editorContext(auth.RoleViewer)

	// Create a page for AI & presence checks.
	c, out := call(t, mux, editor, http.MethodPost, adminBase, map[string]any{
		"slug": "ai-page", "title": "AI Page", "body": "<p>Original</p>", "locale": "tr",
	})
	if c != http.StatusCreated {
		t.Fatalf("create=%d (%s)", c, out.Code)
	}
	page := decodePage(t, out.Data)

	// Notifications: seed one, list (bad limit + ok), dismiss (missing + ok), read-all, digest.
	if err := notif.Add(context.Background(), base.DB, "user-1", "Hello", "World", "/admin/pages/"+page.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := call(t, mux, viewer, http.MethodGet, "/api/v1/admin/notifications", nil); c != http.StatusForbidden {
		t.Fatalf("viewer notifications=%d, want 403", c)
	}
	if c, _ := call(t, mux, editor, http.MethodGet, "/api/v1/admin/notifications?limit=999", nil); c != http.StatusBadRequest {
		t.Fatalf("notifications bad limit=%d, want 400", c)
	}
	c, nOut := call(t, mux, editor, http.MethodGet, "/api/v1/admin/notifications?limit=10", nil)
	if c != http.StatusOK || !strings.Contains(string(nOut.Data), "Hello") {
		t.Fatalf("notifications list=%d %s", c, nOut.Data)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, "/api/v1/admin/notifications/read-all", nil); c != http.StatusNoContent {
		t.Fatalf("read-all=%d, want 204", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, "/api/v1/admin/notifications/missing/dismiss", nil); c != http.StatusNoContent && c != http.StatusNotFound {
		t.Fatalf("dismiss missing=%d, want 204 or 404", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPut, "/api/v1/admin/notifications/digest", map[string]any{"enabled": true, "timezone": "UTC", "frequency": "weekly"}); c != http.StatusNoContent {
		t.Fatalf("digest=%d, want 204", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPut, "/api/v1/admin/notifications/digest", map[string]any{"enabled": true, "timezone": "Mars/Base", "frequency": "weekly"}); c != http.StatusUnprocessableEntity {
		t.Fatalf("digest bad tz=%d, want 422", c)
	}

	// Presence heartbeat / list / leave.
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/presence", nil); c != http.StatusOK {
		t.Fatalf("presence heartbeat=%d", c)
	}
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/"+page.ID+"/presence", nil); c != http.StatusOK {
		t.Fatalf("presence list=%d", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/presence/leave", nil); c != http.StatusNoContent {
		t.Fatalf("presence leave=%d", c)
	}

	// AI status / suggest validation + success / applied.
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/ai/status", nil); c != http.StatusOK {
		t.Fatalf("ai status=%d", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/ai-suggest", map[string]any{"operation": "refine", "consent": false}); c != http.StatusUnprocessableEntity {
		t.Fatalf("ai no consent=%d, want 422", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/ai-suggest", map[string]any{"operation": "bogus", "consent": true}); c != http.StatusUnprocessableEntity {
		t.Fatalf("ai bad op=%d, want 422", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/ai-suggest", map[string]any{"operation": "translate", "target_locale": "zz", "consent": true}); c != http.StatusUnprocessableEntity {
		t.Fatalf("ai bad locale=%d, want 422", c)
	}
	if c, aiOut := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/ai-suggest", map[string]any{"operation": "refine", "consent": true}); c != http.StatusOK || !strings.Contains(string(aiOut.Data), "Better") {
		t.Fatalf("ai suggest=%d %s", c, aiOut.Data)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/ai-applied", nil); c != http.StatusNoContent {
		t.Fatalf("ai applied=%d, want 204", c)
	}

	// AI error branch -> 503.
	prov.setErr(errors.New("upstream"))
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/ai-suggest", map[string]any{"operation": "summary", "consent": true}); c != http.StatusServiceUnavailable {
		t.Fatalf("ai err=%d, want 503", c)
	}

	// Media helper sanity check + slug redirect + missing preview signer.
	base.RecordSlugRedirect = func(context.Context, string, string, string) error { return nil }
	if err := base.recordPublishedSlugChange(context.Background(), pages.Page{Locale: "tr", Slug: "old", Status: pages.StatusPublished}, "tr", "new"); err != nil {
		t.Fatalf("recordPublishedSlugChange: %v", err)
	}
	if err := base.recordPublishedSlugChange(context.Background(), pages.Page{Locale: "tr", Slug: "same", Status: pages.StatusPublished}, "tr", "same"); err != nil {
		t.Fatalf("recordPublishedSlugChange same: %v", err)
	}
	noSigner := base
	noSigner.PreviewSigner = nil
	noSignerMux := http.NewServeMux()
	for _, rt := range noSigner.Routes() {
		noSignerMux.Handle(rt.Pattern, rt.Handler)
	}
	if c, _ := call(t, noSignerMux, editor, http.MethodPost, adminBase+"/"+page.ID+"/preview-link", nil); c != http.StatusNotFound {
		t.Fatalf("preview-link without signer=%d, want 404", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/bulk", map[string]any{"action": "export", "ids": []string{""}}); c != http.StatusUnprocessableEntity {
		t.Fatalf("bulk blank id=%d, want 422", c)
	}
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"?sort=views", nil); c != http.StatusOK {
		t.Fatalf("list sort views=%d", c)
	}
	_ = base.validatePageMedia(context.Background(), pages.Page{Body: `<p>No media refs</p>`})
	if !hasLocale([]string{"en_US", "tr"}, "en-US") || hasLocale([]string{"tr"}, "de") {
		t.Fatal("hasLocale unexpected result")
	}
	if estimateAITokens("hello world") < 1 {
		t.Fatal("estimateAITokens unexpected")
	}
}
