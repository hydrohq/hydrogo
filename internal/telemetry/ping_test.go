package telemetry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestPreferenceAndOptOutEnv(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")

	st, locked := PreferenceState(dir)
	if st != StateEnabled || locked {
		t.Fatalf("got (%q, %v), want (%q, false): telemetry defaults to enabled", st, locked, StateEnabled)
	}

	if err := SetPreference(dir, false); err != nil {
		t.Fatal(err)
	}
	st, locked = PreferenceState(dir)
	if st != StateDisabled || locked {
		t.Fatalf("got (%q, %v), want (%q, false)", st, locked, StateDisabled)
	}

	t.Setenv("HYDRO_TELEMETRY", "1")
	st, locked = PreferenceState(dir)
	if st != StateEnabled || !locked {
		t.Fatalf("expected HYDRO_TELEMETRY=1 to override the stored opt-out, got (%q, %v)", st, locked)
	}

	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "1")
	st, locked = PreferenceState(dir)
	if st != StateDisabled || !locked {
		t.Fatalf("expected DO_NOT_TRACK=1 to force disabled, got (%q, %v)", st, locked)
	}
}

func TestBuckets(t *testing.T) {
	if got := BucketMemMB(32 * 1024 * 1024); got != "<64MB" {
		t.Fatalf("BucketMemMB(32MB)=%q", got)
	}
	if got := BucketMemMB(150 * 1024 * 1024); got != "128-256MB" {
		t.Fatalf("BucketMemMB(150MB)=%q", got)
	}
	if got := BucketCount(4500); got != "1k-10k" {
		t.Fatalf("BucketCount(4500)=%q", got)
	}
	if got := BucketErr5xx(0); got != "0" {
		t.Fatalf("BucketErr5xx(0)=%q", got)
	}
	if got := BucketErr5xx(5); got != "1-9" {
		t.Fatalf("BucketErr5xx(5)=%q", got)
	}
}

func TestResolveInstallIDPersistsUUID(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	first := ResolveInstallID(dir)
	if !isUUID(first) {
		t.Fatalf("expected valid UUID, got %q", first)
	}
	second := ResolveInstallID(dir)
	if first != second {
		t.Fatalf("install ID did not persist: %q vs %q", first, second)
	}
	if _, err := os.Stat(filepath.Join(dir, installIDFilename)); err != nil {
		t.Fatalf("missing install id file: %v", err)
	}
}

func TestStartRespectsConsentAndDeleteRecord(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("CI", "")

	var postCount atomic.Int32
	var delCount atomic.Int32
	gotCh := make(chan PingPayload, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var p PingPayload
			if err := json.NewDecoder(r.Body).Decode(&p); err == nil {
				postCount.Add(1)
				select {
				case gotCh <- p:
				default:
				}
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			var body map[string]string
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil && isUUID(body["install_id"]) {
				delCount.Add(1)
			}
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Opt-out state must NOT transmit any telemetry.
	if err := SetPreference(dir, false); err != nil {
		t.Fatal(err)
	}
	Start(ctx, func(fn func()) { go fn() }, PingConfig{
		DataDir:      dir,
		Version:      "0.7.2",
		Edition:      "core",
		Runtime:      "standalone",
		Dialect:      "sqlite",
		Endpoint:     srv.URL,
		InitialDelay: 10 * time.Millisecond,
		Interval:     time.Hour,
		HTTPClient:   srv.Client(),
	})
	time.Sleep(40 * time.Millisecond)
	if postCount.Load() != 0 {
		t.Fatalf("expected 0 pings after opt-out, got %d", postCount.Load())
	}

	// Default (no preference file) pings on start with coarse buckets.
	if err := os.Remove(filepath.Join(dir, prefFilename)); err != nil {
		t.Fatal(err)
	}
	Start(ctx, func(fn func()) { go fn() }, PingConfig{
		DataDir:      dir,
		Version:      "0.7.2",
		Edition:      "core",
		Runtime:      "standalone",
		Dialect:      "sqlite",
		Endpoint:     srv.URL,
		InitialDelay: 10 * time.Millisecond,
		Interval:     time.Hour,
		HTTPClient:   srv.Client(),
		MetricsProvider: func() (uint64, int64, int64) {
			return 96 * 1024 * 1024, 2500, 0
		},
	})

	var sent PingPayload
	select {
	case sent = <-gotCh:
		if !isUUID(sent.InstallID) || sent.MemBucket != "64-128MB" || sent.ReqBucket != "1k-10k" || sent.Err5xxBucket != "0" {
			t.Fatalf("unexpected ping payload: %+v", sent)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for telemetry ping")
	}

	if err := DeleteRecord(ctx, srv.Client(), srv.URL, sent.InstallID); err != nil {
		t.Fatalf("DeleteRecord failed: %v", err)
	}
	if delCount.Load() != 1 {
		t.Fatalf("delete count=%d, want 1", delCount.Load())
	}
}

func TestStartSkipsDevAndCIBuilds(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("CI", "")

	var postCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		postCount.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	cfg := PingConfig{
		DataDir:      t.TempDir(),
		Version:      "dev",
		Edition:      "core",
		Runtime:      "standalone",
		Dialect:      "sqlite",
		Endpoint:     srv.URL,
		InitialDelay: 10 * time.Millisecond,
		Interval:     time.Hour,
		HTTPClient:   srv.Client(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	Start(ctx, func(fn func()) { go fn() }, cfg)

	t.Setenv("CI", "true")
	cfg.Version = "0.7.9"
	Start(ctx, func(fn func()) { go fn() }, cfg)

	time.Sleep(40 * time.Millisecond)
	if postCount.Load() != 0 {
		t.Fatalf("dev and CI builds must not ping, got %d", postCount.Load())
	}
}
