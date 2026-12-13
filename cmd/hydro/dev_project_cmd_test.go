package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func TestStripNoBuildFlag(t *testing.T) {
	noBuild, clean := stripNoBuildFlag([]string{"--config", "config.yaml", "--no-build", "--port", "8080"})
	if !noBuild {
		t.Fatal("expected noBuild=true")
	}
	want := []string{"--config", "config.yaml", "--port", "8080"}
	if !reflect.DeepEqual(clean, want) {
		t.Fatalf("clean = %v, want %v", clean, want)
	}

	noBuildFalse, cleanFalse := stripNoBuildFlag([]string{"--config", "config.yaml"})
	if noBuildFalse || len(cleanFalse) != 2 {
		t.Fatalf("unexpected result for missing flag: noBuild=%v clean=%v", noBuildFalse, cleanFalse)
	}
}

func TestStripWatchFlagsAndFingerprint(t *testing.T) {
	watch, poll, clean, err := stripWatchFlags([]string{"--watch=false", "--poll", "250ms", "--port", "8080"})
	if err != nil {
		t.Fatalf("stripWatchFlags: %v", err)
	}
	if watch || poll != 250*time.Millisecond {
		t.Fatalf("watch=%v poll=%v", watch, poll)
	}
	if !reflect.DeepEqual(clean, []string{"--port", "8080"}) {
		t.Fatalf("clean=%v", clean)
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "content-types"), 0o750); err != nil {
		t.Fatal(err)
	}
	ct := filepath.Join(dir, "content-types", "posts.yaml")
	if err := os.WriteFile(ct, []byte("id: posts\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := projectWatchFingerprint(dir)
	if err := os.WriteFile(ct, []byte("id: posts\nlabel: Posts\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	after := projectWatchFingerprint(dir)
	if before == "" || before == after {
		t.Fatalf("expected fingerprint to change on YAML edit: before=%q after=%q", before, after)
	}
}
