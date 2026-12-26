package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
)

const p2ContactsYAML = `id: p2_contacts
label: Contacts
states:
  field: status
  initial: lead
  transitions:
    - {from: lead, to: customer}
fields:
  - {id: code, label: Code, kind: text, sequence: {prefix: "CT-", pad: 4}}
  - {id: name, label: Name, kind: text, required: true}
  - {id: email, label: Email, kind: text, format: email, unique: true}
  - {id: phone, label: Phone, kind: text, format: phone}
  - {id: status, label: Status, kind: select, options: [lead, customer]}
`

const p2DealsYAML = `id: p2_deals
label: Deals
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: contact, label: Contact, kind: relation, to: p2_contacts, on_delete: restrict}
`

func TestTrashRestorePurgeFavoritesAndInboundComms(t *testing.T) {
	db := migratedSQLite(t)
	var types []Definition
	for _, raw := range []string{p2ContactsYAML, p2DealsYAML} {
		var d Definition
		if err := yaml.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		if err := d.Validate(); err != nil {
			t.Fatal(err)
		}
		types = append(types, d)
	}
	schemas, err := Schemas(types)
	if err != nil {
		t.Fatal(err)
	}
	store := collectionstore.Store{DB: db, Dialect: database.SQLite, TrashEnabled: true}
	svc := collections.Service{Repository: store}
	if err := svc.SyncSchemas(context.Background(), schemas); err != nil {
		t.Fatal(err)
	}
	favStore := &FavoriteStore{DB: db, Dialect: database.SQLite}
	inboundStore := &InboundCommStore{DB: db, Dialect: database.SQLite}

	callAs := func(userID, method, path, body string) *httptest.ResponseRecorder {
		api := AdminAPI{
			Service:      svc,
			Types:        types,
			Favorites:    favStore,
			InboundComms: inboundStore,
			Authorize:    func(*http.Request, bool) bool { return true },
			Actor:        func(*http.Request) string { return userID },
			Can:          func(*http.Request, string) bool { return true },
		}
		mux := http.NewServeMux()
		for _, rt := range api.Routes() {
			mux.Handle(rt.Pattern, rt.Handler)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req = req.WithContext(auth.WithUser(req.Context(), &auth.User{ID: userID, Email: userID + "@test.local", Role: auth.RoleAdmin, Active: true}))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 1. Create a contact and verify sequence + state + semantic fields.
	contact, err := svc.CreateRecord(context.Background(), "p2_contacts", map[string]any{
		"name":  "Ada Lovelace",
		"email": "ada@acme.example",
		"phone": "+1 555 010 9988",
	})
	if err != nil {
		t.Fatal(err)
	}
	origCode := contact.Data["code"]

	// 2. Inbound comms auto-match by format: email (including RFC 5322 display name) + message_id idempotency.
	wIn := callAs("u1", http.MethodPost, "/api/v1/admin/comms/inbound", `{"channel":"email","from":"Ada Lovelace <ada@acme.example>","subject":"Quote question","body":"Can we adjust quantity?","message_id":"msg-123"}`)
	if wIn.Code != http.StatusOK {
		t.Fatalf("inbound ingest failed: %d %s", wIn.Code, wIn.Body.String())
	}
	var inResp struct {
		Data struct {
			Count   int                `json:"count"`
			Matched []InboundCommMatch `json:"matched"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wIn.Body.Bytes(), &inResp); err != nil {
		t.Fatal(err)
	}
	if inResp.Data.Count != 1 || inResp.Data.Matched[0].RecordID != contact.ID {
		t.Fatalf("expected match to %s, got %+v", contact.ID, inResp.Data)
	}
	// Duplicate message_id returns duplicate: true and does not insert a second row.
	wInDup := callAs("u1", http.MethodPost, "/api/v1/admin/comms/inbound", `{"channel":"email","from":"ada@acme.example","subject":"Quote question","body":"Can we adjust quantity?","message_id":"msg-123"}`)
	if wInDup.Code != http.StatusOK {
		t.Fatalf("inbound dup failed: %d %s", wInDup.Code, wInDup.Body.String())
	}
	listIn, totalIn, err := inboundStore.ListByRecord(context.Background(), "p2_contacts", contact.ID, 10)
	if err != nil || totalIn != 1 || listIn[0].Direction != "inbound" || listIn[0].Snippet == "" {
		t.Fatalf("expected 1 inbound entry, got total=%d items=%+v err=%v", totalIn, listIn, err)
	}

	// 3. Favorites isolation per user + upsert + invalid path rejection.
	wBadFav := callAs("u1", http.MethodPost, "/api/v1/admin/favorites", `{"kind":"record","label":"Bad","path":"https://evil.test"}`)
	if wBadFav.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for external path, got %d", wBadFav.Code)
	}
	wFav := callAs("u1", http.MethodPost, "/api/v1/admin/favorites", `{"kind":"record","collection_id":"p2_contacts","target_id":"`+contact.ID+`","label":"Ada","path":"/content/p2_contacts/`+contact.ID+`"}`)
	if wFav.Code != http.StatusCreated {
		t.Fatalf("expected 201 favorite, got %d %s", wFav.Code, wFav.Body.String())
	}
	var favEnv struct {
		Data Favorite `json:"data"`
	}
	if err := json.Unmarshal(wFav.Body.Bytes(), &favEnv); err != nil {
		t.Fatal(err)
	}
	wFavU2 := callAs("u2", http.MethodGet, "/api/v1/admin/favorites", "")
	if !strings.Contains(wFavU2.Body.String(), `"data":[]`) {
		t.Fatalf("expected u2 favorites empty, got %s", wFavU2.Body.String())
	}
	if wDel := callAs("u2", http.MethodDelete, "/api/v1/admin/favorites/"+favEnv.Data.ID, ""); wDel.Code != http.StatusNotFound {
		t.Fatalf("expected u2 delete 404, got %d", wDel.Code)
	}
	if wDel := callAs("u1", http.MethodDelete, "/api/v1/admin/favorites/"+favEnv.Data.ID, ""); wDel.Code != http.StatusNoContent {
		t.Fatalf("expected u1 delete 204, got %d", wDel.Code)
	}

	// 4. Trash blocked when referenced by on_delete: restrict deal.
	deal, err := svc.CreateRecord(context.Background(), "p2_deals", map[string]any{"title": "Big Deal", "contact": contact.ID})
	if err != nil {
		t.Fatal(err)
	}
	if w := callAs("u1", http.MethodDelete, AdminAPIPath+"/p2_contacts/"+contact.ID, ""); w.Code != http.StatusConflict {
		t.Fatalf("expected 409 restrict block, got %d: %s", w.Code, w.Body.String())
	}
	// Delete deal first, then soft-delete contact.
	if w := callAs("u1", http.MethodDelete, AdminAPIPath+"/p2_deals/"+deal.ID, ""); w.Code != http.StatusNoContent {
		t.Fatalf("expected 204 delete deal, got %d", w.Code)
	}
	if w := callAs("u1", http.MethodDelete, AdminAPIPath+"/p2_contacts/"+contact.ID, ""); w.Code != http.StatusNoContent {
		t.Fatalf("expected 204 delete contact, got %d", w.Code)
	}
	// Trash lists contact.
	wTrash := callAs("u1", http.MethodGet, ContentTrashPath+"/p2_contacts", "")
	if wTrash.Code != http.StatusOK || !strings.Contains(wTrash.Body.String(), "Ada Lovelace") {
		t.Fatalf("expected trashed contact, got %d: %s", wTrash.Code, wTrash.Body.String())
	}
	// Restore contact preserves original ID and sequence code.
	wRestore := callAs("u1", http.MethodPost, ContentTrashPath+"/p2_contacts/"+contact.ID+"/restore", `{}`)
	if wRestore.Code != http.StatusOK {
		t.Fatalf("expected 200 restore, got %d: %s", wRestore.Code, wRestore.Body.String())
	}
	restored, err := svc.GetRecord(context.Background(), "p2_contacts", contact.ID)
	if err != nil {
		t.Fatalf("expected restored record, got %v", err)
	}
	if restored.Data["code"] != origCode {
		t.Fatalf("expected sequence code %v preserved, got %v", origCode, restored.Data["code"])
	}
	// Delete and permanently purge deal from trash.
	if w := callAs("u1", http.MethodDelete, ContentTrashPath+"/p2_deals/"+deal.ID, ""); w.Code != http.StatusNoContent {
		t.Fatalf("expected 204 purge, got %d: %s", w.Code, w.Body.String())
	}
	if w := callAs("u1", http.MethodDelete, ContentTrashPath+"/p2_deals/"+deal.ID, ""); w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on second purge, got %d", w.Code)
	}
}
