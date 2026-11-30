package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/updater"
)

func TestBuildSignedManifestAndVerify(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_HYDRO_SIGN_KEY", base64.StdEncoding.EncodeToString(priv))

	tmpDir := t.TempDir()
	assetsDir := filepath.Join(tmpDir, "assets")
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	linuxBin := []byte("linux-amd64-binary-payload")
	winBin := []byte("windows-amd64-binary-payload")
	if err := os.WriteFile(filepath.Join(assetsDir, "hydrogo_v0.5.0_linux_amd64"), linuxBin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assetsDir, "hydrogo_v0.5.0_windows_amd64.exe"), winBin, 0o755); err != nil {
		t.Fatal(err)
	}

	notesFile := filepath.Join(tmpDir, "notes.md")
	if err := os.WriteFile(notesFile, []byte("\n### Added\n- Self-update changelog display\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(tmpDir, "out", "hydro-update.json")
	err = run([]string{
		"--version", "0.5.0",
		"--tag", "v0.5.0",
		"--edition", "core",
		"--sdk-version", "1.0.0",
		"--notes-file", notesFile,
		"--base-url", "https://github.com/hydrohq/hydrogo/releases/download/v0.5.0/",
		"--assets-dir", assetsDir,
		"--private-key-env", "TEST_HYDRO_SIGN_KEY",
		"--out", outPath,
	}, os.Stderr)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	var signed updater.SignedUpdateManifest
	if err := json.Unmarshal(raw, &signed); err != nil {
		t.Fatal(err)
	}
	manifest, err := updater.VerifySignedUpdateManifest(signed, pub)
	if err != nil {
		t.Fatalf("VerifySignedUpdateManifest failed: %v", err)
	}
	if manifest.Version != "0.5.0" || manifest.Edition != "core" || manifest.MinSDKVersion != "1.0.0" {
		t.Fatalf("unexpected manifest metadata: %+v", manifest)
	}
	if manifest.Notes != "### Added\n- Self-update changelog display" {
		t.Fatalf("unexpected trimmed notes: %q", manifest.Notes)
	}

	linuxSum := sha256.Sum256(linuxBin)
	linuxAsset, ok := manifest.Assets["linux/amd64"]
	if !ok {
		t.Fatal("missing linux/amd64 asset")
	}
	if linuxAsset.SHA256 != hex.EncodeToString(linuxSum[:]) {
		t.Fatalf("linux/amd64 sha256=%s want=%s", linuxAsset.SHA256, hex.EncodeToString(linuxSum[:]))
	}
	if linuxAsset.URL != "https://github.com/hydrohq/hydrogo/releases/download/v0.5.0/hydrogo_v0.5.0_linux_amd64" {
		t.Fatalf("unexpected linux URL: %s", linuxAsset.URL)
	}
	if linuxAsset.Size != int64(len(linuxBin)) {
		t.Fatalf("linux size=%d want=%d", linuxAsset.Size, len(linuxBin))
	}

	winAsset, ok := manifest.Assets["windows/amd64"]
	if !ok || winAsset.URL != "https://github.com/hydrohq/hydrogo/releases/download/v0.5.0/hydrogo_v0.5.0_windows_amd64.exe" {
		t.Fatalf("unexpected windows/amd64 asset: %+v", winAsset)
	}
}

func TestBuildSignedManifestRejectsMissingKeyOrBinaries(t *testing.T) {
	tmpDir := t.TempDir()
	err := run([]string{
		"--version", "0.5.0",
		"--tag", "v0.5.0",
		"--base-url", "https://example.com/dl",
		"--assets-dir", tmpDir,
		"--private-key-env", "MISSING_TEST_KEY",
		"--out", filepath.Join(tmpDir, "out.json"),
	}, os.Stderr)
	if err == nil {
		t.Fatal("expected error when private key env var is empty")
	}

	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	t.Setenv("TEST_HYDRO_SEED_KEY", base64.StdEncoding.EncodeToString(priv.Seed()))
	err = run([]string{
		"--version", "0.5.0",
		"--tag", "v0.5.0",
		"--base-url", "https://example.com/dl",
		"--assets-dir", tmpDir,
		"--private-key-env", "TEST_HYDRO_SEED_KEY",
		"--out", filepath.Join(tmpDir, "out.json"),
	}, os.Stderr)
	if err == nil {
		t.Fatal("expected error when no platform binaries exist in assets-dir")
	}
}
