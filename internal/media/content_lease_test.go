package media

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/storage"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type leaseRepo struct {
	mu       sync.Mutex
	assets   map[string]Asset
	getErr   error
	pending  func(Asset) error
	createOK int
}

func (r *leaseRepo) Get(_ context.Context, _ database.Executor, id string) (Asset, error) {
	if r.getErr != nil {
		return Asset{}, r.getErr
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	asset, ok := r.assets[id]
	if !ok {
		return Asset{}, sql.ErrNoRows
	}
	return asset, nil
}

func (r *leaseRepo) CreatePending(_ context.Context, _ database.Executor, asset Asset) error {
	if r.pending != nil {
		if err := r.pending(asset); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.assets[asset.ID] = asset
	r.createOK++
	return nil
}

func (r *leaseRepo) MarkReady(_ context.Context, _ database.Executor, id, visibility string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	asset := r.assets[id]
	asset.Status = "ready"
	asset.Visibility = visibility
	r.assets[id] = asset
	return nil
}

func (r *leaseRepo) committed(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.assets[id]
	return ok
}

// gatedQuota rejects only the first upload after the duplicate has entered its
// asset commit, simulating a cleanup that runs between the duplicate's check
// and its commit.
type uploadTag struct{}

type gatedQuota struct {
	bEntered  chan struct{}
	allowDone chan struct{}
}

func (q *gatedQuota) CheckStorageQuota(ctx context.Context, _ int64) error {
	if ctx.Value(uploadTag{}) == "rejected" {
		<-q.bEntered
		return storage.ErrQuotaExceeded
	}
	return nil
}

func newLeaseService(t *testing.T, repo *leaseRepo, quota QuotaChecker) Service {
	t.Helper()
	dir := t.TempDir()
	dbDir := t.TempDir()
	db, err := database.Open(context.Background(), database.SQLite, filepath.Join(dbDir, "lease.sqlite"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	uploader, err := NewUploader(dir, 10<<20)
	if err != nil {
		t.Fatalf("uploader: %v", err)
	}
	return Service{
		Transactions: database.NewTransactor(db),
		Uploader:     uploader,
		Assets:       repo,
		QuotaChecker: quota,
	}
}

func contentFiles(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir: %v", err)
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() && filepath.Ext(entry.Name()) != "" {
			count++
		}
	}
	return count
}

// A rejected duplicate may not delete a content file while another request is
// between its ownership check and its asset commit.
func TestDuplicateUploadCommitBeatsRejectedCleanup(t *testing.T) {
	repo := &leaseRepo{assets: map[string]Asset{}}
	quota := &gatedQuota{bEntered: make(chan struct{}), allowDone: make(chan struct{})}
	svc := newLeaseService(t, repo, quota)
	payload := createTestPNG(6, 6)

	repo.pending = func(Asset) error {
		close(quota.bEntered)
		<-quota.allowDone
		return nil
	}

	var rejectedErr error
	var rejectedWg, commitWg sync.WaitGroup
	var result *UploadResult
	var commitErr error
	rejectedWg.Add(1)
	go func() {
		defer rejectedWg.Done()
		ctx := context.WithValue(context.Background(), uploadTag{}, "rejected")
		_, rejectedErr = svc.Upload(ctx, bytes.NewReader(payload), "same.png")
	}()
	commitWg.Add(1)
	go func() {
		defer commitWg.Done()
		result, commitErr = svc.Upload(context.Background(), bytes.NewReader(payload), "same.png")
	}()
	<-quota.bEntered
	rejectedWg.Wait() // the rejected upload cleaned up while the duplicate waits
	close(quota.allowDone)
	commitWg.Wait()

	if commitErr != nil {
		t.Fatalf("duplicate upload: %v", commitErr)
	}
	if !errors.Is(rejectedErr, storage.ErrQuotaExceeded) {
		t.Fatalf("first upload = %v, want quota rejection", rejectedErr)
	}
	if _, statErr := os.Stat(result.StoragePath); statErr != nil {
		t.Fatalf("duplicate commit lost the shared content file: %v", statErr)
	}
	if !repo.committed(result.ID) {
		t.Fatal("duplicate asset row was not committed")
	}
}

// A failed ownership lookup is not proof that no asset row exists. The file is
// kept so a concurrent or retried commit cannot lose it.
func TestCleanupKeepsFileWhenOwnershipLookupFails(t *testing.T) {
	repo := &leaseRepo{assets: map[string]Asset{}, getErr: errors.New("database unavailable")}
	quota := rejectingQuota{}
	svc := newLeaseService(t, repo, quota)
	payload := createTestPNG(7, 7)

	_, err := svc.Upload(context.Background(), bytes.NewReader(payload), "orphan.png")
	if !errors.Is(err, storage.ErrQuotaExceeded) {
		t.Fatalf("upload = %v, want quota rejection", err)
	}
	if got := contentFiles(t, svc.Uploader.StorageDir); got != 1 {
		t.Fatalf("content files = %d, want the file kept on an uncertain lookup", got)
	}
}

type rejectingQuota struct{}

func (rejectingQuota) CheckStorageQuota(context.Context, int64) error {
	return storage.ErrQuotaExceeded
}

// A direct-upload completion that names another asset's object key must not
// delete that object when the quota rejects the completion.
func TestQuotaRejectionDoesNotDeleteUnverifiedQuarantineKey(t *testing.T) {
	svc, memStore, repo, _ := newDirectUploadService(t, rejectingQuotaReserver{err: storage.ErrQuotaExceeded})
	ctx := tenant.WithScope(context.Background(), tenant.Scope{TenantID: "tenant-a", Slug: "alpha"})
	ownedKey := "tenants/tenant-a/quarantine/asset-a"
	otherKey := "tenants/tenant-a/quarantine/asset-b"
	repo.assets["asset-a"] = Asset{ID: "asset-a", StorageKey: ownedKey, Status: "pending", SizeBytes: 1}
	payload := createTestPNG(8, 8)
	if err := memStore.Put(ctx, otherKey, bytes.NewReader(payload), int64(len(payload)), "image/png"); err != nil {
		t.Fatal(err)
	}

	err := svc.CompleteQuarantineUpload(ctx, "asset-a", otherKey, int64(len(payload)), "", VisibilityPrivate)
	if !errors.Is(err, storage.ErrQuotaExceeded) {
		t.Fatalf("completion = %v, want quota rejection", err)
	}
	if _, ok := memStore.objects[otherKey]; !ok {
		t.Fatal("completion deleted an object key that the pending asset does not own")
	}
	if _, ok := memStore.objects[ownedKey]; ok {
		t.Fatal("test seeded the wrong ownership state")
	}
}

type reserveRejectQuota struct {
	mu       sync.Mutex
	recorded int
}

func (*reserveRejectQuota) CheckStorageQuota(context.Context, int64) error { return nil }

func (*reserveRejectQuota) ReserveStorage(context.Context, database.QueryExecutor, QuotaReservation) error {
	return storage.ErrQuotaExceeded
}

func (q *reserveRejectQuota) RecordQuotaRejection(context.Context, error, string, int64) {
	q.mu.Lock()
	q.recorded++
	q.mu.Unlock()
}

// A reservation rejection happens inside the asset transaction. The recorder
// must run after that transaction rolled back so the threshold state that
// justified the rejection survives.
func TestReservationRejectionCallsRecorderAfterRollback(t *testing.T) {
	repo := &leaseRepo{assets: map[string]Asset{}}
	quota := &reserveRejectQuota{}
	svc := newLeaseService(t, repo, quota)
	_, err := svc.Upload(context.Background(), bytes.NewReader(createTestPNG(9, 9)), "rejected.png")
	if !errors.Is(err, storage.ErrQuotaExceeded) {
		t.Fatalf("upload = %v, want quota rejection", err)
	}
	quota.mu.Lock()
	recorded := quota.recorded
	quota.mu.Unlock()
	if recorded != 1 {
		t.Fatalf("quota rejection recorder calls = %d, want 1", recorded)
	}
	if len(repo.assets) != 0 {
		t.Fatalf("rejected upload persisted %d asset rows", len(repo.assets))
	}
}
