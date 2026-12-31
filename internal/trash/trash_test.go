package trash

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
)

type fakeRepo struct {
	entries    []Entry
	listLimit  int
	listErr    error
	moved      bool
	restored   bool
	movedStamp time.Time
	lastKind   Kind
	lastID     string
	err        error
}

func (r *fakeRepo) List(_ context.Context, limit int) ([]Entry, error) {
	r.listLimit = limit
	if r.listErr != nil {
		return nil, r.listErr
	}
	return r.entries, nil
}
func (r *fakeRepo) Move(_ context.Context, kind Kind, id string, ts time.Time) error {
	r.moved, r.lastKind, r.lastID, r.movedStamp = true, kind, id, ts
	return r.err
}
func (r *fakeRepo) Restore(_ context.Context, kind Kind, id string, ts time.Time) error {
	r.restored, r.lastKind, r.lastID, r.movedStamp = true, kind, id, ts
	return r.err
}

type fakeTxRepo struct {
	fakeRepo
	movedWithin    bool
	restoredWithin bool
}

func (r *fakeTxRepo) MoveWithin(_ context.Context, _ database.Executor, kind Kind, id string, ts time.Time) error {
	r.movedWithin, r.lastKind, r.lastID, r.movedStamp = true, kind, id, ts
	return r.err
}
func (r *fakeTxRepo) RestoreWithin(_ context.Context, _ database.Executor, kind Kind, id string, ts time.Time) error {
	r.restoredWithin, r.lastKind, r.lastID, r.movedStamp = true, kind, id, ts
	return r.err
}

type fakeTxRunner struct {
	called bool
	err    error
}

func (t *fakeTxRunner) Within(_ context.Context, fn func(database.Executor) error) error {
	t.called = true
	if t.err != nil {
		return t.err
	}
	return fn(nil)
}

type fakeAudit struct {
	actions []string
	targets []string
	ids     []string
	err     error
}

func (a *fakeAudit) Record(_ context.Context, _ database.Executor, id, action, target string) error {
	a.ids = append(a.ids, id)
	a.actions = append(a.actions, action)
	a.targets = append(a.targets, target)
	return a.err
}

func TestServiceListValidationAndDefaultLimit(t *testing.T) {
	if _, err := (Service{}).List(context.Background(), 10); err == nil {
		t.Fatal("expected error when repository is nil")
	}
	repo := &fakeRepo{entries: []Entry{{Kind: Pages, ID: "p1", Label: "Home"}}}
	svc := Service{Repository: repo}

	for _, in := range []int{0, -5, 101} {
		got, err := svc.List(context.Background(), in)
		if err != nil || len(got) != 1 || repo.listLimit != 50 {
			t.Fatalf("limit=%d -> got=%v limitUsed=%d err=%v", in, got, repo.listLimit, err)
		}
	}
	if _, err := svc.List(context.Background(), 25); err != nil || repo.listLimit != 25 {
		t.Fatalf("expected limit 25, got %d err=%v", repo.listLimit, err)
	}
}

func TestServiceMoveAndRestoreValidation(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	longID := strings.Repeat("a", 129)
	repo := &fakeRepo{}
	svc := Service{Repository: repo}

	for _, tc := range []struct {
		s    Service
		kind Kind
		id   string
	}{
		{Service{}, Pages, "p1"},
		{svc, Kind("unknown"), "p1"},
		{svc, Pages, ""},
		{svc, Pages, longID},
	} {
		if err := tc.s.Move(context.Background(), tc.kind, tc.id, now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Move(%s,%q) = %v, want ErrNotFound", tc.kind, tc.id, err)
		}
		if err := tc.s.Restore(context.Background(), tc.kind, tc.id, now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Restore(%s,%q) = %v, want ErrNotFound", tc.kind, tc.id, err)
		}
	}

	// Non-transactional repo paths succeed without audit.
	for _, kind := range []Kind{Pages, News, Submissions, Media} {
		if err := svc.Move(context.Background(), kind, "id-1", now); err != nil {
			t.Fatalf("Move(%s): %v", kind, err)
		}
		if !repo.moved || repo.lastKind != kind || !repo.movedStamp.Equal(now) {
			t.Fatalf("unexpected non-tx move state for %s", kind)
		}
		if err := svc.Restore(context.Background(), kind, "id-1", now); err != nil {
			t.Fatalf("Restore(%s): %v", kind, err)
		}
		if !repo.restored || !repo.movedStamp.Equal(now.Add(-Retention)) {
			t.Fatalf("unexpected non-tx restore stamp for %s: %v", kind, repo.movedStamp)
		}
	}

	// Audit without transactional repo must fail closed.
	auditedNonTx := Service{Repository: repo, Audit: &fakeAudit{}}
	if err := auditedNonTx.Move(context.Background(), Pages, "id-1", now); err == nil {
		t.Fatal("expected error when audit configured without transactional repo")
	}
}

func TestServiceTransactionalMoveRestoreAndAudit(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	repo := &fakeTxRepo{}
	tx := &fakeTxRunner{}
	aud := &fakeAudit{}
	svc := Service{Repository: repo, Transactions: tx, Audit: aud}

	if err := svc.Move(context.Background(), Pages, "page-1", now); err != nil {
		t.Fatalf("tx Move: %v", err)
	}
	if !tx.called || !repo.movedWithin || len(aud.actions) != 1 || aud.actions[0] != "content.trashed" || aud.targets[0] != "pages:page-1" {
		t.Fatalf("unexpected move audit state: called=%v moved=%v actions=%v targets=%v", tx.called, repo.movedWithin, aud.actions, aud.targets)
	}

	if err := svc.Restore(context.Background(), News, "news-2", now); err != nil {
		t.Fatalf("tx Restore: %v", err)
	}
	if !repo.restoredWithin || len(aud.actions) != 2 || aud.actions[1] != "content.restored" || aud.targets[1] != "news:news-2" {
		t.Fatalf("unexpected restore audit state: restored=%v actions=%v targets=%v", repo.restoredWithin, aud.actions, aud.targets)
	}

	// Repo error short-circuits audit recording.
	repo.err = errors.New("db fail")
	if err := svc.Move(context.Background(), Media, "m-1", now); err == nil {
		t.Fatal("expected db error")
	}
	if len(aud.actions) != 2 {
		t.Fatalf("audit should not record on repo error, got %v", aud.actions)
	}

	// Audit error propagates.
	repo.err = nil
	aud.err = errors.New("audit fail")
	if err := svc.Move(context.Background(), Submissions, "s-1", now); err == nil {
		t.Fatal("expected audit error")
	}
}
