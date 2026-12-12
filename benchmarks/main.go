// Command benchmarks runs a reproducible benchmark suite for HydroGo,
// measuring release binary size, cold start to /healthz, idle and under-load RSS,
// and concurrent read/write RPS with p50/p95/p99 latencies.
//
// Usage:
//
//	go run ./benchmarks
//	./benchmarks/run.sh
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	duration := flag.Duration("duration", 3*time.Second, "duration per workload scenario")
	readConc := flag.Int("read-concurrency", 25, "concurrent workers for read workloads")
	writeConc := flag.Int("write-concurrency", 25, "concurrent workers for write workloads")
	seedCount := flag.Int("seed", 200, "number of articles to seed before read/write workloads")
	jsonOut := flag.String("json-out", filepath.Join("benchmarks", "results", "latest.json"), "path to write JSON report")
	mdOut := flag.String("md-out", filepath.Join("benchmarks", "results", "latest.md"), "path to write Markdown report")
	postgresURL := flag.String("postgres-url", os.Getenv("HYDRO_BENCH_POSTGRES_URL"), "optional PostgreSQL DSN to benchmark alongside SQLite")
	flag.Parse()

	backends := []BackendConfig{
		{
			Dialect:          "sqlite",
			Duration:         *duration,
			ReadConcurrency:  *readConc,
			WriteConcurrency: *writeConc,
			SeedCount:        *seedCount,
		},
	}
	if *postgresURL != "" {
		backends = append(backends, BackendConfig{
			Dialect:          "postgres",
			PostgresURL:      *postgresURL,
			Duration:         *duration,
			ReadConcurrency:  *readConc,
			WriteConcurrency: *writeConc,
			SeedCount:        *seedCount,
		})
	}

	for _, b := range backends {
		if err := ValidateBackendConfig(b); err != nil {
			fmt.Fprintf(os.Stderr, "invalid benchmark configuration: %v\n", err)
			os.Exit(2)
		}
	}

	repoRoot, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "getwd: %v\n", err)
		os.Exit(1)
	}

	buildDir, err := os.MkdirTemp("", "hydro-bench-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "create build dir: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(buildDir) }()

	fmt.Println("==> Building release hydro binary...")
	binPath, binMetrics, err := BuildReleaseBinary(repoRoot, buildDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("    Binary size: %d bytes (%.2f MiB) built in %.1f ms\n",
		binMetrics.SizeBytes, binMetrics.SizeMiB, binMetrics.BuildDurationMs)

	var backendReports []BackendReport
	for _, b := range backends {
		fmt.Printf("==> Running benchmark suite on %s...\n", b.Dialect)
		rep, err := RunBackendBenchmark(binPath, b)
		if err != nil {
			fmt.Fprintf(os.Stderr, "benchmark (%s) failed: %v\n", b.Dialect, err)
			os.Exit(1)
		}
		backendReports = append(backendReports, rep)
	}

	report := Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Environment: EnvironmentInfo{
			GoVersion: runtime.Version(),
			OS:        runtime.GOOS,
			Arch:      runtime.GOARCH,
			CPUs:      runtime.NumCPU(),
		},
		Binary:   binMetrics,
		Backends: backendReports,
	}

	if err := WriteReportFiles(report, *jsonOut, *mdOut); err != nil {
		fmt.Fprintf(os.Stderr, "write reports: %v\n", err)
		os.Exit(1)
	}

	fmt.Println()
	fmt.Print(FormatMarkdown(report))
	if *jsonOut != "" {
		fmt.Printf("JSON report written to %s\n", *jsonOut)
	}
	if *mdOut != "" {
		fmt.Printf("Markdown report written to %s\n", *mdOut)
	}
}
