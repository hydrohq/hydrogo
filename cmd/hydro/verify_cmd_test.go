package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestVerifyLiveStarterPacks(t *testing.T) {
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
