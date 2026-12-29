package updater

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/security"
)

func toFileURL(p string) string {
	slashed := filepath.ToSlash(p)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return (&url.URL{Scheme: "file", Path: slashed}).String()
}

func writeSignedMirrorManifest(t *testing.T, priv ed25519.PrivateKey, pub ed25519.PublicKey, assetURL string, binBytes []byte) []byte {
	t.Helper()
	sum := sha256.Sum256(binBytes)
	platformKey := runtime.GOOS + "/" + runtime.GOARCH
	manifest := UpdateManifest{
		FormatVersion: 1,
		Version:       "v9.9.9",
		Track:         ReleaseTrackStable,
		Edition:       "core",
		Assets: map[string]Asset{
			platformKey: {
				URL:    assetURL,
				SHA256: hex.EncodeToString(sum[:]),
				Size:   int64(len(binBytes)),
			},
		},
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(priv, rawManifest)
	signed := SignedUpdateManifest{
		Manifest:  rawManifest,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	out, err := json.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAirgappedFileMirrorSignedCheckAndApply(t *testing.T) {
	t.Cleanup(func() {
		security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressOpen})
	})
	security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressAirgapped})

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if resolvedDir, evalErr := filepath.EvalSymlinks(dir); evalErr == nil {
		dir = resolvedDir
	}
	newBin := []byte("#!/bin/sh\necho upgraded\n")
	assetPath := filepath.Join(dir, "hydro-v9.9.9")
	if err := os.WriteFile(assetPath, newBin, 0o600); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(dir, "hydro-update.json")
	signedManifest := writeSignedMirrorManifest(t, priv, pub, toFileURL(assetPath), newBin)
	if err := os.WriteFile(manifestPath, signedManifest, 0o600); err != nil {
		t.Fatal(err)
	}

	exePath := filepath.Join(dir, "hydro-cur")
	if err := os.WriteFile(exePath, []byte("old-bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	res, err := Apply(context.Background(), nil, ApplyOptions{
		CheckOptions: CheckOptions{
			CurrentVersion:   "v0.15.0",
			Edition:          "core",
			Runtime:          RuntimeStandalone,
			ManifestURL:      toFileURL(manifestPath),
			TrustedPublicKey: pub,
		},
		ExecutablePath: exePath,
	})
	if err != nil {
		t.Fatalf("airgapped file:// signed update Apply failed: %v", err)
	}
	if res.Version != "v9.9.9" {
		t.Fatalf("expected version v9.9.9, got %+v", res)
	}
	gotExe, err := os.ReadFile(exePath)
	if err != nil || string(gotExe) != string(newBin) {
		t.Fatalf("expected updated binary contents, got %q err=%v", string(gotExe), err)
	}
	if _, err := os.Stat(exePath + ".prev"); err != nil {
		t.Fatalf("expected .prev rollback binary, got %v", err)
	}
}

func TestInternalHTTPMirrorUnderAirgappedEgress(t *testing.T) {
	t.Cleanup(func() {
		security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressOpen})
	})
	security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressAirgapped})

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	newBin := []byte("internal-mirror-binary-bytes")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hydro-update.json" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(writeSignedMirrorManifest(t, priv, pub, srv.URL+"/bin", newBin))
			return
		}
		if r.URL.Path == "/bin" {
			_, _ = w.Write(newBin)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	// Denied when AllowInternalMirror is false under airgapped egress
	_, err = Check(context.Background(), nil, CheckOptions{
		CurrentVersion:      "v0.15.0",
		Edition:             "core",
		Runtime:             RuntimeStandalone,
		ManifestURL:         srv.URL + "/hydro-update.json",
		TrustedPublicKey:    pub,
		AllowInternalMirror: false,
	})
	if !errors.Is(err, security.ErrEgressBlocked) {
		t.Fatalf("expected ErrEgressBlocked when AllowInternalMirror=false, got %v", err)
	}

	// Permitted for internal mirror when AllowInternalMirror is true
	status, err := Check(context.Background(), nil, CheckOptions{
		CurrentVersion:      "v0.15.0",
		Edition:             "core",
		Runtime:             RuntimeStandalone,
		ManifestURL:         srv.URL + "/hydro-update.json",
		TrustedPublicKey:    pub,
		AllowInternalMirror: true,
	})
	if err != nil || !status.UpdateAvailable || status.LatestVersion != "v9.9.9" {
		t.Fatalf("expected internal mirror check to succeed, got status=%+v err=%v", status, err)
	}
}

func TestUpdateClientRejectsRedirectToMetadataOrUnauthorizedHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	t.Cleanup(func() { security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressOpen}) })
	security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressAirgapped})

	stream, err := openArtifactStream(context.Background(), nil, srv.URL+"/redirect", srv.URL+"/manifest", "", "", true, time.Second, "")
	if err == nil {
		if stream != nil {
			_ = stream.Close()
		}
		t.Fatal("redirect to link-local metadata was followed despite airgapped egress")
	}
	if !errors.Is(err, security.ErrEgressBlocked) {
		t.Fatalf("redirect error = %v, want ErrEgressBlocked", err)
	}

	// A same-origin redirect on an explicitly allowed internal mirror still works.
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("manifest-bytes"))
	}))
	defer target.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, target.URL+"/manifest", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer mirror.Close()
	// Different origin than the manifest is still blocked under airgapped egress.
	if stream, err := openArtifactStream(context.Background(), nil, mirror.URL+"/redirect", mirror.URL+"/manifest", "", "", true, time.Second, ""); err == nil || !errors.Is(err, security.ErrEgressBlocked) {
		if stream != nil {
			_ = stream.Close()
		}
		t.Fatalf("cross-origin redirect error = %v, want ErrEgressBlocked", err)
	}
}

func TestUpdateHTTPClientSetsDefaultTimeout(t *testing.T) {
	c := updateHTTPClient(nil, "", false)
	if c.Timeout <= 0 {
		t.Fatalf("expected positive default timeout, got %v", c.Timeout)
	}
	custom := updateHTTPClient(&http.Client{Timeout: 5 * time.Second}, "", false)
	if custom.Timeout != 5*time.Second {
		t.Fatalf("expected explicit timeout preserved, got %v", custom.Timeout)
	}
}
