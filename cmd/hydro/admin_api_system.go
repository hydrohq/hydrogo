package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/audit"
	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/backup"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/i18n"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/telemetry"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/updater"
)

const adminLocaleCookieName = i18n.AdminLocaleCookieName

func setAdminLocaleCookie(w http.ResponseWriter, locale string, secure bool) {
	http.SetCookie(w, &http.Cookie{Name: adminLocaleCookieName, Value: i18n.ResolveCatalogLocale(locale), Path: "/", MaxAge: int((365 * 24 * time.Hour).Seconds()), Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- Secure follows the secure_cookies setting (off only for plain-HTTP development); the cookie is HttpOnly and SameSite
}

// adminAccountLocaleHandler stores the admin UI language preference.
func (a *serveApp) adminAccountLocaleHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	var input struct {
		Locale string `json:"locale"`
	}
	if !api.DecodeJSON(w, r, &input, 4<<10) {
		return
	}
	locale := strings.TrimSpace(input.Locale)
	if locale == "" {
		// An empty locale clears the saved choice: follow the project default.
		http.SetCookie(w, &http.Cookie{Name: adminLocaleCookieName, Value: "", Path: "/", MaxAge: -1, Secure: a.cfg.Security.SecureCookies, HttpOnly: true, SameSite: http.SameSiteLaxMode}) // #nosec G124 -- Secure follows the secure_cookies setting (off only for plain-HTTP development); the cookie is HttpOnly and SameSite
		api.WriteData(w, http.StatusOK, map[string]any{"locale": nil}, nil)
		return
	}
	if !i18n.IsSupportedCatalogLocale(locale) {
		api.WriteValidation(w, r, map[string]string{"locale": "invalid"})
		return
	}
	setAdminLocaleCookie(w, locale, a.cfg.Security.SecureCookies)
	api.WriteData(w, http.StatusOK, map[string]string{"locale": i18n.ResolveCatalogLocale(locale)}, nil)
}

// adminI18nHandler serves the admin catalog for one locale as a flat map.
func (a *serveApp) adminI18nHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	requested := r.PathValue("locale")
	if !i18n.IsSupportedCatalogLocale(requested) {
		api.WriteError(w, r, http.StatusNotFound, "unsupported locale", nil)
		return
	}
	tenantID := ""
	if scope, err := tenant.FromContext(r.Context()); err == nil {
		tenantID = scope.TenantID
	}
	rows := i18n.CatalogRows(tenantID, requested)
	messages := make(map[string]string, len(rows))
	for _, row := range rows {
		messages[row.Key] = row.Translation
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, messages, map[string]any{"locale": i18n.ResolveCatalogLocale(requested), "supported": i18n.SupportedCatalogLocales()})
}

type adminSystemInfo struct {
	Version         string                  `json:"version"`
	GoVersion       string                  `json:"go_version"`
	Dialect         string                  `json:"dialect"`
	CapacityProfile string                  `json:"capacity_profile"`
	DevMode         bool                    `json:"dev_mode"`
	SafeMode        bool                    `json:"safe_mode"`
	Modules         map[string]bool         `json:"modules"`
	PublicOrigin    string                  `json:"public_origin,omitempty"`
	TenancyEnabled  bool                    `json:"tenancy_enabled"`
	Support         adminSupport            `json:"support"`
	StaffNotice     *adminNotice            `json:"staff_notice,omitempty"`
	Residency       *config.ResidencyConfig `json:"residency,omitempty"`
	StartedAt       time.Time               `json:"started_at"`
}

type adminSupport struct {
	Enabled     bool   `json:"enabled"`
	AgencyName  string `json:"agency_name,omitempty"`
	Email       string `json:"email,omitempty"`
	Phone       string `json:"phone,omitempty"`
	WhatsAppURL string `json:"whatsapp_url,omitempty"`
	SLABadge    string `json:"sla_badge,omitempty"`
	GuideURL    string `json:"guide_url,omitempty"`
}

type adminNotice struct {
	Message    string `json:"message"`
	Severity   string `json:"severity"`
	DismissKey string `json:"dismiss_key"`
}

// adminSystemInfoHandler describes the running instance: version, database,
// enabled modules, support contact and any active staff broadcast notice.
func (a *serveApp) adminSystemInfoHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if user == nil || !user.Active {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	cfg := a.cfg
	info := adminSystemInfo{Version: version, GoVersion: runtime.Version(), Dialect: string(cfg.Database.Dialect), CapacityProfile: string(cfg.Profile), DevMode: a.devMode, SafeMode: cfg.SafeMode, Modules: enabledOnly(a.modules), PublicOrigin: cfg.HTTP.PublicOrigin, TenancyEnabled: a.requireTenantScope, Support: adminSupport{Enabled: cfg.AdminSupport.Enabled, AgencyName: cfg.AdminSupport.AgencyName, Email: cfg.AdminSupport.Email, Phone: cfg.AdminSupport.Phone, WhatsAppURL: cfg.AdminSupport.WhatsAppURL, SLABadge: cfg.AdminSupport.SLABadge, GuideURL: cfg.AdminSupport.GuideURL}}
	if a.metrics != nil {
		info.StartedAt = a.metrics.StartedAt()
	}
	if support := adminstudio.SupportConfigFromContext(r.Context()); support.StaffNoticeActive {
		info.StaffNotice = &adminNotice{Message: support.StaffNoticeMessage, Severity: support.StaffNoticeSeverity, DismissKey: support.StaffNoticeDismissKey}
	}
	if res := effectiveResidency(cfg); !res.IsEmpty() {
		info.Residency = &res
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, info, nil)
}

func (a *serveApp) adminComplianceReportHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) || !auth.Can(user, auth.PermissionOperations) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	tenantID := a.currentWorkspaceTenantID(r)
	report, err := buildComplianceReport(r.Context(), a.cfg, a.db, tenantID)
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "failed to build compliance report", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, report, nil)
}

// adminSystemMetricsHandler exposes the in-process runtime snapshot.
func (a *serveApp) adminSystemMetricsHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) || !auth.Can(user, auth.PermissionOperations) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, a.metrics.Snapshot(), nil)
}

// adminSystemHealthHandler runs the readiness check the load balancer uses
// and reports the outcome as JSON.
func (a *serveApp) adminSystemHealthHandler(ready func(context.Context) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := auth.UserFromContext(r.Context())
		if !activePlatformAdmin(user) {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		status := map[string]any{"ok": true, "checked_at": time.Now().UTC()}
		readinessFailed := false
		if ready != nil {
			checkCtx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			defer cancel()
			if err := ready(checkCtx); err != nil {
				readinessFailed = true
				status["ok"] = false
				status["error"] = err.Error()
			}
		}
		if auditstore.ChainEnabled() {
			store := auditstore.Store{DB: a.db, Dialect: a.cfg.Database.Dialect, RequireTenantScope: a.requireTenantScope}
			service := audit.Service{Store: store, DB: a.db, Dialect: a.cfg.Database.Dialect, RequireTenantScope: a.requireTenantScope}
			tenantID := ""
			if scope, err := tenant.FromContext(r.Context()); err == nil {
				tenantID = scope.TenantID
			}
			res, err := service.VerifyAuditChain(r.Context(), tenantID)
			if err != nil || !res.Valid {
				readinessFailed = true
				status["ok"] = false
				status["audit_chain"] = map[string]any{
					"valid":    false,
					"problems": res.Problems,
				}
			} else {
				status["audit_chain"] = map[string]any{
					"valid": true,
					"links": res.TotalLinks,
				}
			}
		}
		status["alarms"] = a.evaluateOperationalAlarms(r.Context(), readinessFailed)
		w.Header().Set("Cache-Control", "no-store")
		api.WriteData(w, http.StatusOK, status, nil)
	}
}

type adminClientError struct {
	Message   string `json:"message"`
	Stack     string `json:"stack"`
	URL       string `json:"url"`
	UserAgent string `json:"user_agent"`
}

// adminClientErrorHandler records browser-side failures next to the server
// logs so one request id links both sides.
func (a *serveApp) adminClientErrorHandler(limiter security.RateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := auth.UserFromContext(r.Context())
		if user == nil || !user.Active {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return
		}
		if !security.AllowForRequest(limiter, r.Context(), "client-errors:"+user.ID) {
			api.WriteError(w, r, http.StatusTooManyRequests, "too many error reports", nil)
			return
		}
		var input adminClientError
		if !api.DecodeJSON(w, r, &input, 64<<10) {
			return
		}
		input.Message = strings.TrimSpace(input.Message)
		if input.Message == "" || len(input.Message) > 2000 {
			api.WriteValidation(w, r, map[string]string{"message": "invalid"})
			return
		}
		if len(input.Stack) > 16000 {
			input.Stack = input.Stack[:16000]
		}
		logger := a.logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("admin client error", "request_id", security.RequestIDFromContext(r.Context()), "user_id", user.ID, "message", input.Message, "url", input.URL, "user_agent", input.UserAgent, "stack", input.Stack)
		w.WriteHeader(http.StatusAccepted)
	}
}

// adminSystemUpdatesHandler reports current version, runtime mode (standalone,
// cgi, docker), and signed update availability when configured.
func (a *serveApp) adminSystemUpdatesHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	rt := updater.DetectCurrentRuntime(false)
	manifestURL, publicKeyB64, authToken, enabled := resolveUpdateConfigWith(a.cfg.Update)
	siteHost := resolveUpdateSiteHost(a.cfg.HTTP.PublicOrigin, a.cfg.HTTP.SiteURL, a.cfg.HTTP.Domain, r.Host)
	policy := updater.LoadPolicy(a.resolveDataDir())
	plugins := parseBuiltPluginsList(builtPlugins)
	custom := isCustomBuild()

	status := updater.UpdateStatus{
		CurrentVersion: version,
		LatestVersion:  version,
		ReleaseTrack:   policy.ReleaseTrack,
		Edition:        edition,
		CustomBuild:    custom,
		BuiltPlugins:   plugins,
		BuiltGoVersion: builtGoVersion,
		RuntimeMode:    rt,
		CanSelfUpdate:  rt != updater.RuntimeDocker && !custom,
		CheckedAt:      time.Now().UTC().Format(time.RFC3339),
	}
	if custom {
		status.RebuildCommand = updater.BuildCustomRebuildCommand("", plugins)
		status.Reason = fmt.Sprintf("Custom binary (custom_build=true) with compiled Go plugins; stock binary overwrite is locked. Rebuild with: %s", status.RebuildCommand)
	} else if rt == updater.RuntimeDocker {
		status.Reason = "In-place updates are disabled inside containers; pull the new container image instead."
	}
	if enabled {
		tokenHash := sha256.Sum256([]byte(authToken))
		cacheKey := manifestURL + "|" + publicKeyB64 + "|" + hex.EncodeToString(tokenHash[:]) + "|" + siteHost + "|" + string(policy.ReleaseTrack)
		forceRefresh := r.URL.Query().Get("refresh") == "1"
		if !forceRefresh {
			a.updateCacheMu.Lock()
			if a.updateCacheKey == cacheKey && !a.updateCacheAt.IsZero() && time.Since(a.updateCacheAt) < 10*time.Minute {
				status = a.updateCacheStatus
				a.updateCacheMu.Unlock()
				w.Header().Set("Cache-Control", "private, no-store")
				api.WriteData(w, http.StatusOK, status, nil)
				return
			}
			a.updateCacheMu.Unlock()
		}
		if pub, err := decodeUpdatePublicKey(publicKeyB64); err == nil {
			if checked, err := updater.Check(r.Context(), nil, updater.CheckOptions{
				CurrentVersion:      version,
				Edition:             edition,
				SDKVersion:          sdkVersion,
				Track:               policy.ReleaseTrack,
				CustomBuild:         custom,
				BuiltPlugins:        plugins,
				BuiltGoVersion:      builtGoVersion,
				Runtime:             rt,
				ManifestURL:         manifestURL,
				TrustedPublicKey:    pub,
				AuthToken:           authToken,
				SiteHost:            siteHost,
				AllowInternalMirror: a.cfg.Update.AllowPrivateHost,
			}); err == nil {
				status = checked
				a.updateCacheMu.Lock()
				a.updateCacheKey = cacheKey
				a.updateCacheStatus = checked
				a.updateCacheAt = time.Now()
				a.updateCacheMu.Unlock()
			} else {
				status.Reason = err.Error()
			}
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, status, nil)
}

var errUpdateMigrationFailed = errors.New("migration failed after update, rolled back")

func (a *serveApp) resolveDataDir() string {
	if d := strings.TrimSpace(a.cfg.Media.Dir); d != "" {
		return filepath.Dir(d)
	}
	return ""
}

func (a *serveApp) buildUpdateMigrateCommand(ctx context.Context, exePath string) *exec.Cmd {
	args := []string{"migrate"}
	cfgPath := ""
	if a.opts.runtime.configPath != nil {
		cfgPath = strings.TrimSpace(*a.opts.runtime.configPath)
	}
	if cfgPath != "" {
		args = append(args, "--config", cfgPath)
	}
	if a.cfg.Database.Dialect != "" {
		args = append(args, "--database-dialect", string(a.cfg.Database.Dialect))
	}
	if a.cfg.Profile != "" {
		args = append(args, "--capacity-profile", string(a.cfg.Profile))
	}
	// Only pass --database-dsn when the child process will not already receive
	// the DSN from HYDRO_DATABASE_DSN or from the config file; passing it alongside
	// either source triggers config.Load's "multiple secret sources" error.
	hasEnvDSN := strings.TrimSpace(os.Getenv("HYDRO_DATABASE_DSN")) != ""
	hasFlagDSN := a.opts.runtime.databaseDSN != nil && strings.TrimSpace(*a.opts.runtime.databaseDSN) != ""
	needsFlagDSN := !hasEnvDSN && (hasFlagDSN || a.opts.zeroConfig || cfgPath == "")
	if needsFlagDSN && strings.TrimSpace(a.cfg.Database.DSN) != "" {
		args = append(args, "--database-dsn", a.cfg.Database.DSN)
	}
	return exec.CommandContext(ctx, exePath, args...) // #nosec G204 -- verified signed binary path
}

func (a *serveApp) validateUpgradeConfigPreflight() error {
	if a.opts.runtime.configPath == nil {
		return nil
	}
	cfgPath := strings.TrimSpace(*a.opts.runtime.configPath)
	if cfgPath == "" {
		return nil
	}
	if _, err := config.Load(cfgPath, os.LookupEnv, config.Overrides{}); err != nil {
		return fmt.Errorf("config preflight failed before update: %w", err)
	}
	return nil
}

func (a *serveApp) runPreMigrationSnapshot(ctx context.Context, dataDir, targetVersion string, required bool) error {
	if a.db == nil || dataDir == "" {
		if required {
			return errors.New("pre-migration backup required but data directory or database is unavailable")
		}
		return nil
	}
	safeVer := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(targetVersion)
	stamp := time.Now().UTC().Format("20060102-150405")
	switch a.cfg.Database.Dialect {
	case database.SQLite:
		if strings.Contains(a.cfg.Database.DSN, ":memory:") {
			return nil
		}
		backupDir := filepath.Join(dataDir, "backups")
		if realDir, evalErr := filepath.EvalSymlinks(dataDir); evalErr == nil {
			backupDir = filepath.Join(realDir, "backups")
		}
		snapPath := filepath.Join(backupDir, fmt.Sprintf("pre-update-%s-%s.db", safeVer, stamp))
		return backup.SnapshotSQLiteFile(ctx, a.db, snapPath)
	case database.Postgres:
		tools, err := backup.LocatePostgresTools()
		if err != nil {
			return err
		}
		snapPath := filepath.Join(dataDir, "backups", fmt.Sprintf("pre-update-%s-%s.dump", safeVer, stamp))
		if err := os.MkdirAll(filepath.Dir(snapPath), 0o750); err != nil {
			return err
		}
		return tools.Dump(ctx, a.cfg.Database.DSN, snapPath)
	case database.MySQL:
		tools, err := backup.LocateMySQLTools()
		if err != nil {
			return err
		}
		snapPath := filepath.Join(dataDir, "backups", fmt.Sprintf("pre-update-%s-%s.sql", safeVer, stamp))
		if err := os.MkdirAll(filepath.Dir(snapPath), 0o750); err != nil {
			return err
		}
		return tools.Dump(ctx, a.cfg.Database.DSN, snapPath)
	default:
		if required {
			return fmt.Errorf("pre-migration backup unsupported for dialect %s", a.cfg.Database.Dialect)
		}
		return nil
	}
}

var (
	errUpdateInProgress = errors.New("an update is already in progress")
	updateApplyMu       sync.Mutex
)

func (a *serveApp) applySignedUpdate(ctx context.Context, siteHost string) (updater.ApplyResult, error) {
	if !updateApplyMu.TryLock() {
		return updater.ApplyResult{}, errUpdateInProgress
	}
	defer updateApplyMu.Unlock()
	if isCustomBuild() {
		return updater.ApplyResult{}, fmt.Errorf("%w: rebuild with %s", updater.ErrCustomBuildLocked, updater.BuildCustomRebuildCommand("", parseBuiltPluginsList(builtPlugins)))
	}
	if err := a.validateUpgradeConfigPreflight(); err != nil {
		return updater.ApplyResult{}, err
	}
	manifestURL, publicKeyB64, authToken, enabled := resolveUpdateConfigWith(a.cfg.Update)
	if !enabled {
		return updater.ApplyResult{}, errors.New("update manifest not configured")
	}
	pub, err := decodeUpdatePublicKey(publicKeyB64)
	if err != nil {
		return updater.ApplyResult{}, err
	}
	exePath, err := os.Executable()
	if err != nil {
		return updater.ApplyResult{}, errors.New("cannot resolve executable")
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	dataDir := a.resolveDataDir()
	policy := updater.LoadPolicy(dataDir)
	rt := updater.DetectCurrentRuntime(a.opts.cgi)
	checkOpts := updater.CheckOptions{
		CurrentVersion:      version,
		Edition:             edition,
		SDKVersion:          sdkVersion,
		Track:               policy.ReleaseTrack,
		CustomBuild:         isCustomBuild(),
		BuiltPlugins:        parseBuiltPluginsList(builtPlugins),
		BuiltGoVersion:      builtGoVersion,
		Runtime:             rt,
		ManifestURL:         manifestURL,
		TrustedPublicKey:    pub,
		AuthToken:           authToken,
		SiteHost:            siteHost,
		AllowInternalMirror: a.cfg.Update.AllowPrivateHost,
	}
	checkedStatus, checkErr := updater.Check(ctx, nil, checkOpts)
	if checkErr != nil {
		return updater.ApplyResult{}, checkErr
	}
	res, err := updater.Apply(ctx, nil, updater.ApplyOptions{
		CheckOptions:   checkOpts,
		ExecutablePath: exePath,
	})
	if err != nil {
		return updater.ApplyResult{}, err
	}

	if snapErr := a.runPreMigrationSnapshot(ctx, dataDir, res.Version, checkedStatus.RequiresBackup); snapErr != nil {
		if checkedStatus.RequiresBackup {
			_ = updater.Rollback(exePath)
			return updater.ApplyResult{}, fmt.Errorf("pre-migration backup failed (rolled back): %w", snapErr)
		}
		if a.logger != nil {
			a.logger.WarnContext(ctx, "pre-update backup failed (continuing)", "error", snapErr)
		}
	}

	// Run migrations with the new binary using a detached context so a closed
	// browser tab cannot abort mid-migration; rollback if migrations fail.
	migCtx, cancelMig := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Minute)
	defer cancelMig()
	if out, migErr := a.buildUpdateMigrateCommand(migCtx, exePath).CombinedOutput(); migErr != nil {
		_ = updater.Rollback(exePath)
		return updater.ApplyResult{}, fmt.Errorf("%w: %v", errUpdateMigrationFailed, errors.Join(migErr, errors.New(string(out))))
	}

	_ = updater.WritePendingMarker(dataDir, updater.PendingUpdateMarker{
		FromVersion:    version,
		ToVersion:      res.Version,
		ExecutablePath: exePath,
		BackupPath:     res.BackupPath,
		AppliedAt:      time.Now().UTC().Format(time.RFC3339),
	})

	a.restartMu.Lock()
	a.restartExecutable = exePath
	a.restartMu.Unlock()
	return res, nil
}

// adminSystemUpdatesApplyHandler verifies and applies a signed binary update,
// runs database migrations with the new binary, and schedules a graceful re-exec.
func (a *serveApp) adminSystemUpdatesApplyHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	var payload struct {
		Confirm bool `json:"confirm"`
	}
	if !api.DecodeJSON(w, r, &payload, 4<<10) {
		return
	}
	if !payload.Confirm {
		api.WriteValidation(w, r, map[string]string{"confirm": "must be true"})
		return
	}
	siteHost := resolveUpdateSiteHost(a.cfg.HTTP.PublicOrigin, a.cfg.HTTP.SiteURL, a.cfg.HTTP.Domain, r.Host)
	res, err := a.applySignedUpdate(r.Context(), siteHost)
	if err != nil {
		if errors.Is(err, errUpdateInProgress) {
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
			return
		}
		if errors.Is(err, errUpdateMigrationFailed) {
			api.WriteInternalError(w, r, "migration failed after update, rolled back", err)
			return
		}
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}

	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusAccepted, map[string]any{
		"version":    res.Version,
		"runtime":    res.Runtime,
		"restarting": !a.opts.cgi,
	}, nil)

	if !a.opts.cgi && a.stop != nil {
		go func() {
			time.Sleep(250 * time.Millisecond)
			a.stop()
		}()
	}
}

// adminSystemUpdatesPolicyHandler returns the current optional auto-update policy.
func (a *serveApp) adminSystemUpdatesPolicyHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, updater.LoadPolicy(a.resolveDataDir()), nil)
}

// adminSystemUpdatesPolicySetHandler updates the optional auto-update policy and maintenance window.
func (a *serveApp) adminSystemUpdatesPolicySetHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	var payload struct {
		Channel         string `json:"channel"`
		ReleaseTrack    string `json:"release_track"`
		WindowStartHour *int   `json:"window_start_hour"`
		WindowEndHour   *int   `json:"window_end_hour"`
	}
	if !api.DecodeJSON(w, r, &payload, 4<<10) {
		return
	}
	ch, ok := updater.NormalizeAutoUpdateChannel(payload.Channel)
	if !ok {
		api.WriteValidation(w, r, map[string]string{"channel": "must be off, patch, or minor"})
		return
	}
	dataDir := a.resolveDataDir()
	cur := updater.LoadPolicy(dataDir)
	if cur.EnvLocked {
		api.WriteError(w, r, http.StatusConflict, "auto-update policy is locked by HYDRO_AUTO_UPDATE", nil)
		return
	}
	if strings.TrimSpace(payload.ReleaseTrack) != "" {
		tr, ok := updater.NormalizeReleaseTrack(payload.ReleaseTrack)
		if !ok {
			api.WriteValidation(w, r, map[string]string{"release_track": "must be stable, beta, or alpha"})
			return
		}
		if cur.TrackEnvLocked && tr != cur.ReleaseTrack {
			api.WriteError(w, r, http.StatusConflict, "release track is locked by HYDRO_UPDATE_TRACK", nil)
			return
		}
		cur.ReleaseTrack = tr
	}
	cur.Channel = ch
	if payload.WindowStartHour != nil {
		if *payload.WindowStartHour < 0 || *payload.WindowStartHour > 23 {
			api.WriteValidation(w, r, map[string]string{"window_start_hour": "must be between 0 and 23"})
			return
		}
		cur.WindowStartHour = *payload.WindowStartHour
	}
	if payload.WindowEndHour != nil {
		if *payload.WindowEndHour < 0 || *payload.WindowEndHour > 23 {
			api.WriteValidation(w, r, map[string]string{"window_end_hour": "must be between 0 and 23"})
			return
		}
		cur.WindowEndHour = *payload.WindowEndHour
	}
	if err := updater.SavePolicy(dataDir, cur); err != nil {
		api.WriteInternalError(w, r, "save auto-update policy failed", err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, updater.LoadPolicy(dataDir), nil)
}

func (a *serveApp) telemetryPingConfig() telemetry.PingConfig {
	dataDir := a.resolveDataDir()
	rt := string(updater.DetectCurrentRuntime(a.opts.cgi))
	tenancy := "single"
	if a.requireTenantScope || a.cfg.Tenancy.Enabled {
		tenancy = "multi"
	}
	return telemetry.PingConfig{
		DataDir:   dataDir,
		Version:   version,
		Edition:   edition,
		Runtime:   rt,
		Dialect:   string(a.cfg.Database.Dialect),
		Env:       telemetry.DetectEnvironment(a.devMode, a.cfg.HTTP.PublicOrigin, a.cfg.HTTP.Address, rt),
		Tenancy:   tenancy,
		Modules:   sortedModuleNames(a.modules),
		StartedAt: a.startedAt,
		MetricsProvider: func() (uint64, int64, int64) {
			if a.metrics == nil {
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				return ms.HeapInuse, 0, 0
			}
			snap := a.metrics.Snapshot()
			return snap.HeapInUseBytes, int64(snap.Requests), int64(snap.Errors5xx) // #nosec G115 -- bounded telemetry counters
		},
	}
}

// adminSystemTelemetryHandler returns current consent state and the exact live payload preview.
func (a *serveApp) adminSystemTelemetryHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	cfg := a.telemetryPingConfig()
	state, envLocked := telemetry.PreferenceState(cfg.DataDir)
	preview := telemetry.BuildPayload(cfg)
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{
		"state":           state,
		"enabled":         state == telemetry.StateEnabled,
		"env_locked":      envLocked,
		"endpoint":        telemetry.Endpoint(""),
		"preview_payload": preview,
	}, nil)
}

// adminSystemTelemetrySetHandler updates explicit opt-in consent and optionally deletes past telemetry.
func (a *serveApp) adminSystemTelemetrySetHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	var payload struct {
		Enabled    bool `json:"enabled"`
		DeletePast bool `json:"delete_past"`
	}
	if !api.DecodeJSON(w, r, &payload, 4<<10) {
		return
	}
	cfg := a.telemetryPingConfig()
	if _, locked := telemetry.PreferenceState(cfg.DataDir); locked {
		api.WriteError(w, r, http.StatusConflict, "telemetry preference is locked by environment variable", nil)
		return
	}
	if err := telemetry.SetPreference(cfg.DataDir, payload.Enabled); err != nil {
		api.WriteInternalError(w, r, "save telemetry preference failed", err)
		return
	}
	if payload.Enabled {
		baseCtx := context.WithoutCancel(r.Context())
		go func() {
			ctx, cancel := context.WithTimeout(baseCtx, 6*time.Second)
			defer cancel()
			_ = telemetry.SendPing(ctx, nil, telemetry.Endpoint(""), telemetry.BuildPayload(cfg))
		}()
	} else if payload.DeletePast {
		installID := telemetry.ResolveInstallID(cfg.DataDir)
		if err := telemetry.DeleteRecord(r.Context(), nil, telemetry.Endpoint(""), installID); err != nil {
			api.WriteError(w, r, http.StatusBadGateway, err.Error(), nil)
			return
		}
	}
	state, envLocked := telemetry.PreferenceState(cfg.DataDir)
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{
		"state":           state,
		"enabled":         state == telemetry.StateEnabled,
		"env_locked":      envLocked,
		"deleted_past":    !payload.Enabled && payload.DeletePast,
		"preview_payload": telemetry.BuildPayload(cfg),
	}, nil)
}
