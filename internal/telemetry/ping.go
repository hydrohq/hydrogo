package telemetry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	// DefaultEndpoint is the Cloudflare Worker D1 endpoint receiving anonymous installation counts.
	DefaultEndpoint     = "https://updates.hydrogo.dev/telemetry/ping"
	installIDFilename   = ".hydro-install-id"
	defaultStartDelay   = 15 * time.Second
	defaultPingInterval = 24 * time.Hour
)

// PingConfig configures anonymous, opt-out installation telemetry.
type PingConfig struct {
	DataDir      string
	Version      string
	Edition      string
	Runtime      string
	Dialect      string
	Endpoint     string
	InitialDelay time.Duration
	Interval     time.Duration
	HTTPClient   *http.Client
}

// PingPayload contains strictly anonymous, non-PII runtime metadata.
type PingPayload struct {
	InstallID string `json:"install_id"`
	Version   string `json:"version"`
	Edition   string `json:"edition"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Runtime   string `json:"runtime"`
	Dialect   string `json:"dialect"`
}

// Disabled returns true when telemetry is opted out via HYDRO_TELEMETRY or DO_NOT_TRACK.
func Disabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("HYDRO_TELEMETRY")))
	if v == "0" || v == "false" || v == "off" || v == "no" {
		return true
	}
	dnt := strings.ToLower(strings.TrimSpace(os.Getenv("DO_NOT_TRACK")))
	return dnt == "1" || dnt == "true" || dnt == "yes"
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

// Start launches the non-blocking background telemetry loop if not disabled.
func Start(ctx context.Context, spawn func(func()), cfg PingConfig) {
	if Disabled() || spawn == nil {
		return
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = strings.TrimSpace(os.Getenv("HYDRO_TELEMETRY_URL"))
	}
	if endpoint == "" {
		endpoint = DefaultEndpoint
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
	installID := ResolveInstallID(cfg.DataDir)
	payload := PingPayload{
		InstallID: installID,
		Version:   nonEmpty(cfg.Version, "dev"),
		Edition:   nonEmpty(cfg.Edition, "core"),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		Runtime:   nonEmpty(cfg.Runtime, "standalone"),
		Dialect:   nonEmpty(cfg.Dialect, "sqlite"),
	}

	spawn(func() {
		timer := time.NewTimer(cfg.InitialDelay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		_ = SendPing(ctx, cfg.HTTPClient, endpoint, payload)

		ticker := time.NewTicker(cfg.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = SendPing(ctx, cfg.HTTPClient, endpoint, payload)
			}
		}
	})
}

// SendPing transmits a single anonymous ping payload to endpoint.
func SendPing(ctx context.Context, client *http.Client, endpoint string, payload PingPayload) error {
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
