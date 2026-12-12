package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const releaseBuildFlags = `-trimpath -buildvcs=false -ldflags="-s -w -buildid="`

const articleSchemaYAML = `id: articles
label: Articles
public: true
realtime: false
fields:
  - {id: title, label: Title, kind: text, required: true, list: true, searchable: true}
  - {id: content, label: Content, kind: text}
  - {id: status, label: Status, kind: select, options: [draft, published], list: true}
`

// BackendConfig configures a benchmark run against a single database dialect.
type BackendConfig struct {
	Dialect          string
	PostgresURL      string
	Duration         time.Duration
	ReadConcurrency  int
	WriteConcurrency int
	SeedCount        int
}

// ValidateBackendConfig rejects configurations that would silently produce a
// meaningless report (zero requests, zero workers or a non-positive runtime).
func ValidateBackendConfig(cfg BackendConfig) error {
	if cfg.Dialect == "" {
		return fmt.Errorf("dialect is required")
	}
	if cfg.Duration <= 0 {
		return fmt.Errorf("duration must be greater than zero, got %s", cfg.Duration)
	}
	if cfg.ReadConcurrency <= 0 {
		return fmt.Errorf("read-concurrency must be greater than zero, got %d", cfg.ReadConcurrency)
	}
	if cfg.WriteConcurrency <= 0 {
		return fmt.Errorf("write-concurrency must be greater than zero, got %d", cfg.WriteConcurrency)
	}
	if cfg.SeedCount <= 0 {
		return fmt.Errorf("seed must be greater than zero, got %d", cfg.SeedCount)
	}
	return nil
}

// BuildReleaseBinary compiles ./cmd/hydro with release flags into outDir and measures its size.
func BuildReleaseBinary(repoRoot, outDir string) (string, BinaryMetrics, error) {
	binPath := filepath.Join(outDir, "hydro")
	t0 := time.Now()
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", binPath, "./cmd/hydro") // #nosec G204 -- builds local hydro binary into temp dir
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", BinaryMetrics{}, fmt.Errorf("build release binary: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	buildDur := time.Since(t0)

	info, err := os.Stat(binPath)
	if err != nil {
		return "", BinaryMetrics{}, fmt.Errorf("stat binary: %w", err)
	}
	sizeBytes := info.Size()
	return binPath, BinaryMetrics{
		BuildFlags:      releaseBuildFlags,
		SizeBytes:       sizeBytes,
		SizeMiB:         BytesToMiB(sizeBytes),
		BuildDurationMs: DurationMillis(buildDur),
	}, nil
}

// RunBackendBenchmark runs startup, memory, and concurrent read/write benchmarks on one backend.
func RunBackendBenchmark(binPath string, cfg BackendConfig) (BackendReport, error) {
	if err := ValidateBackendConfig(cfg); err != nil {
		return BackendReport{}, err
	}
	tempDir, err := os.MkdirTemp("", fmt.Sprintf("hydro-bench-%s-*", cfg.Dialect))
	if err != nil {
		return BackendReport{}, fmt.Errorf("create temp workspace: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	port, err := findFreePort()
	if err != nil {
		return BackendReport{}, fmt.Errorf("find free port: %w", err)
	}

	host := fmt.Sprintf("127.0.0.1:%d", port)
	baseURL := "http://" + host

	ctDir := filepath.Join(tempDir, "content-types")
	dataDir := filepath.Join(tempDir, "data")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		return BackendReport{}, err
	}
	if err := os.MkdirAll(dataDir, 0o750); err != nil {
		return BackendReport{}, err
	}
	if err := os.WriteFile(filepath.Join(ctDir, "articles.yaml"), []byte(articleSchemaYAML), 0o600); err != nil {
		return BackendReport{}, err
	}

	dsn := filepath.Join(dataDir, "bench.sqlite")
	if cfg.Dialect == "postgres" {
		dsn = cfg.PostgresURL
	}

	cfgYAML := buildBenchConfigYAML(port, host, cfg.Dialect, dsn)
	cfgPath := filepath.Join(tempDir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfgYAML), 0o600); err != nil {
		return BackendReport{}, err
	}

	if err := runCommandInDir(tempDir, binPath, "migrate", "--config", cfgPath); err != nil {
		return BackendReport{}, fmt.Errorf("migrate (%s): %w", cfg.Dialect, err)
	}

	token, err := createBenchServiceToken(tempDir, binPath, cfgPath)
	if err != nil {
		return BackendReport{}, fmt.Errorf("service-account (%s): %w", cfg.Dialect, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	srvCmd := exec.CommandContext(ctx, binPath, "serve", "--config", cfgPath) // #nosec G204 -- runs local binary we just built
	srvCmd.Dir = tempDir
	srvCmd.Stdout = io.Discard
	srvCmd.Stderr = io.Discard

	tStart := time.Now()
	if err := srvCmd.Start(); err != nil {
		cancel()
		return BackendReport{}, fmt.Errorf("start server: %w", err)
	}
	defer func() {
		cancel()
		_ = srvCmd.Wait()
	}()

	coldStart, err := waitForHealthz(tStart, baseURL, host, 15*time.Second)
	if err != nil {
		return BackendReport{}, fmt.Errorf("cold start (%s): %w", cfg.Dialect, err)
	}

	time.Sleep(200 * time.Millisecond)
	idleRSS, err := ReadProcessRSS(srvCmd.Process.Pid)
	if err != nil {
		return BackendReport{}, fmt.Errorf("idle rss (%s): %w", cfg.Dialect, err)
	}

	if cfg.SeedCount > 0 {
		if err := seedBenchArticles(baseURL, host, token, cfg.SeedCount); err != nil {
			return BackendReport{}, fmt.Errorf("seed (%s): %w", cfg.Dialect, err)
		}
	}

	peakRSS := idleRSS
	var rssMu sync.Mutex
	rssStop := make(chan struct{})
	rssDone := make(chan struct{})
	go func() {
		defer close(rssDone)
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-rssStop:
				return
			case <-ticker.C:
				if rss, readErr := ReadProcessRSS(srvCmd.Process.Pid); readErr == nil {
					rssMu.Lock()
					if rss > peakRSS {
						peakRSS = rss
					}
					rssMu.Unlock()
				}
			}
		}
	}()

	workloads := []WorkloadReport{
		runLoadWorkload("Healthcheck Read", "GET", "/healthz", baseURL+"/healthz", host, "", cfg.ReadConcurrency, cfg.Duration),
		runLoadWorkload("Public Content Read", "GET", "/api/v1/content/articles", baseURL+"/api/v1/content/articles", host, "", cfg.ReadConcurrency, cfg.Duration),
		runLoadWorkload("Authenticated Content Write", "POST", "/api/v1/admin/content/articles", baseURL+"/api/v1/admin/content/articles", host, token, cfg.WriteConcurrency, cfg.Duration),
	}

	close(rssStop)
	<-rssDone

	if finalRSS, readErr := ReadProcessRSS(srvCmd.Process.Pid); readErr == nil && finalRSS > peakRSS {
		peakRSS = finalRSS
	}

	return BackendReport{
		Dialect:     cfg.Dialect,
		ColdStartMs: DurationMillis(coldStart),
		IdleRSSKiB:  idleRSS,
		IdleRSSMiB:  KiBToMiB(idleRSS),
		LoadRSSKiB:  peakRSS,
		LoadRSSMiB:  KiBToMiB(peakRSS),
		SeedCount:   cfg.SeedCount,
		Workloads:   workloads,
	}, nil
}

func buildBenchConfigYAML(port int, host, dialect, dsn string) string {
	return fmt.Sprintf(`profile: standard
modules: [core, auth, media, collections]
http:
  address: "127.0.0.1:%d"
  public_origin: "http://%s"
  behind_proxy: true
  trusted_proxies: ["127.0.0.1"]
database:
  dialect: %q
  dsn: %q
content_types_dir: "content-types"
security:
  secure_cookies: false
  enable_hsts: false
  public_content_rate_per_minute: 10000000
`, port, host, dialect, dsn)
}

func findFreePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func runCommandInDir(dir, bin string, args ...string) error {
	cmd := exec.Command(bin, args...) // #nosec G204 -- runs local binary we just built
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func createBenchServiceToken(dir, binPath, cfgPath string) (string, error) {
	cmd := exec.Command(binPath, "service-account", "create", // #nosec G204 -- runs local binary we just built
		"--name", "bench-runner",
		"--permissions", "admin.content.read,admin.content.write",
		"--expires-days", "30",
		"--config", cfgPath,
	)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%w (%s)", err, strings.TrimSpace(string(out)))
	}
	m := regexp.MustCompile(`(?m)^(hyd_\S+)$`).FindStringSubmatch(string(out))
	if m == nil {
		return "", fmt.Errorf("token not found in service-account output")
	}
	return m[1], nil
}

func waitForHealthz(t0 time.Time, baseURL, host string, timeout time.Duration) (time.Duration, error) {
	client := &http.Client{Timeout: 200 * time.Millisecond}
	deadline := t0.Add(timeout)
	for time.Now().Before(deadline) {
		req, _ := http.NewRequest("GET", baseURL+"/healthz", nil)
		req.Host = host
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return time.Since(t0), nil
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	return 0, fmt.Errorf("timed out waiting for %s/healthz after %s", baseURL, timeout)
}

func seedBenchArticles(baseURL, host, token string, count int) error {
	body := strings.Repeat("HydroGo reproducible benchmark payload. ", 10)
	client := &http.Client{
		Transport: &http.Transport{MaxIdleConnsPerHost: 8},
		Timeout:   10 * time.Second,
	}
	var next, failed atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for {
				i := int(next.Add(1))
				if i > count {
					return
				}
				payload := fmt.Sprintf(`{"title":"Seed article %d","content":%q,"status":"published"}`, i, body)
				req, _ := http.NewRequest("POST", baseURL+"/api/v1/admin/content/articles", bytes.NewBufferString(payload))
				req.Host = host
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token)
				req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.2.%d.%d", workerID+1, (i%200)+1))
				resp, err := client.Do(req)
				if err != nil {
					failed.Add(1)
					continue
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
					failed.Add(1)
				}
			}
		}(w)
	}
	wg.Wait()
	if f := failed.Load(); f > 0 {
		return fmt.Errorf("%d of %d seed writes failed", f, count)
	}
	return nil
}

func runLoadWorkload(name, method, endpointPath, fullURL, host, token string, concurrency int, duration time.Duration) WorkloadReport {
	client := &http.Client{
		Transport: &http.Transport{
			MaxIdleConnsPerHost: concurrency,
			DisableKeepAlives:   false,
		},
	}

	var totalReqs, errCount atomic.Int64
	var mu sync.Mutex
	latencies := make([]time.Duration, 0, 10000)

	var stopping atomic.Bool
	time.AfterFunc(duration, func() { stopping.Store(true) })

	var wg sync.WaitGroup
	start := time.Now()
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			localLat := make([]time.Duration, 0, 1000)
			counter := 0
			for !stopping.Load() {
				counter++
				reqCtx, reqCancel := context.WithTimeout(context.Background(), 5*time.Second)
				var bodyReader io.Reader
				if method == "POST" {
					payload := fmt.Sprintf(`{"title":"Bench item %d-%d","status":"draft"}`, workerID, counter)
					bodyReader = bytes.NewBufferString(payload)
				}
				req, _ := http.NewRequestWithContext(reqCtx, method, fullURL, bodyReader)
				req.Host = host
				req.Header.Set("X-Forwarded-For", fmt.Sprintf("10.1.%d.%d", workerID+1, (counter%200)+1))
				if method == "POST" {
					req.Header.Set("Content-Type", "application/json")
				}
				if token != "" {
					req.Header.Set("Authorization", "Bearer "+token)
				}

				t0 := time.Now()
				resp, err := client.Do(req)
				dur := time.Since(t0)

				if err != nil {
					errCount.Add(1)
				} else {
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
					if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusCreated {
						errCount.Add(1)
					} else {
						localLat = append(localLat, dur)
						totalReqs.Add(1)
					}
				}
				reqCancel()
			}
			mu.Lock()
			latencies = append(latencies, localLat...)
			mu.Unlock()
		}(i)
	}
	wg.Wait()
	elapsed := time.Since(start)

	pct := CalcPercentiles(latencies)
	reqs := totalReqs.Load()
	rps := 0.0
	if elapsed > 0 {
		rps = float64(reqs) / elapsed.Seconds()
	}

	return WorkloadReport{
		Name:          name,
		Method:        method,
		Endpoint:      endpointPath,
		Concurrency:   concurrency,
		DurationMs:    DurationMillis(elapsed),
		TotalRequests: reqs,
		Errors:        errCount.Load(),
		RPS:           rps,
		P50Ms:         DurationMillis(pct.P50),
		P95Ms:         DurationMillis(pct.P95),
		P99Ms:         DurationMillis(pct.P99),
	}
}
