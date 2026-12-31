package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
)

func TestReleaseManifestRunAndDecodeMax(t *testing.T) {
	if _, err := decodeEd25519PrivateKey(""); err == nil {
		t.Fatal("expected error for empty key")
	}
	if _, err := decodeEd25519PrivateKey("not-base64!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	if _, err := decodeEd25519PrivateKey(base64.StdEncoding.EncodeToString([]byte("short"))); err == nil {
		t.Fatal("expected error for short key")
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := decodeEd25519PrivateKey(base64.StdEncoding.EncodeToString(priv.Seed())); err != nil || len(got) != ed25519.PrivateKeySize {
		t.Fatalf("seed decode failed: err=%v len=%d", err, len(got))
	}

	var stderr bytes.Buffer
	if err := run([]string{"--version="}, &stderr); err == nil {
		t.Fatal("expected error for missing version")
	}

	// Full signed manifest build in temp dir.
	dir := t.TempDir()
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(assetsDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, spec := range releasePlatforms {
		name := "hydrogo_v0.24.2_" + spec.goos + "_" + spec.goarch + spec.ext
		if err := os.WriteFile(filepath.Join(assetsDir, name), []byte("bin-"+name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TEST_SIGN_KEY", base64.StdEncoding.EncodeToString(priv))
	outPath := filepath.Join(dir, "hydro-update.json")
	err = run([]string{
		"--version", "0.24.2",
		"--tag", "v0.24.2",
		"--base-url", "https://github.com/hydrohq/hydrogo/releases/download/v0.24.2",
		"--assets-dir", assetsDir,
		"--private-key-env", "TEST_SIGN_KEY",
		"--out", outPath,
	}, &stderr)
	if err != nil {
		t.Fatalf("run release-manifest: %v", err)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("expected signed manifest written: %v", err)
	}
}
