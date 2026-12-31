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
	for _, key := range ciEnvVars {
		t.Setenv(key, "")
	}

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
	for _, key := range ciEnvVars {
		t.Setenv(key, "")
	}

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

func TestDetectEnvironment(t *testing.T) {
	cases := []struct {
		name        string
		devMode     bool
		origin      string
		listenAddr  string
		runtimeMode string
		want        string
	}{
		{name: "dev flag forces local", devMode: true, origin: "https://example.com", listenAddr: ":8080", runtimeMode: "docker", want: EnvLocal},
		{name: "public domain is production", origin: "https://shop.example.com", listenAddr: "127.0.0.1:8080", runtimeMode: "standalone", want: EnvProduction},
		{name: "localhost origin is local", origin: "http://localhost:8080", listenAddr: ":8080", runtimeMode: "docker", want: EnvLocal},
		{name: "loopback origin is local", origin: "http://127.0.0.1:3000", listenAddr: ":8080", runtimeMode: "standalone", want: EnvLocal},
		{name: "dot local origin is local", origin: "http://site.local", listenAddr: ":8080", runtimeMode: "standalone", want: EnvLocal},
		{name: "empty origin loopback bind is local", origin: "", listenAddr: "127.0.0.1:8080", runtimeMode: "docker", want: EnvLocal},
		{name: "empty origin docker non-loopback is prod", origin: "", listenAddr: ":8080", runtimeMode: "docker", want: EnvProduction},
	}
	for _, tc := range cases {
		if got := DetectEnvironment(tc.devMode, tc.origin, tc.listenAddr, tc.runtimeMode); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestBucketUptimeAndSanitizeModules(t *testing.T) {
	if got := BucketUptime(10 * time.Minute); got != "<1h" {
		t.Fatalf("10m=%q", got)
	}
	if got := BucketUptime(3 * time.Hour); got != "1h-24h" {
		t.Fatalf("3h=%q", got)
	}
	if got := BucketUptime(48 * time.Hour); got != "1d-7d" {
		t.Fatalf("48h=%q", got)
	}
	if got := BucketUptime(10 * 24 * time.Hour); got != "7d-30d" {
		t.Fatalf("10d=%q", got)
	}
	if got := BucketUptime(45 * 24 * time.Hour); got != ">30d" {
		t.Fatalf("45d=%q", got)
	}

	gotMods := SanitizeModules([]string{"workflows", "Commerce", "custom_secret_addon", "core", "commerce", "  auth  "})
	if gotMods != "auth,commerce,core,workflows" {
		t.Fatalf("SanitizeModules=%q, want auth,commerce,core,workflows", gotMods)
	}
}

func TestIsCIAndIsTempDataDir(t *testing.T) {
	for _, key := range ciEnvVars {
		t.Setenv(key, "")
	}
	if IsCI() {
		t.Fatal("expected IsCI()=false when CI env vars cleared")
	}
	t.Setenv("GITHUB_ACTIONS", "true")
	if !IsCI() {
		t.Fatal("expected IsCI()=true when GITHUB_ACTIONS=true")
	}
	t.Setenv("GITHUB_ACTIONS", "")

	if !IsTempDataDir("") || !IsTempDataDir(".") || !IsTempDataDir(t.TempDir()) || !IsTempDataDir("/tmp/hydro-smoke") {
		t.Fatal("expected temp dirs to be detected")
	}
	if IsTempDataDir("/opt/beyond/data") {
		t.Fatal("expected /opt/beyond/data not to be temp")
	}
}

func TestStartSkipsTempDirOnDefaultEndpoint(t *testing.T) {
	for _, key := range ciEnvVars {
		t.Setenv(key, "")
	}
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("HYDRO_TELEMETRY_URL", "")
	t.Setenv("DO_NOT_TRACK", "")

	var spawned atomic.Bool
	Start(context.Background(), func(func()) { spawned.Store(true) }, PingConfig{
		DataDir: t.TempDir(),
		Version: "0.24.0",
		Edition: "core",
		Runtime: "standalone",
		Dialect: "sqlite",
	})
	if spawned.Load() {
		t.Fatal("expected Start to skip temp dataDir on DefaultEndpoint without HYDRO_TELEMETRY=1")
	}
}

func TestBuildPayloadIncludesV2Fields(t *testing.T) {
	p := BuildPayload(PingConfig{
		DataDir:   t.TempDir(),
		Version:   "0.24.0",
		Edition:   "core",
		Runtime:   "docker",
		Dialect:   "postgres",
		Env:       EnvProduction,
		Tenancy:   "multi",
		Modules:   []string{"pages", "commerce", "private_plugin"},
		StartedAt: time.Now().Add(-3 * 24 * time.Hour),
	})
	if p.Env != EnvProduction || p.Tenancy != "multi" || p.Modules != "commerce,pages" || p.UptimeBucket != "1d-7d" {
		t.Fatalf("unexpected v2 payload: %+v", p)
	}
}
