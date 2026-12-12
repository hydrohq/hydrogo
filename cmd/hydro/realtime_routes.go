package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func (a *serveApp) realtimeRoutes() []router.Route {
	if a == nil || a.realtimeHub == nil {
		return nil
	}
	return []router.Route{
		{Pattern: "GET /api/v1/realtime/events", Access: router.Public, Handler: http.HandlerFunc(a.handleRealtimeSSE)},
		{Pattern: "GET /api/v1/realtime/ws", Access: router.Public, Handler: http.HandlerFunc(a.handleRealtimeWS)},
	}
}

func (a *serveApp) handleRealtimeSSE(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "method not allowed", nil)
		return
	}
	tenantID, topics, ok := a.authorizeRealtimeRequest(w, r)
	if !ok {
		return
	}
	realtime.ServeAuthorizedSSE(w, r, a.realtimeHub, tenantID, topics)
}

func (a *serveApp) handleRealtimeWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "method not allowed", nil)
		return
	}
	tenantID, topics, ok := a.authorizeRealtimeRequest(w, r)
	if !ok {
		return
	}
	realtime.ServeAuthorizedWebSocket(w, r, a.realtimeHub, tenantID, topics, a.realtimeAllowedOrigins())
}

func (a *serveApp) authorizeRealtimeRequest(w http.ResponseWriter, r *http.Request) (string, []string, bool) {
	tenantID := tenantIDFromContext(r.Context())
	if a.requireTenantScope {
		scope, err := tenant.Require(r.Context())
		if err != nil {
			api.WriteError(w, r, http.StatusForbidden, "tenant scope required", nil)
			return "", nil, false
		}
		tenantID = scope.TenantID
	}

	topics, err := realtime.ParseChannelsParam(r.URL.Query().Get("channels"))
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return "", nil, false
	}

	principal := a.resolveRealtimePrincipal(r)
	contentPrincipal := a.toContentPrincipal(principal)
	defs := a.contentTypesForContext(r.Context())

	allowContent := func(collectionID string) bool {
		for _, def := range defs {
			if def.ID != collectionID {
				continue
			}
			if !def.Realtime || (!def.Public && def.AccessRules == nil) {
				return false
			}
			rule := collectionSearchReadRule(def)
			if rule == "" {
				return def.Public
			}
			return ruleAllowsCollectionPrecheck(rule, contentPrincipal)
		}
		return false
	}

	for _, topic := range topics {
		if !realtime.AuthorizeTopic(principal, topic, allowContent) {
			if !principal.Authenticated {
				api.WriteError(w, r, http.StatusUnauthorized, "authentication required for channel "+topic, nil)
				return "", nil, false
			}
			api.WriteError(w, r, http.StatusForbidden, "subscription forbidden for channel "+topic, nil)
			return "", nil, false
		}
	}
	return tenantID, topics, true
}

func (a *serveApp) resolveRealtimePrincipal(r *http.Request) realtime.ChannelPrincipal {
	if user := auth.UserFromContext(r.Context()); user != nil && user.Active {
		return realtime.ChannelPrincipal{
			Authenticated: true,
			IsAdmin:       user.Role == auth.RoleAdmin,
			IsStaff:       user.Role == auth.RoleAdmin || user.Role == auth.RoleEditor || user.Role == auth.RoleViewer,
			UserID:        user.ID,
			Role:          string(user.Role),
		}
	}
	if a.authSvc != nil {
		if credential, isToken := auth.APITokenFromRequest(r); isToken {
			if user, token, err := a.authSvc.ValidateAPIToken(r.Context(), credential); err == nil && user != nil && user.Active {
				isAdmin := token.Kind != auth.APITokenKey && user.Role == auth.RoleAdmin
				return realtime.ChannelPrincipal{
					Authenticated: true,
					IsAdmin:       isAdmin,
					IsStaff:       true,
					UserID:        user.ID,
					Role:          string(user.Role),
				}
			}
		} else if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
			if _, user, err := a.authSvc.ValidateSession(r.Context(), cookie.Value); err == nil && user != nil && user.Active {
				return realtime.ChannelPrincipal{
					Authenticated: true,
					IsAdmin:       user.Role == auth.RoleAdmin,
					IsStaff:       true,
					UserID:        user.ID,
					Role:          string(user.Role),
				}
			}
		}
	}
	if member, ok := a.authenticateExtensionMember(r); ok && member != nil {
		return realtime.ChannelPrincipal{
			Authenticated: true,
			IsMember:      true,
			MemberID:      member.ID,
			Role:          "member",
		}
	}
	return realtime.ChannelPrincipal{}
}

func (a *serveApp) toContentPrincipal(p realtime.ChannelPrincipal) contenttypes.Principal {
	if !p.Authenticated {
		return contenttypes.Principal{Anonymous: true}
	}
	return contenttypes.Principal{
		ID:       firstNonEmpty(p.UserID, p.MemberID),
		Role:     p.Role,
		IsAdmin:  p.IsAdmin,
		IsMember: p.IsMember,
	}
}

func (a *serveApp) realtimeAllowedOrigins() []string {
	origins := append([]string(nil), a.cfg.Security.PublicAPIOrigins...)
	if strings.TrimSpace(a.cfg.HTTP.PublicOrigin) != "" {
		origins = append(origins, strings.TrimSpace(a.cfg.HTTP.PublicOrigin))
	}
	return origins
}

type extensionRealtimePublisher struct {
	app *serveApp
}

func (p extensionRealtimePublisher) Publish(ctx context.Context, channel string, payload any) error {
	if p.app == nil || p.app.realtimeHub == nil {
		return nil
	}
	topic := strings.ToLower(strings.TrimSpace(channel))
	if !realtime.ValidTopic(topic) {
		return &invalidRealtimeTopicError{topic: channel}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return p.app.realtimeHub.Publish(ctx, realtime.Event{
		Topic: topic,
		Time:  time.Now().UTC(),
		Data:  raw,
	})
}

type invalidRealtimeTopicError struct {
	topic string
}

func (e *invalidRealtimeTopicError) Error() string {
	return "invalid realtime channel " + e.topic
}
