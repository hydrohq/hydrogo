// Package webhooks delivers signed application events to configured external
// systems. It contains no persistence; durable outbox leasing remains the
// responsibility of the caller.
package webhooks

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo/internal/security"
)

var ErrInvalidEndpoint = errors.New("invalid webhook endpoint")

const maxWebhookBackoff = 30 * time.Second

type Endpoint struct {
	ID     string
	URL    string
	Secret string
	Topics map[string]struct{}
	// AllowInternal lets this endpoint be a loopback/private address (a
	// frontend on the same host). Off by default: webhook targets are public.
	AllowInternal bool
}

type Event struct {
	ID             string `json:"id"`
	Topic          string `json:"topic"`
	AggregateID    string `json:"aggregate_id"`
	PayloadVersion int    `json:"payload_version"`
	Data           any    `json:"data,omitempty"`
}

type Dispatcher struct {
	Client      *http.Client
	Endpoints   []Endpoint
	MaxAttempts int
	Backoff     time.Duration
	Sleep       func(context.Context, time.Duration) error
	// AllowInternalAddresses lets an endpoint point at a loopback/private/
	// link-local address. False (the default) is correct for this package's
	// usual case -- an admin-configured notification to an external, third-
	// party system, where a loopback/metadata-address target is never
	// legitimate and is the SSRF case rejectInternalHost exists for. A
	// caller with a genuinely different trust model -- e.g. a same-
	// deployment synchronous extension hook, configured with the same
	// trust as the rest of the server's own config file, which may
	// legitimately target a sidecar service on localhost -- sets this true.
	AllowInternalAddresses bool
}

type TestResult struct {
	Body      string        `json:"body"`
	Signature string        `json:"signature"`
	Timestamp string        `json:"timestamp"`
	Status    int           `json:"status"`
	Latency   time.Duration `json:"latency"`
	Response  string        `json:"response"`
}

// Test sends exactly one signed request and deliberately bypasses the durable event queue and retry loop.
func (d Dispatcher) Test(ctx context.Context, endpoint Endpoint, event Event) (TestResult, error) {
	if !endpoint.matches(event.Topic) {
		return TestResult{}, errors.New("endpoint does not subscribe to this topic")
	}
	if err := validateEndpoint(endpoint, d.AllowInternalAddresses); err != nil {
		return TestResult{}, err
	}
	if event.ID == "" || event.PayloadVersion < 1 {
		return TestResult{}, errors.New("invalid test event")
	}
	body, err := json.Marshal(event)
	if err != nil {
		return TestResult{}, err
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	sig := signatureAt(body, endpoint.Secret, timestamp)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(body))
	if err != nil {
		return TestResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "HydroGo-Webhook/1")
	req.Header.Set("Idempotency-Key", event.ID)
	req.Header.Set("X-Hydro-Event", event.Topic)
	req.Header.Set("X-Hydro-Signature", sig)
	req.Header.Set("X-Hydro-Signature-256", sig)
	req.Header.Set("X-Hydro-Timestamp", timestamp)
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	start := time.Now()
	response, err := safeClient(client, d.AllowInternalAddresses).Do(req)
	latency := time.Since(start)
	if err != nil {
		return TestResult{Body: string(body), Signature: sig, Timestamp: timestamp, Latency: latency}, err
	}
	defer response.Body.Close()
	preview, readErr := io.ReadAll(io.LimitReader(response.Body, 2049))
	if readErr != nil {
		return TestResult{Body: string(body), Signature: sig, Timestamp: timestamp, Status: response.StatusCode, Latency: latency}, readErr
	}
	if len(preview) > 2048 {
		preview = preview[:2048]
	}
	result := TestResult{Body: string(body), Signature: sig, Timestamp: timestamp, Status: response.StatusCode, Latency: latency, Response: string(preview)}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return result, fmt.Errorf("webhook returned status %d", response.StatusCode)
	}
	return result, nil
}

func (d Dispatcher) Dispatch(ctx context.Context, event Event) error {
	if strings.TrimSpace(event.ID) == "" || strings.TrimSpace(event.Topic) == "" || event.PayloadVersion < 1 {
		return errors.New("invalid webhook event")
	}
	body, err := json.Marshal(event)
	if err != nil {
		return err
	}
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	attempts := d.MaxAttempts
	if attempts < 1 || attempts > 10 {
		attempts = 3
	}
	backoff := d.Backoff
	if backoff <= 0 {
		backoff = 250 * time.Millisecond
	}
	if backoff > maxWebhookBackoff {
		backoff = maxWebhookBackoff
	}
	sleep := d.Sleep
	if sleep == nil {
		sleep = func(ctx context.Context, delay time.Duration) error {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		}
	}
	var failures []string
	for _, endpoint := range d.Endpoints {
		if !endpoint.matches(event.Topic) {
			continue
		}
		allowInternal := d.AllowInternalAddresses || endpoint.AllowInternal
		if err := validateEndpoint(endpoint, allowInternal); err != nil {
			return err
		}
		endpointClient := safeClient(client, allowInternal)
		var delivered bool
		var lastErr error
		for attempt := 1; attempt <= attempts; attempt++ {
			request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL, bytes.NewReader(body))
			if err != nil {
				return err
			}
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("User-Agent", "HydroGo-Webhook/1")
			request.Header.Set("Idempotency-Key", event.ID)
			request.Header.Set("X-Hydro-Event", event.Topic)
			timestamp := strconv.FormatInt(time.Now().Unix(), 10)
			sig := signatureAt(body, endpoint.Secret, timestamp)
			request.Header.Set("X-Hydro-Signature", sig)
			request.Header.Set("X-Hydro-Signature-256", sig)
			request.Header.Set("X-Hydro-Timestamp", timestamp)
			response, err := endpointClient.Do(request)
			if err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
				_ = response.Body.Close()
				if response.StatusCode >= 200 && response.StatusCode < 300 {
					delivered = true
					break
				}
				err = fmt.Errorf("unexpected status %s", response.Status)
			}
			lastErr = err
			if attempt < attempts {
				if sleepErr := sleep(ctx, backoff*time.Duration(1<<(attempt-1))); sleepErr != nil {
					return sleepErr
				}
			}
		}
		if !delivered {
			failures = append(failures, endpoint.ID+": "+lastErr.Error())
		}
	}
	if len(failures) > 0 {
		return fmt.Errorf("webhook delivery failed: %s", strings.Join(failures, "; "))
	}
	return nil
}

func (e Endpoint) matches(topic string) bool {
	_, ok := e.Topics[topic]
	return ok
}

func validateEndpoint(endpoint Endpoint, allowInternal bool) error {
	if strings.TrimSpace(endpoint.ID) == "" || strings.TrimSpace(endpoint.Secret) == "" {
		return ErrInvalidEndpoint
	}
	if err := validateURL(endpoint.URL, allowInternal); err != nil {
		return ErrInvalidEndpoint
	}
	return nil
}

func validateURL(raw string, allowInternal bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return ErrInvalidEndpoint
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return ErrInvalidEndpoint
	}
	if u.Port() == "" && strings.Contains(u.Host, ":") && !strings.HasPrefix(u.Host, "[") {
		return ErrInvalidEndpoint
	}
	if !allowInternal {
		if err := rejectInternalHost(u.Hostname()); err != nil {
			return ErrInvalidEndpoint
		}
	}
	return nil
}

// rejectInternalHost refuses a hostname given as a literal IP that is
// loopback, private, link-local (this covers the 169.254.169.254 cloud
// metadata address), or otherwise non-routable -- an operator-configured
// webhook endpoint must point at a genuine external system, never back into
// this host's own network. A hostname (as opposed to a literal IP) is
// deliberately not resolved here: a real DNS lookup on every Dispatch call
// and every redirect hop would add a network dependency and latency to a
// pure validation function, and still could not fully close a DNS-rebinding
// window (a safe answer now, a different one at actual dial time) without
// dial-time revalidation instead. Acceptable for a destination only an
// admin can configure today; revisit before this is ever reachable through
// a less trusted path.
func rejectInternalHost(hostname string) error {
	// "localhost" is a fixed, well-known loopback name (RFC 6761), cheap to
	// special-case without a general DNS lookup.
	if strings.EqualFold(hostname, "localhost") {
		return ErrInvalidEndpoint
	}
	ip := net.ParseIP(hostname)
	if ip == nil {
		return nil
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
		return ErrInvalidEndpoint
	}
	return nil
}

// safeClient preserves the caller's transport and redirect policy while
// preventing a valid public webhook URL from redirecting to an invalid target.
// Redirects are a second URL boundary and must receive the same validation as
// the configured endpoint. Socket-level dialer controls enforce that resolved
// IPs cannot bypass SSRF protections via DNS rebinding.
type safeClientKey struct {
	base          *http.Transport
	allowInternal bool
}

var (
	sharedExternalTransport = security.NewSSRFProtectedTransport(false)
	sharedInternalTransport = security.NewSSRFProtectedTransport(true)
	sharedClonedTransports  sync.Map
)

func safeClient(client *http.Client, allowInternal bool) *http.Client {
	copy := *client
	previous := copy.CheckRedirect
	copy.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if previous != nil {
			if err := previous(req, via); err != nil {
				return err
			}
		}
		return validateURL(req.URL.String(), allowInternal)
	}
	if copy.Transport == nil {
		if allowInternal {
			copy.Transport = sharedInternalTransport
		} else {
			copy.Transport = sharedExternalTransport
		}
	} else if t, ok := copy.Transport.(*http.Transport); ok {
		key := safeClientKey{base: t, allowInternal: allowInternal}
		if cached, ok := sharedClonedTransports.Load(key); ok {
			copy.Transport = cached.(*http.Transport)
		} else {
			cloned := t.Clone()
			dialer := security.NewSSRFDialer(allowInternal)
			cloned.DialContext = dialer.DialContext
			actual, _ := sharedClonedTransports.LoadOrStore(key, cloned)
			copy.Transport = actual.(*http.Transport)
		}
	}
	return &copy
}

func signature(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func signatureAt(body []byte, secret, timestamp string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = io.WriteString(mac, timestamp+".")
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

// VerifySignature checks whether headerSig matches the expected HMAC-SHA256 signature
// of body and timestamp using secret.
func VerifySignature(body []byte, secret, timestamp, headerSig string) bool {
	if secret == "" || headerSig == "" {
		return false
	}
	expected := signatureAt(body, secret, timestamp)
	return hmac.Equal([]byte(expected), []byte(headerSig))
}
