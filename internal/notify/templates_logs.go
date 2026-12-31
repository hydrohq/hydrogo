package notify

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// NotificationTemplate defines the Core contract for notification_templates
// records used to render channeled messages.
type NotificationTemplate struct {
	ID        string    `json:"id"`
	Key       string    `json:"key"`
	Channel   Channel   `json:"channel"`
	Locale    string    `json:"locale,omitempty"`
	Subject   string    `json:"subject"`
	Body      string    `json:"body"`
	Category  string    `json:"category,omitempty"`
	Active    bool      `json:"active"`
	TenantID  string    `json:"tenant_id,omitempty"`
	UpdatedAt time.Time `json:"updated_at,omitempty"`
}

// TemplateResolver resolves a NotificationTemplate by tenant, key, channel,
// and optional locale.
type TemplateResolver interface {
	ResolveTemplate(ctx context.Context, tenantID, key string, channel Channel, locale string) (NotificationTemplate, error)
}

// MemoryTemplateResolver is an in-memory TemplateResolver safe for concurrent
// use in tests and lightweight runtimes.
type MemoryTemplateResolver struct {
	mu        sync.RWMutex
	templates map[string]NotificationTemplate
}

// NewMemoryTemplateResolver creates an empty MemoryTemplateResolver.
func NewMemoryTemplateResolver() *MemoryTemplateResolver {
	return &MemoryTemplateResolver{
		templates: make(map[string]NotificationTemplate),
	}
}

func templateMapKey(tenantID, key string, channel Channel, locale string) string {
	return strings.TrimSpace(tenantID) + "|" +
		strings.TrimSpace(key) + "|" +
		strings.ToLower(strings.TrimSpace(string(channel))) + "|" +
		strings.ToLower(strings.TrimSpace(locale))
}

// Put registers or updates a template in the in-memory resolver.
func (r *MemoryTemplateResolver) Put(tmpl NotificationTemplate) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.templates == nil {
		r.templates = make(map[string]NotificationTemplate)
	}
	r.templates[templateMapKey(tmpl.TenantID, tmpl.Key, tmpl.Channel, tmpl.Locale)] = tmpl
}

func (r *MemoryTemplateResolver) ResolveTemplate(_ context.Context, tenantID, key string, channel Channel, locale string) (NotificationTemplate, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	candidates := []string{
		templateMapKey(tenantID, key, channel, locale),
		templateMapKey(tenantID, key, channel, ""),
		templateMapKey("", key, channel, locale),
		templateMapKey("", key, channel, ""),
	}
	for _, k := range candidates {
		if tmpl, ok := r.templates[k]; ok && tmpl.Active {
			return tmpl, nil
		}
	}
	return NotificationTemplate{}, fmt.Errorf("%w: key=%q channel=%q locale=%q", ErrTemplateNotFound, key, channel, locale)
}

// RenderTemplate substitutes {{var}} placeholders in tmpl.Subject and tmpl.Body.
func RenderTemplate(tmpl NotificationTemplate, vars map[string]any) (subject, body string) {
	if len(vars) == 0 {
		return tmpl.Subject, tmpl.Body
	}
	replacements := make([]string, 0, len(vars)*2)
	for k, v := range vars {
		replacements = append(replacements, "{{"+k+"}}", fmt.Sprint(v))
	}
	replacer := strings.NewReplacer(replacements...)
	return replacer.Replace(tmpl.Subject), replacer.Replace(tmpl.Body)
}

// DeliveryLog defines the Core audit contract for delivery_logs records.
type DeliveryLog struct {
	ID                string         `json:"id,omitempty"`
	OutboxID          string         `json:"outbox_id,omitempty"`
	TenantID          string         `json:"tenant_id,omitempty"`
	Channel           Channel        `json:"channel"`
	Provider          string         `json:"provider"`
	ProviderMessageID string         `json:"provider_message_id,omitempty"`
	Recipient         string         `json:"recipient"`
	TemplateKey       string         `json:"template_key,omitempty"`
	Status            DeliveryStatus `json:"status"`
	Error             string         `json:"error,omitempty"`
	ConsentReason     string         `json:"consent_reason,omitempty"`
	Attempt           int            `json:"attempt"`
	CreatedAt         time.Time      `json:"created_at"`
}

// DeliveryLogger records notification delivery outcomes for auditability.
type DeliveryLogger interface {
	RecordDelivery(ctx context.Context, entry DeliveryLog) error
}

// NoopDeliveryLogger discards delivery logs when no audit sink is configured.
type NoopDeliveryLogger struct{}

func (NoopDeliveryLogger) RecordDelivery(_ context.Context, _ DeliveryLog) error {
	return nil
}

// MemoryDeliveryLogger stores DeliveryLog entries in memory with mutex protection.
type MemoryDeliveryLogger struct {
	mu      sync.Mutex
	entries []DeliveryLog
}

const maxMemoryDeliveryLogs = 1000

func (l *MemoryDeliveryLogger) RecordDelivery(_ context.Context, entry DeliveryLog) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) >= maxMemoryDeliveryLogs {
		copy(l.entries, l.entries[len(l.entries)-maxMemoryDeliveryLogs+1:])
		l.entries = l.entries[:maxMemoryDeliveryLogs-1]
	}
	l.entries = append(l.entries, entry)
	return nil
}

// Entries returns a snapshot copy of all recorded DeliveryLog entries.
func (l *MemoryDeliveryLogger) Entries() []DeliveryLog {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]DeliveryLog, len(l.entries))
	copy(out, l.entries)
	return out
}
