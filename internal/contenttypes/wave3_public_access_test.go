package contenttypes

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWave3PublicFalseCreateOnlyDeniesReadAndExpand(t *testing.T) {
	service, types := newServiceFor(t, `id: leads
label: Leads
public: false
access_rules:
  create: "public"
fields:
  - {id: email, label: Email, kind: text, required: true}
`, `id: articles
label: Articles
public: true
fields:
  - {id: title, label: Title, kind: text, required: true}
  - {id: lead, label: Lead, kind: relation, to: leads}
`)
	leadRec, err := service.CreateRecord(context.Background(), "leads", map[string]any{"email": "secret@example.test"})
	if err != nil {
		t.Fatalf("create lead: %v", err)
	}
	if _, err := service.CreateRecord(context.Background(), "articles", map[string]any{"title": "Hello", "lead": leadRec.ID}); err != nil {
		t.Fatalf("create article: %v", err)
	}

	api := PublicAPI{Service: service, Types: types}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/content/{type}", api.List)
	mux.HandleFunc("GET /api/v1/content/{type}/{id}", api.Get)
	mux.HandleFunc("POST /api/v1/content/{type}", api.Create)

	// Anonymous POST create must succeed
	postReq := httptest.NewRequest(http.MethodPost, "/api/v1/content/leads", bytes.NewBufferString(`{"email":"new@example.test"}`))
	postReq.Header.Set("Content-Type", "application/json")
	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, postReq)
	if postRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on public create, got %d: %s", postRec.Code, postRec.Body.String())
	}

	// Anonymous GET list and detail must return 404
	for _, path := range []string{"/api/v1/content/leads", "/api/v1/content/leads/" + leadRec.ID} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s: expected 404, got %d: %s", path, rec.Code, rec.Body.String())
		}
	}

	// ?expand=lead must NOT leak the private leads record
	expReq := httptest.NewRequest(http.MethodGet, "/api/v1/content/articles?expand=lead", nil)
	expRec := httptest.NewRecorder()
	mux.ServeHTTP(expRec, expReq)
	if bytes.Contains(expRec.Body.Bytes(), []byte("secret@example.test")) {
		t.Fatalf("?expand= leaked private record: %s", expRec.Body.String())
	}
}
