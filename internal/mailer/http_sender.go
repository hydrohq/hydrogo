package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"
)

const (
	ProviderSMTP     = "smtp"
	ProviderResend   = "resend"
	ProviderPostmark = "postmark"

	defaultResendEndpoint   = "https://api.resend.com/emails"
	defaultPostmarkEndpoint = "https://api.postmarkapp.com/email"
)

// HTTPConfig configures a zero-SDK transactional HTTP email provider
// (Resend or Postmark).
type HTTPConfig struct {
	Provider     string
	APIKey       string
	From         string
	EndpointURL  string
	Timeout      time.Duration
	MaxPerSecond int
	MaxPerHour   int
	HTTPClient   *http.Client
}

// HTTPSender delivers transactional email over HTTPS using Resend or Postmark
// without external provider SDKs.
type HTTPSender struct {
	config      HTTPConfig
	endpoint    string
	sendLimiter *sendLimiter
	client      *http.Client
}

// NewHTTPSender validates cfg and constructs a rate-limited HTTP mail sender.
func NewHTTPSender(cfg HTTPConfig) (*HTTPSender, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider != ProviderResend && provider != ProviderPostmark {
		return nil, fmt.Errorf("unsupported HTTP mail provider %q", cfg.Provider)
	}
	if strings.TrimSpace(cfg.APIKey) == "" || strings.ContainsAny(cfg.APIKey, "\r\n\x00") {
		return nil, errors.New("mail api_key is required")
	}
	from := strings.TrimSpace(cfg.From)
	if from == "" || strings.ContainsAny(from, "\r\n") {
		return nil, errors.New("mail from is required")
	}
	if parsed, err := mail.ParseAddress(from); err != nil || parsed.Address != from {
		return nil, errors.New("mail from is invalid")
	}
	endpoint := strings.TrimSpace(cfg.EndpointURL)
	if endpoint == "" {
		if provider == ProviderResend {
			endpoint = defaultResendEndpoint
		} else {
			endpoint = defaultPostmarkEndpoint
		}
	} else if !validMailEndpointURL(endpoint) {
		return nil, errors.New("mail endpoint_url is invalid")
	}

	limiter, err := newSendLimiter(cfg.MaxPerSecond, cfg.MaxPerHour)
	if err != nil {
		return nil, err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: timeout}
	}
	cfg.Provider = provider
	cfg.From = from
	cfg.Timeout = timeout
	return &HTTPSender{
		config:      cfg,
		endpoint:    endpoint,
		sendLimiter: limiter,
		client:      client,
	}, nil
}

func validMailEndpointURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	host := u.Hostname()
	return u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")
}

// Send delivers message through the configured HTTP provider API.
func (s *HTTPSender) Send(ctx context.Context, message Message) error {
	if s == nil {
		return errors.New("HTTP mail sender is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validateMessage(message); err != nil {
		return err
	}
	if err := s.sendLimiter.Wait(ctx); err != nil {
		return err
	}

	payload, err := s.encodePayload(message)
	if err != nil {
		return err
	}

	opCtx, cancel := context.WithTimeout(ctx, s.config.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(opCtx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("mail http request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	switch s.config.Provider {
	case ProviderResend:
		req.Header.Set("Authorization", "Bearer "+s.config.APIKey)
	case ProviderPostmark:
		req.Header.Set("X-Postmark-Server-Token", s.config.APIKey)
	}

	resp, err := s.client.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("mail %s send failed: %w", s.config.Provider, err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(body))
		if detail != "" {
			detail = strings.ReplaceAll(detail, s.config.APIKey, "[REDACTED]")
			return fmt.Errorf("mail %s returned status %d: %s", s.config.Provider, resp.StatusCode, detail)
		}
		return fmt.Errorf("mail %s returned status %d", s.config.Provider, resp.StatusCode)
	}
	return nil
}

func (s *HTTPSender) encodePayload(message Message) ([]byte, error) {
	switch s.config.Provider {
	case ProviderResend:
		type resendAttachment struct {
			Filename    string `json:"filename"`
			Content     string `json:"content"`
			ContentType string `json:"content_type,omitempty"`
		}
		req := struct {
			From        string             `json:"from"`
			To          []string           `json:"to"`
			Subject     string             `json:"subject"`
			Text        string             `json:"text,omitempty"`
			HTML        string             `json:"html,omitempty"`
			Attachments []resendAttachment `json:"attachments,omitempty"`
		}{
			From:    s.config.From,
			To:      []string{strings.TrimSpace(message.To)},
			Subject: message.Subject,
			Text:    message.Body,
			HTML:    message.HTMLBody,
		}
		for _, att := range message.Attachments {
			req.Attachments = append(req.Attachments, resendAttachment{
				Filename:    att.Filename,
				Content:     base64.StdEncoding.EncodeToString(att.Data),
				ContentType: att.ContentType,
			})
		}
		return json.Marshal(req)

	case ProviderPostmark:
		type postmarkAttachment struct {
			Name        string `json:"Name"`
			Content     string `json:"Content"`
			ContentType string `json:"ContentType"`
		}
		req := struct {
			From        string               `json:"From"`
			To          string               `json:"To"`
			Subject     string               `json:"Subject"`
			TextBody    string               `json:"TextBody,omitempty"`
			HtmlBody    string               `json:"HtmlBody,omitempty"`
			Attachments []postmarkAttachment `json:"Attachments,omitempty"`
		}{
			From:     s.config.From,
			To:       strings.TrimSpace(message.To),
			Subject:  message.Subject,
			TextBody: message.Body,
			HtmlBody: message.HTMLBody,
		}
		for _, att := range message.Attachments {
			req.Attachments = append(req.Attachments, postmarkAttachment{
				Name:        att.Filename,
				Content:     base64.StdEncoding.EncodeToString(att.Data),
				ContentType: att.ContentType,
			})
		}
		return json.Marshal(req)

	default:
		return nil, fmt.Errorf("unsupported HTTP mail provider %q", s.config.Provider)
	}
}
