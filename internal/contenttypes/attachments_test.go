package contenttypes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/migrations"
)

type memAttachmentBlobs struct {
	mu    sync.Mutex
	files map[string][]byte
}

func newMemAttachmentBlobs() *memAttachmentBlobs {
	return &memAttachmentBlobs{files: make(map[string][]byte)}
}

func (m *memAttachmentBlobs) Put(_ context.Context, key string, r io.Reader, _ int64, _ string) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[key] = b
	return nil
}

func (m *memAttachmentBlobs) Get(_ context.Context, key string) (io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.files[key]
	if !ok {
		return nil, errors.New("not found")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m *memAttachmentBlobs) Delete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, key)
	return nil
}

func newMultipartUploadRequest(t *testing.T, url, fieldID, filename string, content []byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	if err := mw.WriteField("field_id", fieldID); err != nil {
		t.Fatal(err)
	}
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, url, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestRecordScopedPrivateAttachmentsRBACAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	db, err := database.Open(ctx, database.SQLite, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	def := Definition{
		ID:         "intake_forms",
		Label:      "Intake Forms",
		TitleField: "title",
		AccessRules: &AccessRules{
			Read:   "authenticated",
			Update: "authenticated",
		},
		Fields: []Field{
			{ID: "title", Label: "Title", Kind: "text", Required: true},
			{ID: "consent_pdf", Label: "Consent PDF", Kind: "attachment", Visibility: "private", ReadPermission: "intake.att.read", WritePermission: "intake.att.write"},
		},
	}
	if err := def.Validate(); err != nil {
		t.Fatalf("Definition.Validate failed: %v", err)
	}
	schemas, err := Schemas([]Definition{def})
	if err != nil {
		t.Fatal(err)
	}

	colStore := collectionstore.Store{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	svc := collections.Service{Repository: colStore}
	scopeAlpha, err := tenant.NewScope("tenant-alpha", "tenant-alpha")
	if err != nil {
		t.Fatal(err)
	}
	scopeBeta, err := tenant.NewScope("tenant-beta", "tenant-beta")
	if err != nil {
		t.Fatal(err)
	}
	alphaCtx := tenant.WithScope(ctx, scopeAlpha)
	betaCtx := tenant.WithScope(ctx, scopeBeta)
	if err := svc.SyncSchemas(alphaCtx, schemas); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncSchemas(betaCtx, schemas); err != nil {
		t.Fatal(err)
	}
	rec, err := svc.CreateRecord(alphaCtx, "intake_forms", map[string]any{"title": "Patient Consent"})
	if err != nil {
		t.Fatal(err)
	}

	blobs := newMemAttachmentBlobs()
	attStore := AttachmentStore{DB: db, Dialect: database.SQLite, RequireTenantScope: true}
	adminAPI := AdminAPI{
		Service:   svc,
		Types:     []Definition{def},
		Authorize: func(_ *http.Request, _ bool) bool { return true },
		Can: func(r *http.Request, perm string) bool {
			return r.Header.Get("X-Perms") == "all" || strings.Contains(r.Header.Get("X-Perms"), perm)
		},
		Actor:           func(_ *http.Request) string { return "staff@example.com" },
		Attachments:     attStore,
		AttachmentBlobs: blobs,
	}
	pubAPI := PublicAPI{
		Service:         svc,
		Types:           []Definition{def},
		Attachments:     attStore,
		AttachmentBlobs: blobs,
		ResolvePrincipal: func(r *http.Request) Principal {
			if r.Header.Get("X-Auth") == "1" {
				return Principal{Email: "member@example.com", IsMember: true, Role: r.Header.Get("X-Perms")}
			}
			return Principal{Anonymous: true}
		},
	}

	// 1. Upload without write_permission -> 403.
	reqDenied := newMultipartUploadRequest(t, "/api/v1/admin/content/intake_forms/"+rec.ID+"/attachments", "consent_pdf", "consent.txt", []byte("signed consent"))
	reqDenied = reqDenied.WithContext(alphaCtx)
	reqDenied.SetPathValue("type", "intake_forms")
	reqDenied.SetPathValue("id", rec.ID)
	reqDenied.Header.Set("X-Perms", "intake.att.read")
	recDenied := httptest.NewRecorder()
	adminAPI.UploadAttachment(recDenied, reqDenied)
	if recDenied.Code != http.StatusForbidden {
		t.Fatalf("upload without write_permission status = %d, want 403", recDenied.Code)
	}

	// 2. Upload with write_permission -> 201 and excluded from media_assets gallery.
	reqUp := newMultipartUploadRequest(t, "/api/v1/admin/content/intake_forms/"+rec.ID+"/attachments", "consent_pdf", "../consent.txt", []byte("signed consent"))
	reqUp = reqUp.WithContext(alphaCtx)
	reqUp.SetPathValue("type", "intake_forms")
	reqUp.SetPathValue("id", rec.ID)
	reqUp.Header.Set("X-Perms", "all")
	recUp := httptest.NewRecorder()
	adminAPI.UploadAttachment(recUp, reqUp)
	if recUp.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, want 201 (%s)", recUp.Code, recUp.Body.String())
	}
	var upEnv struct {
		Data Attachment `json:"data"`
	}
	if err := json.Unmarshal(recUp.Body.Bytes(), &upEnv); err != nil {
		t.Fatal(err)
	}
	if upEnv.Data.ID == "" || upEnv.Data.Visibility != "private" || upEnv.Data.Filename != "consent.txt" {
		t.Fatalf("unexpected uploaded attachment: %+v", upEnv.Data)
	}
	var mediaCount int
	_ = db.QueryRowContext(ctx, "SELECT COUNT(*) FROM media_assets").Scan(&mediaCount)
	if mediaCount != 0 {
		t.Fatalf("private attachment leaked into media_assets gallery (%d rows)", mediaCount)
	}

	// 3. Anonymous public download -> 401; unauthorized portal user -> 403; authorized portal user -> 200.
	anonReq := httptest.NewRequest(http.MethodGet, "/api/v1/content/intake_forms/"+rec.ID+"/attachments/"+upEnv.Data.ID, nil).WithContext(alphaCtx)
	anonReq.SetPathValue("type", "intake_forms")
	anonReq.SetPathValue("id", rec.ID)
	anonReq.SetPathValue("att_id", upEnv.Data.ID)
	anonRec := httptest.NewRecorder()
	pubAPI.DownloadAttachment(anonRec, anonReq)
	if anonRec.Code != http.StatusUnauthorized {
		t.Fatalf("anon download status = %d, want 401", anonRec.Code)
	}

	noPermReq := httptest.NewRequest(http.MethodGet, "/api/v1/content/intake_forms/"+rec.ID+"/attachments/"+upEnv.Data.ID, nil).WithContext(alphaCtx)
	noPermReq.SetPathValue("type", "intake_forms")
	noPermReq.SetPathValue("id", rec.ID)
	noPermReq.SetPathValue("att_id", upEnv.Data.ID)
	noPermReq.Header.Set("X-Auth", "1")
	noPermRec := httptest.NewRecorder()
	pubAPI.DownloadAttachment(noPermRec, noPermReq)
	if noPermRec.Code != http.StatusForbidden {
		t.Fatalf("portal download without read_permission status = %d, want 403", noPermRec.Code)
	}

	okReq := httptest.NewRequest(http.MethodGet, "/api/v1/content/intake_forms/"+rec.ID+"/attachments/"+upEnv.Data.ID, nil).WithContext(alphaCtx)
	okReq.SetPathValue("type", "intake_forms")
	okReq.SetPathValue("id", rec.ID)
	okReq.SetPathValue("att_id", upEnv.Data.ID)
	okReq.Header.Set("X-Auth", "1")
	okReq.Header.Set("X-Perms", "intake.att.read")
	okRec := httptest.NewRecorder()
	pubAPI.DownloadAttachment(okRec, okReq)
	if okRec.Code != http.StatusOK || okRec.Body.String() != "signed consent" {
		t.Fatalf("authorized download failed: status=%d body=%q", okRec.Code, okRec.Body.String())
	}
	if !strings.Contains(okRec.Header().Get("Content-Disposition"), "attachment") || okRec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security download headers: %+v", okRec.Header())
	}

	// 4. Cross-tenant access -> 404.
	crossReq := httptest.NewRequest(http.MethodGet, "/api/v1/admin/content/intake_forms/"+rec.ID+"/attachments/"+upEnv.Data.ID, nil).WithContext(betaCtx)
	crossReq.SetPathValue("type", "intake_forms")
	crossReq.SetPathValue("id", rec.ID)
	crossReq.SetPathValue("att_id", upEnv.Data.ID)
	crossReq.Header.Set("X-Perms", "all")
	crossRec := httptest.NewRecorder()
	adminAPI.DownloadAttachment(crossRec, crossReq)
	if crossRec.Code != http.StatusNotFound {
		t.Fatalf("cross-tenant download status = %d, want 404", crossRec.Code)
	}

	// 5. Delete removes metadata & blob.
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/admin/content/intake_forms/"+rec.ID+"/attachments/"+upEnv.Data.ID, nil).WithContext(alphaCtx)
	delReq.SetPathValue("type", "intake_forms")
	delReq.SetPathValue("id", rec.ID)
	delReq.SetPathValue("att_id", upEnv.Data.ID)
	delReq.Header.Set("X-Perms", "all")
	delRec := httptest.NewRecorder()
	adminAPI.DeleteAttachment(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want 204", delRec.Code)
	}
	if len(blobs.files) != 0 {
		t.Fatalf("expected blob store empty after delete, got %d files", len(blobs.files))
	}
}
