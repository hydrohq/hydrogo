package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/modules/site"
)

type oauthProviderStatus struct {
	ID                string   `json:"id"`
	Label             string   `json:"label"`
	Configured        bool     `json:"configured"`
	Enabled           bool     `json:"enabled"`
	CallbackURL       string   `json:"callback_url"`
	MemberCallbackURL string   `json:"member_callback_url"`
	EnvVars           []string `json:"env_vars"`
}

var oauthProviderCatalog = []struct {
	id    string
	label string
}{
	{id: "google", label: "Google"},
	{id: "github", label: "GitHub"},
	{id: "apple", label: "Apple"},
	{id: "discord", label: "Discord"},
	{id: "microsoft", label: "Microsoft"},
	{id: "oidc", label: "Custom OIDC"},
}

func oauthSettingKey(provider string) string {
	return "auth.oauth." + provider + ".enabled"
}

func (a *serveApp) isOAuthProviderEnabled(ctx context.Context, provider string) bool {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if a.authHTTP.SocialOAuth == nil {
		return false
	}
	if _, ok := a.authHTTP.SocialOAuth.Providers[provider]; !ok {
		return false
	}
	if !a.modules["site"] || a.db == nil {
		return true
	}
	setting, found, err := a.siteStore.GetSetting(ctx, a.db, oauthSettingKey(provider))
	if err != nil || !found {
		return true
	}
	val := strings.ToLower(strings.TrimSpace(setting.Value))
	return val != "false" && val != "0" && val != "off"
}

func (a *serveApp) activeOAuthProviders(ctx context.Context) []string {
	var active []string
	for _, entry := range oauthProviderCatalog {
		if a.isOAuthProviderEnabled(ctx, entry.id) {
			active = append(active, entry.id)
		}
	}
	return active
}

func (a *serveApp) listOAuthProviderStatuses(ctx context.Context) []oauthProviderStatus {
	origin := oauthBaseOrigin(a.cfg.HTTP.PublicOrigin, a.cfg.HTTP.Address, isProductionEnvironment())
	statuses := make([]oauthProviderStatus, 0, len(oauthProviderCatalog))
	for _, entry := range oauthProviderCatalog {
		upper := strings.ToUpper(entry.id)
		var configured bool
		callbackURL := ""
		if origin != "" {
			callbackURL = origin + "/auth/oauth/" + entry.id + "/callback"
		}
		memberCallbackURL := ""
		if origin != "" {
			memberCallbackURL = origin + "/member/oauth/" + entry.id + "/callback"
		}
		if a.authHTTP.SocialOAuth != nil {
			if cfg, ok := a.authHTTP.SocialOAuth.Providers[entry.id]; ok {
				configured = true
				if cfg.RedirectURL != "" {
					callbackURL = cfg.RedirectURL
				}
			}
		}
		if a.memberOAuthHTTP != nil {
			if cfg, ok := a.memberOAuthHTTP.Providers[entry.id]; ok && cfg.RedirectURL != "" {
				memberCallbackURL = cfg.RedirectURL
			}
		}
		enabled := false
		if configured {
			enabled = a.isOAuthProviderEnabled(ctx, entry.id)
		}
		statuses = append(statuses, oauthProviderStatus{
			ID:                entry.id,
			Label:             entry.label,
			Configured:        configured,
			Enabled:           enabled,
			CallbackURL:       callbackURL,
			MemberCallbackURL: memberCallbackURL,
			EnvVars: []string{
				"HYDRO_OAUTH_" + upper + "_CLIENT_ID",
				"HYDRO_OAUTH_" + upper + "_CLIENT_SECRET",
			},
		})
	}
	return statuses
}

func (a *serveApp) adminOAuthListHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !auth.Can(user, auth.PermissionUsersManage) && !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{
		"providers": a.listOAuthProviderStatuses(r.Context()),
	}, nil)
}

func (a *serveApp) adminOAuthToggleHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !auth.Can(user, auth.PermissionUsersManage) && !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	if !a.modules["site"] || a.db == nil {
		api.WriteError(w, r, http.StatusBadRequest, "site module must be enabled to toggle OAuth providers", nil)
		return
	}
	var req struct {
		Provider string `json:"provider"`
		Enabled  bool   `json:"enabled"`
	}
	if !api.DecodeJSON(w, r, &req, 4<<10) {
		return
	}
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	validProvider := false
	for _, entry := range oauthProviderCatalog {
		if entry.id == provider {
			validProvider = true
			break
		}
	}
	if !validProvider && a.authHTTP.SocialOAuth != nil {
		if _, ok := a.authHTTP.SocialOAuth.Providers[provider]; ok {
			validProvider = true
		}
	}
	if !validProvider {
		api.WriteValidation(w, r, map[string]string{"provider": "unsupported OAuth provider"})
		return
	}
	val := "false"
	if req.Enabled {
		val = "true"
	}
	if err := a.siteStore.UpsertSetting(r.Context(), a.db, site.Setting{
		Key:       oauthSettingKey(provider),
		Value:     val,
		Public:    false,
		UpdatedAt: time.Now().UTC(),
	}); err != nil {
		api.WriteInternalError(w, r, "failed to save OAuth provider setting", err)
		return
	}
	if a.auditRecorder != nil {
		_ = a.auditRecorder.Record(r.Context(), "auth.oauth.toggled", provider+":"+val)
	}
	api.WriteData(w, http.StatusOK, map[string]any{
		"providers": a.listOAuthProviderStatuses(r.Context()),
	}, nil)
}
