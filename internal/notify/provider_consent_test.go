package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

type spyProvider struct {
	name      string
	channels  map[notify.Channel]bool
	calls     atomic.Int32
	mu        sync.Mutex
	requests  []notify.NotificationRequest
	sendErr   error
	messageID string
}

func newSpyProvider(name string, channels ...notify.Channel) *spyProvider {
	chMap := make(map[notify.Channel]bool, len(channels))
	for _, ch := range channels {
		chMap[ch] = true
	}
	return &spyProvider{
		name:     name,
		channels: chMap,
	}
}

func (p *spyProvider) Name() string { return p.name }

func (p *spyProvider) Supports(ch notify.Channel) bool {
	return p.channels[ch]
}

func (p *spyProvider) SendNotification(_ context.Context, req notify.NotificationRequest) (notify.DeliveryResult, error) {
	p.calls.Add(1)
	p.mu.Lock()
	p.requests = append(p.requests, req)
	p.mu.Unlock()

	if p.sendErr != nil {
		return notify.DeliveryResult{
			Provider: p.name,
			Channel:  req.Channel,
			Status:   notify.DeliveryStatusFailed,
			Error:    p.sendErr.Error(),
		}, p.sendErr
	}
	msgID := p.messageID
	if msgID == "" {
		msgID = "msg_123"
	}
	return notify.DeliveryResult{
		Provider:          p.name,
		ProviderMessageID: msgID,
		Channel:           req.Channel,
		Status:            notify.DeliveryStatusSent,
		DeliveredAt:       time.Now().UTC(),
	}, nil
}

func (p *spyProvider) lastRequest() (notify.NotificationRequest, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.requests) == 0 {
		return notify.NotificationRequest{}, false
	}
	return p.requests[len(p.requests)-1], true
}

func TestProviderRouterChannelDispatchAndRaceSafety(t *testing.T) {
	ctx := context.Background()
	router := notify.NewProviderRouter()

	emailProv := newSpyProvider("smtp", notify.ChannelEmail)
	msgProv := newSpyProvider("messaging", notify.ChannelSMS, notify.ChannelWhatsApp, notify.ChannelPush, notify.ChannelInApp, notify.ChannelWebhook, notify.ChannelBroadcast)

	if err := router.Register(emailProv, notify.ChannelEmail); err != nil {
		t.Fatalf("register email provider: %v", err)
	}
	if err := router.Register(msgProv, notify.ChannelSMS, notify.ChannelWhatsApp, notify.ChannelPush, notify.ChannelInApp, notify.ChannelWebhook, notify.ChannelBroadcast); err != nil {
		t.Fatalf("register messaging provider: %v", err)
	}

	// Verify all supported channels dispatch cleanly in parallel under -race.
	channels := notify.SupportedChannels()
	var wg sync.WaitGroup
	for _, ch := range channels {
		ch := ch
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := router.SendNotification(ctx, notify.NotificationRequest{
				Channel:   ch,
				Recipient: "user@example.com",
				Subject:   "Hello",
				Body:      "World",
			})
			if err != nil {
				t.Errorf("channel %s dispatch error: %v", ch, err)
				return
			}
			if res.Status != notify.DeliveryStatusSent {
				t.Errorf("channel %s expected sent status, got %q", ch, res.Status)
			}
		}()
	}
	wg.Wait()

	if emailProv.calls.Load() != 1 {
		t.Fatalf("expected 1 email call, got %d", emailProv.calls.Load())
	}
	if msgProv.calls.Load() != 6 {
		t.Fatalf("expected 6 messaging calls, got %d", msgProv.calls.Load())
	}

	// Unknown / invalid channel.
	if _, err := router.SendNotification(ctx, notify.NotificationRequest{
		Channel:   notify.Channel("carrier_pigeon"),
		Recipient: "user@example.com",
	}); !errors.Is(err, notify.ErrInvalidChannel) {
		t.Fatalf("expected ErrInvalidChannel, got %v", err)
	}

	// Unregistered valid channel.
	emptyRouter := notify.NewProviderRouter()
	if _, err := emptyRouter.SendNotification(ctx, notify.NotificationRequest{
		Channel:   notify.ChannelSMS,
		Recipient: "+15550001",
	}); !errors.Is(err, notify.ErrUnsupportedChannel) {
		t.Fatalf("expected ErrUnsupportedChannel, got %v", err)
	}

	// Provider error propagation.
	failingProv := newSpyProvider("failing", notify.ChannelEmail)
	failingProv.sendErr = errors.New("upstream 503")
	failRouter := notify.NewProviderRouter()
	_ = failRouter.Register(failingProv, notify.ChannelEmail)
	res, err := failRouter.SendNotification(ctx, notify.NotificationRequest{
		Channel:   notify.ChannelEmail,
		Recipient: "user@example.com",
	})
	if err == nil || !strings.Contains(err.Error(), "upstream 503") {
		t.Fatalf("expected upstream 503 error, got %v", err)
	}
	if res.Status != notify.DeliveryStatusFailed {
		t.Fatalf("expected failed status, got %q", res.Status)
	}
}

func TestConsentCheckerFailClosedBehavior(t *testing.T) {
	ctx := context.Background()

	t.Run("nil ConsentChecker fails closed before provider is called", func(t *testing.T) {
		prov := newSpyProvider("email", notify.ChannelEmail)
		logs := &notify.MemoryDeliveryLogger{}
		d := notify.Dispatcher{
			Provider:       prov,
			ConsentChecker: nil,
			DeliveryLogs:   logs,
		}
		res, err := d.Dispatch(ctx, notify.NotificationRequest{
			Channel:   notify.ChannelEmail,
			Recipient: "a@example.com",
		})
		if !errors.Is(err, notify.ErrConsentCheckerRequired) {
			t.Fatalf("expected ErrConsentCheckerRequired, got %v", err)
		}
		if prov.calls.Load() != 0 {
			t.Fatalf("provider must not be called when ConsentChecker is nil, got %d calls", prov.calls.Load())
		}
		if res.Status != notify.DeliveryStatusBlockedConsent {
			t.Fatalf("expected blocked_consent status, got %q", res.Status)
		}
		entries := logs.Entries()
		if len(entries) != 1 || entries[0].Status != notify.DeliveryStatusBlockedConsent {
			t.Fatalf("expected 1 blocked_consent delivery log, got %+v", entries)
		}
	})

	t.Run("denied consent blocks dispatch before provider is called", func(t *testing.T) {
		prov := newSpyProvider("sms", notify.ChannelSMS)
		logs := &notify.MemoryDeliveryLogger{}
		d := notify.Dispatcher{
			Provider: prov,
			ConsentChecker: notify.ConsentCheckFunc(func(_ context.Context, req notify.ConsentCheckRequest) (bool, string, error) {
				if req.Channel != notify.ChannelSMS || req.Recipient != "+15551234" {
					t.Errorf("unexpected consent request: %+v", req)
				}
				return false, "user_unsubscribed", nil
			}),
			DeliveryLogs: logs,
		}
		res, err := d.Dispatch(ctx, notify.NotificationRequest{
			Channel:   notify.ChannelSMS,
			Recipient: "+15551234",
			Category:  "marketing",
		})
		if !errors.Is(err, notify.ErrConsentDenied) {
			t.Fatalf("expected ErrConsentDenied, got %v", err)
		}
		if !strings.Contains(err.Error(), "user_unsubscribed") {
			t.Fatalf("expected reason in error, got %v", err)
		}
		if prov.calls.Load() != 0 {
			t.Fatalf("provider must not be called when consent is denied, got %d calls", prov.calls.Load())
		}
		if res.Status != notify.DeliveryStatusBlockedConsent {
			t.Fatalf("expected blocked_consent status, got %q", res.Status)
		}
		entries := logs.Entries()
		if len(entries) != 1 || entries[0].ConsentReason != "user_unsubscribed" {
			t.Fatalf("expected consent reason in delivery log, got %+v", entries)
		}
	})

	t.Run("consent checker error fails closed before provider is called", func(t *testing.T) {
		prov := newSpyProvider("whatsapp", notify.ChannelWhatsApp)
		logs := &notify.MemoryDeliveryLogger{}
		d := notify.Dispatcher{
			Provider: prov,
			ConsentChecker: notify.ConsentCheckFunc(func(_ context.Context, _ notify.ConsentCheckRequest) (bool, string, error) {
				return true, "", errors.New("consent store timeout")
			}),
			DeliveryLogs: logs,
		}
		res, err := d.Dispatch(ctx, notify.NotificationRequest{
			Channel:   notify.ChannelWhatsApp,
			Recipient: "+15551234",
		})
		if !errors.Is(err, notify.ErrConsentCheckFailed) {
			t.Fatalf("expected ErrConsentCheckFailed, got %v", err)
		}
		if prov.calls.Load() != 0 {
			t.Fatalf("provider must not be called when consent check errors, got %d calls", prov.calls.Load())
		}
		if res.Status != notify.DeliveryStatusBlockedConsent {
			t.Fatalf("expected blocked_consent status, got %q", res.Status)
		}
	})

	t.Run("DenyAllConsentChecker blocks dispatch", func(t *testing.T) {
		prov := newSpyProvider("push", notify.ChannelPush)
		d := notify.Dispatcher{
			Provider:       prov,
			ConsentChecker: notify.DenyAllConsentChecker{},
		}
		if _, err := d.Dispatch(ctx, notify.NotificationRequest{
			Channel:   notify.ChannelPush,
			Recipient: "device-1",
		}); !errors.Is(err, notify.ErrConsentDenied) {
			t.Fatalf("expected ErrConsentDenied, got %v", err)
		}
		if prov.calls.Load() != 0 {
			t.Fatalf("provider must not be called, got %d", prov.calls.Load())
		}
	})
}

func TestDefaultNoopAndAllowAllContracts(t *testing.T) {
	ctx := context.Background()
	d := notify.Dispatcher{
		Provider:       notify.NoopNotificationProvider{},
		ConsentChecker: notify.AllowAllConsentChecker{},
		DeliveryLogs:   notify.NoopDeliveryLogger{},
	}

	res, err := d.Dispatch(ctx, notify.NotificationRequest{
		Channel:   notify.ChannelInApp,
		Recipient: "user_42",
		Subject:   "Welcome",
		Body:      "Account ready",
	})
	if err != nil {
		t.Fatalf("expected noop dispatch to succeed, got %v", err)
	}
	if res.Status != notify.DeliveryStatusNoop || res.Provider != "noop" {
		t.Fatalf("unexpected noop result: %+v", res)
	}
}

func TestOutboxIntegrationWithProviderConsentTemplatesAndLogs(t *testing.T) {
	ctx := context.Background()

	t.Run("templated outbox notification dispatches and logs delivery", func(t *testing.T) {
		db, store := setupOutboxTestDB(t)
		templates := notify.NewMemoryTemplateResolver()
		templates.Put(notify.NotificationTemplate{
			ID:       "tmpl_1",
			Key:      "order_paid",
			Channel:  notify.ChannelEmail,
			Locale:   "en",
			Subject:  "Order {{order_no}} confirmed",
			Body:     "Hi {{name}}, total is {{total}}.",
			Category: "transactional",
			Active:   true,
		})

		prov := newSpyProvider("smtp", notify.ChannelEmail)
		prov.messageID = "smtp-999"
		logs := &notify.MemoryDeliveryLogger{}

		err := store.EnqueueNotification(ctx, db, notify.NotificationRequest{
			Channel:     notify.ChannelEmail,
			Recipient:   "buyer@example.com",
			TemplateKey: "order_paid",
			Locale:      "en",
			TemplateVars: map[string]any{
				"order_no": "ORD-101",
				"name":     "Alex",
				"total":    "42.00",
			},
		})
		if err != nil {
			t.Fatalf("enqueue notification: %v", err)
		}

		worker := notify.Worker{
			DB:                  db,
			Store:               store,
			Provider:            prov,
			ConsentChecker:      notify.AllowAllConsentChecker{},
			Templates:           templates,
			DeliveryLogs:        logs,
			MaxDeliveryAttempts: 3,
		}

		processed, err := worker.RunOnce(ctx, time.Now().UTC())
		if err != nil {
			t.Fatalf("run once: %v", err)
		}
		if processed != 1 {
			t.Fatalf("expected 1 processed, got %d", processed)
		}
		if prov.calls.Load() != 1 {
			t.Fatalf("expected 1 provider call, got %d", prov.calls.Load())
		}
		req, ok := prov.lastRequest()
		if !ok {
			t.Fatal("expected recorded provider request")
		}
		if req.Subject != "Order ORD-101 confirmed" || req.Body != "Hi Alex, total is 42.00." {
			t.Fatalf("unexpected rendered template: subject=%q body=%q", req.Subject, req.Body)
		}

		var sentAt *string
		if err := db.QueryRowContext(ctx, "SELECT sent_at FROM notification_outbox LIMIT 1").Scan(&sentAt); err != nil {
			t.Fatalf("query sent_at: %v", err)
		}
		if sentAt == nil {
			t.Fatal("expected sent_at to be set")
		}

		entries := logs.Entries()
		if len(entries) != 1 {
			t.Fatalf("expected 1 delivery log, got %d", len(entries))
		}
		if entries[0].Status != notify.DeliveryStatusSent || entries[0].ProviderMessageID != "smtp-999" || entries[0].TemplateKey != "order_paid" {
			t.Fatalf("unexpected delivery log entry: %+v", entries[0])
		}
	})

	t.Run("consent denied in outbox dead-letters immediately without calling provider", func(t *testing.T) {
		db, store := setupOutboxTestDB(t)
		prov := newSpyProvider("sms", notify.ChannelSMS)
		logs := &notify.MemoryDeliveryLogger{}

		if err := store.EnqueueNotification(ctx, db, notify.NotificationRequest{
			Channel:   notify.ChannelSMS,
			Recipient: "+15559999",
			Subject:   "Promo",
			Body:      "20% off",
			Category:  "marketing",
		}); err != nil {
			t.Fatalf("enqueue notification: %v", err)
		}

		worker := notify.Worker{
			DB:                  db,
			Store:               store,
			Provider:            prov,
			ConsentChecker:      notify.DenyAllConsentChecker{},
			DeliveryLogs:        logs,
			MaxDeliveryAttempts: 3,
		}

		processed, err := worker.RunOnce(ctx, time.Now().UTC())
		if err != nil {
			t.Fatalf("run once: %v", err)
		}
		if processed != 1 {
			t.Fatalf("expected 1 processed, got %d", processed)
		}
		if prov.calls.Load() != 0 {
			t.Fatalf("provider must not be called when consent denied, got %d", prov.calls.Load())
		}

		var sentAt *string
		var lastErr string
		if err := db.QueryRowContext(ctx, "SELECT sent_at, last_error FROM notification_outbox LIMIT 1").Scan(&sentAt, &lastErr); err != nil {
			t.Fatalf("query outbox: %v", err)
		}
		if sentAt != nil {
			t.Fatalf("expected sent_at to remain nil, got %v", *sentAt)
		}
		if !strings.HasPrefix(lastErr, "dead_letter:") || !strings.Contains(lastErr, "consent denied") {
			t.Fatalf("expected dead_letter consent error, got %q", lastErr)
		}

		entries := logs.Entries()
		if len(entries) != 1 || entries[0].Status != notify.DeliveryStatusBlockedConsent {
			t.Fatalf("expected blocked_consent log, got %+v", entries)
		}
	})

	t.Run("consent checker error in outbox fails closed and retries", func(t *testing.T) {
		db, store := setupOutboxTestDB(t)
		prov := newSpyProvider("webhook", notify.ChannelWebhook)
		logs := &notify.MemoryDeliveryLogger{}

		if err := store.EnqueueNotification(ctx, db, notify.NotificationRequest{
			Channel:   notify.ChannelWebhook,
			Recipient: "https://hooks.example.test/events",
			Body:      `{"event":"created"}`,
		}); err != nil {
			t.Fatalf("enqueue notification: %v", err)
		}

		var failCheck atomic.Bool
		failCheck.Store(true)
		worker := notify.Worker{
			DB:       db,
			Store:    store,
			Provider: prov,
			ConsentChecker: notify.ConsentCheckFunc(func(_ context.Context, _ notify.ConsentCheckRequest) (bool, string, error) {
				if failCheck.Load() {
					return true, "", fmt.Errorf("consent db unavailable")
				}
				return true, "ok", nil
			}),
			DeliveryLogs:        logs,
			MaxDeliveryAttempts: 3,
			InitialBackoff:      50 * time.Millisecond,
		}

		now := time.Now().UTC().Add(time.Second)
		if _, err := worker.RunOnce(ctx, now); err != nil {
			t.Fatalf("run once attempt 1: %v", err)
		}
		if prov.calls.Load() != 0 {
			t.Fatalf("provider must not be called on consent check error, got %d", prov.calls.Load())
		}

		// Recover consent checker and run after backoff.
		failCheck.Store(false)
		if _, err := worker.RunOnce(ctx, now.Add(100*time.Millisecond)); err != nil {
			t.Fatalf("run once attempt 2: %v", err)
		}
		if prov.calls.Load() != 1 {
			t.Fatalf("expected 1 provider call after consent recovery, got %d", prov.calls.Load())
		}

		entries := logs.Entries()
		if len(entries) != 2 {
			t.Fatalf("expected 2 delivery logs (blocked + sent), got %d", len(entries))
		}
		if entries[0].Status != notify.DeliveryStatusBlockedConsent || entries[1].Status != notify.DeliveryStatusSent {
			t.Fatalf("unexpected delivery log sequence: %+v", entries)
		}
	})
}

func TestWorkerLegacySenderFailsClosedWithoutConsentChecker(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)

	if err := store.Enqueue(ctx, db, "telegram", notify.Message{Title: "Alert", Body: "cpu high"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	sender := &mockFailingSender{}
	worker := notify.Worker{DB: db, Store: store, Sender: sender, MaxDeliveryAttempts: 3}

	if _, err := worker.RunOnce(ctx, time.Now().UTC().Add(time.Second)); err != nil {
		t.Fatalf("run once: %v", err)
	}
	if sender.callCount != 0 {
		t.Fatalf("sender must not run without a consent checker, got %d calls", sender.callCount)
	}
	var sentAt *string
	var lastErr string
	if err := db.QueryRowContext(ctx, "SELECT sent_at, last_error FROM notification_outbox").Scan(&sentAt, &lastErr); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if sentAt != nil {
		t.Fatalf("expected sent_at nil, got %v", *sentAt)
	}
	if !strings.Contains(lastErr, notify.ErrConsentCheckerRequired.Error()) {
		t.Fatalf("expected fail-closed consent error, got %q", lastErr)
	}
}

func TestWorkerLegacySenderWithConsentSendsOnce(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)

	if err := store.Enqueue(ctx, db, "operational", notify.Message{Title: "Alert", Body: "cpu high"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	sender := &mockFailingSender{}
	worker := notify.Worker{
		DB:             db,
		Store:          store,
		Sender:         sender,
		ConsentChecker: notify.AllowAllConsentChecker{},
	}
	now := time.Now().UTC().Add(time.Second)
	if _, err := worker.RunOnce(ctx, now); err != nil {
		t.Fatalf("run once: %v", err)
	}
	if _, err := worker.RunOnce(ctx, now.Add(time.Second)); err != nil {
		t.Fatalf("run once again: %v", err)
	}
	if sender.callCount != 1 {
		t.Fatalf("expected exactly one send, got %d", sender.callCount)
	}
}

func TestEnqueueNotificationPinsTenantFromTrustedScope(t *testing.T) {
	ctx := tenant.WithScope(context.Background(), tenant.Scope{TenantID: "tenant_a", Slug: "tenant-a"})
	db, _ := setupOutboxTestDB(t)
	store := notify.OutboxStore{Dialect: database.SQLite, RequireTenantScope: true}

	err := store.EnqueueNotification(ctx, db, notify.NotificationRequest{
		Channel:   notify.ChannelEmail,
		Recipient: "buyer@example.com",
		Subject:   "Order",
		Body:      "Confirmed",
		TenantID:  "tenant_b",
	})
	if err != nil {
		t.Fatalf("enqueue notification: %v", err)
	}

	var rowTenant string
	var payload string
	if err := db.QueryRowContext(ctx, "SELECT tenant_id, payload FROM notification_outbox").Scan(&rowTenant, &payload); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if rowTenant != "tenant_a" {
		t.Fatalf("expected row tenant tenant_a, got %q", rowTenant)
	}
	var req notify.NotificationRequest
	if err := json.Unmarshal([]byte(payload), &req); err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	if req.TenantID != "tenant_a" {
		t.Fatalf("expected payload tenant pinned to tenant_a, got %q", req.TenantID)
	}
}

func TestSenderProviderAcceptsOperatorChannelsThroughDispatcher(t *testing.T) {
	sender := &mockFailingSender{}
	dispatcher := notify.Dispatcher{
		Provider: notify.SenderProvider{
			ProviderName: "operational",
			Channels:     []notify.Channel{"telegram", "operational"},
			Sender:       sender,
		},
		ConsentChecker: notify.AllowAllConsentChecker{},
	}
	res, err := dispatcher.Dispatch(context.Background(), notify.NotificationRequest{
		ID:       "nob_1",
		Channel:  "telegram",
		Subject:  "Alert",
		Body:     "cpu high",
		TenantID: "tenant_a",
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if res.Status != notify.DeliveryStatusSent || sender.callCount != 1 {
		t.Fatalf("expected one send, got status=%q calls=%d", res.Status, sender.callCount)
	}

	if _, err := dispatcher.Dispatch(context.Background(), notify.NotificationRequest{Channel: "pager", Body: "x"}); !errors.Is(err, notify.ErrInvalidChannel) {
		t.Fatalf("expected unsupported channel to be rejected, got %v", err)
	}
}

func TestClaimDueLeasesEachRowToOneWorker(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)
	store.ClaimLease = 2 * time.Second
	if err := store.Enqueue(ctx, db, "telegram", notify.Message{Title: "Alert", Body: "once"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	now := time.Now().UTC().Add(time.Second)

	first, err := store.ClaimDue(ctx, db, now, 5, 10)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if len(first) != 1 {
		t.Fatalf("expected one claimed row, got %d", len(first))
	}
	// A second worker polling at the same instant must not get the row again.
	second, err := store.ClaimDue(ctx, db, now, 5, 10)
	if err != nil {
		t.Fatalf("second claim: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("lease did not hide the claimed row: %d", len(second))
	}
	// After the lease expires the row is reclaimed instead of being stuck.
	later, err := store.ClaimDue(ctx, db, now.Add(3*time.Second), 5, 10)
	if err != nil {
		t.Fatalf("claim after lease: %v", err)
	}
	if len(later) != 1 {
		t.Fatalf("expected the row after the lease expired, got %d", len(later))
	}
}

func TestConcurrentWorkersDeliverDueRowOnce(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)
	store.ClaimLease = time.Minute
	if err := store.Enqueue(ctx, db, "operational", notify.Message{Title: "Alert", Body: "once"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	sender := &mockFailingSender{}
	w1 := notify.Worker{DB: db, Store: store, Sender: sender, ConsentChecker: notify.AllowAllConsentChecker{}}
	w2 := notify.Worker{DB: db, Store: store, Sender: sender, ConsentChecker: notify.AllowAllConsentChecker{}}
	now := time.Now().UTC().Add(time.Second)

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, worker := range []notify.Worker{w1, w2} {
		wg.Add(1)
		go func(w notify.Worker) {
			defer wg.Done()
			<-start
			_, err := w.RunOnce(ctx, now)
			errs <- err
		}(worker)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("worker: %v", err)
		}
	}
	if sender.callCount != 1 {
		t.Fatalf("expected exactly one delivery across workers, got %d", sender.callCount)
	}
}

func TestLateWorkerCannotMarkReclaimedNotification(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)
	store.ClaimLease = time.Second
	if err := store.Enqueue(ctx, db, "telegram", notify.Message{Title: "Alert", Body: "once"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	now := time.Now().UTC().Add(time.Second)

	first, err := store.ClaimDue(ctx, db, now, 5, 10)
	if err != nil || len(first) != 1 {
		t.Fatalf("first claim: %v %d", err, len(first))
	}
	// The first worker is slow; the lease expires and a second worker reclaims.
	second, err := store.ClaimDue(ctx, db, now.Add(2*time.Second), 5, 10)
	if err != nil || len(second) != 1 {
		t.Fatalf("second claim: %v %d", err, len(second))
	}
	if first[0].ID != second[0].ID {
		t.Fatalf("expected the same row to be reclaimed")
	}
	if first[0].Attempts != 1 || second[0].Attempts != 2 {
		t.Fatalf("attempts token did not move on reclaim: first=%d second=%d", first[0].Attempts, second[0].Attempts)
	}

	// The stale worker's late writes must not touch the reclaimed row.
	if err := store.MarkSent(ctx, db, first[0].ID, first[0].Attempts, now); !errors.Is(err, notify.ErrLeaseLost) {
		t.Fatalf("stale MarkSent = %v, want ErrLeaseLost", err)
	}
	if err := store.RecordRetry(ctx, db, first[0].ID, first[0].Attempts, now.Add(time.Hour), "stale"); !errors.Is(err, notify.ErrLeaseLost) {
		t.Fatalf("stale RecordRetry = %v, want ErrLeaseLost", err)
	}
	if err := store.MarkDeadLetter(ctx, db, first[0].ID, first[0].Attempts, "stale"); !errors.Is(err, notify.ErrLeaseLost) {
		t.Fatalf("stale MarkDeadLetter = %v, want ErrLeaseLost", err)
	}

	var sentAt *string
	var lastErr string
	if err := db.QueryRowContext(ctx, "SELECT sent_at, last_error FROM notification_outbox").Scan(&sentAt, &lastErr); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if sentAt != nil || lastErr != "" {
		t.Fatalf("stale worker changed the row: sent_at=%v last_error=%q", sentAt, lastErr)
	}

	// The current owner still completes normally.
	if err := store.MarkSent(ctx, db, second[0].ID, second[0].Attempts, now.Add(2*time.Second)); err != nil {
		t.Fatalf("owner MarkSent: %v", err)
	}
}

func TestRenewLeaseKeepsOwnershipAndRejectsStaleToken(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)
	store.ClaimLease = time.Minute
	if err := store.Enqueue(ctx, db, "telegram", notify.Message{Title: "Alert", Body: "slow"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	now := time.Now().UTC().Add(time.Second)
	claimed, err := store.ClaimDue(ctx, db, now, 5, 10)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim: %v %d", err, len(claimed))
	}
	// Renew far past the original lease; the row must not be reclaimable then.
	if err := store.RenewLease(ctx, db, claimed[0].ID, claimed[0].Attempts, now.Add(10*time.Minute)); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if again, err := store.ClaimDue(ctx, db, now.Add(2*time.Minute), 5, 10); err != nil || len(again) != 0 {
		t.Fatalf("renewed lease was stolen: err=%v n=%d", err, len(again))
	}
	// A stale token cannot extend a claim it no longer owns.
	if err := store.RenewLease(ctx, db, claimed[0].ID, claimed[0].Attempts+1, now.Add(20*time.Minute)); !errors.Is(err, notify.ErrLeaseLost) {
		t.Fatalf("stale renew = %v, want ErrLeaseLost", err)
	}
}

func TestExpiredFinalAttemptIsDeadLettered(t *testing.T) {
	ctx := context.Background()
	db, store := setupOutboxTestDB(t)
	store.ClaimLease = time.Second
	if err := store.Enqueue(ctx, db, "telegram", notify.Message{Title: "Alert", Body: "final attempt"}); err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	now := time.Now().UTC().Add(time.Second)

	// maxAttempts=1: the claim takes the only allowed attempt, then the worker
	// "crashes" without marking it sent or retrying it.
	claimed, err := store.ClaimDue(ctx, db, now, 1, 10)
	if err != nil || len(claimed) != 1 || claimed[0].Attempts != 1 {
		t.Fatalf("claim final attempt: err=%v n=%d", err, len(claimed))
	}

	// After the lease expires the row must be recovered, not left pending forever.
	again, err := store.ClaimDue(ctx, db, now.Add(5*time.Second), 1, 10)
	if err != nil {
		t.Fatalf("claim after crash: %v", err)
	}
	if len(again) != 0 {
		t.Fatalf("exhausted row must not be claimable again, got %d", len(again))
	}

	var sentAt *string
	var nextRaw string
	var lastErr string
	if err := db.QueryRowContext(ctx, "SELECT sent_at, next_attempt_at, last_error FROM notification_outbox").Scan(&sentAt, &nextRaw, &lastErr); err != nil {
		t.Fatalf("query outbox: %v", err)
	}
	if sentAt != nil {
		t.Fatalf("expected sent_at nil, got %v", *sentAt)
	}
	if !strings.HasPrefix(lastErr, "dead_letter:") || !strings.Contains(lastErr, "lease expired after final delivery attempt") {
		t.Fatalf("expected dead-letter recovery error, got %q", lastErr)
	}
	next, err := time.Parse(time.RFC3339Nano, nextRaw)
	if err != nil {
		t.Fatalf("parse next_attempt_at: %v", err)
	}
	if !next.After(now.Add(90 * 24 * time.Hour)) {
		t.Fatalf("expected dead-lettered row parked far in the future, got %v", next)
	}
}
