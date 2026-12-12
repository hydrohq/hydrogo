package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/mcp"
)

type aiAccessTokenItem struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Prefix     string   `json:"prefix"`
	Scopes     []string `json:"scopes"`
	CreatedAt  string   `json:"created_at"`
	LastUsedAt string   `json:"last_used_at,omitempty"`
	ExpiresAt  string   `json:"expires_at,omitempty"`
}

type aiAccessAuditItem struct {
	ID        string `json:"id"`
	At        string `json:"at"`
	Actor     string `json:"actor"`
	Action    string `json:"action"`
	Resource  string `json:"resource"`
	Target    string `json:"target"`
	RequestID string `json:"request_id,omitempty"`
}

type aiAccessOverview struct {
	EndpointURL     string              `json:"endpoint_url"`
	ProtocolVersion string              `json:"protocol_version"`
	AuthRequired    bool                `json:"auth_required"`
	ClientConfigs   map[string]string   `json:"client_configs"`
	Tools           []mcp.ToolSummary   `json:"tools"`
	Tokens          []aiAccessTokenItem `json:"tokens"`
	AuditEntries    []aiAccessAuditItem `json:"audit_entries"`
}

func (a *serveApp) resolveMCPEndpointURL(r *http.Request) string {
	origin := strings.TrimSpace(a.cfg.HTTP.PublicOrigin)
	if origin == "" && r != nil && strings.TrimSpace(r.Host) != "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
			scheme = "https"
		}
		origin = scheme + "://" + strings.TrimSpace(r.Host)
	}
	if origin == "" {
		origin = "http://127.0.0.1:8080"
	}
	return strings.TrimRight(origin, "/") + "/api/v1/mcp"
}

func buildMCPClientConfigs(endpointURL string) map[string]string {
	format := func(v any) string {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return "{}"
		}
		return string(b)
	}
	httpServer := map[string]any{
		"mcpServers": map[string]any{
			"hydrogo": map[string]any{
				"url": endpointURL,
				"headers": map[string]string{
					"Authorization": "Bearer <YOUR_HYDRO_TOKEN>",
				},
			},
		},
	}
	claudeCode := map[string]any{
		"mcpServers": map[string]any{
			"hydrogo": map[string]any{
				"type": "http",
				"url":  endpointURL,
				"headers": map[string]string{
					"Authorization": "Bearer <YOUR_HYDRO_TOKEN>",
				},
			},
		},
	}
	stdioBridge := map[string]any{
		"mcpServers": map[string]any{
			"hydrogo": map[string]any{
				"command": "hydro",
				"args":    []string{"mcp", "--config", "config.yaml"},
			},
		},
	}
	return map[string]string{
		"antigravity":    format(httpServer),
		"cursor":         format(httpServer),
		"claude_code":    format(claudeCode),
		"claude_desktop": format(stdioBridge),
	}
}

func (a *serveApp) adminAIAccessHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}

	endpointURL := a.resolveMCPEndpointURL(r)
	tokens := make([]aiAccessTokenItem, 0)
	if a.authSvc != nil {
		seen := make(map[string]struct{})
		appendToken := func(tok auth.APIToken) {
			if tok.RevokedAt != nil {
				return
			}
			if _, exists := seen[tok.ID]; exists {
				return
			}
			seen[tok.ID] = struct{}{}
			item := aiAccessTokenItem{
				ID:        tok.ID,
				Name:      tok.Name,
				Kind:      string(tok.Kind),
				Prefix:    tok.Prefix,
				Scopes:    append([]string(nil), tok.Scopes...),
				CreatedAt: tok.CreatedAt.UTC().Format("2006-01-02T15:04:05Z"),
			}
			if tok.LastUsedAt != nil {
				item.LastUsedAt = tok.LastUsedAt.UTC().Format("2006-01-02T15:04:05Z")
			}
			if tok.ExpiresAt != nil {
				item.ExpiresAt = tok.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z")
			}
			tokens = append(tokens, item)
		}
		if keys, err := a.authSvc.ListAPIKeys(r.Context()); err == nil {
			for _, k := range keys {
				appendToken(k)
			}
		}
		if personal, err := a.authSvc.ListAPITokens(r.Context(), user.ID); err == nil {
			for _, p := range personal {
				appendToken(p)
			}
		}
	}

	auditEntries := make([]aiAccessAuditItem, 0)
	if a.db != nil {
		explorer := auditstore.Store{
			DB:                 a.db,
			Dialect:            a.cfg.Database.Dialect,
			RequireTenantScope: a.requireTenantScope,
		}
		if result, err := explorer.Explore(r.Context(), auditstore.ExplorerFilter{Limit: 100}); err == nil {
			for _, ev := range result.Events {
				if !isAIAccessAuditEvent(ev.Action, ev.ActorEmail, ev.BeforeJSON, ev.AfterJSON) {
					continue
				}
				actor := ev.ActorEmail
				if actor == "" {
					actor = "ai_agent"
				}
				auditEntries = append(auditEntries, aiAccessAuditItem{
					ID:        ev.ID,
					At:        ev.CreatedAt,
					Actor:     actor,
					Action:    ev.Action,
					Resource:  ev.ResourceType,
					Target:    ev.TargetID,
					RequestID: ev.RequestID,
				})
				if len(auditEntries) >= 50 {
					break
				}
			}
		}
	}

	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, aiAccessOverview{
		EndpointURL:     endpointURL,
		ProtocolVersion: "2025-03-26",
		AuthRequired:    a.authSvc != nil,
		ClientConfigs:   buildMCPClientConfigs(endpointURL),
		Tools:           mcp.CatalogSummary(a.modules["workflows"]),
		Tokens:          tokens,
		AuditEntries:    auditEntries,
	}, nil)
}

func isAIAccessAuditEvent(action, actorEmail, beforeJSON, afterJSON string) bool {
	if strings.Contains(afterJSON, `"ai_agent"`) || strings.Contains(beforeJSON, `"ai_agent"`) {
		return true
	}
	if strings.HasPrefix(action, "mcp.") || strings.HasPrefix(action, "ai_access.") || action == "content_type.defined" {
		return true
	}
	return auth.IsServiceAccountEmail(actorEmail)
}

func (a *serveApp) adminAIAccessRevokeTokenHandler(w http.ResponseWriter, r *http.Request) {
	user := auth.UserFromContext(r.Context())
	if !activePlatformAdmin(user) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	if a.authSvc == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "authentication service is unavailable", nil)
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "token id is required", nil)
		return
	}
	if err := a.authSvc.RevokeAPIToken(r.Context(), id, ""); err != nil {
		if errors.Is(err, auth.ErrAPITokenNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "token not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to revoke token", nil)
		return
	}
	if a.auditRecorder != nil {
		_ = a.auditRecorder.Record(r.Context(), "ai_access.token.revoked", id)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"revoked": true, "id": id}, nil)
}
