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
	tenantID, topics, allowEvent, ok := a.authorizeRealtimeRequestFiltered(w, r)
	if !ok {
		return
	}
	realtime.ServeAuthorizedSSEFiltered(w, r, a.realtimeHub, tenantID, topics, allowEvent)
}

func (a *serveApp) handleRealtimeWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "method not allowed", nil)
		return
	}
	tenantID, topics, allowEvent, ok := a.authorizeRealtimeRequestFiltered(w, r)
	if !ok {
		return
	}
	realtime.ServeAuthorizedWebSocketFiltered(w, r, a.realtimeHub, tenantID, topics, a.realtimeAllowedOrigins(), allowEvent)
}

func (a *serveApp) authorizeRealtimeRequest(w http.ResponseWriter, r *http.Request) (string, []string, bool) {
	tenantID, topics, _, ok := a.authorizeRealtimeRequestFiltered(w, r)
	return tenantID, topics, ok
}

func (a *serveApp) authorizeRealtimeRequestFiltered(w http.ResponseWriter, r *http.Request) (string, []string, func(realtime.Event) bool, bool) {
	tenantID := tenantIDFromContext(r.Context())
	if a.requireTenantScope {
		scope, err := tenant.Require(r.Context())
		if err != nil {
			api.WriteError(w, r, http.StatusForbidden, "tenant scope required", nil)
			return "", nil, nil, false
		}
		tenantID = scope.TenantID
	}

	topics, err := realtime.ParseChannelsParam(r.URL.Query().Get("channels"))
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return "", nil, nil, false
	}

	principal, staffUser, memberEmail := a.resolveRealtimePrincipalWithUser(r)
	contentPrincipal := a.toContentPrincipal(principal)
	if contentPrincipal.Email == "" {
		if staffUser != nil {
			contentPrincipal.Email = staffUser.Email
		} else if memberEmail != "" {
			contentPrincipal.Email = memberEmail
		}
	}
	defs := a.contentTypesForContext(r.Context())
	defsByID := make(map[string]contenttypes.Definition, len(defs))
	for _, def := range defs {
		defsByID[def.ID] = def
	}

	allowContent := func(collectionID string) bool {
		def, exists := defsByID[collectionID]
		if !exists {
			return false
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

	for _, topic := range topics {
		if !realtime.AuthorizeTopic(principal, topic, allowContent) {
			if !principal.Authenticated {
				api.WriteError(w, r, http.StatusUnauthorized, "authentication required for channel "+topic, nil)
				return "", nil, nil, false
			}
			api.WriteError(w, r, http.StatusForbidden, "subscription forbidden for channel "+topic, nil)
			return "", nil, nil, false
		}
	}

	allowEvent := func(event realtime.Event) bool {
		if !strings.HasPrefix(event.Topic, "content:") {
			return true
		}
		rest := strings.TrimPrefix(event.Topic, "content:")
		collectionID := rest
		if idx := strings.IndexByte(rest, ':'); idx >= 0 {
			collectionID = rest[:idx]
		}
		def, exists := defsByID[collectionID]
		if !exists {
			return false
		}
		if principal.IsStaff {
			if staffUser == nil || !auth.Can(staffUser, auth.PermissionContentRead) {
				return false
			}
			if !principal.IsAdmin && def.Access != nil && !auth.Can(staffUser, def.Access.All) {
				var payload contenttypes.RealtimePayload
				if err := json.Unmarshal(event.Data, &payload); err != nil || payload.Record == nil {
					return false
				}
				owner, _ := payload.Record[def.Access.Owner].(string)
				return staffUser.Email != "" && owner == staffUser.Email
			}
			return true
		}

		readRule := collectionSearchReadRule(def)
		var payload contenttypes.RealtimePayload
		if err := json.Unmarshal(event.Data, &payload); err != nil {
			return !def.Drafts && readRule == ""
		}
		if payload.Record == nil {
			return !def.Drafts && readRule == ""
		}
		if def.Drafts {
			status, _ := payload.Record[contenttypes.StatusField].(string)
			if strings.TrimSpace(strings.ToLower(status)) != "published" {
				if readRule == "" || !contentPrincipal.IsMember {
					return false
				}
			}
		}
		if readRule != "" {
			allowed, err := contenttypes.EvaluateRule(readRule, contentPrincipal, payload.Record, true)
			if err != nil || !allowed {
				return false
			}
		}
		return true
	}

	return tenantID, topics, allowEvent, true
}

func (a *serveApp) resolveRealtimePrincipal(r *http.Request) realtime.ChannelPrincipal {
	p, _, _ := a.resolveRealtimePrincipalWithUser(r)
	return p
}

func (a *serveApp) resolveRealtimePrincipalWithUser(r *http.Request) (realtime.ChannelPrincipal, *auth.User, string) {
	if user := auth.UserFromContext(r.Context()); user != nil && user.Active {
		return realtime.ChannelPrincipal{
			Authenticated: true,
			IsAdmin:       user.Role == auth.RoleAdmin,
			IsStaff:       true,
			UserID:        user.ID,
			Role:          string(user.Role),
		}, user, ""
	}
	if a.authSvc != nil {
		credential, isToken := auth.APITokenFromRequest(r)
		if !isToken {
			for _, raw := range strings.Split(r.Header.Get("Sec-WebSocket-Protocol"), ",") {
				trimmed := strings.TrimSpace(raw)
				if strings.HasPrefix(trimmed, "hydrogo.bearer.") {
					cand := strings.TrimPrefix(trimmed, "hydrogo.bearer.")
					if cand != "" {
						credential = cand
						isToken = true
						break
					}
				}
			}
		}
		if isToken {
			if user, token, err := a.authSvc.ValidateAPIToken(r.Context(), credential); err == nil && user != nil && user.Active {
				isAdmin := token.Kind != auth.APITokenKey && user.Role == auth.RoleAdmin
				if token.Kind == auth.APITokenKey {
					user = auth.APIKeyUser(user)
				}
				return realtime.ChannelPrincipal{
					Authenticated: true,
					IsAdmin:       isAdmin,
					IsStaff:       true,
					UserID:        user.ID,
					Role:          string(user.Role),
				}, user, ""
			}
		} else if !auth.HasExplicitAuthHeader(r) {
			if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
				if _, user, err := a.authSvc.ValidateSession(r.Context(), cookie.Value); err == nil && user != nil && user.Active {
					return realtime.ChannelPrincipal{
						Authenticated: true,
						IsAdmin:       user.Role == auth.RoleAdmin,
						IsStaff:       true,
						UserID:        user.ID,
						Role:          string(user.Role),
					}, user, ""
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
		}, nil, member.Email
	}
	return realtime.ChannelPrincipal{}, nil, ""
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
