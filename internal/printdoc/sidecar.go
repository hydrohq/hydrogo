package printdoc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultSidecarTimeout = 15 * time.Second
	maxPDFBytes           = 20 << 20 // 20 MiB
)

var (
	// ErrSidecarDisabled is returned when PDF conversion is requested without
	// an enabled external PDF sidecar.
	ErrSidecarDisabled = errors.New("pdf sidecar is disabled")
	// ErrSidecarInvalidResponse is returned when the sidecar returns a
	// non-PDF payload or unexpected status.
	ErrSidecarInvalidResponse = errors.New("pdf sidecar returned an invalid response")
)

// PDFRequest is the JSON payload sent to an optional external PDF sidecar.
type PDFRequest struct {
	HTML     string  `json:"html"`
	Profile  Profile `json:"profile"`
	Template string  `json:"template"`
	Title    string  `json:"title,omitempty"`
}

// PDFConverter converts rendered print HTML into PDF bytes via an external
// sidecar process. Core never embeds Chromium.
type PDFConverter interface {
	Convert(ctx context.Context, req PDFRequest) ([]byte, error)
}

// SidecarConfig configures the optional external PDF sidecar HTTP client.
// Disabled by default.
type SidecarConfig struct {
	Enabled   bool
	Endpoint  string
	Timeout   time.Duration
	AuthToken string
}

// SidecarClient implements PDFConverter over HTTP. When Enabled is false,
// Convert always returns ErrSidecarDisabled without making network calls.
type SidecarClient struct {
	cfg    SidecarConfig
	client *http.Client
}

// NewSidecarClient validates cfg and returns a SidecarClient. When cfg.Enabled
// is false, it returns a disabled client (no network calls).
func NewSidecarClient(cfg SidecarConfig) (*SidecarClient, error) {
	if !cfg.Enabled {
		return &SidecarClient{cfg: SidecarConfig{Enabled: false}}, nil
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		return nil, errors.New("pdf sidecar endpoint is required when enabled")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid pdf sidecar endpoint %q", cfg.Endpoint)
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultSidecarTimeout
	}
	cfg.Endpoint = endpoint
	cfg.Timeout = timeout
	return &SidecarClient{
		cfg:    cfg,
		client: &http.Client{Timeout: timeout},
	}, nil
}

// Enabled reports whether the sidecar client is active.
func (c *SidecarClient) Enabled() bool {
	return c != nil && c.cfg.Enabled
}

// Convert sends rendered HTML to the configured external PDF sidecar and
// returns the resulting PDF bytes.
func (c *SidecarClient) Convert(ctx context.Context, req PDFRequest) ([]byte, error) {
	if !c.Enabled() {
		return nil, ErrSidecarDisabled
	}
	if strings.TrimSpace(req.HTML) == "" {
		return nil, errors.New("html payload is required")
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal pdf request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build pdf sidecar request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/pdf")
	if token := strings.TrimSpace(c.cfg.AuthToken); token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("pdf sidecar request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: status %d", ErrSidecarInvalidResponse, resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, maxPDFBytes+1)
	pdfBytes, err := io.ReadAll(limited)
	if err != nil {
		return nil, fmt.Errorf("read pdf sidecar response: %w", err)
	}
	if len(pdfBytes) > maxPDFBytes {
		return nil, fmt.Errorf("%w: pdf exceeds %d bytes", ErrSidecarInvalidResponse, maxPDFBytes)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		return nil, fmt.Errorf("%w: missing PDF header", ErrSidecarInvalidResponse)
	}
	return pdfBytes, nil
}
