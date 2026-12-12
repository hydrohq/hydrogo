package notify

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// ConsentCheckRequest carries the context needed to verify recipient opt-in
// before a notification is dispatched.
type ConsentCheckRequest struct {
	TenantID  string            `json:"tenant_id,omitempty"`
	Recipient string            `json:"recipient"`
	Channel   Channel           `json:"channel"`
	Category  string            `json:"category,omitempty"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// ConsentChecker verifies whether a recipient may be contacted on a channel.
// Callers must treat errors and allowed==false as fail-closed (never send).
type ConsentChecker interface {
	CheckConsent(ctx context.Context, req ConsentCheckRequest) (allowed bool, reason string, err error)
}

// ConsentCheckFunc adapts a function into a ConsentChecker.
type ConsentCheckFunc func(ctx context.Context, req ConsentCheckRequest) (bool, string, error)

func (f ConsentCheckFunc) CheckConsent(ctx context.Context, req ConsentCheckRequest) (bool, string, error) {
	return f(ctx, req)
}

// AllowAllConsentChecker is an explicit opt-in default that permits all
// notifications when no external consent store is wired.
type AllowAllConsentChecker struct{}

func (AllowAllConsentChecker) CheckConsent(_ context.Context, _ ConsentCheckRequest) (bool, string, error) {
	return true, "allow_all", nil
}

// DenyAllConsentChecker is a strict fail-closed default that blocks all
// notifications unless a specific checker is configured.
type DenyAllConsentChecker struct{}

func (DenyAllConsentChecker) CheckConsent(_ context.Context, _ ConsentCheckRequest) (bool, string, error) {
	return false, "deny_all", nil
}

// Dispatcher coordinates template resolution, fail-closed consent checking,
// provider delivery, and delivery log auditing.
type Dispatcher struct {
	Provider       NotificationProvider
	ConsentChecker ConsentChecker
	Templates      TemplateResolver
	DeliveryLogs   DeliveryLogger
}

// Dispatch validates the request, optionally resolves and renders a template,
// enforces fail-closed ConsentChecker verification before invoking Provider,
// and records a DeliveryLog entry when DeliveryLogs is configured.
func (d Dispatcher) Dispatch(ctx context.Context, req NotificationRequest) (DeliveryResult, error) {
	return d.dispatchWithAttempt(ctx, req, 1)
}

func (d Dispatcher) dispatchWithAttempt(ctx context.Context, req NotificationRequest, attempt int) (DeliveryResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if attempt <= 0 {
		attempt = 1
	}

	ch, err := ParseChannel(string(req.Channel))
	if err != nil {
		// Operator-configured providers may use their own channel names (for
		// example a chat alert channel). Accept one only when the configured
		// provider explicitly claims it; otherwise fail as invalid.
		custom := Channel(normalizeChannelName(req.Channel))
		if custom == "" || d.Provider == nil || !d.Provider.Supports(custom) {
			res := DeliveryResult{
				Channel: req.Channel,
				Status:  DeliveryStatusFailed,
				Error:   err.Error(),
			}
			d.recordLog(ctx, req, res, "", attempt)
			return res, err
		}
		ch = custom
	}
	req.Channel = ch

	if req.TemplateKey != "" {
		if d.Templates == nil {
			err := fmt.Errorf("%w: %s (no template resolver configured)", ErrTemplateNotFound, req.TemplateKey)
			res := DeliveryResult{Channel: ch, Status: DeliveryStatusFailed, Error: err.Error()}
			d.recordLog(ctx, req, res, "", attempt)
			return res, err
		}
		tmpl, err := d.Templates.ResolveTemplate(ctx, req.TenantID, req.TemplateKey, ch, req.Locale)
		if err != nil {
			res := DeliveryResult{Channel: ch, Status: DeliveryStatusFailed, Error: err.Error()}
			d.recordLog(ctx, req, res, "", attempt)
			return res, err
		}
		subj, body := RenderTemplate(tmpl, req.TemplateVars)
		if strings.TrimSpace(req.Subject) == "" {
			req.Subject = subj
		}
		if strings.TrimSpace(req.Body) == "" {
			req.Body = body
		}
		if strings.TrimSpace(req.Category) == "" {
			req.Category = tmpl.Category
		}
	}

	// Fail-closed consent verification BEFORE calling any provider.
	if d.ConsentChecker == nil {
		res := DeliveryResult{
			Channel: ch,
			Status:  DeliveryStatusBlockedConsent,
			Error:   ErrConsentCheckerRequired.Error(),
		}
		d.recordLog(ctx, req, res, "consent_checker_missing", attempt)
		return res, ErrConsentCheckerRequired
	}

	allowed, reason, consentErr := d.ConsentChecker.CheckConsent(ctx, ConsentCheckRequest{
		TenantID:  req.TenantID,
		Recipient: req.Recipient,
		Channel:   ch,
		Category:  req.Category,
		Metadata:  req.Metadata,
	})
	if consentErr != nil {
		wrapped := fmt.Errorf("%w: %v", ErrConsentCheckFailed, consentErr)
		res := DeliveryResult{
			Channel: ch,
			Status:  DeliveryStatusBlockedConsent,
			Error:   wrapped.Error(),
		}
		d.recordLog(ctx, req, res, reason, attempt)
		return res, wrapped
	}
	if !allowed {
		msg := strings.TrimSpace(reason)
		if msg == "" {
			msg = "recipient opted out"
		}
		wrapped := fmt.Errorf("%w: %s", ErrConsentDenied, msg)
		res := DeliveryResult{
			Channel: ch,
			Status:  DeliveryStatusBlockedConsent,
			Error:   wrapped.Error(),
		}
		d.recordLog(ctx, req, res, msg, attempt)
		return res, wrapped
	}

	if d.Provider == nil {
		res := DeliveryResult{
			Channel: ch,
			Status:  DeliveryStatusFailed,
			Error:   ErrProviderNotConfigured.Error(),
		}
		d.recordLog(ctx, req, res, reason, attempt)
		return res, ErrProviderNotConfigured
	}

	// Providers that support idempotent delivery (or can log it) receive the
	// outbox id, so a retry after a failed "mark sent" write cannot double-send.
	if req.ID != "" {
		if req.Metadata == nil {
			req.Metadata = make(map[string]string, 1)
		}
		if _, ok := req.Metadata["idempotency_key"]; !ok {
			req.Metadata["idempotency_key"] = req.ID
		}
	}

	res, sendErr := d.Provider.SendNotification(ctx, req)
	if res.Channel == "" {
		res.Channel = ch
	}
	if res.Provider == "" {
		res.Provider = d.Provider.Name()
	}
	if sendErr != nil {
		res.Status = DeliveryStatusFailed
		if res.Error == "" {
			res.Error = sendErr.Error()
		}
		d.recordLog(ctx, req, res, reason, attempt)
		return res, sendErr
	}
	if res.Status == "" {
		res.Status = DeliveryStatusSent
	}
	if res.DeliveredAt.IsZero() {
		res.DeliveredAt = time.Now().UTC()
	}
	d.recordLog(ctx, req, res, reason, attempt)
	return res, nil
}

func (d Dispatcher) recordLog(ctx context.Context, req NotificationRequest, res DeliveryResult, consentReason string, attempt int) {
	if d.DeliveryLogs == nil {
		return
	}
	_ = d.DeliveryLogs.RecordDelivery(ctx, DeliveryLog{
		OutboxID:          req.ID,
		TenantID:          req.TenantID,
		Channel:           res.Channel,
		Provider:          res.Provider,
		ProviderMessageID: res.ProviderMessageID,
		Recipient:         req.Recipient,
		TemplateKey:       req.TemplateKey,
		Status:            res.Status,
		Error:             res.Error,
		ConsentReason:     consentReason,
		Attempt:           attempt,
		CreatedAt:         time.Now().UTC(),
	})
}
