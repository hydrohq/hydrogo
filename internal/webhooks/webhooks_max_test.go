package webhooks

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDispatcherTestAndWorkerHelpersMax(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Hydro-Event") == "order.fail" {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("boom"))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(strings.Repeat("a", 2100)))
	}))
	defer srv.Close()

	d := Dispatcher{AllowInternalAddresses: true, Client: srv.Client()}
	ep := Endpoint{ID: "ep-1", URL: srv.URL, Secret: "whsec-test-secret-1234", Topics: map[string]struct{}{"order.created": {}, "order.fail": {}}}

	// Topic mismatch.
	if _, err := d.Test(context.Background(), ep, Event{ID: "e1", Topic: "user.created", PayloadVersion: 1}); err == nil {
		t.Fatal("expected topic mismatch error")
	}
	// Invalid event.
	if _, err := d.Test(context.Background(), ep, Event{ID: "", Topic: "order.created", PayloadVersion: 1}); err == nil {
		t.Fatal("expected invalid event error")
	}
	// Successful response truncates preview to 2048 bytes.
	res, err := d.Test(context.Background(), ep, Event{ID: "e2", Topic: "order.created", PayloadVersion: 1})
	if err != nil {
		t.Fatalf("Test ok: %v", err)
	}
	if res.Status != http.StatusOK || len(res.Response) != 2048 || res.Signature == "" || res.Timestamp == "" {
		t.Fatalf("unexpected TestResult: status=%d respLen=%d sig=%q", res.Status, len(res.Response), res.Signature)
	}
	// Non-2xx returns error alongside TestResult.
	resFail, err := d.Test(context.Background(), ep, Event{ID: "e3", Topic: "order.fail", PayloadVersion: 1})
	if err == nil || resFail.Status != http.StatusInternalServerError {
		t.Fatalf("expected 500 error, got status=%d err=%v", resFail.Status, err)
	}

	// safeClient without AllowInternalAddresses wraps transport safely.
	sc := safeClient(&http.Client{Timeout: time.Second}, false)
	if sc == nil || sc.Transport == nil {
		t.Fatal("expected safeClient with non-nil transport")
	}
	if scInternal := safeClient(&http.Client{Timeout: time.Second}, true); scInternal == nil {
		t.Fatal("expected non-nil internal safeClient")
	}

	// Worker helpers.
	w := Worker{PollInterval: 5 * time.Millisecond, MaxPollInterval: time.Second}
	if _, _, err := w.pollBounds(); !errors.Is(err, ErrInvalidWorkerLoop) {
		t.Fatalf("expected ErrInvalidWorkerLoop, got %v", err)
	}
	w = Worker{}
	base, maxP, err := w.pollBounds()
	if err != nil || base <= 0 || maxP < base {
		t.Fatalf("unexpected default pollBounds: base=%v max=%v err=%v", base, maxP, err)
	}
	if got := nextPollInterval(100*time.Millisecond, 500*time.Millisecond); got != 200*time.Millisecond {
		t.Fatalf("nextPollInterval = %v", got)
	}
	if got := nextPollInterval(400*time.Millisecond, 500*time.Millisecond); got != 500*time.Millisecond {
		t.Fatalf("nextPollInterval cap = %v", got)
	}
	if err := sleepContext(context.Background(), time.Millisecond); err != nil {
		t.Fatalf("sleepContext: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sleepContext(ctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}
