package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/scaffold"
)

func TestVerifyLiveStarterPacks(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	for _, pack := range []string{"erp-lite", "crm-core"} {
		t.Run(pack, func(t *testing.T) {
			ctDir := filepath.Join("..", "..", "examples", "packs", pack, "content-types")
			var stdout, stderr bytes.Buffer
			err := verifyCommand([]string{"--dir", ctDir, "--live", "--json"}, &stdout, &stderr)
			if err != nil {
				t.Fatalf("hydro verify --live failed for %s: %v\nstdout:\n%s\nstderr:\n%s", pack, err, stdout.String(), stderr.String())
			}
			var out verifyOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("decode verify report: %v\nraw:\n%s", err, stdout.String())
			}
			if out.Live == nil || out.Live.Failed != 0 || out.Live.TotalCases < 40 {
				t.Fatalf("unexpected live report for %s: %+v", pack, out.Live)
			}
			t.Logf("%s: static=%d errs/%d warns, live=%d/%d passed", pack, out.Static.Errors, out.Static.Warnings, out.Live.Passed, out.Live.TotalCases)
		})
	}
}

func TestVerifyLiveAllScaffoldPresets(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	presets := scaffold.Presets()
	if len(presets) < 12 {
		t.Fatalf("expected at least 12 scaffold presets, got %d", len(presets))
	}
	for _, preset := range presets {
		t.Run(preset.Name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), preset.Name)
			if _, err := scaffold.Create(scaffold.Options{Dir: dir, Preset: preset.Name}); err != nil {
				t.Fatalf("scaffold %s: %v", preset.Name, err)
			}
			var stdout, stderr bytes.Buffer
			err := verifyCommand([]string{"--config", filepath.Join(dir, "config.yaml"), "--live", "--json"}, &stdout, &stderr)
			if err != nil {
				t.Fatalf("hydro verify --live failed for preset %s: %v\nstdout:\n%s\nstderr:\n%s", preset.Name, err, stdout.String(), stderr.String())
			}
			var out verifyOutput
			if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
				t.Fatalf("decode verify report for %s: %v\nraw:\n%s", preset.Name, err, stdout.String())
			}
			if out.Static.Errors != 0 {
				t.Fatalf("preset %s has %d static errors: %+v", preset.Name, out.Static.Errors, out.Static.Findings)
			}
			if len(preset.ContentTypes) > 0 {
				if out.Live == nil || out.Live.Failed != 0 || out.Live.TotalCases == 0 {
					t.Fatalf("preset %s unexpected live report: %+v", preset.Name, out.Live)
				}
				t.Logf("%s: static=%d errs/%d warns, live=%d/%d passed", preset.Name, out.Static.Errors, out.Static.Warnings, out.Live.Passed, out.Live.TotalCases)
			} else {
				t.Logf("%s: static=%d errs/%d warns (no content types)", preset.Name, out.Static.Errors, out.Static.Warnings)
			}
		})
	}
}
