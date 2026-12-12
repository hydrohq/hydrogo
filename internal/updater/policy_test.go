package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSemverChangeType(t *testing.T) {
	cases := []struct {
		cur, next string
		want      string
	}{
		{"0.7.1", "0.7.1", "none"},
		{"0.7.2", "0.7.1", "none"},
		{"0.7.1", "0.7.2", "patch"},
		{"v0.7.1", "v0.8.0", "minor"},
		{"0.8.4", "1.0.0", "major"},
		{"1.2.3", "2.0.0", "major"},
		{"dev", "0.7.2", "major"},
	}
	for _, tc := range cases {
		if got := SemverChangeType(tc.cur, tc.next); got != tc.want {
			t.Fatalf("SemverChangeType(%q, %q) = %q, want %q", tc.cur, tc.next, got, tc.want)
		}
	}
}

func TestCheckMinUpgradeFromAndAutoUpdateFlag(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	platformKey := runtime.GOOS + "/" + runtime.GOARCH
	allowFalse := false
	currentManifest := UpdateManifest{
		FormatVersion:  1,
		Version:        "0.8.0",
		Edition:        "core",
		MinUpgradeFrom: "0.7.0",
		AutoUpdate:     &allowFalse,
		Assets: map[string]Asset{
			platformKey: {URL: "https://example.com/hydro", SHA256: "abc", Size: 10},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := json.Marshal(currentManifest)
		sig := ed25519.Sign(priv, raw)
		_ = json.NewEncoder(w).Encode(SignedUpdateManifest{
			Manifest:  raw,
			PublicKey: base64.StdEncoding.EncodeToString(pub),
			Signature: base64.StdEncoding.EncodeToString(sig),
		})
	}))
	defer srv.Close()

	// Too old version must be blocked by min_upgrade_from on both Check and Apply
	oldStatus, err := Check(context.Background(), srv.Client(), CheckOptions{
		CurrentVersion:   "0.6.5",
		Edition:          "core",
		Runtime:          RuntimeStandalone,
		ManifestURL:      srv.URL,
		TrustedPublicKey: pub,
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if oldStatus.CanSelfUpdate || oldStatus.AutoUpdateAllowed {
		t.Fatalf("expected old version blocked, got %+v", oldStatus)
	}
	if _, applyErr := Apply(context.Background(), srv.Client(), ApplyOptions{
		CheckOptions: CheckOptions{
			CurrentVersion:   "0.6.5",
			Edition:          "core",
			Runtime:          RuntimeStandalone,
			ManifestURL:      srv.URL,
			TrustedPublicKey: pub,
		},
		ExecutablePath: filepath.Join(t.TempDir(), "hydro"),
	}); !errors.Is(applyErr, ErrUpgradePathBlocked) {
		t.Fatalf("Apply err = %v, want ErrUpgradePathBlocked", applyErr)
	}

	// Eligible version with auto_update=false allows manual update, blocks auto-update
	eligibleStatus, err := Check(context.Background(), srv.Client(), CheckOptions{
		CurrentVersion:   "0.7.1",
		Edition:          "core",
		Runtime:          RuntimeStandalone,
		ManifestURL:      srv.URL,
		TrustedPublicKey: pub,
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !eligibleStatus.CanSelfUpdate || eligibleStatus.AutoUpdateAllowed || eligibleStatus.ChangeType != "minor" {
		t.Fatalf("unexpected eligible status: %+v", eligibleStatus)
	}
}

func TestEvaluateAutoUpdateMatrix(t *testing.T) {
	inWindow := time.Date(2026, 12, 1, 3, 30, 0, 0, time.UTC)
	outWindow := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	wrapTime := time.Date(2026, 12, 1, 1, 15, 0, 0, time.UTC)

	if !InMaintenanceWindow(wrapTime, 23, 2) || InMaintenanceWindow(inWindow, 23, 2) {
		t.Fatal("wrap-around maintenance window evaluation failed")
	}

	patchStatus := UpdateStatus{
		CurrentVersion:    "0.7.1",
		LatestVersion:     "0.7.2",
		UpdateAvailable:   true,
		CanSelfUpdate:     true,
		AutoUpdateAllowed: true,
		ChangeType:        "patch",
	}
	minorStatus := UpdateStatus{
		CurrentVersion:    "0.7.1",
		LatestVersion:     "0.8.0",
		UpdateAvailable:   true,
		CanSelfUpdate:     true,
		AutoUpdateAllowed: true,
		ChangeType:        "minor",
	}
	majorStatus := UpdateStatus{
		CurrentVersion:    "0.7.1",
		LatestVersion:     "1.0.0",
		UpdateAvailable:   true,
		CanSelfUpdate:     true,
		AutoUpdateAllowed: false,
		ChangeType:        "major",
	}

	if ok, _ := EvaluateAutoUpdate(AutoUpdatePolicy{Channel: AutoUpdateOff, WindowStartHour: 3, WindowEndHour: 5}, patchStatus, inWindow); ok {
		t.Fatal("off channel must never allow auto-update")
	}
	if ok, _ := EvaluateAutoUpdate(AutoUpdatePolicy{Channel: AutoUpdatePatch, WindowStartHour: 3, WindowEndHour: 5}, patchStatus, outWindow); ok {
		t.Fatal("outside maintenance window must block")
	}
	if ok, reason := EvaluateAutoUpdate(AutoUpdatePolicy{Channel: AutoUpdatePatch, WindowStartHour: 3, WindowEndHour: 5}, patchStatus, inWindow); !ok {
		t.Fatalf("expected patch in window allowed, got %s", reason)
	}
	if ok, _ := EvaluateAutoUpdate(AutoUpdatePolicy{Channel: AutoUpdatePatch, WindowStartHour: 3, WindowEndHour: 5}, minorStatus, inWindow); ok {
		t.Fatal("patch channel must skip minor releases")
	}
	if ok, reason := EvaluateAutoUpdate(AutoUpdatePolicy{Channel: AutoUpdateMinor, WindowStartHour: 3, WindowEndHour: 5}, minorStatus, inWindow); !ok {
		t.Fatalf("expected minor in window allowed on minor channel, got %s", reason)
	}
	if ok, _ := EvaluateAutoUpdate(AutoUpdatePolicy{Channel: AutoUpdateMinor, WindowStartHour: 3, WindowEndHour: 5}, majorStatus, inWindow); ok {
		t.Fatal("major updates must never auto-apply")
	}

	// 6-hour failure backoff for same version, but allows newer patch
	backoffPolicy := AutoUpdatePolicy{
		Channel:            AutoUpdatePatch,
		WindowStartHour:    3,
		WindowEndHour:      5,
		LastOutcome:        "rolled_back",
		LastAttemptAt:      inWindow.Add(-2 * time.Hour).UTC().Format(time.RFC3339),
		LastAttemptVersion: "0.7.2",
	}
	if ok, _ := EvaluateAutoUpdate(backoffPolicy, patchStatus, inWindow); ok {
		t.Fatal("expected 6-hour backoff to block same failed version")
	}
	fixedStatus := patchStatus
	fixedStatus.LatestVersion = "0.7.3"
	if ok, reason := EvaluateAutoUpdate(backoffPolicy, fixedStatus, inWindow); !ok {
		t.Fatalf("expected newer fixed patch 0.7.3 not blocked by 0.7.2 backoff, got %s", reason)
	}
}

func TestPolicyPersistenceEnvLockAndPendingMarker(t *testing.T) {
	t.Setenv("HYDRO_AUTO_UPDATE", "")
	dir := t.TempDir()

	def := LoadPolicy(dir)
	if def.Channel != AutoUpdateOff || def.EnvLocked || def.WindowStartHour != 3 || def.WindowEndHour != 5 {
		t.Fatalf("unexpected default policy: %+v", def)
	}

	def.Channel = AutoUpdatePatch
	def.WindowStartHour = 2
	def.WindowEndHour = 4
	if err := SavePolicy(dir, def); err != nil {
		t.Fatalf("SavePolicy failed: %v", err)
	}
	loaded := LoadPolicy(dir)
	if loaded.Channel != AutoUpdatePatch || loaded.WindowStartHour != 2 || loaded.WindowEndHour != 4 || loaded.EnvLocked {
		t.Fatalf("unexpected loaded policy: %+v", loaded)
	}

	t.Setenv("HYDRO_AUTO_UPDATE", "minor")
	locked := LoadPolicy(dir)
	if locked.Channel != AutoUpdateMinor || !locked.EnvLocked {
		t.Fatalf("expected HYDRO_AUTO_UPDATE env lock, got %+v", locked)
	}

	marker := PendingUpdateMarker{
		FromVersion:    "0.7.1",
		ToVersion:      "0.7.2",
		ExecutablePath: filepath.Join(dir, "hydro"),
		BackupPath:     filepath.Join(dir, "hydro.prev"),
		AppliedAt:      time.Now().UTC().Format(time.RFC3339),
	}
	if err := WritePendingMarker(dir, marker); err != nil {
		t.Fatalf("WritePendingMarker failed: %v", err)
	}
	readBack, err := ReadPendingMarker(dir)
	if err != nil || readBack == nil || readBack.ToVersion != "0.7.2" {
		t.Fatalf("ReadPendingMarker failed: %+v err=%v", readBack, err)
	}
	if err := ClearPendingMarker(dir); err != nil {
		t.Fatalf("ClearPendingMarker failed: %v", err)
	}
	afterClear, err := ReadPendingMarker(dir)
	if err != nil || afterClear != nil {
		t.Fatalf("expected nil after clear, got %+v err=%v", afterClear, err)
	}
}

func TestCheckCustomEditionGuidesHydroBuild(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	platformKey := runtime.GOOS + "/" + runtime.GOARCH
	currentManifest := UpdateManifest{
		FormatVersion: 1,
		Version:       "0.13.0",
		Edition:       "core",
		Assets: map[string]Asset{
			platformKey: {URL: "https://example.com/hydro", SHA256: "abc", Size: 10},
		},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := json.Marshal(currentManifest)
		sig := ed25519.Sign(priv, raw)
		_ = json.NewEncoder(w).Encode(SignedUpdateManifest{
			Manifest:  raw,
			PublicKey: base64.StdEncoding.EncodeToString(pub),
			Signature: base64.StdEncoding.EncodeToString(sig),
		})
	}))
	defer srv.Close()

	status, err := Check(context.Background(), srv.Client(), CheckOptions{
		CurrentVersion:   "0.12.0",
		Edition:          "custom",
		Runtime:          RuntimeStandalone,
		ManifestURL:      srv.URL,
		TrustedPublicKey: pub,
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if !status.UpdateAvailable || status.CanSelfUpdate || status.AutoUpdateAllowed {
		t.Fatalf("expected update visible but self-update blocked for custom edition, got %+v", status)
	}
	if !containsSubstring(status.Reason, "hydro.build.yaml") || !containsSubstring(status.Reason, "hydro build") {
		t.Fatalf("expected custom rebuild instructions in reason, got %q", status.Reason)
	}
}

func containsSubstring(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || (len(sub) > 0 && indexString(s, sub) >= 0))
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
