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

// Discord delivers plain-text operational alerts to a Discord channel webhook.
type Discord struct {
	WebhookURL string
	HTTPClient *http.Client
}

func (d Discord) Enabled() bool { return strings.TrimSpace(d.WebhookURL) != "" }

func (d Discord) httpClient() *http.Client {
	if d.HTTPClient != nil {
		return d.HTTPClient
	}
	return defaultHTTPClient
}

func (d Discord) Send(ctx context.Context, msg Message) error {
	if !d.Enabled() {
		return errors.New("notify: discord webhook_url is required")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	body, err := json.Marshal(map[string]string{"content": msg.Text()})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSpace(d.WebhookURL), bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("notify: invalid discord webhook request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := d.httpClient().Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return fmt.Errorf("notify: discord request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(string(raw))
		if detail != "" {
			return fmt.Errorf("notify: discord rejected the message (status %d): %s", resp.StatusCode, detail)
		}
		return fmt.Errorf("notify: discord rejected the message (status %d)", resp.StatusCode)
	}
	return nil
}
