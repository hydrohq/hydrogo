package push

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type DevicePlatform string

const (
	DevicePlatformFCM     DevicePlatform = "fcm"
	DevicePlatformAPNs    DevicePlatform = "apns"
	DevicePlatformWebPush DevicePlatform = "webpush"

	PrincipalStaff  = "staff"
	PrincipalMember = "member"
)

var (
	ErrInvalidDevice  = errors.New("invalid push device registration")
	ErrDeviceNotFound = errors.New("push device not found")
)

var apnsDeviceTokenPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{16,512}$`)

type Device struct {
	ID            string          `json:"id"`
	TenantID      string          `json:"tenant_id,omitempty"`
	PrincipalType string          `json:"principal_type"`
	PrincipalID   string          `json:"principal_id"`
	Platform      DevicePlatform  `json:"platform"`
	Token         string          `json:"token,omitempty"`
	DeviceName    string          `json:"device_name,omitempty"`
	Keys          json.RawMessage `json:"keys,omitempty"`
	LastSeenAt    time.Time       `json:"last_seen_at"`
	DisabledAt    *time.Time      `json:"disabled_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

func (d *Device) NormalizeAndValidate() error {
	d.PrincipalType = strings.ToLower(strings.TrimSpace(d.PrincipalType))
	if d.PrincipalType == "" {
		d.PrincipalType = PrincipalStaff
	}
	if d.PrincipalType != PrincipalStaff && d.PrincipalType != PrincipalMember {
		return ErrInvalidDevice
	}
	d.PrincipalID = strings.TrimSpace(d.PrincipalID)
	if d.PrincipalID == "" || len(d.PrincipalID) > 128 {
		return ErrInvalidDevice
	}
	d.Platform = DevicePlatform(strings.ToLower(strings.TrimSpace(string(d.Platform))))
	d.Token = strings.TrimSpace(d.Token)
	d.DeviceName = strings.TrimSpace(d.DeviceName)
	if len(d.DeviceName) > 255 {
		return ErrInvalidDevice
	}

	switch d.Platform {
	case DevicePlatformFCM:
		if len(d.Token) < 16 || len(d.Token) > 512 || strings.ContainsAny(d.Token, " \t\r\n") {
			return ErrInvalidDevice
		}
		if len(d.Keys) == 0 {
			d.Keys = json.RawMessage(`{}`)
		}
	case DevicePlatformAPNs:
		if len(d.Token) < 16 || len(d.Token) > 512 || !apnsDeviceTokenPattern.MatchString(d.Token) {
			return ErrInvalidDevice
		}
		if len(d.Keys) == 0 {
			d.Keys = json.RawMessage(`{}`)
		}
	case DevicePlatformWebPush:
		if len(d.Token) < 12 || len(d.Token) > 512 {
			return ErrInvalidDevice
		}
		u, err := url.Parse(d.Token)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || !safePushEndpointHost(u.Hostname()) {
			return ErrInvalidDevice
		}
		var web struct {
			Keys struct {
				Auth   string `json:"auth"`
				P256dh string `json:"p256dh"`
			} `json:"keys"`
			Auth   string `json:"auth"`
			P256dh string `json:"p256dh"`
		}
		if len(d.Keys) == 0 || json.Unmarshal(d.Keys, &web) != nil {
			return ErrInvalidDevice
		}
		authSecret := web.Keys.Auth
		if authSecret == "" {
			authSecret = web.Auth
		}
		p256 := web.Keys.P256dh
		if p256 == "" {
			p256 = web.P256dh
		}
		if len(authSecret) < 8 || len(p256) < 20 {
			return ErrInvalidDevice
		}
	default:
		return ErrInvalidDevice
	}
	return nil
}

type DeviceRepository interface {
	UpsertDevice(ctx context.Context, d Device) (Device, error)
	ListDevices(ctx context.Context, principalType, principalID string) ([]Device, error)
	DeleteDevice(ctx context.Context, principalType, principalID, id string) error
	DisableDevice(ctx context.Context, id string) error
}

func newDeviceID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("pdev_%d", time.Now().UnixNano())
	}
	return "pdev_" + hex.EncodeToString(b)
}
