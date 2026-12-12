package notify

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// Channel identifies a vendor-neutral notification delivery channel.
type Channel string

const (
	ChannelEmail     Channel = "email"
	ChannelSMS       Channel = "sms"
	ChannelWhatsApp  Channel = "whatsapp"
	ChannelPush      Channel = "push"
	ChannelInApp     Channel = "in_app"
	ChannelWebhook   Channel = "webhook"
	ChannelBroadcast Channel = "broadcast"
)

var validChannels = []Channel{
	ChannelEmail,
	ChannelSMS,
	ChannelWhatsApp,
	ChannelPush,
	ChannelInApp,
	ChannelWebhook,
	ChannelBroadcast,
}

// SupportedChannels returns a copy of all built-in Core notification channels.
func SupportedChannels() []Channel {
	return slices.Clone(validChannels)
}

// IsValidChannel reports whether ch is one of the supported Core channels.
func IsValidChannel(ch Channel) bool {
	return slices.Contains(validChannels, Channel(strings.ToLower(strings.TrimSpace(string(ch)))))
}

// ParseChannel normalizes and validates a channel name.
func ParseChannel(raw string) (Channel, error) {
	ch := Channel(strings.ToLower(strings.TrimSpace(raw)))
	if ch == "" || !slices.Contains(validChannels, ch) {
		return "", fmt.Errorf("%w: %q", ErrInvalidChannel, raw)
	}
	return ch, nil
}

var (
	// ErrInvalidChannel indicates an empty or unrecognized notification channel.
	ErrInvalidChannel = errors.New("notify: invalid channel")
	// ErrUnsupportedChannel indicates no provider is registered for the requested channel.
	ErrUnsupportedChannel = errors.New("notify: unsupported channel")
	// ErrProviderNotConfigured indicates no NotificationProvider is configured.
	ErrProviderNotConfigured = errors.New("notify: notification provider is not configured")
	// ErrConsentCheckerRequired indicates fail-closed dispatch without a ConsentChecker.
	ErrConsentCheckerRequired = errors.New("notify: consent checker is required")
	// ErrConsentDenied indicates the recipient has not granted consent for the channel/category.
	ErrConsentDenied = errors.New("notify: consent denied")
	// ErrConsentCheckFailed indicates consent verification failed (fail-closed).
	ErrConsentCheckFailed = errors.New("notify: consent check failed")
	// ErrTemplateNotFound indicates the requested notification template could not be resolved.
	ErrTemplateNotFound = errors.New("notify: template not found")
)

// NotificationRequest describes a single channeled or templated notification
// to be dispatched through a NotificationProvider.
type NotificationRequest struct {
	ID           string            `json:"id,omitempty"`
	TenantID     string            `json:"tenant_id,omitempty"`
	Channel      Channel           `json:"channel"`
	Recipient    string            `json:"recipient"`
	Subject      string            `json:"subject,omitempty"`
	Body         string            `json:"body,omitempty"`
	TemplateKey  string            `json:"template_key,omitempty"`
	TemplateVars map[string]any    `json:"template_vars,omitempty"`
	Locale       string            `json:"locale,omitempty"`
	Category     string            `json:"category,omitempty"`
	Metadata     map[string]string `json:"metadata,omitempty"`
}

// DeliveryStatus records the outcome of a notification dispatch attempt.
type DeliveryStatus string

const (
	DeliveryStatusSent           DeliveryStatus = "sent"
	DeliveryStatusFailed         DeliveryStatus = "failed"
	DeliveryStatusBlockedConsent DeliveryStatus = "blocked_consent"
	DeliveryStatusDeadLetter     DeliveryStatus = "dead_letter"
	DeliveryStatusNoop           DeliveryStatus = "noop"
)

// DeliveryResult describes the provider response for a dispatched notification.
type DeliveryResult struct {
	Provider          string         `json:"provider"`
	ProviderMessageID string         `json:"provider_message_id,omitempty"`
	Channel           Channel        `json:"channel"`
	Status            DeliveryStatus `json:"status"`
	DeliveredAt       time.Time      `json:"delivered_at"`
	Error             string         `json:"error,omitempty"`
}

// NotificationProvider is the vendor-neutral Core contract for delivering
// notifications across channels without embedding third-party messaging SDKs.
type NotificationProvider interface {
	Name() string
	Supports(channel Channel) bool
	SendNotification(ctx context.Context, req NotificationRequest) (DeliveryResult, error)
}

// NoopNotificationProvider is a default no-op provider that accepts valid
// channels and records a DeliveryStatusNoop outcome without external I/O.
// If Channels is empty, it supports all Core channels.
type NoopNotificationProvider struct {
	ProviderName string
	Channels     []Channel
}

func (p NoopNotificationProvider) Name() string {
	if strings.TrimSpace(p.ProviderName) != "" {
		return p.ProviderName
	}
	return "noop"
}

func (p NoopNotificationProvider) Supports(channel Channel) bool {
	if !IsValidChannel(channel) {
		return false
	}
	if len(p.Channels) == 0 {
		return true
	}
	normalized := Channel(strings.ToLower(strings.TrimSpace(string(channel))))
	return slices.Contains(p.Channels, normalized)
}

func (p NoopNotificationProvider) SendNotification(_ context.Context, req NotificationRequest) (DeliveryResult, error) {
	ch, err := ParseChannel(string(req.Channel))
	if err != nil {
		return DeliveryResult{
			Provider: p.Name(),
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	if !p.Supports(ch) {
		err := fmt.Errorf("%w: %s", ErrUnsupportedChannel, ch)
		return DeliveryResult{
			Provider: p.Name(),
			Channel:  ch,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	return DeliveryResult{
		Provider:    p.Name(),
		Channel:     ch,
		Status:      DeliveryStatusNoop,
		DeliveredAt: time.Now().UTC(),
	}, nil
}

// ProviderRouter routes NotificationRequests by channel to registered
// NotificationProviders. It is safe for concurrent use.
type ProviderRouter struct {
	mu        sync.RWMutex
	providers map[Channel]NotificationProvider
}

// NewProviderRouter creates an empty ProviderRouter.
func NewProviderRouter() *ProviderRouter {
	return &ProviderRouter{
		providers: make(map[Channel]NotificationProvider),
	}
}

// Register binds a NotificationProvider to one or more channels.
func (r *ProviderRouter) Register(provider NotificationProvider, channels ...Channel) error {
	if provider == nil {
		return ErrProviderNotConfigured
	}
	if len(channels) == 0 {
		return errors.New("notify: at least one channel is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.providers == nil {
		r.providers = make(map[Channel]NotificationProvider)
	}
	for _, raw := range channels {
		ch, err := ParseChannel(string(raw))
		if err != nil {
			return err
		}
		if !provider.Supports(ch) {
			return fmt.Errorf("%w: provider %q does not support %s", ErrUnsupportedChannel, provider.Name(), ch)
		}
		r.providers[ch] = provider
	}
	return nil
}

func (r *ProviderRouter) Name() string {
	return "router"
}

func (r *ProviderRouter) Supports(channel Channel) bool {
	ch, err := ParseChannel(string(channel))
	if err != nil {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.providers[ch]
	return ok
}

func (r *ProviderRouter) SendNotification(ctx context.Context, req NotificationRequest) (DeliveryResult, error) {
	ch, err := ParseChannel(string(req.Channel))
	if err != nil {
		return DeliveryResult{
			Provider: r.Name(),
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	req.Channel = ch

	r.mu.RLock()
	provider := r.providers[ch]
	r.mu.RUnlock()
	if provider == nil {
		err := fmt.Errorf("%w: %s", ErrUnsupportedChannel, ch)
		return DeliveryResult{
			Provider: r.Name(),
			Channel:  ch,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	return provider.SendNotification(ctx, req)
}

// SenderProvider adapts a legacy plain-text Sender into a NotificationProvider
// that accepts one or more operator-configured channel names (for example the
// chat alert channels "telegram", "slack" or "discord"), which are not part of
// the built-in Core channel set. An empty Channels slice accepts any channel.
type SenderProvider struct {
	ProviderName string
	Channels     []Channel
	Sender       Sender
}

func (p SenderProvider) Name() string {
	if strings.TrimSpace(p.ProviderName) != "" {
		return p.ProviderName
	}
	return "sender"
}

func (p SenderProvider) Supports(channel Channel) bool {
	name := normalizeChannelName(channel)
	if name == "" {
		return false
	}
	if len(p.Channels) == 0 {
		return true
	}
	for _, supported := range p.Channels {
		if normalizeChannelName(supported) == name {
			return true
		}
	}
	return false
}

func (p SenderProvider) SendNotification(ctx context.Context, req NotificationRequest) (DeliveryResult, error) {
	if p.Sender == nil {
		return DeliveryResult{
			Provider: p.Name(),
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    ErrProviderNotConfigured.Error(),
		}, ErrProviderNotConfigured
	}
	if !p.Supports(req.Channel) {
		err := fmt.Errorf("%w: %s", ErrUnsupportedChannel, req.Channel)
		return DeliveryResult{
			Provider: p.Name(),
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	if err := p.Sender.Send(ctx, Message{Title: req.Subject, Body: req.Body}); err != nil {
		return DeliveryResult{
			Provider: p.Name(),
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	return DeliveryResult{
		Provider:    p.Name(),
		Channel:     req.Channel,
		Status:      DeliveryStatusSent,
		DeliveredAt: time.Now().UTC(),
	}, nil
}

func normalizeChannelName(channel Channel) string {
	return strings.ToLower(strings.TrimSpace(string(channel)))
}

// senderProvider adapts a legacy plain-text Sender into a NotificationProvider
// for a single channel.
type senderProvider struct {
	name    string
	channel Channel
	sender  Sender
}

// WrapSender adapts an existing Sender into a NotificationProvider for channel.
func WrapSender(name string, channel Channel, sender Sender) NotificationProvider {
	if strings.TrimSpace(name) == "" {
		name = "sender"
	}
	return senderProvider{
		name:    name,
		channel: channel,
		sender:  sender,
	}
}

func (s senderProvider) Name() string {
	return s.name
}

func (s senderProvider) Supports(channel Channel) bool {
	return strings.EqualFold(strings.TrimSpace(string(channel)), strings.TrimSpace(string(s.channel)))
}

func (s senderProvider) SendNotification(ctx context.Context, req NotificationRequest) (DeliveryResult, error) {
	if s.sender == nil {
		return DeliveryResult{
			Provider: s.name,
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    ErrProviderNotConfigured.Error(),
		}, ErrProviderNotConfigured
	}
	if !s.Supports(req.Channel) {
		err := fmt.Errorf("%w: %s", ErrUnsupportedChannel, req.Channel)
		return DeliveryResult{
			Provider: s.name,
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	msg := Message{Title: req.Subject, Body: req.Body}
	if err := s.sender.Send(ctx, msg); err != nil {
		return DeliveryResult{
			Provider: s.name,
			Channel:  req.Channel,
			Status:   DeliveryStatusFailed,
			Error:    err.Error(),
		}, err
	}
	return DeliveryResult{
		Provider:    s.name,
		Channel:     req.Channel,
		Status:      DeliveryStatusSent,
		DeliveredAt: time.Now().UTC(),
	}, nil
}
