package transport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/trash"
)

type stubTrashRepo struct {
	entries    []trash.Entry
	listErr    error
	moveErr    error
	restoreErr error
}

func (s *stubTrashRepo) List(context.Context, int) ([]trash.Entry, error) {
	return s.entries, s.listErr
}

func (s *stubTrashRepo) Move(context.Context, trash.Kind, string, time.Time) error {
	return s.moveErr
}

func (s *stubTrashRepo) Restore(context.Context, trash.Kind, string, time.Time) error {
	return s.restoreErr
}

func newTrashMux(t *testing.T, repo trash.Repository, after func(context.Context, trash.Kind, string)) http.Handler {
	t.Helper()
	h := Handler{Service: trash.Service{Repository: repo}, AfterMutation: after}
	mux, err := router.New(h.Routes(), func(r *http.Request) bool {
		u := auth.UserFromContext(r.Context())
		return u != nil && u.Active
	})
	if err != nil {
		t.Fatal(err)
	}
	return security.CSRFMiddleware(false, nil)(mux)
}

func TestTrashListFilteringPermissionsAndErrors(t *testing.T) {
	now := time.Now().UTC()
	repo := &stubTrashRepo{
		entries: []trash.Entry{
			{Kind: trash.Pages, ID: "p1", Label: "About", Trashed: true, DeletedAt: now},
			{Kind: trash.Submissions, ID: "s1", Label: "Contact", Trashed: true, DeletedAt: now},
		},
	}
	h := newTrashMux(t, repo, nil)

	// No content or site permissions -> 403.
	noPerm := &auth.User{ID: "u1", Role: auth.RoleViewer, Active: true, PermissionOverrides: map[string]bool{auth.PermissionContentRead: false}}
	req := httptest.NewRequest(http.MethodGet, AdminBasePath, nil).WithContext(auth.WithUser(context.Background(), noPerm))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no perm list status=%d, want 403", rec.Code)
	}

	// Invalid limit -> 400.
	admin := &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}
	for _, q := range []string{"?limit=0", "?limit=101", "?limit=abc"} {
		req = httptest.NewRequest(http.MethodGet, AdminBasePath+q, nil).WithContext(auth.WithUser(context.Background(), admin))
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("list %s status=%d, want 400", q, rec.Code)
		}
	}

	// Editor sees pages only (submissions hidden).
	editor := &auth.User{ID: "e1", Role: auth.RoleEditor, Active: true}
	req = httptest.NewRequest(http.MethodGet, AdminBasePath+"?limit=10", nil).WithContext(auth.WithUser(context.Background(), editor))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("editor list status=%d: %s", rec.Code, rec.Body.String())
	}
	var env struct {
		Data []trashEntry `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	if len(env.Data) != 1 || env.Data[0].ID != "p1" {
		t.Fatalf("editor expected only p1, got %+v", env.Data)
	}

	// Admin filtered by ?kind=submissions sees s1 only.
	req = httptest.NewRequest(http.MethodGet, AdminBasePath+"?kind=submissions", nil).WithContext(auth.WithUser(context.Background(), admin))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &env)
	if rec.Code != http.StatusOK || len(env.Data) != 1 || env.Data[0].ID != "s1" {
		t.Fatalf("admin filtered submissions=%d %+v", rec.Code, env.Data)
	}

	// List repository error -> 503.
	repo.listErr = errors.New("db down")
	req = httptest.NewRequest(http.MethodGet, AdminBasePath, nil).WithContext(auth.WithUser(context.Background(), admin))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("list err status=%d, want 503", rec.Code)
	}
}

func TestTrashMoveRestoreErrorsAndAfterMutationHook(t *testing.T) {
	admin := &auth.User{ID: "a1", Role: auth.RoleAdmin, Active: true}
	doMut := func(h http.Handler, method, target string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, nil).WithContext(auth.WithUser(context.Background(), admin))
		req.AddCookie(&http.Cookie{Name: security.CSRFCookieName, Value: "tok"})
		req.Header.Set(security.CSRFHeaderName, "tok")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	var calls []string
	repo := &stubTrashRepo{}
	h := newTrashMux(t, repo, func(_ context.Context, k trash.Kind, id string) {
		calls = append(calls, string(k)+":"+id)
	})

	if r := doMut(h, http.MethodDelete, AdminBasePath+"/pages/p9"); r.Code != http.StatusNoContent {
		t.Fatalf("move ok status=%d", r.Code)
	}
	if r := doMut(h, http.MethodPost, AdminBasePath+"/pages/p9/restore"); r.Code != http.StatusNoContent {
		t.Fatalf("restore ok status=%d", r.Code)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 AfterMutation calls, got %v", calls)
	}

	// NotFound -> 404.
	repo.moveErr = trash.ErrNotFound
	repo.restoreErr = trash.ErrNotFound
	if r := doMut(h, http.MethodDelete, AdminBasePath+"/pages/p9"); r.Code != http.StatusNotFound {
		t.Fatalf("move 404 status=%d", r.Code)
	}
	if r := doMut(h, http.MethodPost, AdminBasePath+"/pages/p9/restore"); r.Code != http.StatusNotFound {
		t.Fatalf("restore 404 status=%d", r.Code)
	}

	// Unexpected error -> 503.
	repo.moveErr = errors.New("boom")
	repo.restoreErr = errors.New("boom")
	if r := doMut(h, http.MethodDelete, AdminBasePath+"/pages/p9"); r.Code != http.StatusServiceUnavailable {
		t.Fatalf("move 503 status=%d", r.Code)
	}
	if r := doMut(h, http.MethodPost, AdminBasePath+"/pages/p9/restore"); r.Code != http.StatusServiceUnavailable {
		t.Fatalf("restore 503 status=%d", r.Code)
	}
}
