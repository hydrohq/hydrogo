package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestStartSpan(t *testing.T) {
	ctx, span := StartSpan(context.Background(), "telemetry-test", "op")
	if ctx == nil || span == nil {
		t.Fatalf("StartSpan returned nil context or span")
	}
	span.End()
}

func TestAllBucketThresholds(t *testing.T) {
	const mb = 1024 * 1024
	memCases := []struct {
		bytes uint64
		want  string
	}{
		{0, "<64MB"},
		{63 * mb, "<64MB"},
		{64 * mb, "64-128MB"},
		{128 * mb, "128-256MB"},
		{256 * mb, "256-512MB"},
		{512 * mb, "512MB-1GB"},
		{1024 * mb, ">1GB"},
		{4096 * mb, ">1GB"},
	}
	for _, tc := range memCases {
		if got := BucketMemMB(tc.bytes); got != tc.want {
			t.Errorf("BucketMemMB(%d) = %q, want %q", tc.bytes, got, tc.want)
		}
	}

	countCases := []struct {
		n    int64
		want string
	}{
		{-5, "0"},
		{0, "0"},
		{1, "<100"},
		{99, "<100"},
		{100, "100-1k"},
		{999, "100-1k"},
		{1000, "1k-10k"},
		{9999, "1k-10k"},
		{10000, "10k-100k"},
		{99999, "10k-100k"},
		{100000, ">100k"},
	}
	for _, tc := range countCases {
		if got := BucketCount(tc.n); got != tc.want {
			t.Errorf("BucketCount(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}

	errCases := []struct {
		n    int64
		want string
	}{
		{-1, "0"},
		{0, "0"},
		{1, "1-9"},
		{9, "1-9"},
		{10, "10-99"},
		{99, "10-99"},
		{100, "100+"},
	}
	for _, tc := range errCases {
		if got := BucketErr5xx(tc.n); got != tc.want {
			t.Errorf("BucketErr5xx(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestHostExtractorsAndHelpers(t *testing.T) {
	originCases := []struct {
		raw  string
		want string
	}{
		{"https://Shop.Example.COM./path", "shop.example.com"},
		{"shop.example.com:8443", "shop.example.com"},
		{"http://[::1]:8080/x", "::1"},
		{"://bad\x00url", ""},
	}
	for _, tc := range originCases {
		if got := extractOriginHost(tc.raw); got != tc.want {
			t.Errorf("extractOriginHost(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	listenCases := []struct {
		addr string
		want string
	}{
		{"", ""},
		{"127.0.0.1:8080", "127.0.0.1"},
		{"[::1]:8080", "::1"},
		{"Example.Local.", "example.local"},
		{"[LOCALHOST]", "localhost"},
	}
	for _, tc := range listenCases {
		if got := extractListenHost(tc.addr); got != tc.want {
			t.Errorf("extractListenHost(%q) = %q, want %q", tc.addr, got, tc.want)
		}
	}

	if !isUUID("12345678-1234-4234-8234-123456789aBc") {
		t.Error("expected valid UUID")
	}
	for _, bad := range []string{
		"",
		"short",
		"12345678_1234-4234-8234-123456789abc",
		"12345678-1234-4234-8234-123456789abz",
	} {
		if isUUID(bad) {
			t.Errorf("isUUID(%q) = true, want false", bad)
		}
	}

	if got := nonEmpty("  ", "fallback"); got != "fallback" {
		t.Errorf("nonEmpty blank = %q", got)
	}
	if got := nonEmpty("  v1 ", "fallback"); got != "v1" {
		t.Errorf("nonEmpty value = %q", got)
	}
}

func TestDisabledEndpointPreferenceAndEnv(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	t.Setenv("HYDRO_TELEMETRY_URL", "")

	for _, off := range []string{"0", "false", "off", "no"} {
		t.Setenv("HYDRO_TELEMETRY", off)
		if !Disabled() {
			t.Errorf("HYDRO_TELEMETRY=%q should disable telemetry", off)
		}
	}
	t.Setenv("HYDRO_TELEMETRY", "")
	for _, dnt := range []string{"1", "true", "yes"} {
		t.Setenv("DO_NOT_TRACK", dnt)
		if !Disabled() {
			t.Errorf("DO_NOT_TRACK=%q should disable telemetry", dnt)
		}
	}
	t.Setenv("DO_NOT_TRACK", "")
	if Disabled() {
		t.Error("expected telemetry enabled when env vars cleared")
	}

	if got := Endpoint("https://custom.example/ping"); got != "https://custom.example/ping" {
		t.Errorf("Endpoint override = %q", got)
	}
	t.Setenv("HYDRO_TELEMETRY_URL", "https://env.example/ping")
	if got := Endpoint(""); got != "https://env.example/ping" {
		t.Errorf("Endpoint env = %q", got)
	}
	t.Setenv("HYDRO_TELEMETRY_URL", "")
	if got := Endpoint(""); got != DefaultEndpoint {
		t.Errorf("Endpoint default = %q", got)
	}

	if err := SetPreference("", false); err != nil {
		t.Errorf("SetPreference empty dir err = %v", err)
	}
	if err := SetPreference(".", true); err != nil {
		t.Errorf("SetPreference dot dir err = %v", err)
	}

	dir := t.TempDir()
	if err := SetPreference(dir, true); err != nil {
		t.Fatal(err)
	}
	if st, locked := PreferenceState(dir); st != StateEnabled || locked {
		t.Errorf("PreferenceState enabled = (%q, %v)", st, locked)
	}
	if err := os.WriteFile(filepath.Join(dir, prefFilename), []byte("unknown\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, locked := PreferenceState(dir); st != StateEnabled || locked {
		t.Errorf("PreferenceState unknown = (%q, %v)", st, locked)
	}

	if id := ResolveInstallID(""); !isUUID(id) {
		t.Errorf("ResolveInstallID empty dir = %q", id)
	}
	if got := SanitizeModules(nil); got != "" {
		t.Errorf("SanitizeModules(nil) = %q", got)
	}
}

func TestSendPingDeleteRecordAndStartErrors(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "0")
	t.Setenv("DO_NOT_TRACK", "")
	if err := SendPing(context.Background(), nil, "http://127.0.0.1:1/ping", PingPayload{Version: "0.24.2"}); err != nil {
		t.Fatalf("disabled SendPing should be no-op, got %v", err)
	}

	t.Setenv("HYDRO_TELEMETRY", "")
	var status atomic.Int32
	status.Store(http.StatusNoContent)
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
		}
		w.WriteHeader(int(status.Load()))
	}))
	defer srv.Close()

	if err := SendPing(context.Background(), nil, srv.URL, PingPayload{Version: "0.24.2"}); err != nil {
		t.Fatalf("SendPing(204) failed: %v", err)
	}
	if err := SendPing(context.Background(), srv.Client(), "://bad\x00url", PingPayload{Version: "0.24.2"}); err == nil {
		t.Fatal("expected error for invalid SendPing URL")
	}
	if err := DeleteRecord(context.Background(), srv.Client(), srv.URL, "not-a-uuid"); err == nil {
		t.Fatal("expected error for invalid install_id")
	}
	if err := DeleteRecord(context.Background(), nil, srv.URL, "12345678-1234-4234-8234-123456789abc"); err != nil {
		t.Fatalf("DeleteRecord(204) failed: %v", err)
	}
	if err := DeleteRecord(context.Background(), srv.Client(), "://bad\x00url", "12345678-1234-4234-8234-123456789abc"); err == nil {
		t.Fatal("expected error for invalid DeleteRecord URL")
	}
	status.Store(http.StatusInternalServerError)
	if err := DeleteRecord(context.Background(), srv.Client(), srv.URL, "12345678-1234-4234-8234-123456789abc"); err == nil {
		t.Fatal("expected error for HTTP 500 DeleteRecord")
	}

	// Verify ticker branch and graceful context cancellation in Start.
	for _, key := range ciEnvVars {
		t.Setenv(key, "")
	}
	status.Store(http.StatusNoContent)
	before := posts.Load()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	Start(ctx, func(fn func()) {
		go func() {
			defer close(done)
			fn()
		}()
	}, PingConfig{
		DataDir:      t.TempDir(),
		Version:      "0.24.2",
		Endpoint:     srv.URL,
		InitialDelay: 5 * time.Millisecond,
		Interval:     10 * time.Millisecond,
		HTTPClient:   srv.Client(),
	})
	deadline := time.Now().Add(2 * time.Second)
	for posts.Load() < before+2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Start goroutine did not exit after cancel")
	}
	if posts.Load() < before+2 {
		t.Fatalf("expected initial and ticker pings, got delta %d", posts.Load()-before)
	}
}
