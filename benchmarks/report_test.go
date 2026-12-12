package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCalcPercentiles(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		p := CalcPercentiles(nil)
		if p.P50 != 0 || p.P95 != 0 || p.P99 != 0 {
			t.Fatalf("expected zero percentiles for empty slice, got %+v", p)
		}
	})

	t.Run("unsorted 100 samples", func(t *testing.T) {
		latencies := make([]time.Duration, 100)
		for i := 0; i < 100; i++ {
			latencies[i] = time.Duration(100-i) * time.Millisecond
		}
		origFirst := latencies[0]
		p := CalcPercentiles(latencies)
		if latencies[0] != origFirst {
			t.Fatalf("expected input slice not to be mutated")
		}
		if p.P50 != 51*time.Millisecond {
			t.Fatalf("expected p50=51ms, got %s", p.P50)
		}
		if p.P95 != 96*time.Millisecond {
			t.Fatalf("expected p95=96ms, got %s", p.P95)
		}
		if p.P99 != 100*time.Millisecond {
			t.Fatalf("expected p99=100ms, got %s", p.P99)
		}
	})

	t.Run("single sample", func(t *testing.T) {
		p := CalcPercentiles([]time.Duration{7 * time.Millisecond})
		if p.P50 != 7*time.Millisecond || p.P95 != 7*time.Millisecond || p.P99 != 7*time.Millisecond {
			t.Fatalf("expected all percentiles=7ms, got %+v", p)
		}
	})
}

func TestParseProcStatusRSS(t *testing.T) {
	sample := "Name:\thydro\nState:\tS (sleeping)\nVmSize:\t  123456 kB\nVmRSS:\t   45678 kB\nThreads:\t8\n"
	rss, err := ParseProcStatusRSS(sample)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rss != 45678 {
		t.Fatalf("expected 45678 KiB, got %d", rss)
	}

	if _, err := ParseProcStatusRSS("Name:\thydro\n"); err == nil {
		t.Fatalf("expected error when VmRSS is missing")
	}
}

func TestParsePsRSS(t *testing.T) {
	rss, err := ParsePsRSS("  32768 \n")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rss != 32768 {
		t.Fatalf("expected 32768 KiB, got %d", rss)
	}

	if _, err := ParsePsRSS("   "); err == nil {
		t.Fatalf("expected error on empty ps output")
	}
}

func sampleReport() Report {
	return Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   "2026-12-12T16:00:00Z",
		Environment: EnvironmentInfo{
			GoVersion: "go1.27.5",
			OS:        "linux",
			Arch:      "amd64",
			CPUs:      4,
		},
		Binary: BinaryMetrics{
			BuildFlags:      releaseBuildFlags,
			SizeBytes:       31457280,
			SizeMiB:         30.0,
			BuildDurationMs: 1250.5,
		},
		Backends: []BackendReport{
			{
				Dialect:     "sqlite",
				ColdStartMs: 42.35,
				IdleRSSKiB:  24576,
				IdleRSSMiB:  24.0,
				LoadRSSKiB:  49152,
				LoadRSSMiB:  48.0,
				SeedCount:   200,
				Workloads: []WorkloadReport{
					{
						Name:          "Public Content Read",
						Method:        "GET",
						Endpoint:      "/api/v1/content/articles",
						Concurrency:   25,
						DurationMs:    3000.0,
						TotalRequests: 15000,
						Errors:        0,
						RPS:           5000.0,
						P50Ms:         3.2,
						P95Ms:         8.4,
						P99Ms:         14.1,
					},
				},
			},
		},
	}
}

func TestFormatJSONDeterministic(t *testing.T) {
	rep := sampleReport()
	raw1, err := FormatJSON(rep)
	if err != nil {
		t.Fatalf("FormatJSON: %v", err)
	}
	raw2, err := FormatJSON(rep)
	if err != nil {
		t.Fatalf("FormatJSON second call: %v", err)
	}
	if string(raw1) != string(raw2) {
		t.Fatalf("expected deterministic JSON output")
	}

	var decoded Report
	if err := json.Unmarshal(raw1, &decoded); err != nil {
		t.Fatalf("unmarshal generated JSON: %v", err)
	}
	if decoded.SchemaVersion != SchemaVersion || decoded.Binary.SizeBytes != 31457280 {
		t.Fatalf("unexpected decoded report: %+v", decoded)
	}
	if len(decoded.Backends) != 1 || decoded.Backends[0].Dialect != "sqlite" {
		t.Fatalf("unexpected decoded backends: %+v", decoded.Backends)
	}
}

func TestFormatMarkdown(t *testing.T) {
	md := FormatMarkdown(sampleReport())
	requiredSubstrings := []string{
		"# HydroGo Benchmark Report",
		"## Release Binary",
		"31457280 bytes (30.00 MiB)",
		"## Backend: `sqlite`",
		"Cold Start (`/healthz` 200) | 42.35 ms",
		"Idle RSS | 24576 KiB (24.00 MiB)",
		"Peak Under-Load RSS | 49152 KiB (48.00 MiB)",
		"| Public Content Read | `GET` | `/api/v1/content/articles` | 25 | 15000 | 0 | 5000.0 | 3.20 | 8.40 | 14.10 |",
	}
	for _, want := range requiredSubstrings {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q\nfull output:\n%s", want, md)
		}
	}
}

func TestWriteReportFiles(t *testing.T) {
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "nested", "report.json")
	mdPath := filepath.Join(dir, "nested", "report.md")

	if err := WriteReportFiles(sampleReport(), jsonPath, mdPath); err != nil {
		t.Fatalf("WriteReportFiles: %v", err)
	}

	jsonBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read json report: %v", err)
	}
	if !strings.Contains(string(jsonBytes), `"schema_version": "1.0"`) {
		t.Fatalf("unexpected json file content: %s", string(jsonBytes))
	}

	mdBytes, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read md report: %v", err)
	}
	if !strings.Contains(string(mdBytes), "# HydroGo Benchmark Report") {
		t.Fatalf("unexpected md file content: %s", string(mdBytes))
	}
}
