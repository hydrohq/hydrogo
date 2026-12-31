package transport

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
)

func TestPagesTransportEndpointsAndErrors(t *testing.T) {
	_, mux := newTestHandler(t)
	editor := editorContext(auth.RoleEditor)
	viewer := editorContext(auth.RoleViewer)

	// Block catalog & layouts (200 for editor/viewer, 403 for unauthenticated).
	if code, _ := call(t, mux, context.Background(), http.MethodGet, adminBase+"/blocks", nil); code != http.StatusForbidden {
		t.Fatalf("anon blocks status=%d, want 403", code)
	}
	if code, _ := call(t, mux, viewer, http.MethodGet, adminBase+"/blocks", nil); code != http.StatusOK {
		t.Fatalf("viewer blocks status=%d, want 200", code)
	}
	if code, _ := call(t, mux, editor, http.MethodGet, adminBase+"/layouts", nil); code != http.StatusOK {
		t.Fatalf("editor layouts status=%d, want 200", code)
	}

	// Create + publish a page.
	code, out := call(t, mux, editor, http.MethodPost, adminBase, map[string]any{
		"slug": "pricing", "title": "Pricing", "body": "<p>Plans</p>", "locale": "tr",
	})
	if code != http.StatusCreated {
		t.Fatalf("create status=%d (%s)", code, out.Code)
	}
	page := decodePage(t, out.Data)

	// Viewer cannot create/update/publish/translate/bulk/preview-link.
	if c, _ := call(t, mux, viewer, http.MethodPost, adminBase, map[string]any{}); c != http.StatusForbidden {
		t.Fatalf("viewer create status=%d, want 403", c)
	}
	if c, _ := call(t, mux, viewer, http.MethodPut, adminBase+"/"+page.ID, map[string]any{"version": 1}); c != http.StatusForbidden {
		t.Fatalf("viewer update status=%d, want 403", c)
	}
	if c, _ := call(t, mux, viewer, http.MethodPost, adminBase+"/"+page.ID+"/publish", map[string]any{"version": 1}); c != http.StatusForbidden {
		t.Fatalf("viewer publish status=%d, want 403", c)
	}

	// Invalid layout_template, missing version on update/publish.
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase, map[string]any{"slug": "x", "title": "X", "layout_template": "no-such-layout"}); c != http.StatusUnprocessableEntity {
		t.Fatalf("bad layout status=%d, want 422", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPut, adminBase+"/"+page.ID, map[string]any{"slug": "pricing", "title": "P"}); c != http.StatusUnprocessableEntity {
		t.Fatalf("missing version update status=%d, want 422", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/publish", map[string]any{}); c != http.StatusUnprocessableEntity {
		t.Fatalf("missing version publish status=%d, want 422", c)
	}

	// List query validation & sorting.
	for _, q := range []string{"?limit=0", "?limit=200", "?offset=-1", "?status=archived"} {
		if c, _ := call(t, mux, editor, http.MethodGet, adminBase+q, nil); c != http.StatusBadRequest {
			t.Fatalf("list %s status=%d, want 400", q, c)
		}
	}
	for _, q := range []string{"?sort=title", "?sort=-title", "?sort=updated_at", "?locale=tr"} {
		if c, _ := call(t, mux, editor, http.MethodGet, adminBase+q, nil); c != http.StatusOK {
			t.Fatalf("list %s status=%d, want 200", q, c)
		}
	}

	// Admin get (200 + 404).
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/"+page.ID, nil); c != http.StatusOK {
		t.Fatalf("admin get status=%d", c)
	}
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/missing", nil); c != http.StatusNotFound {
		t.Fatalf("admin get missing status=%d, want 404", c)
	}

	// Publish & public by-slug + missing + invalid limit.
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/publish", map[string]any{"version": 1}); c != http.StatusOK {
		t.Fatalf("publish status=%d", c)
	}
	if c, _ := call(t, mux, context.Background(), http.MethodGet, publicBase+"/by-slug?locale=tr&slug=pricing", nil); c != http.StatusOK {
		t.Fatalf("by-slug status=%d", c)
	}
	if c, _ := call(t, mux, context.Background(), http.MethodGet, publicBase+"/tr/no-such-page", nil); c != http.StatusNotFound {
		t.Fatalf("public missing status=%d, want 404", c)
	}
	if c, _ := call(t, mux, context.Background(), http.MethodGet, publicBase+"?limit=999", nil); c != http.StatusBadRequest {
		t.Fatalf("public bad limit status=%d, want 400", c)
	}

	// Translate: invalid same locale -> 422, new locale -> 201, stale update -> 409, valid update -> 200.
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/translate", map[string]any{"locale": "tr", "title": "Same"}); c != http.StatusUnprocessableEntity {
		t.Fatalf("translate same locale status=%d, want 422", c)
	}
	c, trOut := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/translate", map[string]any{"locale": "en", "title": "Pricing EN", "body": "<p>Plans EN</p>"})
	if c != http.StatusCreated {
		t.Fatalf("translate create status=%d (%s)", c, trOut.Code)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/translate", map[string]any{"locale": "en", "title": "Pricing EN 2", "body": "<p>2</p>", "version": 99}); c != http.StatusConflict {
		t.Fatalf("translate stale status=%d, want 409", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/translate", map[string]any{"locale": "en", "title": "Pricing EN 2", "body": "<p>2</p>", "version": 1}); c != http.StatusOK {
		t.Fatalf("translate update status=%d, want 200", c)
	}

	// Bulk CSV export + invalid action/ids.
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/bulk", map[string]any{"action": "delete", "ids": []string{page.ID}}); c != http.StatusUnprocessableEntity {
		t.Fatalf("bulk bad action status=%d, want 422", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/bulk", map[string]any{"action": "export", "ids": []string{}}); c != http.StatusUnprocessableEntity {
		t.Fatalf("bulk empty ids status=%d, want 422", c)
	}
	bulkBody, _ := json.Marshal(map[string]any{"action": "export", "ids": []string{page.ID}})
	bulkReq := httptest.NewRequest(http.MethodPost, adminBase+"/bulk", bytes.NewReader(bulkBody)).WithContext(editor)
	bulkReq.Header.Set("Content-Type", "application/json")
	bulkRec := httptest.NewRecorder()
	mux.ServeHTTP(bulkRec, bulkReq)
	if bulkRec.Code != http.StatusOK || !strings.Contains(bulkRec.Body.String(), "pricing") {
		t.Fatalf("bulk export status=%d body=%s", bulkRec.Code, bulkRec.Body.String())
	}

	// Preview link + public preview + bad token.
	c, pvOut := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/preview-link", nil)
	if c != http.StatusCreated {
		t.Fatalf("preview-link status=%d", c)
	}
	var pv struct {
		URL string `json:"url"`
	}
	_ = json.Unmarshal(pvOut.Data, &pv)
	if c, _ := call(t, mux, context.Background(), http.MethodGet, pv.URL, nil); c != http.StatusOK {
		t.Fatalf("publicPreview valid status=%d url=%s", c, pv.URL)
	}
	if c, _ := call(t, mux, context.Background(), http.MethodGet, publicBase+"/"+page.ID+"/preview?token=bad", nil); c != http.StatusNotFound {
		t.Fatalf("publicPreview bad status=%d, want 404", c)
	}

	// Revisions: list bad limit, get revision, restore stale & valid.
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/"+page.ID+"/revisions?limit=99", nil); c != http.StatusBadRequest {
		t.Fatalf("revisions bad limit status=%d, want 400", c)
	}
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/"+page.ID+"/revisions/1", nil); c != http.StatusOK {
		t.Fatalf("revision 1 status=%d", c)
	}
	if c, _ := call(t, mux, editor, http.MethodGet, adminBase+"/"+page.ID+"/revisions/999", nil); c != http.StatusNotFound {
		t.Fatalf("revision 999 status=%d, want 404", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/revisions/1/restore", map[string]any{"version": 99}); c != http.StatusConflict {
		t.Fatalf("restore stale status=%d, want 409", c)
	}
	if c, _ := call(t, mux, editor, http.MethodPost, adminBase+"/"+page.ID+"/revisions/1/restore", map[string]any{"version": 2}); c != http.StatusOK {
		t.Fatalf("restore valid status=%d", c)
	}

	// Import CSV: map -> preview -> import.
	sendImport := func(fields map[string]string) (int, envelope) {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fw, _ := mw.CreateFormFile("file", "pages.csv")
		_, _ = fw.Write([]byte("locale,slug,title,body\ntr,imported-page,Imported,<p>Hello</p>\ntr,pricing,Dup,<p>Dup</p>\n"))
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		_ = mw.Close()
		req := httptest.NewRequest(http.MethodPost, adminBase+"/import", &buf).WithContext(editor)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var res envelope
		_ = json.Unmarshal(rec.Body.Bytes(), &res)
		return rec.Code, res
	}
	if c, r := sendImport(nil); c != http.StatusOK || !strings.Contains(string(r.Data), `"step":"map"`) {
		t.Fatalf("import map=%d %s", c, r.Data)
	}
	if c, r := sendImport(map[string]string{"map_locale": "0", "map_slug": "1", "map_title": "2", "map_body": "3", "action": "preview"}); c != http.StatusOK || !strings.Contains(string(r.Data), `"valid":1`) {
		t.Fatalf("import preview=%d %s", c, r.Data)
	}
	if c, r := sendImport(map[string]string{"map_locale": "0", "map_slug": "1", "map_title": "2", "map_body": "3", "action": "import"}); c != http.StatusOK || !strings.Contains(string(r.Data), `"created":1`) {
		t.Fatalf("import run=%d %s", c, r.Data)
	}
}
