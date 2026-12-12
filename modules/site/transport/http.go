package transport

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/analytics"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/database"
	formstore "github.com/hydrohq/hydrogo/internal/forms/sqlstore"
	"github.com/hydrohq/hydrogo/internal/geolocation"
	"github.com/hydrohq/hydrogo/internal/guards"
	"github.com/hydrohq/hydrogo/internal/mailer"
	"github.com/hydrohq/hydrogo/internal/media"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/modules/site"
)

type Route struct {
	Pattern string
	Public  bool
	Handler http.Handler
}

// PinnedSetting is a site setting fixed above the database by config.yaml or
// the environment. Source names the tier ("config.yaml" or "env") so the
// Admin UI can explain the lock.
type PinnedSetting struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

type Handler struct {
	DB            database.Executor
	Store         site.Store
	Service       *site.Service
	Redirects     *site.RedirectRegistry
	SitemapOrigin string
	// ConfigPinnedSettings are values the operator fixed in config.yaml or the
	// environment. They win over the database and cannot be edited through the
	// settings API (see internal/config/precedence.go).
	ConfigPinnedSettings map[string]PinnedSetting
	SitemapProvider      func(context.Context) ([]site.SitemapEntry, error)
	SitemapStream        site.SitemapStream
	SitemapCategories    []string
	InvalidateDiscovery  func()
	NavigationLocales    []string
	RequireTenantScope   bool

	// Forms (only when the forms module is enabled).
	FormsEnabled      bool
	AllowedForms      map[string]struct{}
	Media             *media.Service
	SubmissionLimiter security.RateLimiter
	FormViewLimiter   security.RateLimiter
	FormMetrics       analytics.FormMetrics
	VisitorHasher     *analytics.VisitorHasher
	Turnstile         interface {
		Verify(context.Context, string, string) (bool, error)
	}
	GeoResolver interface {
		ResolveRequest(*http.Request) geolocation.Location
	}
	Realtime interface {
		Publish(context.Context, realtime.Event) error
	}
}

func (h Handler) Routes() []Route {
	routes := []Route{
		{Pattern: "GET /api/v1/site/settings", Public: true, Handler: http.HandlerFunc(h.publicSettings)},
		{Pattern: "GET /api/v1/site/themes", Public: true, Handler: http.HandlerFunc(h.publicThemes)},
		{Pattern: "GET /api/v1/site/maintenance", Public: true, Handler: http.HandlerFunc(h.publicMaintenance)},
		{Pattern: "GET /api/v1/site/navigation/{locale}", Public: true, Handler: http.HandlerFunc(h.navigation)},
		{Pattern: "GET /api/v1/site/redirects", Public: true, Handler: http.HandlerFunc(h.publicRedirects)},
		{Pattern: "GET /sitemap.xml", Public: true, Handler: http.HandlerFunc(h.sitemap)},
		{Pattern: "GET /sitemap-index.xml", Public: true, Handler: http.HandlerFunc(h.sitemapIndex)},
		{Pattern: "GET /sitemap-pages.xml", Public: true, Handler: http.HandlerFunc(h.sitemapPart)},
		{Pattern: "GET /sitemap-articles.xml", Public: true, Handler: http.HandlerFunc(h.sitemapArticlePart)},

		{Pattern: "GET /api/v1/admin/site/settings", Handler: http.HandlerFunc(h.adminSettings)},
		{Pattern: "PUT /api/v1/admin/site/settings", Handler: http.HandlerFunc(h.adminSaveSettings)},
		{Pattern: "GET /api/v1/admin/site/maintenance", Handler: http.HandlerFunc(h.adminMaintenance)},
		{Pattern: "PUT /api/v1/admin/site/maintenance", Handler: http.HandlerFunc(h.adminSaveMaintenance)},
		{Pattern: "GET /api/v1/admin/site/staff-notice", Handler: http.HandlerFunc(h.adminStaffNotice)},
		{Pattern: "PUT /api/v1/admin/site/staff-notice", Handler: http.HandlerFunc(h.adminSaveStaffNotice)},
		{Pattern: "GET /api/v1/admin/site/social-links", Handler: http.HandlerFunc(h.adminSocialLinks)},
		{Pattern: "PUT /api/v1/admin/site/social-links", Handler: http.HandlerFunc(h.adminSaveSocialLinks)},
		{Pattern: "GET /api/v1/admin/site/business-profile", Handler: http.HandlerFunc(h.adminBusinessProfile)},
		{Pattern: "PUT /api/v1/admin/site/business-profile", Handler: http.HandlerFunc(h.adminSaveBusinessProfile)},
		{Pattern: "GET /api/v1/admin/site/translations/{locale}", Handler: http.HandlerFunc(h.adminTranslations)},
		{Pattern: "PUT /api/v1/admin/site/translations/{locale}", Handler: http.HandlerFunc(h.adminSaveTranslations)},
		{Pattern: "GET /api/v1/admin/site/navigation/{locale}", Handler: http.HandlerFunc(h.adminNavigation)},
		{Pattern: "PUT /api/v1/admin/site/navigation/{locale}", Handler: http.HandlerFunc(h.adminSaveNavigation)},
		{Pattern: "GET /api/v1/admin/site/redirects", Handler: http.HandlerFunc(h.adminRedirects)},
		{Pattern: "POST /api/v1/admin/site/redirects", Handler: http.HandlerFunc(h.adminCreateRedirect)},
		{Pattern: "POST /api/v1/admin/site/redirects/import", Handler: http.HandlerFunc(h.adminImportRedirects)},
		{Pattern: "PUT /api/v1/admin/site/redirects/{id}", Handler: http.HandlerFunc(h.adminUpdateRedirect)},
		{Pattern: "DELETE /api/v1/admin/site/redirects/{id}", Handler: http.HandlerFunc(h.adminDeleteRedirect)},
		{Pattern: "GET /api/v1/admin/site/not-found", Handler: http.HandlerFunc(h.adminNotFound)},
		{Pattern: "POST /api/v1/admin/site/not-found/convert", Handler: http.HandlerFunc(h.adminConvertNotFound)},
		{Pattern: "DELETE /api/v1/admin/site/not-found", Handler: http.HandlerFunc(h.adminDeleteNotFound)},
	}
	if h.FormsEnabled {
		routes = append(routes,
			Route{Pattern: "GET /api/v1/forms/{form}", Public: true, Handler: http.HandlerFunc(h.publicForm)},
			Route{Pattern: "POST /api/v1/forms/{form}/submit", Public: true, Handler: http.HandlerFunc(h.submitForm)},
			Route{Pattern: "POST /api/v1/forms/{form}/view", Public: true, Handler: http.HandlerFunc(h.recordFormView)},
			Route{Pattern: "GET /api/v1/admin/site/forms", Handler: http.HandlerFunc(h.adminForms)},
			Route{Pattern: "POST /api/v1/admin/site/forms", Handler: http.HandlerFunc(h.adminCreateForm)},
			Route{Pattern: "GET /api/v1/admin/site/forms/{id}", Handler: http.HandlerFunc(h.adminForm)},
			Route{Pattern: "PUT /api/v1/admin/site/forms/{id}", Handler: http.HandlerFunc(h.adminUpdateForm)},
			Route{Pattern: "DELETE /api/v1/admin/site/forms/{id}", Handler: http.HandlerFunc(h.adminDeleteForm)},
			Route{Pattern: "GET /api/v1/admin/site/inbox", Handler: http.HandlerFunc(h.adminInbox)},
			Route{Pattern: "GET /api/v1/admin/site/inbox/export.csv", Handler: http.HandlerFunc(h.adminInboxExportCSV)},
			Route{Pattern: "GET /api/v1/admin/site/inbox/export.xlsx", Handler: http.HandlerFunc(h.adminInboxExportXLSX)},
			Route{Pattern: "POST /api/v1/admin/site/inbox/purge", Handler: http.HandlerFunc(h.adminPurgeInbox)},
			Route{Pattern: "GET /api/v1/admin/site/inbox/{id}", Handler: http.HandlerFunc(h.adminInboxItem)},
			Route{Pattern: "PATCH /api/v1/admin/site/inbox/{id}", Handler: http.HandlerFunc(h.adminUpdateInboxItem)},
			Route{Pattern: "GET /api/v1/admin/site/inbox/{id}/notes", Handler: http.HandlerFunc(h.adminInboxNotes)},
			Route{Pattern: "POST /api/v1/admin/site/inbox/{id}/notes", Handler: http.HandlerFunc(h.adminAddInboxNote)},
		)
	}
	return routes
}

// requireSiteManage answers 403 unless the signed-in user may manage the
// site and the service is wired.
func (h Handler) requireSiteManage(w http.ResponseWriter, r *http.Request) bool {
	user := auth.UserFromContext(r.Context())
	if !auth.Can(user, auth.PermissionSiteManage) {
		api.WriteError(w, r, http.StatusForbidden, "site management permission required", nil)
		return false
	}
	if h.Service == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "site service unavailable", nil)
		return false
	}
	return true
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	return api.DecodeJSON(w, r, target, 256<<10)
}

// writeSiteError maps module errors onto the API envelope.
func writeSiteError(w http.ResponseWriter, r *http.Request, err error, message string) {
	switch {
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, formstore.ErrFormNotFound):
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
	case errors.Is(err, site.ErrIdempotencyConflict):
		api.WriteError(w, r, http.StatusConflict, message, nil)
	case errors.Is(err, site.ErrInvalidSetting), errors.Is(err, site.ErrInvalidNavigation), errors.Is(err, site.ErrInvalidRedirect), errors.Is(err, site.ErrInvalidInboxState), errors.Is(err, site.ErrInvalidSubmission), errors.Is(err, site.ErrInvalidIdempotencyKey):
		api.WriteError(w, r, http.StatusUnprocessableEntity, message, nil)
	case errors.Is(err, site.ErrStoreRequired), errors.Is(err, site.ErrRedirectStoreRequired), errors.Is(err, site.ErrLeadStoreRequired), errors.Is(err, site.ErrMailQueueRequired), errors.Is(err, site.ErrIdempotencyStoreRequired), errors.Is(err, mailer.ErrSpoolLeaseInvalid), errors.Is(err, database.ErrDatabaseRequired):
		api.WriteError(w, r, http.StatusServiceUnavailable, message, nil)
	default:
		api.WriteError(w, r, http.StatusUnprocessableEntity, message, nil)
	}
}

func randomID(prefix string) (string, error) {
	value := make([]byte, 16)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(value), nil
}

func requestIP(r *http.Request) string { return requestmeta.ClientIP(r) }

func (h Handler) publicSettings(w http.ResponseWriter, r *http.Request) {
	if database.RequireExecutor(h.DB) != nil || guards.IsNil(h.Store) {
		api.WriteError(w, r, http.StatusServiceUnavailable, "site settings unavailable", nil)
		return
	}
	settings, err := h.Store.ListPublicSettings(r.Context(), h.DB)
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "site settings unavailable", nil)
		return
	}
	result := make(map[string]string, len(settings))
	for _, setting := range settings {
		result[setting.Key] = setting.Value
	}
	// The public site must see the effective value: a setting pinned by
	// config.yaml or HYDRO_SITE_SETTINGS wins over the stored row, and one that
	// is only pinned (never stored) is still part of the answer.
	for key, pin := range h.ConfigPinnedSettings {
		if _, public := plainSettingKeys[key]; public {
			result[key] = pin.Value
		}
	}
	api.WriteData(w, http.StatusOK, result, nil)
}

func (h Handler) publicThemes(w http.ResponseWriter, r *http.Request) {
	var activeID, rawTokens string
	if database.RequireExecutor(h.DB) == nil && !guards.IsNil(h.Store) {
		if settings, err := h.Store.ListPublicSettings(r.Context(), h.DB); err == nil {
			for _, setting := range settings {
				switch setting.Key {
				case site.ThemeSettingIDKey:
					activeID = setting.Value
				case site.ThemeSettingTokensKey:
					rawTokens = setting.Value
				}
			}
		}
	}
	// A pinned theme wins over the database row, and a pinned value is served
	// even when nothing is stored, so the public site renders what the config
	// process actually uses.
	if pin, pinned := h.ConfigPinnedSettings[site.ThemeSettingIDKey]; pinned {
		activeID = pin.Value
	}
	if pin, pinned := h.ConfigPinnedSettings[site.ThemeSettingTokensKey]; pinned {
		rawTokens = pin.Value
	}
	previewID := r.URL.Query().Get("theme_preview")
	active, tokens := site.ResolveTheme(activeID, rawTokens, previewID)
	api.WriteData(w, http.StatusOK, map[string]any{
		"themes":  site.DefaultThemes(),
		"active":  active,
		"tokens":  tokens,
		"preview": strings.TrimSpace(previewID) != "" && active.ID == strings.TrimSpace(previewID),
	}, nil)
}

func (h Handler) publicMaintenance(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "site maintenance unavailable", nil)
		return
	}
	setting, found, err := h.Service.GetSetting(r.Context(), site.MaintenanceSettingKey)
	if pin, pinned := h.ConfigPinnedSettings[site.MaintenanceSettingKey]; pinned {
		// The operator pinned the maintenance state: the public endpoint must
		// answer from that value, never from a stale database row.
		setting, found, err = site.Setting{Key: site.MaintenanceSettingKey, Value: pin.Value}, true, nil
	}
	if err != nil || !found {
		api.WriteData(w, http.StatusOK, map[string]any{
			"enabled": false,
			"active":  false,
			"allowed": false,
		}, nil)
		return
	}
	m := site.MaintenanceFromSetting(setting)
	now := time.Now().UTC()
	active := m.ActiveAt(now)

	allowed := false
	previewKey := r.URL.Query().Get("preview_key")
	if previewKey == "" {
		if cookie, err := r.Cookie("hydro_maintenance_preview"); err == nil {
			previewKey = cookie.Value
		}
	}
	if previewKey != "" && m.AllowsPreviewKey(previewKey) {
		allowed = true
	}
	clientIP := requestIP(r)
	if ip := net.ParseIP(clientIP); ip != nil {
		for _, entry := range m.Allowlist {
			if entry == clientIP {
				allowed = true
				break
			}
			if _, cidr, err := net.ParseCIDR(entry); err == nil && cidr.Contains(ip) {
				allowed = true
				break
			}
		}
	}

	api.WriteData(w, http.StatusOK, map[string]any{
		"enabled":   m.Enabled,
		"active":    active,
		"allowed":   allowed,
		"headline":  m.Headline,
		"message":   m.Message,
		"starts_at": m.StartsAt,
		"ends_at":   m.EndsAt,
	}, nil)
}

func (h Handler) navigation(w http.ResponseWriter, r *http.Request) {
	if database.RequireExecutor(h.DB) != nil || guards.IsNil(h.Store) {
		api.WriteError(w, r, http.StatusServiceUnavailable, "navigation unavailable", nil)
		return
	}
	items, err := h.Store.ListNavigation(r.Context(), h.DB, r.PathValue("locale"))
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "navigation unavailable", nil)
		return
	}
	if items == nil {
		items = []site.NavigationItem{}
	}
	api.WriteData(w, http.StatusOK, items, nil)
}

type publicRedirect struct {
	Pattern    string `json:"pattern"`
	Kind       string `json:"kind"`
	TargetPath string `json:"target_path"`
	Status     int    `json:"status"`
}

// publicRedirects lists the active rules so a headless frontend can apply
// them; hit counts and ids stay private.
func (h Handler) publicRedirects(w http.ResponseWriter, r *http.Request) {
	if h.Service == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "redirects unavailable", nil)
		return
	}
	rules, err := h.Service.ListRedirectRules(r.Context(), 1000)
	if err != nil {
		writeSiteError(w, r, err, "redirects unavailable")
		return
	}
	result := make([]publicRedirect, 0, len(rules))
	for _, rule := range rules {
		result = append(result, publicRedirect{Pattern: rule.Pattern, Kind: rule.Kind, TargetPath: rule.TargetPath, Status: rule.Status})
	}
	api.WriteData(w, http.StatusOK, result, nil)
}
