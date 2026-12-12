package main

import (
	"reflect"
	"testing"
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
