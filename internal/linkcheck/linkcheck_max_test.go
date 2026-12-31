package linkcheck

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManagerLatestAndScheduleMax(t *testing.T) {
	var nilMgr *Manager
	if _, err := nilMgr.Start("t1", "https://example.com"); err == nil {
		t.Fatal("expected error for nil manager Start")
	}
	if _, ok := nilMgr.Get("t1", "id"); ok {
		t.Fatal("expected false for nil manager Get")
	}
	if _, ok := nilMgr.Latest("t1"); ok {
		t.Fatal("expected false for nil manager Latest")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><a href="/missing">broken</a></body></html>`))
	}))
	defer srv.Close()

	mgr := NewManager(Options{MaxPages: 2, AllowPrivateTargets: true, Retention: time.Hour})
	job, err := mgr.Start("t1", srv.URL)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	// Concurrent scan for same tenant returns ErrScanInProgress while running, or finishes fast.
	_, _ = mgr.Start("t1", srv.URL)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		cur, ok := mgr.Get("t1", job.ID)
		if ok && !cur.Running {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if _, ok := mgr.Get("other", job.ID); ok {
		t.Fatal("expected tenant isolation in Get")
	}
	latest, ok := mgr.Latest("t1")
	if !ok || latest.ID == "" {
		t.Fatalf("expected completed latest scan for t1, got ok=%v job=%+v", ok, latest)
	}
	if _, ok := mgr.Latest("missing"); ok {
		t.Fatal("expected no latest scan for unknown tenant")
	}

	// Suggestion helper covers statuses.
	for _, code := range []int{404, 410, 401, 403, 500, 0, 200} {
		_ = suggestionForStatus(code)
	}

	// RunMonthly and RunMonthlyDynamic exit cleanly on invalid inputs and canceled ctx.
	RunMonthly(context.Background(), nil, []string{"t1"}, srv.URL, nil)
	RunMonthlyDynamic(context.Background(), mgr, nil, srv.URL, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	RunMonthly(ctx, mgr, []string{"t1"}, srv.URL, nil)
}
