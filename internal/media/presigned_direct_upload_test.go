package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/storage"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type memoryBlobStore struct {
	objects map[string][]byte
}

func newMemoryBlobStore() *memoryBlobStore {
	return &memoryBlobStore{objects: make(map[string][]byte)}
}

func (m *memoryBlobStore) Put(_ context.Context, key string, r io.Reader, size int64, _ string) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	m.objects[key] = data
	return nil
}

func (m *memoryBlobStore) Get(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := m.objects[key]
	if !ok {
		return nil, errors.New("object not found")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (m *memoryBlobStore) Delete(_ context.Context, key string) error {
	delete(m.objects, key)
	return nil
}

type mockQuarantineSigner struct {
	*memoryBlobStore
}

func (m *mockQuarantineSigner) PresignedQuarantineUploadURL(_ context.Context, key string, expiry time.Duration) (string, error) {
	return "https://s3.example.test/bucket/" + key + "?signed=true&expires=" + expiry.String(), nil
}

func TestUploadURLAndConfirmUpload(t *testing.T) {
	memStore := newMemoryBlobStore()
	signer := &mockQuarantineSigner{memoryBlobStore: memStore}
	repo := &mockDirectUploadAssetRepo{assets: make(map[string]Asset)}

	db, err := database.Open(context.Background(), database.SQLite, "file:upload-url-test?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	svc := Service{
		BlobStore:    signer,
		Assets:       repo,
		Transactions: database.NewTransactor(db),
		Uploader: &Uploader{
			MaxBytes: 10 << 20, // 10MB
		},
	}
	h := HTTPHandler{
		Service: svc,
		DB:      db,
	}

	mux := http.NewServeMux()
	for _, route := range h.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}

	editor := &auth.User{ID: "editor1", Role: auth.RoleEditor, Active: true}

	// 1. Unauthenticated request rejected
	req := httptest.NewRequest("POST", "/api/v1/media/upload-url", strings.NewReader(`{"filename":"test.png"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden for unauthenticated request, got %d", w.Code)
	}

	// 2. Disallowed extension rejected
	req = httptest.NewRequest("POST", "/api/v1/media/upload-url", strings.NewReader(`{"filename":"danger.exe"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(context.Background(), editor))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for disallowed extension, got %d", w.Code)
	}

	// 3. Oversized request rejected
	req = httptest.NewRequest("POST", "/api/v1/media/upload-url", strings.NewReader(`{"filename":"big.png","size_bytes":20000000}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(context.Background(), editor))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for oversized file, got %d", w.Code)
	}

	// 4. Valid upload URL request
	req = httptest.NewRequest("POST", "/api/v1/media/upload-url", strings.NewReader(`{"filename":"photo.png","mime_type":"image/png","size_bytes":1024}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(context.Background(), editor))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created for valid upload-url request, got %d: %s", w.Code, w.Body.String())
	}

	var res struct {
		Data struct {
			AssetID   string `json:"asset_id"`
			ObjectKey string `json:"object_key"`
			UploadURL string `json:"upload_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if res.Data.AssetID == "" || res.Data.ObjectKey == "" || res.Data.UploadURL == "" {
		t.Fatalf("expected asset_id, object_key, upload_url in response: %+v", res.Data)
	}

	// Verify pending asset was stored
	if asset, ok := repo.assets[res.Data.AssetID]; !ok || asset.Status != "pending" {
		t.Fatalf("expected pending asset stored in repository, got %+v", repo.assets)
	}

	// 5. Direct upload simulation: simulate client uploading directly to S3
	payload := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x02\x00\x00\x00\x90wS\xde")
	_ = memStore.Put(context.Background(), res.Data.ObjectKey, bytes.NewReader(payload), int64(len(payload)), "image/png")

	// 6. Confirm upload
	confirmBody := `{"asset_id":"` + res.Data.AssetID + `","object_key":"` + res.Data.ObjectKey + `","size_bytes":` + jsonNumber(len(payload)) + `,"visibility":"public"}`
	req = httptest.NewRequest("POST", "/api/v1/media/confirm", strings.NewReader(confirmBody))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(context.Background(), editor))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for confirm, got %d: %s", w.Code, w.Body.String())
	}

	if asset, ok := repo.assets[res.Data.AssetID]; !ok || asset.Status != "ready" || asset.Visibility != "public" {
		t.Fatalf("expected asset promoted to ready and public, got %+v", asset)
	}

	// 7. Disallowed mime_type in upload-url and confirm is rejected
	req = httptest.NewRequest("POST", "/api/v1/media/upload-url", strings.NewReader(`{"filename":"page.png","mime_type":"text/html","size_bytes":128}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(context.Background(), editor))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for text/html mime_type, got %d", w.Code)
	}

	// 8. HTML payload disguised in quarantine is rejected on confirm
	badKey := "quarantine/fake-html"
	badPayload := "<html><script>alert(1)</script></html>"
	_ = memStore.Put(context.Background(), badKey, strings.NewReader(badPayload), int64(len(badPayload)), "image/png")
	req = httptest.NewRequest("POST", "/api/v1/media/confirm", strings.NewReader(`{"object_key":"`+badKey+`","size_bytes":`+jsonNumber(len(badPayload))+`,"visibility":"public"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(auth.WithUser(context.Background(), editor))
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for HTML payload in quarantine, got %d: %s", w.Code, w.Body.String())
	}

	// 9. Cross-tenant quarantine key is rejected
	otherTenantKey := "tenants/tenant-b/quarantine/item-1"
	_ = memStore.Put(context.Background(), otherTenantKey, bytes.NewReader(payload), int64(len(payload)), "image/png")
	tenantCtx := tenant.WithScope(auth.WithUser(context.Background(), editor), tenant.Scope{TenantID: "tenant-a", Slug: "tenant-a"})
	req = httptest.NewRequest("POST", "/api/v1/media/confirm", strings.NewReader(`{"object_key":"`+otherTenantKey+`","size_bytes":`+jsonNumber(len(payload))+`,"visibility":"private"}`))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(tenantCtx)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for cross-tenant quarantine key, got %d: %s", w.Code, w.Body.String())
	}
}

func jsonNumber(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

type mockDirectUploadAssetRepo struct {
	assets map[string]Asset
}

func (m *mockDirectUploadAssetRepo) Get(_ context.Context, _ database.Executor, id string) (Asset, error) {
	asset, ok := m.assets[id]
	if !ok {
		return Asset{}, errors.New("not found")
	}
	return asset, nil
}

func (m *mockDirectUploadAssetRepo) CreatePending(_ context.Context, _ database.Executor, asset Asset) error {
	m.assets[asset.ID] = asset
	return nil
}

func (m *mockDirectUploadAssetRepo) MarkReady(_ context.Context, _ database.Executor, id, visibility string) error {
	asset, ok := m.assets[id]
	if !ok {
		return errors.New("not found")
	}
	asset.Status = "ready"
	asset.Visibility = visibility
	m.assets[id] = asset
	return nil
}

func (m *mockDirectUploadAssetRepo) SetSizeBytes(_ context.Context, _ database.Executor, id string, size int64) error {
	asset, ok := m.assets[id]
	if !ok {
		return errors.New("not found")
	}
	asset.SizeBytes = size
	m.assets[id] = asset
	return nil
}

func (m *mockDirectUploadAssetRepo) MarkReadyVerified(_ context.Context, _ database.Executor, id, storageKey, visibility string) error {
	asset, ok := m.assets[id]
	if !ok {
		return errors.New("not found")
	}
	if asset.StorageKey != storageKey {
		return errors.New("storage key mismatch")
	}
	asset.Status = "ready"
	asset.Visibility = visibility
	m.assets[id] = asset
	return nil
}

type rejectingQuotaReserver struct{ err error }

func (r rejectingQuotaReserver) CheckStorageQuota(context.Context, int64) error { return nil }

func (r rejectingQuotaReserver) ReserveStorage(context.Context, database.QueryExecutor, QuotaReservation) error {
	return r.err
}

// switchingQuotaReserver accepts the pending registration and rejects the
// later promotion at a chosen call, so both the init and confirm gates can be
// exercised against the same service.
type switchingQuotaReserver struct {
	rejectOn int
	calls    int
	err      error
}

func (r *switchingQuotaReserver) CheckStorageQuota(context.Context, int64) error { return nil }

func (r *switchingQuotaReserver) ReserveStorage(context.Context, database.QueryExecutor, QuotaReservation) error {
	r.calls++
	if r.calls == r.rejectOn {
		return r.err
	}
	return nil
}

func newDirectUploadService(t *testing.T, checkers ...QuotaChecker) (Service, *memoryBlobStore, *mockDirectUploadAssetRepo, *http.ServeMux) {
	t.Helper()
	memStore := newMemoryBlobStore()
	signer := &mockQuarantineSigner{memoryBlobStore: memStore}
	repo := &mockDirectUploadAssetRepo{assets: make(map[string]Asset)}
	db, err := database.Open(context.Background(), database.SQLite, filepath.Join(t.TempDir(), "direct-upload.sqlite"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	svc := Service{
		BlobStore:    signer,
		Assets:       repo,
		Transactions: database.NewTransactor(db),
		Uploader:     &Uploader{MaxBytes: 10 << 20},
	}
	if len(checkers) > 0 {
		svc.QuotaChecker = checkers[0]
	}
	h := HTTPHandler{Service: svc, DB: db}
	mux := http.NewServeMux()
	for _, route := range h.Routes() {
		mux.Handle(route.Pattern, route.Handler)
	}
	return svc, memStore, repo, mux
}

func directUploadRequest(t *testing.T, path, body string) *http.Request {
	t.Helper()
	request := httptest.NewRequest("POST", path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	scope, err := tenant.NewScope("tenant-a", "alpha")
	if err != nil {
		t.Fatal(err)
	}
	ctx := tenant.WithScope(request.Context(), scope)
	ctx = auth.WithUser(ctx, &auth.User{ID: "editor1", Role: auth.RoleEditor, Active: true})
	return request.WithContext(ctx)
}

func TestDirectUploadRequiresPositiveSizeAndPersistsMeasuredBytes(t *testing.T) {
	_, memStore, repo, mux := newDirectUploadService(t)

	// A zero declared size is rejected instead of becoming a quota no-op.
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/upload-url", `{"filename":"photo.png","mime_type":"image/png","size_bytes":0}`))
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("zero-size upload-url = %d %s, want 422", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/upload-url", `{"filename":"photo.png","mime_type":"image/png","size_bytes":4096}`))
	if response.Code != http.StatusCreated {
		t.Fatalf("upload-url = %d %s, want 201", response.Code, response.Body.String())
	}
	var created struct {
		Data struct {
			AssetID   string `json:"asset_id"`
			ObjectKey string `json:"object_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}

	payload := createTestPNG(3, 3)
	if err := memStore.Put(context.Background(), created.Data.ObjectKey, bytes.NewReader(payload), int64(len(payload)), "image/png"); err != nil {
		t.Fatal(err)
	}

	response = httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/confirm",
		`{"asset_id":"`+created.Data.AssetID+`","object_key":"`+created.Data.ObjectKey+`","size_bytes":0}`))
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("zero-size confirm = %d %s, want 422", response.Code, response.Body.String())
	}

	response = httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/confirm",
		`{"asset_id":"`+created.Data.AssetID+`","object_key":"`+created.Data.ObjectKey+`","size_bytes":`+jsonNumber(len(payload))+`}`))
	if response.Code != http.StatusOK {
		t.Fatalf("confirm = %d %s, want 200", response.Code, response.Body.String())
	}
	asset := repo.assets[created.Data.AssetID]
	if asset.Status != "ready" || asset.SizeBytes != int64(len(payload)) {
		t.Fatalf("asset status=%q size=%d, want ready/%d (measured bytes, not the 4096 claim)", asset.Status, asset.SizeBytes, len(payload))
	}
}

func TestDirectUploadInitReservesQuotaAndFailsClosed(t *testing.T) {
	_, memStore, repo, mux := newDirectUploadService(t, rejectingQuotaReserver{err: storage.ErrQuotaExceeded})

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/upload-url", `{"filename":"photo.png","mime_type":"image/png","size_bytes":4096}`))
	if response.Code != http.StatusInsufficientStorage {
		t.Fatalf("over-quota upload-url = %d %s, want 507", response.Code, response.Body.String())
	}
	if len(repo.assets) != 0 {
		t.Fatalf("rejected upload-url created %d pending assets", len(repo.assets))
	}
	if len(memStore.objects) != 0 {
		t.Fatalf("rejected upload-url wrote %d objects", len(memStore.objects))
	}
}

func TestDirectUploadQuotaRejectionReturns507AndRemovesQuarantineObject(t *testing.T) {
	_, memStore, _, mux := newDirectUploadService(t, &switchingQuotaReserver{rejectOn: 2, err: storage.ErrQuotaExceeded})

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/upload-url", `{"filename":"photo.png","mime_type":"image/png","size_bytes":4096}`))
	if response.Code != http.StatusCreated {
		t.Fatalf("upload-url = %d %s, want 201", response.Code, response.Body.String())
	}
	var created struct {
		Data struct {
			AssetID   string `json:"asset_id"`
			ObjectKey string `json:"object_key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	payload := createTestPNG(4, 4)
	_ = memStore.Put(context.Background(), created.Data.ObjectKey, bytes.NewReader(payload), int64(len(payload)), "image/png")

	response = httptest.NewRecorder()
	mux.ServeHTTP(response, directUploadRequest(t, "/api/v1/media/confirm",
		`{"asset_id":"`+created.Data.AssetID+`","object_key":"`+created.Data.ObjectKey+`","size_bytes":`+jsonNumber(len(payload))+`}`))
	if response.Code != http.StatusInsufficientStorage {
		t.Fatalf("quota-rejected confirm = %d %s, want 507", response.Code, response.Body.String())
	}
	if _, ok := memStore.objects[created.Data.ObjectKey]; ok {
		t.Fatal("rejected quarantine object was left behind")
	}
}
