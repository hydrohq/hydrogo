package push

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"context"
)

type APNSConfig struct {
	KeyID         string
	TeamID        string
	BundleID      string
	PrivateKeyPEM []byte
	Sandbox       bool
	Endpoint      string
}

// APNSSender delivers notifications to Apple Push Notification service over HTTP/2
// using ES256 provider authentication tokens (.p8 ECDSA key).
type APNSSender struct {
	keyID    string
	teamID   string
	bundleID string
	key      *ecdsa.PrivateKey
	endpoint string
	client   *http.Client
	mu       sync.Mutex
	jwt      string
	jwtAt    time.Time
}

func NewAPNSSender(cfg APNSConfig, client *http.Client) (*APNSSender, error) {
	keyID := strings.TrimSpace(cfg.KeyID)
	teamID := strings.TrimSpace(cfg.TeamID)
	bundleID := strings.TrimSpace(cfg.BundleID)
	if keyID == "" || teamID == "" || bundleID == "" || len(cfg.PrivateKeyPEM) == 0 {
		return nil, errors.New("APNs key_id, team_id, bundle_id, and private key are required")
	}
	block, _ := pem.Decode(cfg.PrivateKeyPEM)
	if block == nil {
		return nil, errors.New("invalid APNs private key PEM")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		parsed, err = x509.ParseECPrivateKey(block.Bytes)
		if err != nil {
			return nil, errors.New("invalid APNs ECDSA private key")
		}
	}
	ecKey, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("APNs private key must be ECDSA")
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		if cfg.Sandbox {
			endpoint = "https://api.sandbox.push.apple.com"
		} else {
			endpoint = "https://api.push.apple.com"
		}
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &APNSSender{
		keyID:    keyID,
		teamID:   teamID,
		bundleID: bundleID,
		key:      ecKey,
		endpoint: strings.TrimRight(endpoint, "/"),
		client:   client,
	}, nil
}

func (s *APNSSender) providerToken(now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jwt != "" && now.Sub(s.jwtAt) < 45*time.Minute {
		return s.jwt, nil
	}
	encode := func(v any) string {
		raw, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(raw)
	}
	header := encode(map[string]string{"alg": "ES256", "kid": s.keyID})
	claims := encode(map[string]any{"iss": s.teamID, "iat": now.UTC().Unix()})
	unsigned := header + "." + claims
	digest := sha256.Sum256([]byte(unsigned))
	r, sigS, err := ecdsa.Sign(rand.Reader, s.key, digest[:])
	if err != nil {
		return "", err
	}
	_ = crypto.SHA256
	rawSig := make([]byte, 64)
	r.FillBytes(rawSig[:32])
	sigS.FillBytes(rawSig[32:])
	s.jwt = unsigned + "." + base64.RawURLEncoding.EncodeToString(rawSig)
	s.jwtAt = now
	return s.jwt, nil
}

func (s *APNSSender) Send(ctx context.Context, sub Subscription, message Message) error {
	tok, err := s.providerToken(time.Now().UTC())
	if err != nil {
		return err
	}
	payload := map[string]any{
		"aps": map[string]any{
			"alert": map[string]string{
				"title": message.Title,
				"body":  message.Body,
			},
			"sound": "default",
		},
	}
	if message.URL != "" {
		payload["url"] = message.URL
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	target := s.endpoint + "/3/device/" + url.PathEscape(strings.TrimSpace(sub.Endpoint))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, strings.NewReader(string(bodyBytes))) // #nosec G704 -- operator-configured APNs endpoint
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "bearer "+tok)
	req.Header.Set("apns-topic", s.bundleID)
	req.Header.Set("apns-push-type", "alert")
	req.Header.Set("Content-Type", "application/json")

	resp, err := s.client.Do(req) // #nosec G704 -- operator-configured APNs endpoint
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusGone {
		return ErrInvalidSubscription
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	var errResp struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&errResp)
	if resp.StatusCode == http.StatusBadRequest && (errResp.Reason == "BadDeviceToken" || errResp.Reason == "Unregistered" || errResp.Reason == "DeviceTokenNotForTopic") {
		return ErrInvalidSubscription
	}
	return fmt.Errorf("APNs rejected notification (%d %s)", resp.StatusCode, errResp.Reason)
}
