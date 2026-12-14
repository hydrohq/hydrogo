package push

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/notify"
)

const PrivacyRedactedBody = "You have a new notification"

// PushChannel adapts the unified push_devices registry and Web/FCM/APNs senders
// to notify.NotificationProvider for notify.ChannelPush.
type PushChannel struct {
	Devices     DeviceRepository
	Web         Sender
	FCM         Sender
	APNS        Sender
	PrivacyMode bool
	Logger      *slog.Logger
}

func (c PushChannel) Name() string {
	return "push"
}

func (c PushChannel) Supports(ch notify.Channel) bool {
	return ch == notify.ChannelPush
}

func (c PushChannel) SendNotification(ctx context.Context, req notify.NotificationRequest) (notify.DeliveryResult, error) {
	now := time.Now().UTC()
	out := notify.DeliveryResult{
		Provider:    c.Name(),
		Channel:     notify.ChannelPush,
		Status:      notify.DeliveryStatusFailed,
		DeliveredAt: now,
	}
	if c.Devices == nil {
		out.Error = "push device repository is not configured"
		return out, errors.New(out.Error)
	}
	principalType, principalID := parsePushRecipient(req.Recipient, req.Metadata)
	if principalID == "" {
		out.Error = "push recipient principal id is required"
		return out, ErrInvalidSubscription
	}

	devices, err := c.Devices.ListDevices(ctx, principalType, principalID)
	if err != nil {
		out.Error = err.Error()
		return out, err
	}

	msg := c.buildMessage(req)
	if err := msg.Validate(); err != nil {
		out.Error = err.Error()
		return out, err
	}

	var delivered int
	var lastErr error
	for _, dev := range devices {
		if dev.DisabledAt != nil {
			continue
		}
		sender := c.senderFor(dev.Platform)
		if sender == nil {
			continue
		}
		sub := Subscription{
			ID:       dev.ID,
			UserID:   dev.PrincipalID,
			Platform: mapDevicePlatform(dev.Platform),
			Endpoint: dev.Token,
			Keys:     normalizeWebKeys(dev),
		}
		if sendErr := sender.Send(ctx, sub, msg); sendErr != nil {
			lastErr = sendErr
			if errors.Is(sendErr, ErrInvalidSubscription) {
				_ = c.Devices.DisableDevice(ctx, dev.ID)
			} else if c.Logger != nil {
				c.Logger.WarnContext(ctx, "push notification delivery failed", "device_id", dev.ID, "platform", dev.Platform, "error", sendErr)
			}
			continue
		}
		delivered++
	}

	if delivered == 0 {
		if lastErr == nil {
			lastErr = ErrDeviceNotFound
		}
		out.Error = lastErr.Error()
		return out, lastErr
	}
	out.Status = notify.DeliveryStatusSent
	out.ProviderMessageID = fmt.Sprintf("push:%d", delivered)
	return out, nil
}

func (c PushChannel) buildMessage(req notify.NotificationRequest) Message {
	title := strings.TrimSpace(req.Subject)
	if title == "" {
		title = "Notification"
	}
	body := strings.TrimSpace(req.Body)
	var targetURL string
	if req.Metadata != nil {
		targetURL = strings.TrimSpace(req.Metadata["url"])
	}
	if c.PrivacyMode {
		body = PrivacyRedactedBody
		targetURL = ""
	}
	if body == "" {
		body = title
	}
	return Message{
		Title: title,
		Body:  body,
		URL:   targetURL,
	}
}

func (c PushChannel) senderFor(p DevicePlatform) Sender {
	switch p {
	case DevicePlatformFCM:
		return c.FCM
	case DevicePlatformAPNs:
		return c.APNS
	case DevicePlatformWebPush:
		return c.Web
	default:
		return nil
	}
}

func parsePushRecipient(recipient string, meta map[string]string) (string, string) {
	ptype := PrincipalStaff
	if meta != nil {
		if v := strings.ToLower(strings.TrimSpace(meta["principal_type"])); v == PrincipalMember || v == PrincipalStaff {
			ptype = v
		}
	}
	raw := strings.TrimSpace(recipient)
	if strings.HasPrefix(raw, PrincipalMember+":") {
		return PrincipalMember, strings.TrimSpace(strings.TrimPrefix(raw, PrincipalMember+":"))
	}
	if strings.HasPrefix(raw, PrincipalStaff+":") {
		return PrincipalStaff, strings.TrimSpace(strings.TrimPrefix(raw, PrincipalStaff+":"))
	}
	return ptype, raw
}

func mapDevicePlatform(p DevicePlatform) Platform {
	if p == DevicePlatformWebPush {
		return PlatformWeb
	}
	return PlatformMobile
}

func normalizeWebKeys(dev Device) json.RawMessage {
	if dev.Platform != DevicePlatformWebPush || len(dev.Keys) == 0 {
		return dev.Keys
	}
	// If web push keys already match WebPushSender {endpoint, keys:{auth,p256dh}}, keep them;
	// otherwise wrap auth/p256dh + endpoint into WebPushSender shape.
	var parsed map[string]any
	if json.Unmarshal(dev.Keys, &parsed) != nil {
		return dev.Keys
	}
	if _, hasEndpoint := parsed["endpoint"]; hasEndpoint {
		return dev.Keys
	}
	keysObj, ok := parsed["keys"].(map[string]any)
	if !ok {
		keysObj = parsed
	}
	wrapped, err := json.Marshal(map[string]any{
		"endpoint": dev.Token,
		"keys":     keysObj,
	})
	if err != nil {
		return dev.Keys
	}
	return wrapped
}
