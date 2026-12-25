package contenttypes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
)

type spyCommStore struct {
	items   []CommunicationEntry
	retried string
}

func (s *spyCommStore) ListRecordCommunications(_ context.Context, _, _ string, _, _ int) ([]CommunicationEntry, int, error) {
	return s.items, len(s.items), nil
}

func (s *spyCommStore) RetryRecordCommunication(_ context.Context, _, _, id string) error {
	for i := range s.items {
		if s.items[i].ID == id && s.items[i].CanRetry {
			s.retried = id
			s.items[i].Status = "queued"
			s.items[i].CanRetry = false
			return nil
		}
	}
	return errors.New("not retryable")
}

func TestCommunicationsHTTPPermissionsAndRetry(t *testing.T) {
	db := migratedSQLite(t)
	var def Definition
	raw := `id: comms_customers
label: Customers
permissions:
  read: crm.customers.read
  write: crm.customers.write
fields:
  - {id: name, label: Name, kind: text, required: true}
`
	if err := yaml.Unmarshal([]byte(raw), &def); err != nil {
		t.Fatal(err)
	}
	schemas, err := Schemas([]Definition{def})
	if err != nil {
		t.Fatal(err)
	}
	svc := collections.Service{Repository: collectionstore.Store{DB: db, Dialect: database.SQLite}}
	if err := svc.SyncSchemas(context.Background(), schemas); err != nil {
		t.Fatal(err)
	}
	rec, err := svc.CreateRecord(context.Background(), "comms_customers", map[string]any{"name": "Acme"})
	if err != nil {
		t.Fatal(err)
	}
	spy := &spyCommStore{
		items: []CommunicationEntry{
			{ID: "nob_1", Channel: "email", Status: "sent", RecipientMasked: "al***@example.com", Subject: "Welcome", Timestamp: "2026-12-25T10:00:00Z"},
			{ID: "nob_2", Channel: "sms", Status: "failed", RecipientMasked: "***4567", LastError: "timeout", Attempts: 3, Timestamp: "2026-12-25T10:05:00Z", CanRetry: true},
		},
	}

	call := func(method, path string, perms map[string]bool) *httptest.ResponseRecorder {
		api := AdminAPI{
			Service:        svc,
			Types:          []Definition{def},
			Communications: spy,
			Authorize:      func(*http.Request, bool) bool { return true },
			Actor:          func(*http.Request) string { return "ops@test.local" },
			Can:            func(_ *http.Request, p string) bool { return perms[p] },
		}
		w := httptest.NewRecorder()
		adminMux(api).ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}

	// Missing read permission -> 403
	w := call(http.MethodGet, "/api/v1/admin/content/comms_customers/"+rec.ID+"/communications", map[string]bool{})
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing read perm: want 403 got %d", w.Code)
	}

	// With read permission -> 200 and masked recipients
	w = call(http.MethodGet, "/api/v1/admin/content/comms_customers/"+rec.ID+"/communications", map[string]bool{"crm.customers.read": true})
	if w.Code != http.StatusOK {
		t.Fatalf("list comms: want 200 got %d: %s", w.Code, w.Body.String())
	}
	var listResp struct {
		Data []CommunicationEntry `json:"data"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &listResp)
	if len(listResp.Data) != 2 || listResp.Data[0].RecipientMasked != "al***@example.com" {
		t.Fatalf("unexpected comms list: %+v", listResp.Data)
	}

	// Retry without write permission -> 403
	w = call(http.MethodPost, "/api/v1/admin/content/comms_customers/"+rec.ID+"/communications/nob_2/retry", map[string]bool{"crm.customers.read": true})
	if w.Code != http.StatusForbidden {
		t.Fatalf("retry without write perm: want 403 got %d", w.Code)
	}

	// Retry with write permission -> 200
	w = call(http.MethodPost, "/api/v1/admin/content/comms_customers/"+rec.ID+"/communications/nob_2/retry", map[string]bool{"crm.customers.read": true, "crm.customers.write": true})
	if w.Code != http.StatusOK || spy.retried != "nob_2" {
		t.Fatalf("retry: want 200 & nob_2, got %d (%s)", w.Code, spy.retried)
	}
}
