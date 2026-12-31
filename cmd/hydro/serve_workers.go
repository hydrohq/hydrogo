package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"os"
	"time"

	adminstudiosql "github.com/hydrohq/hydrogo/internal/adminstudio/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/linkcheck"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/internal/observability"
	outboxstore "github.com/hydrohq/hydrogo/internal/outbox/sqlstore"
	"github.com/hydrohq/hydrogo/internal/telemetry"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/updater"
	"github.com/hydrohq/hydrogo/internal/webhooks"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

// initMetrics creates the runtime metrics and their cache, job and database
// stats providers.
func (a *serveApp) initMetrics() {
	cfg, db := a.cfg, a.db
	metrics := observability.NewMetrics()
	a.metrics = metrics
	metrics.SetWorkerConcurrency(a.budget.WorkerConcurrency)
	a.newsWorker.OnRetry = metrics.RecordWorkerRetry
	a.newsWorker.OnDeadLetter = metrics.RecordWorkerDeadLetter
	contentService := a.contentService
	metrics.SetCacheStatsProvider(func() observability.CacheStats {
		if contentService.PublicCache == nil {
			return observability.CacheStats{}
		}
		stats := contentService.PublicCache.Stats()
		return observability.CacheStats{Hits: stats.Hits, Misses: stats.Misses, Loads: stats.Loads, LoadErrors: stats.LoadErrors, Evictions: stats.Evictions, Expirations: stats.Expirations}
	})
	jobActive := "0"
	jobDead := "1"
	if cfg.Database.Dialect == database.Postgres {
		jobActive = "FALSE"
		jobDead = "TRUE"
	}
	metrics.SetJobStatsProvider(func() observability.JobStats {
		stats := observability.JobStats{}
		statsCtx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		if err := db.QueryRowContext(statsCtx, "SELECT COUNT(*) FROM jobs WHERE dead_lettered = "+jobActive+" AND type <> 'ext_cron'").Scan(&stats.Depth); err != nil {
			return observability.JobStats{}
		}
		if err := db.QueryRowContext(statsCtx, "SELECT COUNT(*) FROM jobs WHERE lease_until IS NOT NULL AND type <> 'ext_cron'").Scan(&stats.Leased); err != nil {
			return observability.JobStats{Depth: stats.Depth}
		}
		if err := db.QueryRowContext(statsCtx, "SELECT COUNT(*) FROM jobs WHERE dead_lettered = "+jobDead+" AND type <> 'ext_cron'").Scan(&stats.DeadLettered); err != nil {
			return observability.JobStats{Depth: stats.Depth, Leased: stats.Leased}
		}
		return stats
	})
	metrics.SetDatabaseStatsProvider(func() observability.DatabaseStats {
		stats := db.Stats()
		return observability.DatabaseStats{MaxOpenConnections: stats.MaxOpenConnections, OpenConnections: stats.OpenConnections, InUseConnections: stats.InUse, IdleConnections: stats.Idle, WaitCount: stats.WaitCount, WaitDuration: stats.WaitDuration}
	})
}

type expiredSessionCleaner interface {
	DeleteExpired(context.Context, time.Time) (int64, error)
}

type sessionCleanupObserver interface {
	RecordSessionCleanup(int64)
	RecordSessionCleanupError()
}

type tenantScopedCleaner struct {
	cleaner   expiredSessionCleaner
	getScopes func() []tenant.Scope
}

func (t *tenantScopedCleaner) DeleteExpired(ctx context.Context, now time.Time) (int64, error) {
	if t.cleaner == nil {
		return 0, nil
	}
	scopes := t.getScopes()
	var total int64
	for _, scope := range scopes {
		scopedCtx := tenant.WithScope(ctx, scope)
		n, err := t.cleaner.DeleteExpired(scopedCtx, now)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

// newServeLogger logs JSON, or the readable development format in dev mode.
func newServeLogger(stderr io.Writer) *slog.Logger {
	logWriter := stderr
	if logWriter == nil {
		logWriter = io.Discard
	}
	if os.Getenv("HYDRO_DEV_MODE") == "1" {
		return slog.New(observability.DevelopmentHandler(logWriter))
	}
	return slog.New(slog.NewJSONHandler(logWriter, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

// startWorkers starts the long-running background workers of a standalone or
// FastCGI process; CGI requests run their jobs through the lazy cron instead.
func (a *serveApp) startWorkers() {
	ctx, cfg, db, modules, stderr := a.ctx, a.cfg, a.db, a.modules, a.stderr
	requireTenantScope, logger := a.requireTenantScope, a.logger
	cgiMode, metrics := a.opts.cgi, a.metrics
	if !cgiMode {
		var storeCleaner expiredSessionCleaner = a.sessionStore
		var memberCleaner expiredSessionCleaner = a.memberSessions
		if requireTenantScope {
			storeCleaner = &tenantScopedCleaner{cleaner: a.sessionStore, getScopes: a.getTenantScopes}
			if a.memberSessions != nil {
				memberCleaner = &tenantScopedCleaner{cleaner: a.memberSessions, getScopes: a.getTenantScopes}
			}
		}
		a.spawn(func() { runSessionCleanupObserved(ctx, storeCleaner, stderr, metrics) })
		if a.mobileAuthHTTP.Mobile != nil {
			var mobileCleaner expiredSessionCleaner = a.mobileAuthHTTP.Mobile
			if requireTenantScope {
				mobileCleaner = &tenantScopedCleaner{cleaner: a.mobileAuthHTTP.Mobile, getScopes: a.getTenantScopes}
			}
			a.spawn(func() { runSessionCleanup(ctx, mobileCleaner, stderr) })
		}
		if modules["members"] && memberCleaner != nil {
			a.spawn(func() { runSessionCleanup(ctx, memberCleaner, stderr) })
		}
	}
	if modules["media"] && !cgiMode {
		a.spawn(func() { runStaleMediaTempSweeper(ctx, cfg.Media.Dir, stderr) })
	}
	if modules["forms"] && a.smtpSender != nil && !cgiMode && !cfg.SafeMode {
		if modules["pages"] {
			a.mailWorker.OnSchedule = func(jobCtx context.Context, now time.Time) error {
				_, err := runAdminWeeklyDigestOnce(jobCtx, now, db, a.transactioner, adminstudiosql.Store{Dialect: cfg.Database.Dialect}, a.userStore, a.spoolStore, a.getTenantScopes(), requireTenantScope, modules["analytics"], modules["members"])
				return err
			}
		}
		a.spawn(func() { a.mailWorker.Run(ctx, 500*time.Millisecond) })
	}
	if modules["news"] && !cgiMode && !cfg.SafeMode {
		a.spawn(func() { runNewsWorker(ctx, db, a.newsWorker, metrics, stderr, a.budget.WorkerConcurrency) })
	}
	if modules["commerce"] && !cgiMode && !cfg.SafeMode {
		a.spawn(func() { runCommerceReservationSweeper(ctx, commerce.Worker{Service: a.commerceService()}, db, stderr) })
		a.spawn(func() {
			runCommerceReconciliationAlert(ctx, a.commerceService(), db, a.commercePaymentProviderName(), a.commerceNotifier(), logger, stderr)
		})
		a.spawn(func() { runCommercePendingPaymentCheck(ctx, a, a.commerceService(), db, logger) })
		a.spawn(func() {
			runCommerceRefundReminder(ctx, a.commerceService(), a.commerceNotifier(), logger, stderr)
		})
		if a.invoiceAutoIssueOnPaid() {
			if invoiceProvider := a.commerceInvoiceProvider(); invoiceProvider != nil {
				a.spawn(func() { runCommerceInvoiceWorker(ctx, a, invoiceProvider, logger, stderr) })
			}
		}
		a.startMarketingWorkers(ctx, db, logger)
	}
	if !cfg.SafeMode && !cgiMode && (modules["pages"] || modules["news"] || modules["commerce"] || (modules["collections"] && subscribesToContent(cfg.Webhooks)) || (modules["site"] && subscribesToSite(cfg.Webhooks)) || (modules["members"] && subscribesToMember(cfg.Webhooks))) {
		a.spawn(func() {
			runOutboxWorker(ctx, webhooks.Worker{DB: db, Store: outboxstore.Store{Dialect: cfg.Database.Dialect, RequireTenantScope: requireTenantScope}, GetTenantScopes: a.getTenantScopes, Dispatcher: webhooks.Dispatcher{Endpoints: a.webhookEndpoints}, WorkerID: "outbox-worker-0", Lease: time.Minute, RetryAfter: time.Minute}, stderr)
		})
	}
	if sender := a.operationalNotifier(); sender != nil && !cgiMode && !cfg.SafeMode {
		a.spawn(func() {
			worker := notify.Worker{
				DB:    db,
				Store: notify.OutboxStore{Dialect: cfg.Database.Dialect, RequireTenantScope: requireTenantScope},
				// Operational alerts go to the operator's own chat channels, so the
				// explicit allow-all checker keeps them flowing while still going
				// through the same fail-closed consent gate as every other send.
				Provider: notify.SenderProvider{
					ProviderName: "operational",
					Channels:     []notify.Channel{"telegram", "slack", "discord", "operational"},
					Sender:       sender,
				},
				ConsentChecker:      notify.AllowAllConsentChecker{},
				MaxDeliveryAttempts: 5,
				InitialBackoff:      time.Second,
				MaxBackoff:          time.Hour,
				Logger:              logger,
				GetTenantScopes:     a.getTenantScopes,
			}
			_ = worker.Run(ctx, 500*time.Millisecond)
		})
	}
	if !cfg.SafeMode && !cgiMode && modules["site"] && a.linkScanManager != nil && a.linkScanOrigin != "" {
		getTenantKeys := func() []string {
			if !requireTenantScope {
				return []string{"default"}
			}
			scopes := a.getTenantScopes()
			keys := make([]string, 0, len(scopes))
			for _, scope := range scopes {
				keys = append(keys, scope.TenantID)
			}
			return keys
		}
		a.spawn(func() {
			linkcheck.RunMonthlyDynamic(ctx, a.linkScanManager, getTenantKeys, a.linkScanOrigin, func(err error) { logger.WarnContext(ctx, "scheduled link audit could not start", "error", err) })
		})
	}
	if !cfg.SafeMode && !cgiMode {
		a.spawn(func() { runHookSchedules(ctx, cfg, a.hookCaller(), time.Now, logger) })
		if len(a.extensionApp().CronJobs()) > 0 {
			rt := a.extensionRuntime()
			a.spawn(func() { runExtensionCrons(ctx, a.extensionApp(), rt, db, cfg.Database.Dialect, time.Now, logger) })
		}
		if modules["workflows"] && a.workflowEngine != nil {
			a.spawn(func() { runWorkflowWorker(ctx, a.workflowEngine, a.getTenantScopes, requireTenantScope, logger) })
			a.spawn(func() {
				runWorkflowCronTriggers(ctx, a.workflowEngine, db, cfg.Database.Dialect, a.getTenantScopes, requireTenantScope, time.Now, logger)
			})
		}
		a.startAuditSinkAddons(ctx)
	}
	if !cgiMode && (cfg.Database.Dialect == database.SQLite || cfg.Database.Dialect == database.Postgres) {
		a.spawn(func() { database.RunWeeklyMaintenance(ctx, a.runDatabaseMaintenance) })
	}
	if a.externalStorefront != nil && a.cfg.Storefront.External.Command != "" && !cgiMode {
		a.spawn(func() { a.externalStorefront.RunSupervisor(ctx) })
	}
	if !cgiMode {
		telemetry.Start(ctx, a.spawn, a.telemetryPingConfig())
	}
	if !a.devMode && !cgiMode {
		a.startUpdateWatchdog(ctx)
		if _, _, _, enabled := resolveUpdateConfigWith(a.cfg.Update); enabled {
			a.spawn(func() { a.runAutoUpdateLoop(ctx) })
		}
		if notifier := a.operationalNotifier(); notifier != nil {
			a.spawn(func() { a.runOperationalAlarmWatcher(ctx, notifier, defaultAlarmWatchInterval, a.readiness) })
		}
	}
}

func (a *serveApp) startUpdateWatchdog(ctx context.Context) {
	dataDir := a.resolveDataDir()
	marker, err := updater.ReadPendingMarker(dataDir)
	if err != nil || marker == nil {
		return
	}
	a.spawn(func() {
		deadline := time.NewTimer(60 * time.Second)
		ticker := time.NewTicker(3 * time.Second)
		defer deadline.Stop()
		defer ticker.Stop()

		healthy := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-deadline.C:
				if a.logger != nil {
					a.logger.Error("post-update health check timed out; rolling back to .prev binary", "to_version", marker.ToVersion)
				}
				_ = updater.Rollback(marker.ExecutablePath)
				_ = updater.ClearPendingMarker(dataDir)
				if dataDir != "" {
					p := updater.LoadPolicy(dataDir)
					p.LastOutcome = "rolled_back"
					p.LastError = "health check timed out after update"
					_ = updater.SavePolicy(dataDir, p)
				}
				a.restartMu.Lock()
				a.restartExecutable = marker.ExecutablePath
				a.restartMu.Unlock()
				if a.stop != nil {
					a.stop()
				}
				return
			case <-ticker.C:
				checkCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
				readyErr := a.readiness(checkCtx)
				cancel()
				if readyErr == nil {
					healthy++
					if healthy >= 2 {
						_ = updater.ClearPendingMarker(dataDir)
						if dataDir != "" {
							p := updater.LoadPolicy(dataDir)
							p.LastOutcome = "applied"
							p.LastAppliedVersion = marker.ToVersion
							p.LastError = ""
							_ = updater.SavePolicy(dataDir, p)
						}
						if a.logger != nil {
							a.logger.Info("post-update health check verified", "version", marker.ToVersion)
						}
						return
					}
				} else {
					healthy = 0
				}
			}
		}
	})
}

func (a *serveApp) runAutoUpdateLoop(ctx context.Context) {
	jitterSec := int64(0)
	if n, err := rand.Int(rand.Reader, big.NewInt(15*60)); err == nil {
		jitterSec = n.Int64()
	}
	if jitterSec > 0 {
		timer := time.NewTimer(time.Duration(jitterSec) * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
	a.runAutoUpdateTick(ctx)
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			a.runAutoUpdateTick(ctx)
		}
	}
}

func (a *serveApp) runAutoUpdateTick(ctx context.Context) {
	dataDir := a.resolveDataDir()
	if dataDir == "" {
		return
	}
	policy := updater.LoadPolicy(dataDir)
	if policy.Channel == updater.AutoUpdateOff {
		return
	}
	manifestURL, publicKeyB64, authToken, enabled := resolveUpdateConfigWith(a.cfg.Update)
	if !enabled {
		return
	}
	pub, err := decodeUpdatePublicKey(publicKeyB64)
	if err != nil {
		return
	}
	siteHost := resolveUpdateSiteHost(a.cfg.HTTP.PublicOrigin, a.cfg.HTTP.SiteURL, a.cfg.HTTP.Domain)
	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	status, err := updater.Check(checkCtx, nil, updater.CheckOptions{
		CurrentVersion:      version,
		Edition:             edition,
		SDKVersion:          sdkVersion,
		Track:               policy.ReleaseTrack,
		CustomBuild:         isCustomBuild(),
		BuiltPlugins:        parseBuiltPluginsList(builtPlugins),
		BuiltGoVersion:      builtGoVersion,
		Runtime:             updater.DetectCurrentRuntime(a.opts.cgi),
		ManifestURL:         manifestURL,
		TrustedPublicKey:    pub,
		AuthToken:           authToken,
		SiteHost:            siteHost,
		AllowInternalMirror: a.cfg.Update.AllowPrivateHost,
	})
	cancel()
	if err != nil {
		return
	}
	ok, reason := updater.EvaluateAutoUpdate(policy, status, time.Now())
	if !ok {
		if a.logger != nil && status.UpdateAvailable {
			a.logger.Debug("auto-update skipped", "reason", reason, "latest", status.LatestVersion)
		}
		return
	}

	policy.LastAttemptAt = time.Now().UTC().Format(time.RFC3339)
	policy.LastAttemptVersion = status.LatestVersion
	_ = updater.SavePolicy(dataDir, policy)

	applyCtx, applyCancel := context.WithTimeout(ctx, 5*time.Minute)
	res, applyErr := a.applySignedUpdate(applyCtx, siteHost)
	applyCancel()
	if applyErr != nil {
		policy.LastOutcome = "failed"
		policy.LastError = applyErr.Error()
		_ = updater.SavePolicy(dataDir, policy)
		if a.logger != nil {
			a.logger.Warn("auto-update failed", "target_version", status.LatestVersion, "error", applyErr)
		}
		return
	}

	policy.LastOutcome = "applied"
	policy.LastAppliedVersion = res.Version
	policy.LastError = ""
	_ = updater.SavePolicy(dataDir, policy)
	if a.logger != nil {
		a.logger.Info("auto-update applied; restarting server", "version", res.Version)
	}
	if a.stop != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			a.stop()
		}()
	}
}

// runDatabaseMaintenance runs one weekly maintenance pass on its own
// connection and audits the result when the pages module is enabled.
func (a *serveApp) runDatabaseMaintenance(maintenanceCtx context.Context) {
	cfg, logger := a.cfg, a.logger
	maintenanceCtx, cancel := context.WithTimeout(maintenanceCtx, 30*time.Minute)
	defer cancel()
	maintenanceDB, openErr := database.OpenWithOptions(maintenanceCtx, cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(a.budget, cfg.Profile))
	if openErr != nil {
		logger.ErrorContext(maintenanceCtx, "database maintenance connection failed", "error", openErr)
		return
	}
	defer maintenanceDB.Close()
	path := ""
	if cfg.Database.Dialect == database.SQLite {
		path, openErr = sqliteDatabasePath(cfg.Database.DSN)
		if openErr != nil {
			logger.ErrorContext(maintenanceCtx, "database maintenance path unavailable", "error", openErr)
			return
		}
	}
	report, maintenanceErr := database.Maintain(maintenanceCtx, maintenanceDB, cfg.Database.Dialect, path)
	if maintenanceErr != nil {
		logger.ErrorContext(maintenanceCtx, "database maintenance failed", "dialect", cfg.Database.Dialect, "error", maintenanceErr)
		return
	}
	logger.InfoContext(maintenanceCtx, "database maintenance completed", "dialect", report.Dialect, "reclaimed_bytes", report.ReclaimedBytes, "duration", report.Duration, "wal_checkpoint_deferred", report.WALCheckpointDeferred)
	if a.auditRecorder != nil {
		target := fmt.Sprintf("dialect=%s reclaimed_bytes=%d duration=%s wal_checkpoint_deferred=%t", report.Dialect, report.ReclaimedBytes, report.Duration, report.WALCheckpointDeferred)
		if a.requireTenantScope {
			for _, scope := range a.tenantScopes {
				if auditErr := a.auditRecorder.Record(tenant.WithScope(maintenanceCtx, scope), "database.maintenance", target); auditErr != nil {
					logger.ErrorContext(maintenanceCtx, "database maintenance audit failed", "tenant", scope.TenantID, "error", auditErr)
				}
			}
		} else if auditErr := a.auditRecorder.Record(maintenanceCtx, "database.maintenance", target); auditErr != nil {
			logger.ErrorContext(maintenanceCtx, "database maintenance audit failed", "error", auditErr)
		}
	}
}

// waitForWorkers blocks until every goroutine startWorkers launched has
// returned, bounded by the same shutdown budget the HTTP server's own
// graceful shutdown uses. listen already cancelled a.ctx before returning,
// so workers should already be exiting; this only covers the gap between
// "told to stop" and "actually stopped" (a VACUUM INTO mid-flight, a
// backup upload finishing its current chunk).
func (a *serveApp) waitForWorkers() {
	done := make(chan struct{})
	go func() {
		a.workers.Wait()
		close(done)
	}()
	timeout := a.budget.ShutdownTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	select {
	case <-done:
	case <-time.After(timeout):
		if a.logger != nil {
			a.logger.Warn("background workers did not stop within the shutdown budget; exiting anyway", "timeout", timeout)
		}
	}
}
