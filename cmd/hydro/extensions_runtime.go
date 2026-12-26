package main

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/cron"
	"github.com/hydrohq/hydrogo/internal/database"
	jobsstore "github.com/hydrohq/hydrogo/internal/jobs/sqlstore"
	outboxstore "github.com/hydrohq/hydrogo/internal/outbox/sqlstore"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/modules/commerce"
	"github.com/hydrohq/hydrogo/modules/ledger"
	"github.com/hydrohq/hydrogo/modules/members"
)

func (a *serveApp) extensionApp() *hydrogo.App {
	if a != nil && a.extApp != nil {
		return a.extApp
	}
	return hydrogo.DefaultApp()
}

func (a *serveApp) extensionRuntime() *hydrogo.Runtime {
	var records hydrogo.RecordStore
	if a != nil && a.modules["collections"] {
		records = extensionRecordStore{app: a}
	}
	var db *sql.DB
	var logger *slog.Logger
	if a != nil {
		db = a.db
		logger = a.logger
	}
	rt := hydrogo.NewRuntime(db, logger, records)
	if a != nil && a.modules["workflows"] {
		rt.WithWorkflows(extensionWorkflowTriggerer{app: a})
	}
	if a != nil && a.realtimeHub != nil {
		rt.WithRealtime(extensionRealtimePublisher{app: a})
	}
	if a != nil && a.modules["ledger"] {
		rt.WithLedger(extensionLedgerService{app: a})
	}
	return rt
}

type extensionLedgerService struct {
	app *serveApp
}

func (l extensionLedgerService) PostJournal(ctx context.Context, in hydrogo.LedgerPostInput) (hydrogo.LedgerJournal, bool, error) {
	if l.app == nil || !l.app.modules["ledger"] {
		return hydrogo.LedgerJournal{}, false, hydrogo.ErrLedgerDisabled
	}
	lines := make([]ledger.JournalLineInput, len(in.Lines))
	for i, line := range in.Lines {
		lines[i] = ledger.JournalLineInput{
			AccountID:   line.AccountID,
			DebitMinor:  line.DebitMinor,
			CreditMinor: line.CreditMinor,
			Memo:        line.Memo,
		}
	}
	j, created, err := l.app.ledgerService().PostJournal(ctx, ledger.PostJournalInput{
		PostedAt:       in.PostedAt,
		Currency:       in.Currency,
		ReferenceType:  in.ReferenceType,
		ReferenceID:    in.ReferenceID,
		IdempotencyKey: in.IdempotencyKey,
		Memo:           in.Memo,
		CreatedBy:      in.CreatedBy,
		Lines:          lines,
	})
	if err != nil {
		return hydrogo.LedgerJournal{}, false, err
	}
	return toHydroLedgerJournal(j), created, nil
}

func (l extensionLedgerService) ReverseJournal(ctx context.Context, journalID, actorID, reason string) (hydrogo.LedgerJournal, error) {
	if l.app == nil || !l.app.modules["ledger"] {
		return hydrogo.LedgerJournal{}, hydrogo.ErrLedgerDisabled
	}
	j, err := l.app.ledgerService().ReverseJournal(ctx, journalID, actorID, reason)
	if err != nil {
		return hydrogo.LedgerJournal{}, err
	}
	return toHydroLedgerJournal(j), nil
}

func (l extensionLedgerService) GetBalance(ctx context.Context, accountID string) (hydrogo.LedgerAccountBalance, error) {
	if l.app == nil || !l.app.modules["ledger"] {
		return hydrogo.LedgerAccountBalance{}, hydrogo.ErrLedgerDisabled
	}
	b, err := l.app.ledgerService().GetBalance(ctx, accountID)
	if err != nil {
		return hydrogo.LedgerAccountBalance{}, err
	}
	return hydrogo.LedgerAccountBalance{
		AccountID:        b.Account.ID,
		Code:             b.Account.Code,
		Name:             b.Account.Name,
		Type:             string(b.Account.Type),
		Currency:         b.Account.Currency,
		DebitTotalMinor:  b.DebitTotalMinor,
		CreditTotalMinor: b.CreditTotalMinor,
		BalanceMinor:     b.BalanceMinor,
	}, nil
}

func toHydroLedgerJournal(j ledger.Journal) hydrogo.LedgerJournal {
	return hydrogo.LedgerJournal{
		ID:            j.ID,
		PostedAt:      j.PostedAt,
		ReferenceType: j.ReferenceType,
		ReferenceID:   j.ReferenceID,
		Memo:          j.Memo,
		ReversedBy:    j.ReversedBy,
		ReversesID:    j.ReversesID,
		CreatedBy:     j.CreatedBy,
	}
}

type extensionWorkflowTriggerer struct {
	app *serveApp
}

func (t extensionWorkflowTriggerer) Trigger(ctx context.Context, workflowID string, payload map[string]any) (string, error) {
	if t.app == nil || t.app.workflowEngine == nil {
		return "", hydrogo.ErrWorkflowsDisabled
	}
	run, _, err := t.app.workflowEngine.StartRun(ctx, workflowID, "go.runtime", "", payload)
	if err != nil {
		return "", err
	}
	return run.ID, nil
}

type extensionRecordStore struct {
	app *serveApp
}

func (s extensionRecordStore) service() collections.Service {
	if s.app == nil {
		return collections.Service{}
	}
	return s.app.collectionService
}

func (s extensionRecordStore) Get(ctx context.Context, collection, id string) (hydrogo.Record, error) {
	rec, err := s.service().GetRecord(ctx, collection, id)
	if err != nil {
		return hydrogo.Record{}, err
	}
	return toHydroRecord(rec), nil
}

func (s extensionRecordStore) Create(ctx context.Context, collection string, data map[string]any) (hydrogo.Record, error) {
	rec, err := s.service().CreateRecord(ctx, collection, data)
	if err != nil {
		return hydrogo.Record{}, err
	}
	return toHydroRecord(rec), nil
}

func (s extensionRecordStore) Update(ctx context.Context, collection, id string, data map[string]any) (hydrogo.Record, error) {
	rec, err := s.service().UpdateRecord(ctx, collection, id, data)
	if err != nil {
		return hydrogo.Record{}, err
	}
	return toHydroRecord(rec), nil
}

func (s extensionRecordStore) Delete(ctx context.Context, collection, id string) error {
	return s.service().DeleteRecord(ctx, collection, id)
}

func toHydroRecord(rec collections.Record) hydrogo.Record {
	return hydrogo.Record{
		ID:         rec.ID,
		Collection: rec.CollectionID,
		Data:       rec.Data,
		Version:    rec.Version,
		CreatedAt:  rec.CreatedAt,
		UpdatedAt:  rec.UpdatedAt,
	}
}

func (a *serveApp) wireMemberHooks() {
	if !a.modules["members"] {
		return
	}
	app := a.extensionApp()
	a.memberService.BeforeRegister = func(ctx context.Context, email string) error {
		return app.RunBeforeMemberRegister(ctx, &hydrogo.MemberRegisterEvent{Email: email})
	}
	outbox := outboxstore.Store{Dialect: a.cfg.Database.Dialect, RequireTenantScope: a.requireTenantScope}
	emitOutbox := !a.cfg.SafeMode && subscribesToMember(a.cfg.Webhooks)
	db := a.db
	dialect := a.cfg.Database.Dialect
	requireTenantScope := a.requireTenantScope
	logger := a.logger

	a.memberService.AfterRegister = func(ctx context.Context, member *members.Member) {
		if member == nil {
			return
		}
		if emitOutbox && db != nil {
			err := database.NewTenantTransactor(db, dialect, requireTenantScope).Within(ctx, func(tx database.Executor) error {
				return outbox.Enqueue(ctx, tx, "member-registered-"+member.ID, "member.registered", member.ID, 1)
			})
			if err != nil && logger != nil {
				logger.WarnContext(ctx, "enqueue member.registered outbox event failed", "member_id", member.ID, "error", err)
			}
		}
		app.RunAfterMemberRegister(ctx, &hydrogo.MemberRegisterEvent{
			Email:     member.Email,
			MemberID:  member.ID,
			CreatedAt: member.CreatedAt,
		})
		a.triggerWorkflowEvent(ctx, "member.registered", "member-registered-"+member.ID, map[string]any{
			"id":         member.ID,
			"email":      member.Email,
			"created_at": member.CreatedAt.UTC().Format(time.RFC3339),
		})
	}
}

func subscribesToMember(webhooks []config.Webhook) bool {
	for _, webhook := range webhooks {
		for _, topic := range webhook.Topics {
			trimmed := strings.TrimSpace(topic)
			if strings.HasPrefix(trimmed, "member.") || trimmed == "*" || strings.HasPrefix(trimmed, "member:") {
				return true
			}
		}
	}
	return false
}

func (a *serveApp) collectionRecordHooks() *collections.RecordHooks {
	app := a.extensionApp()
	return &collections.RecordHooks{
		BeforeCreate: func(ctx context.Context, collectionID string, data map[string]any) error {
			return app.RunBeforeRecordCreate(ctx, &hydrogo.RecordEvent{
				Collection: collectionID,
				Data:       data,
			})
		},
		AfterCreate: func(ctx context.Context, rec collections.Record) {
			app.RunAfterRecordCreate(ctx, &hydrogo.RecordEvent{
				Collection: rec.CollectionID,
				ID:         rec.ID,
				Data:       rec.Data,
				Version:    rec.Version,
			})
			a.triggerWorkflowEvent(ctx, "content.created", "content-created-"+rec.CollectionID+"-"+rec.ID+"-v"+strconv.Itoa(rec.Version), map[string]any{
				"collection": rec.CollectionID,
				"id":         rec.ID,
				"version":    rec.Version,
				"data":       rec.Data,
			})
			a.syncCollectionSearchUpsert(ctx, rec)
		},
		BeforeUpdate: func(ctx context.Context, collectionID, id string, data map[string]any, stored *collections.Record) error {
			var storedData map[string]any
			var storedVersion int
			if stored != nil {
				storedData = stored.Data
				storedVersion = stored.Version
			}
			return app.RunBeforeRecordUpdate(ctx, &hydrogo.RecordEvent{
				Collection: collectionID,
				ID:         id,
				Data:       data,
				Stored:     storedData,
				Version:    storedVersion,
			})
		},
		AfterUpdate: func(ctx context.Context, rec collections.Record) {
			app.RunAfterRecordUpdate(ctx, &hydrogo.RecordEvent{
				Collection: rec.CollectionID,
				ID:         rec.ID,
				Data:       rec.Data,
				Version:    rec.Version,
			})
			a.triggerWorkflowEvent(ctx, "content.updated", "content-updated-"+rec.CollectionID+"-"+rec.ID+"-v"+strconv.Itoa(rec.Version), map[string]any{
				"collection": rec.CollectionID,
				"id":         rec.ID,
				"version":    rec.Version,
				"data":       rec.Data,
			})
			a.syncCollectionSearchUpsert(ctx, rec)
		},
		AfterSaveTx: func(ctx context.Context, rec collections.Record) error {
			tx, _ := hydrogo.TxFromContext(ctx)
			return app.RunAfterRecordSaveTx(ctx, &hydrogo.RecordEvent{
				Collection: rec.CollectionID,
				ID:         rec.ID,
				Data:       rec.Data,
				Version:    rec.Version,
				Tx:         tx,
			})
		},
		BeforeDelete: func(ctx context.Context, collectionID, id string, stored *collections.Record) error {
			var storedData map[string]any
			var storedVersion int
			if stored != nil {
				storedData = stored.Data
				storedVersion = stored.Version
			}
			return app.RunBeforeRecordDelete(ctx, &hydrogo.RecordEvent{
				Collection: collectionID,
				ID:         id,
				Stored:     storedData,
				Version:    storedVersion,
			})
		},
		AfterDelete: func(ctx context.Context, collectionID, id string, stored *collections.Record) {
			var storedData map[string]any
			var storedVersion int
			if stored != nil {
				storedData = stored.Data
				storedVersion = stored.Version
			}
			app.RunAfterRecordDelete(ctx, &hydrogo.RecordEvent{
				Collection: collectionID,
				ID:         id,
				Stored:     storedData,
				Version:    storedVersion,
			})
			a.triggerWorkflowEvent(ctx, "content.deleted", "content-deleted-"+collectionID+"-"+id+"-v"+strconv.Itoa(storedVersion), map[string]any{
				"collection": collectionID,
				"id":         id,
				"version":    storedVersion,
				"stored":     storedData,
			})
			a.syncCollectionSearchDelete(ctx, collectionID, id)
		},
	}
}

func (a *serveApp) wireCommerceHooks(svc *commerce.Service) {
	if svc == nil {
		return
	}
	app := a.extensionApp()
	svc.AfterOrderPaid = func(ctx context.Context, order commerce.Order) {
		app.RunAfterOrderPaid(ctx, &hydrogo.OrderEvent{
			OrderID:       order.ID,
			OrderNumber:   order.OrderNumber,
			Currency:      order.Currency,
			CustomerEmail: order.GuestEmail,
			MemberID:      order.MemberID,
			TotalCents:    order.TotalCents,
		})
		a.triggerWorkflowEvent(ctx, "order.paid", "order-paid-"+order.ID, map[string]any{
			"order_id":       order.ID,
			"order_number":   order.OrderNumber,
			"currency":       order.Currency,
			"customer_email": order.GuestEmail,
			"member_id":      order.MemberID,
			"total_cents":    order.TotalCents,
		})
		a.runMarketingOrderPaidHooks(ctx, *svc, order)
		if a.realtimeHub != nil {
			pub := extensionRealtimePublisher{app: a}
			eventPayload := map[string]any{
				"event":        "order.paid",
				"order_id":     order.ID,
				"order_number": order.OrderNumber,
				"currency":     order.Currency,
				"total_cents":  order.TotalCents,
				"member_id":    order.MemberID,
			}
			_ = pub.Publish(ctx, "staff:commerce", eventPayload)
			if trimmedMember := strings.TrimSpace(order.MemberID); trimmedMember != "" {
				_ = pub.Publish(ctx, "member:"+strings.ToLower(trimmedMember), eventPayload)
			}
		}
	}
}

func (a *serveApp) customExtensionRoutes() []router.Route {
	specs := a.extensionApp().Routes()
	if len(specs) == 0 {
		return nil
	}
	rt := a.extensionRuntime()
	routes := make([]router.Route, 0, len(specs))
	for _, spec := range specs {
		baseHandler := a.wrapExtensionRouteContext(rt, spec.Handler)
		switch spec.Access {
		case hydrogo.AccessStaff:
			staffHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ctx := r.Context()
				if user := auth.UserFromContext(ctx); user != nil {
					ctx = hydrogo.WithStaffContext(ctx, hydrogo.StaffPrincipal{
						ID:    user.ID,
						Email: user.Email,
						Role:  string(user.Role),
					})
					r = r.WithContext(ctx)
				}
				baseHandler.ServeHTTP(w, r)
			})
			routes = append(routes, router.Route{
				Pattern:    spec.Pattern,
				Access:     router.Protected,
				Permission: spec.Permission,
				Handler:    staffHandler,
			})
		case hydrogo.AccessMember:
			memberHandler := a.requireMemberRouteMiddleware(baseHandler)
			routes = append(routes, router.Route{
				Pattern: spec.Pattern,
				Access:  router.Public,
				Handler: memberHandler,
			})
		default:
			routes = append(routes, router.Route{
				Pattern: spec.Pattern,
				Access:  router.Public,
				Handler: baseHandler,
			})
		}
	}
	return routes
}

func (a *serveApp) wrapExtensionRouteContext(rt *hydrogo.Runtime, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := hydrogo.WithRuntimeContext(r.Context(), rt)
		if scope, err := tenant.FromContext(ctx); err == nil && scope.TenantID != "" {
			ctx = hydrogo.WithTenantIDContext(ctx, scope.TenantID)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *serveApp) requireMemberRouteMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		member, ok := a.authenticateExtensionMember(r)
		if !ok {
			api.WriteError(w, r, http.StatusUnauthorized, "authentication required", nil)
			return
		}
		ctx := hydrogo.WithMemberContext(r.Context(), hydrogo.MemberPrincipal{
			ID:    member.ID,
			Email: member.Email,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (a *serveApp) authenticateExtensionMember(r *http.Request) (*members.Member, bool) {
	if !a.modules["members"] {
		return nil, false
	}
	if auth.HasExplicitAuthHeader(r) {
		authHeader := r.Header.Get("Authorization")
		if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			token := strings.TrimSpace(authHeader[7:])
			if token == "" {
				return nil, false
			}
			if a.memberHTTP.Mobile != nil && a.memberStore.DB != nil {
				if memberID, _, err := a.memberHTTP.Mobile.ValidateAccess(r.Context(), token); err == nil && memberID != "" {
					if member, err := a.memberStore.GetByID(r.Context(), memberID); err == nil && member != nil && member.Active {
						return member, true
					}
				}
			}
			if _, member, err := a.memberService.ValidateSession(r.Context(), token); err == nil && member != nil && member.Active {
				return member, true
			}
		}
		return nil, false
	}
	if cookie, err := r.Cookie(members.SessionCookieName); err == nil && cookie.Value != "" {
		if _, member, err := a.memberService.ValidateSession(r.Context(), cookie.Value); err == nil && member != nil && member.Active {
			return member, true
		}
	}
	return nil, false
}

func (a *serveApp) customExtensionCSRFExemptPaths() []string {
	specs := a.extensionApp().Routes()
	if len(specs) == 0 {
		return nil
	}
	var paths []string
	for _, spec := range specs {
		if !spec.CSRFExempt {
			continue
		}
		_, path, ok := strings.Cut(spec.Pattern, " ")
		if !ok {
			path = spec.Pattern
		}
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		paths = append(paths, path)
		if strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/api/v1/") {
			paths = append(paths, "/api/v1"+strings.TrimPrefix(path, "/api"))
		}
	}
	return paths
}

func runExtensionCrons(ctx context.Context, app *hydrogo.App, rt *hydrogo.Runtime, db *sql.DB, dialect database.Dialect, now func() time.Time, logger *slog.Logger) {
	if app == nil || len(app.CronJobs()) == 0 || db == nil {
		return
	}
	if now == nil {
		now = time.Now
	}
	for {
		wait := time.Until(now().UTC().Truncate(time.Minute).Add(time.Minute))
		if wait <= 0 || wait > time.Minute {
			wait = time.Minute
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		fireExtensionCronsAt(ctx, app, rt, db, dialect, now().UTC().Truncate(time.Minute), logger)
	}
}

func fireExtensionCronsAt(ctx context.Context, app *hydrogo.App, rt *hydrogo.Runtime, db *sql.DB, dialect database.Dialect, minute time.Time, logger *slog.Logger) {
	if app == nil || db == nil {
		return
	}
	jobs := app.CronJobs()
	if len(jobs) == 0 {
		return
	}
	store := jobsstore.Store{Dialect: dialect}
	minuteUTC := minute.UTC().Truncate(time.Minute)
	owner, _ := os.Hostname()
	if owner == "" {
		owner = "hydro"
	}
	if minuteUTC.Minute() == 0 {
		_ = store.PruneCronSlots(ctx, db, minuteUTC.Add(-2*time.Hour))
	}
	slotKeySuffix := minuteUTC.Format("200601021504")
	for _, job := range jobs {
		spec, err := cron.Parse(job.Spec)
		if err != nil || !spec.Matches(minuteUTC) {
			continue
		}
		slotID := "ext-cron:" + job.Name + ":" + slotKeySuffix
		won, err := store.TryClaimCronSlot(ctx, db, slotID, job.Name, owner, minuteUTC, 24*time.Hour)
		if err != nil {
			if logger != nil {
				logger.WarnContext(ctx, "extension cron slot claim failed", "job", job.Name, "error", err)
			}
			continue
		}
		if !won {
			continue
		}
		runOneExtensionCron(ctx, job, rt, logger)
	}
}

func runOneExtensionCron(ctx context.Context, job hydrogo.CronJob, rt *hydrogo.Runtime, logger *slog.Logger) {
	defer func() {
		if rec := recover(); rec != nil && logger != nil {
			logger.ErrorContext(ctx, "extension cron job panicked", "job", job.Name, "panic", rec)
		}
	}()
	if err := job.Run(ctx, rt); err != nil && logger != nil {
		logger.WarnContext(ctx, "extension cron job failed", "job", job.Name, "error", err)
	}
}
