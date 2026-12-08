package notify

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
)

// Slack delivers plain-text operational alerts to a Slack Incoming Webhook.
type Slack struct {
	WebhookURL string
	HTTPClient *http.Client
}

func (s Slack) Enabled() bool { return strings.TrimSpace(s.WebhookURL) != "" }

func (s Slack) httpClient() *http.Client {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return defaultHTTPClient
}

func (s Slack) Send(ctx context.Context, msg Message) error {
	if !s.Enabled() {
		return errors.New("notify: slack webhook_url is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	body, err := json.Marshal(map[string]string{"text": msg.Text()})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(s.WebhookURL), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify: invalid slack webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.httpClient().Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("notify: slack request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(raw))
		if detail != "" {
			return fmt.Errorf("notify: slack rejected the message (status %d): %s", resp.StatusCode, detail)
		}
		return fmt.Errorf("notify: slack rejected the message (status %d)", resp.StatusCode)
	}
	return nil
}
