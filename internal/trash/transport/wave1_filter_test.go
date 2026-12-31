package transport

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/trash"
)

type mixedRepository struct {
	entries []trash.Entry
}

func (m mixedRepository) List(context.Context, int) ([]trash.Entry, error) { return m.entries, nil }
func (m mixedRepository) Move(context.Context, trash.Kind, string, time.Time) error {
	return nil
}
func (m mixedRepository) Restore(context.Context, trash.Kind, string, time.Time) error {
	return nil
}

func TestTrashListExcludesLiveEntries(t *testing.T) {
	now := time.Now().UTC()
	h := Handler{
		Service: trash.Service{
			Repository: mixedRepository{
				entries: []trash.Entry{
					{Kind: trash.Pages, ID: "live-1", Label: "Live Page", Trashed: false},
					{Kind: trash.Pages, ID: "trash-1", Label: "Deleted Page", Trashed: true, DeletedAt: now},
				},
			},
		},
	}
	mux, err := router.New(h.Routes(), func(r *http.Request) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, AdminBasePath, nil)
	req = req.WithContext(auth.WithUser(req.Context(), &auth.User{ID: "u1", Role: auth.RoleAdmin, Active: true}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) != 1 || resp.Data[0].ID != "trash-1" {
		t.Fatalf("expected only trash-1, got %+v", resp.Data)
	}
}
