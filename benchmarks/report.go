package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SchemaVersion identifies the deterministic JSON report schema.
const SchemaVersion = "1.0"

// Report is the top-level benchmark output serialized to JSON and Markdown.
type Report struct {
	SchemaVersion string          `json:"schema_version"`
	GeneratedAt   string          `json:"generated_at"`
	Environment   EnvironmentInfo `json:"environment"`
	Binary        BinaryMetrics   `json:"binary"`
	Backends      []BackendReport `json:"backends"`
}

// EnvironmentInfo records host metadata for reproducibility.
type EnvironmentInfo struct {
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	CPUs      int    `json:"cpus"`
}

// BinaryMetrics captures the compiled release binary size and build time.
type BinaryMetrics struct {
	BuildFlags      string  `json:"build_flags"`
	SizeBytes       int64   `json:"size_bytes"`
	SizeMiB         float64 `json:"size_mib"`
	BuildDurationMs float64 `json:"build_duration_ms"`
}

// BackendReport captures startup, memory, and workload metrics for one DB backend.
type BackendReport struct {
	Dialect     string           `json:"dialect"`
	ColdStartMs float64          `json:"cold_start_ms"`
	IdleRSSKiB  int64            `json:"idle_rss_kib"`
	IdleRSSMiB  float64          `json:"idle_rss_mib"`
	LoadRSSKiB  int64            `json:"load_rss_kib"`
	LoadRSSMiB  float64          `json:"load_rss_mib"`
	SeedCount   int              `json:"seed_count"`
	Workloads   []WorkloadReport `json:"workloads"`
}

// WorkloadReport captures throughput and latency percentiles for a single workload.
type WorkloadReport struct {
	Name          string  `json:"name"`
	Method        string  `json:"method"`
	Endpoint      string  `json:"endpoint"`
	Concurrency   int     `json:"concurrency"`
	DurationMs    float64 `json:"duration_ms"`
	TotalRequests int64   `json:"total_requests"`
	Errors        int64   `json:"errors"`
	RPS           float64 `json:"rps"`
	P50Ms         float64 `json:"p50_ms"`
	P95Ms         float64 `json:"p95_ms"`
	P99Ms         float64 `json:"p99_ms"`
}

// FormatJSON renders the benchmark report as indented, deterministic JSON.
func FormatJSON(r Report) ([]byte, error) {
	if r.SchemaVersion == "" {
		r.SchemaVersion = SchemaVersion
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return nil, fmt.Errorf("encode report json: %w", err)
	}
	return buf.Bytes(), nil
}

// FormatMarkdown renders the benchmark report as a clean Markdown document.
func FormatMarkdown(r Report) string {
	var b strings.Builder

	b.WriteString("# HydroGo Benchmark Report\n\n")
	if r.GeneratedAt != "" {
		fmt.Fprintf(&b, "- **Generated At**: `%s`\n", r.GeneratedAt)
	}
	fmt.Fprintf(&b, "- **Environment**: `%s` (`%s/%s`, `%d` CPUs)\n",
		r.Environment.GoVersion, r.Environment.OS, r.Environment.Arch, r.Environment.CPUs)
	fmt.Fprintf(&b, "- **Schema Version**: `%s`\n\n", r.SchemaVersion)

	b.WriteString("## Release Binary\n\n")
	b.WriteString("| Metric | Value |\n")
	b.WriteString("|---|---|\n")
	fmt.Fprintf(&b, "| Build Flags | `%s` |\n", r.Binary.BuildFlags)
	fmt.Fprintf(&b, "| Binary Size | %d bytes (%.2f MiB) |\n", r.Binary.SizeBytes, r.Binary.SizeMiB)
	fmt.Fprintf(&b, "| Build Duration | %.1f ms |\n\n", r.Binary.BuildDurationMs)

	for _, backend := range r.Backends {
		fmt.Fprintf(&b, "## Backend: `%s`\n\n", backend.Dialect)
		b.WriteString("### Startup & Memory\n\n")
		b.WriteString("| Metric | Value |\n")
		b.WriteString("|---|---|\n")
		fmt.Fprintf(&b, "| Cold Start (`/healthz` 200) | %.2f ms |\n", backend.ColdStartMs)
		fmt.Fprintf(&b, "| Idle RSS | %d KiB (%.2f MiB) |\n", backend.IdleRSSKiB, backend.IdleRSSMiB)
		fmt.Fprintf(&b, "| Peak Under-Load RSS | %d KiB (%.2f MiB) |\n", backend.LoadRSSKiB, backend.LoadRSSMiB)
		fmt.Fprintf(&b, "| Seeded Records | %d |\n\n", backend.SeedCount)

		b.WriteString("### Workloads\n\n")
		b.WriteString("| Workload | Method | Endpoint | Concurrency | Requests | Errors | RPS | p50 (ms) | p95 (ms) | p99 (ms) |\n")
		b.WriteString("|---|---|---|---|---|---|---|---|---|---|\n")
		for _, w := range backend.Workloads {
			fmt.Fprintf(&b, "| %s | `%s` | `%s` | %d | %d | %d | %.1f | %.2f | %.2f | %.2f |\n",
				w.Name, w.Method, w.Endpoint, w.Concurrency,
				w.TotalRequests, w.Errors, w.RPS, w.P50Ms, w.P95Ms, w.P99Ms)
		}
		b.WriteString("\n")
	}

	return b.String()
}

// WriteReportFiles writes JSON and/or Markdown report files, creating parent directories if needed.
func WriteReportFiles(r Report, jsonPath, mdPath string) error {
	if jsonPath != "" {
		raw, err := FormatJSON(r)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(jsonPath), 0o750); err != nil {
			return fmt.Errorf("create json output dir: %w", err)
		}
		if err := os.WriteFile(jsonPath, raw, 0o600); err != nil {
			return fmt.Errorf("write json report: %w", err)
		}
	}
	if mdPath != "" {
		md := FormatMarkdown(r)
		if err := os.MkdirAll(filepath.Dir(mdPath), 0o750); err != nil {
			return fmt.Errorf("create markdown output dir: %w", err)
		}
		if err := os.WriteFile(mdPath, []byte(md), 0o600); err != nil {
			return fmt.Errorf("write markdown report: %w", err)
		}
	}
	return nil
}
