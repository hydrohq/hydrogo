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

func TestDisabledHonorsOptOutEnv(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")
	if Disabled() {
		t.Fatal("expected telemetry enabled by default")
	}
	t.Setenv("HYDRO_TELEMETRY", "0")
	if !Disabled() {
		t.Fatal("expected HYDRO_TELEMETRY=0 to disable telemetry")
	}
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "1")
	if !Disabled() {
		t.Fatal("expected DO_NOT_TRACK=1 to disable telemetry")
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

func TestStartSendsAnonymousPing(t *testing.T) {
	t.Setenv("HYDRO_TELEMETRY", "")
	t.Setenv("DO_NOT_TRACK", "")

	var count atomic.Int32
	gotCh := make(chan PingPayload, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p PingPayload
		if err := json.NewDecoder(r.Body).Decode(&p); err == nil {
			count.Add(1)
			select {
			case gotCh <- p:
			default:
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	Start(ctx, func(fn func()) { go fn() }, PingConfig{
		DataDir:      t.TempDir(),
		Version:      "0.7.2",
		Edition:      "core",
		Runtime:      "standalone",
		Dialect:      "sqlite",
		Endpoint:     srv.URL,
		InitialDelay: 10 * time.Millisecond,
		Interval:     time.Hour,
		HTTPClient:   srv.Client(),
	})

	select {
	case p := <-gotCh:
		if !isUUID(p.InstallID) || p.Version != "0.7.2" || p.Edition != "core" || p.Dialect != "sqlite" {
			t.Fatalf("unexpected ping payload: %+v", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for telemetry ping")
	}
	if count.Load() != 1 {
		t.Fatalf("ping count=%d, want 1", count.Load())
	}
}
