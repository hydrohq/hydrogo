package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// DefaultEndpoint is the Cloudflare Worker D1 endpoint receiving anonymous installation counts.
	DefaultEndpoint     = "https://updates.hydrogo.dev/telemetry/ping"
	installIDFilename   = ".hydro-install-id"
	prefFilename        = ".hydro-telemetry-pref"
	defaultStartDelay   = 45 * time.Second
	defaultPingInterval = 24 * time.Hour

	StateEnabled  = "enabled"
	StateDisabled = "disabled"

	EnvProduction = "production"
	EnvLocal      = "local"
)

// allowedBuiltInModules strictly limits reported module names to built-in open-core modules.
// Custom or private plugin names are never transmitted.
var allowedBuiltInModules = map[string]struct{}{
	"ai":          {},
	"analytics":   {},
	"auth":        {},
	"collections": {},
	"commerce":    {},
	"core":        {},
	"forms":       {},
	"ledger":      {},
	"media":       {},
	"members":     {},
	"news":        {},
	"pages":       {},
	"push":        {},
	"realtime":    {},
	"search":      {},
	"site":        {},
	"workflows":   {},
}

var ciEnvVars = []string{
	"CI",
	"GITHUB_ACTIONS",
	"GITLAB_CI",
	"BUILDKITE",
	"CIRCLECI",
	"JENKINS_URL",
	"TF_BUILD",
}

// MetricsProvider returns coarse process resource, traffic, and 5xx error counts.
type MetricsProvider func() (memBytes uint64, reqCount, err5xxCount int64)

// PingConfig configures transparent, opt-out installation telemetry.
type PingConfig struct {
	DataDir         string
	Version         string
	Edition         string
	Runtime         string
	Dialect         string
	Env             string
	Tenancy         string
	Modules         []string
	StartedAt       time.Time
	Endpoint        string
	InitialDelay    time.Duration
	Interval        time.Duration
	HTTPClient      *http.Client
	MetricsProvider MetricsProvider
}

// PingPayload contains strictly anonymous, non-PII runtime metadata and coarse buckets.
type PingPayload struct {
	InstallID    string `json:"install_id"`
	Version      string `json:"version"`
	Edition      string `json:"edition"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	Runtime      string `json:"runtime"`
	Dialect      string `json:"dialect"`
	Env          string `json:"env,omitempty"`
	Tenancy      string `json:"tenancy,omitempty"`
	Modules      string `json:"modules,omitempty"`
	UptimeBucket string `json:"uptime_bucket,omitempty"`
	MemBucket    string `json:"mem_bucket"`
	ReqBucket    string `json:"req_bucket"`
	Err5xxBucket string `json:"err5xx_bucket"`
}

// Disabled returns true when telemetry is explicitly opted out via env vars.
func Disabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("HYDRO_TELEMETRY")))
	if v == "0" || v == "false" || v == "off" || v == "no" {
		return true
	}
	dnt := strings.ToLower(strings.TrimSpace(os.Getenv("DO_NOT_TRACK")))
	return dnt == "1" || dnt == "true" || dnt == "yes"
}

func forceEnabledEnv() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("HYDRO_TELEMETRY")))
	return v == "1" || v == "true" || v == "on" || v == "yes"
}

// IsCI reports whether the process is running inside a known CI environment.
func IsCI() bool {
	for _, key := range ciEnvVars {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if v != "" && v != "0" && v != "false" {
			return true
		}
	}
	return false
}

// IsTempDataDir reports whether dataDir is empty, current directory, or inside a temporary directory.
func IsTempDataDir(dataDir string) bool {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || dir == "." {
		return true
	}
	cleanDir := filepath.Clean(dir)
	if abs, err := filepath.Abs(cleanDir); err == nil {
		cleanDir = abs
	}
	prefixes := []string{os.TempDir(), "/tmp", "/private/tmp", "/var/folders"}
	for _, p := range prefixes {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		cleanPrefix := filepath.Clean(p)
		if abs, err := filepath.Abs(cleanPrefix); err == nil {
			cleanPrefix = abs
		}
		d, pre := cleanDir, cleanPrefix
		if runtime.GOOS == "windows" {
			d = strings.ToLower(d)
			pre = strings.ToLower(pre)
		}
		if d == pre || strings.HasPrefix(d, pre+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// DetectEnvironment classifies an instance as "local" or "production" using only
// non-PII binding/runtime signals (never transmits domains or IP addresses).
func DetectEnvironment(devMode bool, publicOrigin, listenAddr, runtimeMode string) string {
	if devMode {
		return EnvLocal
	}
	if origin := strings.TrimSpace(publicOrigin); origin != "" {
		host := extractOriginHost(origin)
		if host != "" {
			if isLoopbackOrLocalHost(host) {
				return EnvLocal
			}
			return EnvProduction
		}
	}
	host := extractListenHost(listenAddr)
	if isLoopbackOrLocalHost(host) {
		return EnvLocal
	}
	if strings.EqualFold(strings.TrimSpace(runtimeMode), "docker") {
		return EnvProduction
	}
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return EnvLocal
	}
	return EnvProduction
}

func extractOriginHost(raw string) string {
	v := strings.TrimSpace(raw)
	if !strings.Contains(v, "://") {
		v = "https://" + v
	}
	if u, err := url.Parse(v); err == nil && u.Hostname() != "" {
		return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	}
	return ""
}

func extractListenHost(addr string) string {
	v := strings.TrimSpace(addr)
	if v == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(v); err == nil {
		return strings.TrimSuffix(strings.ToLower(strings.Trim(h, "[]")), ".")
	}
	return strings.TrimSuffix(strings.ToLower(strings.Trim(v, "[]")), ".")
}

func isLoopbackOrLocalHost(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	return h == "localhost" ||
		h == "127.0.0.1" ||
		h == "::1" ||
		strings.HasSuffix(h, ".local") ||
		strings.HasSuffix(h, ".localhost")
}

// SanitizeModules returns a sorted, deduplicated comma-separated list of allowlisted
// built-in module names. Unknown/custom module names are dropped.
func SanitizeModules(modules []string) string {
	if len(modules) == 0 {
		return ""
	}
	seen := make(map[string]struct{}, len(modules))
	out := make([]string, 0, len(modules))
	for _, m := range modules {
		name := strings.ToLower(strings.TrimSpace(m))
		if _, ok := allowedBuiltInModules[name]; !ok {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

// Endpoint returns the configured telemetry endpoint URL.
func Endpoint(override string) string {
	if ep := strings.TrimSpace(override); ep != "" {
		return ep
	}
	if ep := strings.TrimSpace(os.Getenv("HYDRO_TELEMETRY_URL")); ep != "" {
		return ep
	}
	return DefaultEndpoint
}

// PreferenceState reports whether telemetry is enabled or disabled, and whether
// environment variables override the persisted user choice. Telemetry is on by
// default (opt-out): an absent preference file means enabled.
func PreferenceState(dataDir string) (state string, envLocked bool) {
	if Disabled() {
		return StateDisabled, true
	}
	if forceEnabledEnv() {
		return StateEnabled, true
	}
	if dir := strings.TrimSpace(dataDir); dir != "" && dir != "." {
		p := filepath.Join(dir, prefFilename)
		if raw, err := os.ReadFile(p); err == nil { // #nosec G304 -- internal dataDir path
			switch strings.ToLower(strings.TrimSpace(string(raw))) {
			case StateEnabled:
				return StateEnabled, false
			case StateDisabled:
				return StateDisabled, false
			}
		}
	}
	return StateEnabled, false
}

// SetPreference persists the admin user's explicit telemetry consent choice.
func SetPreference(dataDir string, enabled bool) error {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || dir == "." {
		return nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	val := StateDisabled
	if enabled {
		val = StateEnabled
	}
	return os.WriteFile(filepath.Join(dir, prefFilename), []byte(val+"\n"), 0o600)
}

// BucketMemMB maps raw allocated heap/memory bytes into a coarse privacy-preserving range.
func BucketMemMB(bytes uint64) string {
	mb := bytes / (1024 * 1024)
	switch {
	case mb < 64:
		return "<64MB"
	case mb < 128:
		return "64-128MB"
	case mb < 256:
		return "128-256MB"
	case mb < 512:
		return "256-512MB"
	case mb < 1024:
		return "512MB-1GB"
	default:
		return ">1GB"
	}
}

// BucketCount maps a request count into a coarse privacy-preserving bucket.
func BucketCount(n int64) string {
	switch {
	case n <= 0:
		return "0"
	case n < 100:
		return "<100"
	case n < 1000:
		return "100-1k"
	case n < 10000:
		return "1k-10k"
	case n < 100000:
		return "10k-100k"
	default:
		return ">100k"
	}
}

// BucketErr5xx maps a 5xx error count into a coarse bucket.
func BucketErr5xx(n int64) string {
	switch {
	case n <= 0:
		return "0"
	case n < 10:
		return "1-9"
	case n < 100:
		return "10-99"
	default:
		return "100+"
	}
}

// BucketUptime maps process uptime into a coarse privacy-preserving bucket.
func BucketUptime(d time.Duration) string {
	switch {
	case d < time.Hour:
		return "<1h"
	case d < 24*time.Hour:
		return "1h-24h"
	case d < 7*24*time.Hour:
		return "1d-7d"
	case d < 30*24*time.Hour:
		return "7d-30d"
	default:
		return ">30d"
	}
}

// ResolveInstallID loads an existing anonymous UUID from dataDir or generates a new one.
func ResolveInstallID(dataDir string) string {
	if dir := strings.TrimSpace(dataDir); dir != "" && dir != "." {
		p := filepath.Join(dir, installIDFilename)
		if raw, err := os.ReadFile(p); err == nil { // #nosec G304 -- internal dataDir path
			candidate := strings.TrimSpace(string(raw))
			if isUUID(candidate) {
				return candidate
			}
		}
		id := newUUIDv4()
		if err := os.MkdirAll(dir, 0o750); err == nil {
			_ = os.WriteFile(p, []byte(id+"\n"), 0o600)
		}
		return id
	}
	return newUUIDv4()
}

// BuildPayload constructs the exact anonymous telemetry payload that would be sent.
func BuildPayload(cfg PingConfig) PingPayload {
	var memBytes uint64
	var reqCount, err5xxCount int64
	if cfg.MetricsProvider != nil {
		memBytes, reqCount, err5xxCount = cfg.MetricsProvider()
	} else {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		memBytes = ms.HeapInuse
	}

	env := ""
	switch strings.ToLower(strings.TrimSpace(cfg.Env)) {
	case EnvProduction:
		env = EnvProduction
	case EnvLocal:
		env = EnvLocal
	}

	tenancy := "single"
	if strings.EqualFold(strings.TrimSpace(cfg.Tenancy), "multi") {
		tenancy = "multi"
	}

	uptime := "<1h"
	if !cfg.StartedAt.IsZero() {
		uptime = BucketUptime(time.Since(cfg.StartedAt))
	}

	return PingPayload{
		InstallID:    ResolveInstallID(cfg.DataDir),
		Version:      nonEmpty(cfg.Version, "dev"),
		Edition:      nonEmpty(cfg.Edition, "core"),
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		Runtime:      nonEmpty(cfg.Runtime, "standalone"),
		Dialect:      nonEmpty(cfg.Dialect, "sqlite"),
		Env:          env,
		Tenancy:      tenancy,
		Modules:      SanitizeModules(cfg.Modules),
		UptimeBucket: uptime,
		MemBucket:    BucketMemMB(memBytes),
		ReqBucket:    BucketCount(reqCount),
		Err5xxBucket: BucketErr5xx(err5xxCount),
	}
}

// Start launches the non-blocking background telemetry loop (transmits unless opted out).
func Start(ctx context.Context, spawn func(func()), cfg PingConfig) {
	if Disabled() || spawn == nil || !countableBuild(cfg.Version) {
		return
	}
	endpoint := Endpoint(cfg.Endpoint)
	if endpoint == DefaultEndpoint && IsTempDataDir(cfg.DataDir) && !forceEnabledEnv() {
		return
	}
	if cfg.InitialDelay <= 0 {
		cfg.InitialDelay = defaultStartDelay
	}
	if cfg.Interval <= 0 {
		cfg.Interval = defaultPingInterval
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}

	spawn(func() {
		timer := time.NewTimer(cfg.InitialDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		if st, _ := PreferenceState(cfg.DataDir); st == StateEnabled {
			_ = SendPing(ctx, cfg.HTTPClient, endpoint, BuildPayload(cfg))
		}

		ticker := time.NewTicker(cfg.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if st, _ := PreferenceState(cfg.DataDir); st == StateEnabled {
					_ = SendPing(ctx, cfg.HTTPClient, endpoint, BuildPayload(cfg))
				}
			}
		}
	})
}

// countableBuild reports whether this process should appear in install counts:
// released versions only, and never a CI job running the binary as a fixture.
func countableBuild(version string) bool {
	v := strings.ToLower(strings.TrimSpace(version))
	if v == "" || v == "dev" {
		return false
	}
	return !IsCI()
}

// SendPing transmits a single anonymous ping payload to endpoint.
func SendPing(ctx context.Context, client *http.Client, endpoint string, payload PingPayload) error {
	if Disabled() {
		return nil
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "hydrogo/"+payload.Version)
	resp, err := client.Do(req) // #nosec G107 -- configured telemetry endpoint
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// DeleteRecord requests deletion of this installation's telemetry record by install_id.
func DeleteRecord(ctx context.Context, client *http.Client, endpoint, installID string) error {
	if !isUUID(installID) {
		return fmt.Errorf("invalid install_id")
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	raw, err := json.Marshal(map[string]string{"install_id": installID})
	if err != nil {
		return err
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodDelete, Endpoint(endpoint), bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "hydrogo-telemetry-delete")
	resp, err := client.Do(req) // #nosec G107 -- configured telemetry endpoint
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("telemetry delete HTTP %d", resp.StatusCode)
	}
	return nil
}

func newUUIDv4() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func nonEmpty(v, fallback string) string {
	if s := strings.TrimSpace(v); s != "" {
		return s
	}
	return fallback
}
