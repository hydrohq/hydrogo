package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"strings"
	"time"

	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/auth"
	authstore "github.com/hydrohq/hydrogo/internal/auth/sqlstore"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/modules/members"
	memberstore "github.com/hydrohq/hydrogo/modules/members/sqlstore"
	membertransport "github.com/hydrohq/hydrogo/modules/members/transport"
)

type auditRecorderImpl struct {
	store              auditstore.Store
	db                 *sql.DB
	dialect            database.Dialect
	requireTenantScope bool
}

func (r auditRecorderImpl) Record(ctx context.Context, action, targetID string) error {
	return r.RecordDetails(ctx, action, targetID, nil, nil)
}

func (r auditRecorderImpl) RecordDetails(ctx context.Context, action, targetID string, before, after []byte) error {
	if tx, ok := database.TxFromContext(ctx); ok {
		return r.store.RecordChange(ctx, tx, newAuditID(), action, targetID, before, after)
	}
	return database.NewTenantTransactor(r.db, r.dialect, r.requireTenantScope).Within(ctx, func(tx database.Executor) error {
		return r.store.RecordChange(ctx, tx, newAuditID(), action, targetID, before, after)
	})
}

func newAuditRecorder(db *sql.DB, dialect database.Dialect, requireTenantScope bool) auth.DetailedAuditRecorder {
	return auditRecorderImpl{
		store:              auditstore.Store{Dialect: dialect, RequireTenantScope: requireTenantScope},
		db:                 db,
		dialect:            dialect,
		requireTenantScope: requireTenantScope,
	}
}

func configuredMFARoles(values []string) []auth.Role {
	roles := make([]auth.Role, 0, len(values))
	for _, value := range values {
		roles = append(roles, auth.Role(value))
	}
	return roles
}

func newAuditID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("audit-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func oauthBaseOrigin(publicOrigin, httpAddress string, isProd bool) string {
	if origin := strings.TrimRight(strings.TrimSpace(publicOrigin), "/"); origin != "" {
		return origin
	}
	if isProd {
		return ""
	}
	addr := strings.TrimSpace(httpAddress)
	if host, port, err := net.SplitHostPort(addr); err == nil {
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "127.0.0.1"
		}
		return "http://" + net.JoinHostPort(host, port)
	}
	if addr == "" {
		return "http://127.0.0.1:8080"
	}
	return "http://" + addr
}

func resolveOAuthStateKey(isProd bool, logger *slog.Logger) ([]byte, error) {
	raw := os.Getenv("HYDRO_OAUTH_STATE_KEY")
	if len(raw) >= 32 {
		return []byte(raw), nil
	}
	if len(raw) > 0 || isProd {
		return nil, errors.New("HYDRO_OAUTH_STATE_KEY must contain at least 32 bytes when a provider is enabled")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("generate development OAuth state key: %w", err)
	}
	if logger != nil {
		logger.Warn("HYDRO_OAUTH_STATE_KEY not set; using ephemeral development state key")
	}
	return key, nil
}

func configuredSocialOAuth(db *sql.DB, dialect database.Dialect, service *auth.AuthService, audit auth.AuditRecorder, secure, requireTenantScope bool, publicOrigin, httpAddress string, isProd bool, logger *slog.Logger) (*auth.SocialOAuthHandler, error) {
	providers := make(map[string]auth.OAuthProviderConfig)
	baseOrigin := oauthBaseOrigin(publicOrigin, httpAddress, isProd)
	for _, name := range []string{"google", "github", "apple", "discord", "microsoft"} {
		prefix := "HYDRO_OAUTH_" + strings.ToUpper(name) + "_"
		clientID, secret, redirect := os.Getenv(prefix+"CLIENT_ID"), os.Getenv(prefix+"CLIENT_SECRET"), os.Getenv(prefix+"REDIRECT_URL")
		if clientID == "" && secret == "" && redirect == "" {
			continue
		}
		if clientID != "" && secret != "" && redirect == "" && baseOrigin != "" {
			redirect = baseOrigin + "/auth/oauth/" + name + "/callback"
		}
		if clientID == "" || secret == "" || redirect == "" {
			return nil, fmt.Errorf("%s requires CLIENT_ID, CLIENT_SECRET and REDIRECT_URL", prefix)
		}
		provider, err := auth.DefaultOAuthProvider(name, clientID, secret, redirect)
		if err != nil {
			return nil, err
		}
		providers[name] = provider
	}
	if issuer := strings.TrimSpace(os.Getenv("HYDRO_OAUTH_OIDC_ISSUER_URL")); issuer != "" {
		oidcName := strings.ToLower(strings.TrimSpace(os.Getenv("HYDRO_OAUTH_OIDC_NAME")))
		if oidcName == "" {
			oidcName = "oidc"
		}
		clientID, secret := os.Getenv("HYDRO_OAUTH_OIDC_CLIENT_ID"), os.Getenv("HYDRO_OAUTH_OIDC_CLIENT_SECRET")
		redirect := os.Getenv("HYDRO_OAUTH_OIDC_REDIRECT_URL")
		if redirect == "" && baseOrigin != "" {
			redirect = baseOrigin + "/auth/oauth/" + oidcName + "/callback"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		provider, err := auth.DiscoverOIDCProvider(ctx, oidcName, issuer, clientID, secret, redirect, nil, !isProd)
		cancel()
		if err != nil {
			return nil, err
		}
		providers[oidcName] = provider
	}
	if len(providers) == 0 {
		return nil, nil
	}
	key, err := resolveOAuthStateKey(isProd, logger)
	if err != nil {
		return nil, err
	}
	resolver := authstore.OAuthIdentityStore{DB: db, Dialect: dialect, RequireTenantScope: requireTenantScope}
	return &auth.SocialOAuthHandler{Providers: providers, Resolver: resolver, Service: service, Audit: audit, StateKey: key, Secure: secure}, nil
}

// configuredMemberSocialOAuth wires the member-facing social sign-in surface.
// It reuses each provider's admin app credentials (HYDRO_OAUTH_<NAME>_CLIENT_ID/
// _CLIENT_SECRET) and the shared HYDRO_OAUTH_STATE_KEY, since both surfaces run
// in the same process and signing the same way is enough to keep their state
// cookies independent (OAuthFlow gives each its own cookie name and path) —
// deriving the callback URL from publicOrigin/httpAddress when omitted in non-prod.
func configuredMemberSocialOAuth(db *sql.DB, dialect database.Dialect, service members.Service, audit auth.AuditRecorder, secure, requireTenantScope bool, publicOrigin, httpAddress string, isProd bool, logger *slog.Logger) (*membertransport.OAuthHandler, error) {
	providers := make(map[string]auth.OAuthProviderConfig)
	baseOrigin := oauthBaseOrigin(publicOrigin, httpAddress, isProd)
	for _, name := range []string{"google", "github", "apple", "discord", "microsoft"} {
		upper := strings.ToUpper(name)
		clientID, secret := os.Getenv("HYDRO_OAUTH_"+upper+"_CLIENT_ID"), os.Getenv("HYDRO_OAUTH_"+upper+"_CLIENT_SECRET")
		redirect := os.Getenv("HYDRO_MEMBER_OAUTH_" + upper + "_REDIRECT_URL")
		if clientID == "" && secret == "" && redirect == "" {
			continue
		}
		if clientID != "" && secret != "" && redirect == "" && baseOrigin != "" {
			redirect = baseOrigin + "/member/oauth/" + name + "/callback"
		}
		if clientID == "" || secret == "" || redirect == "" {
			return nil, fmt.Errorf("member social sign-in for %s requires HYDRO_OAUTH_%s_CLIENT_ID, HYDRO_OAUTH_%s_CLIENT_SECRET and HYDRO_MEMBER_OAUTH_%s_REDIRECT_URL", name, upper, upper, upper)
		}
		provider, err := auth.DefaultOAuthProvider(name, clientID, secret, redirect)
		if err != nil {
			return nil, err
		}
		providers[name] = provider
	}
	if issuer := strings.TrimSpace(os.Getenv("HYDRO_OAUTH_OIDC_ISSUER_URL")); issuer != "" {
		oidcName := strings.ToLower(strings.TrimSpace(os.Getenv("HYDRO_OAUTH_OIDC_NAME")))
		if oidcName == "" {
			oidcName = "oidc"
		}
		clientID, secret := os.Getenv("HYDRO_OAUTH_OIDC_CLIENT_ID"), os.Getenv("HYDRO_OAUTH_OIDC_CLIENT_SECRET")
		redirect := os.Getenv("HYDRO_MEMBER_OAUTH_OIDC_REDIRECT_URL")
		if redirect == "" && baseOrigin != "" {
			redirect = baseOrigin + "/member/oauth/" + oidcName + "/callback"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		provider, err := auth.DiscoverOIDCProvider(ctx, oidcName, issuer, clientID, secret, redirect, nil, !isProd)
		cancel()
		if err != nil {
			return nil, err
		}
		providers[oidcName] = provider
	}
	if len(providers) == 0 {
		return nil, nil
	}
	key, err := resolveOAuthStateKey(isProd, logger)
	if err != nil {
		return nil, err
	}
	resolver := memberstore.OAuthStore{DB: db, Dialect: dialect, RequireTenantScope: requireTenantScope}
	flow := auth.OAuthFlow{Providers: providers, StateKey: key, Secure: secure, CookieName: "hydro_member_oauth_state", CookiePath: "/member/oauth/", DefaultReturnTo: "/member/account", CancelRedirect: "/member/login?social=cancelled"}
	return &membertransport.OAuthHandler{OAuthFlow: flow, Resolver: resolver, Service: service, Audit: audit, Secure: secure}, nil
}
