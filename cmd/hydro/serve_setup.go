package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	contenttypedata "github.com/hydrohq/hydrogo/content-types"
	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/requestmeta"
	"github.com/hydrohq/hydrogo/internal/router"
	"github.com/hydrohq/hydrogo/internal/scaffold"
	"github.com/hydrohq/hydrogo/internal/security"
)

const setupTokenTTL = 15 * time.Minute

type adminSetupState struct {
	mu        sync.Mutex
	tokenHash [32]byte
	expiresAt time.Time
	completed bool
	now       func() time.Time
}

func (s *adminSetupState) currentTime() time.Time {
	if s != nil && s.now != nil {
		return s.now()
	}
	return time.Now()
}

type setupPresetOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

// setupPresetLabel turns a preset id such as "erp-lite" into a readable label.
func setupPresetLabel(id string) string {
	parts := strings.Split(strings.TrimSpace(id), "-")
	for i, part := range parts {
		if part == "" {
			continue
		}
		parts[i] = strings.ToUpper(part[:1]) + part[1:]
	}
	return strings.Join(parts, " ")
}

// setupPresetSupported reports whether the setup wizard can safely apply this
// preset to the already-running server. Its modules must already be enabled
// (the server wires optional modules and their schema at startup, so flipping
// modules here cannot take effect), and presets that need extra config sections
// such as audit.chain are left to `hydro new` / config edits + restart.
func (a *serveApp) setupPresetSupported(preset scaffold.Preset) bool {
	if strings.TrimSpace(preset.Config) != "" {
		return false
	}
	for _, module := range preset.Modules {
		if !a.modules[strings.ToLower(strings.TrimSpace(module))] {
			return false
		}
	}
	return true
}

// availableSetupPresets lists the scaffold presets this server can actually
// apply as-is, so the wizard never offers a choice that would leave its module
// or config requirements unmet.
func (a *serveApp) availableSetupPresets() []setupPresetOption {
	presets := scaffold.Presets()
	out := make([]setupPresetOption, 0, len(presets))
	for _, preset := range presets {
		if !a.setupPresetSupported(preset) {
			continue
		}
		out = append(out, setupPresetOption{
			ID:          preset.Name,
			Label:       setupPresetLabel(preset.Name),
			Description: preset.Description,
		})
	}
	return out
}

// setupContentTypesPresent reports whether the project already owns content
// type YAML files. Applying a preset then would mix two domains' schemas.
func (a *serveApp) setupContentTypesPresent(ctx context.Context) bool {
	dir := strings.TrimSpace(a.contentTypesDirForContext(ctx))
	if dir == "" {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext == ".yaml" || ext == ".yml" {
			return true
		}
	}
	return false
}

// initFirstRunSetup generates a single-use cryptographic setup token when the
// database contains no admin/staff accounts yet and prints the setup link and
// OpenAPI endpoint to stderr.
func (a *serveApp) initFirstRunSetup() error {
	if a.requireTenantScope || a.userStore == nil || a.opts.cgi || a.opts.fastCGI {
		return nil
	}
	count, err := a.userStore.Count(a.ctx)
	if err != nil {
		return fmt.Errorf("check initial admin count: %w", err)
	}
	if count > 0 {
		// Local runs get the same human-readable pointer as a first run; production
		// keeps stderr to structured logs.
		if a.stderr != nil && !isProductionEnvironment() {
			origin := a.setupDisplayOrigin()
			_, _ = fmt.Fprintf(a.stderr, "\nAdmin:       %s/admin\nAPI & Docs:  %s/api/v1/openapi.json\n\n", origin, origin)
		}
		return nil
	}
	rawBytes := make([]byte, 32)
	if _, err := rand.Read(rawBytes); err != nil {
		return fmt.Errorf("generate setup token: %w", err)
	}
	rawToken := base64.RawURLEncoding.EncodeToString(rawBytes)
	hash := sha256.Sum256([]byte(rawToken))
	a.setupState = &adminSetupState{
		tokenHash: hash,
		expiresAt: time.Now().UTC().Add(setupTokenTTL),
		now:       time.Now,
	}
	origin := a.setupDisplayOrigin()
	a.setupURL = origin + "/admin/setup?token=" + rawToken
	if a.stderr != nil {
		_, _ = fmt.Fprintf(a.stderr, "\nAdmin setup: %s\nAPI & Docs:  %s/api/v1/openapi.json\n\n", a.setupURL, origin)
	}
	return nil
}

func (a *serveApp) setupDisplayOrigin() string {
	if a.cfg.HTTP.AutoTLS && strings.TrimSpace(a.cfg.HTTP.Domain) != "" {
		return "https://" + strings.TrimSpace(a.cfg.HTTP.Domain)
	}
	if origin := strings.TrimRight(strings.TrimSpace(a.cfg.HTTP.PublicOrigin), "/"); origin != "" {
		return origin
	}
	addr := strings.TrimSpace(a.cfg.HTTP.Address)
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

func (a *serveApp) setupRoutes() []router.Route {
	if a.requireTenantScope {
		return nil
	}
	limiter := a.newRateLimiter(10, time.Minute)
	return []router.Route{
		{Pattern: "GET /api/v1/admin/setup/status", Access: router.Public, Handler: a.adminSetupStatusHandler(limiter)},
		{Pattern: "POST /api/v1/admin/setup", Access: router.Public, Handler: a.adminSetupCompleteHandler(limiter)},
	}
}

func (a *serveApp) checkSetupRateLimit(w http.ResponseWriter, r *http.Request, limiter security.RateLimiter) bool {
	if limiter == nil {
		return true
	}
	if !security.AllowForRequest(limiter, r.Context(), "setup:"+requestmeta.ClientIP(r)) {
		security.WriteRateLimitedForRequest(w, r, "too many setup requests", time.Minute)
		return false
	}
	return true
}

func (a *serveApp) adminSetupStatusHandler(limiter security.RateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.checkSetupRateLimit(w, r, limiter) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if a.setupState == nil || a.userStore == nil {
			api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			return
		}
		a.setupState.mu.Lock()
		completed := a.setupState.completed
		tokenHash := a.setupState.tokenHash
		expiresAt := a.setupState.expiresAt
		now := a.setupState.currentTime().UTC()
		a.setupState.mu.Unlock()

		if completed {
			api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			return
		}
		if count, err := a.userStore.Count(r.Context()); err != nil || count > 0 {
			api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			return
		}

		rawToken := strings.TrimSpace(r.URL.Query().Get("token"))
		expired := now.After(expiresAt)
		tokenValid := false
		if rawToken != "" && !expired {
			candidate := sha256.Sum256([]byte(rawToken))
			tokenValid = subtle.ConstantTimeCompare(tokenHash[:], candidate[:]) == 1
		}
		contentTypesPresent := a.setupContentTypesPresent(r.Context())
		presets := a.availableSetupPresets()
		if contentTypesPresent {
			// An existing project (for example one scaffolded with erp-lite)
			// already has its schemas. Offer no preset instead of letting a
			// second domain's content types get mixed into it.
			presets = []setupPresetOption{}
		}
		api.WriteData(w, http.StatusOK, map[string]any{
			"required":              true,
			"token_valid":           tokenValid,
			"expired":               expired,
			"content_types_present": contentTypesPresent,
			"presets":               presets,
		}, nil)
	}
}

func (a *serveApp) adminSetupCompleteHandler(limiter security.RateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.checkSetupRateLimit(w, r, limiter) {
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if a.setupState == nil || a.userStore == nil || a.authSvc == nil {
			api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			return
		}

		var req struct {
			Token    string `json:"token"`
			Email    string `json:"email"`
			Password string `json:"password"`
			Preset   string `json:"preset"`
		}
		if !api.DecodeJSON(w, r, &req, 16<<10) {
			return
		}

		presetName := strings.ToLower(strings.TrimSpace(req.Preset))

		a.setupState.mu.Lock()
		defer a.setupState.mu.Unlock()

		if a.setupState.completed {
			api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			return
		}
		if count, err := a.userStore.Count(r.Context()); err != nil || count > 0 {
			a.setupState.completed = true
			a.setupState.tokenHash = [32]byte{}
			api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			return
		}
		if a.setupState.currentTime().UTC().After(a.setupState.expiresAt) {
			api.WriteError(w, r, http.StatusGone, "setup token expired; restart the server to generate a new link", nil)
			return
		}

		rawToken := strings.TrimSpace(req.Token)
		candidate := sha256.Sum256([]byte(rawToken))
		if rawToken == "" || subtle.ConstantTimeCompare(a.setupState.tokenHash[:], candidate[:]) != 1 {
			api.WriteError(w, r, http.StatusForbidden, "invalid setup token", nil)
			return
		}
		if presetName != "" {
			preset, lookupErr := scaffold.Lookup(presetName)
			if lookupErr != nil || !a.setupPresetSupported(preset) {
				api.WriteValidation(w, r, map[string]string{"preset": "this starter preset needs modules or config not enabled on this server; create a new project with hydro new instead"})
				return
			}
			if a.setupContentTypesPresent(r.Context()) {
				api.WriteValidation(w, r, map[string]string{"preset": "this project already has content types; leave the preset empty"})
				return
			}
		}

		user, err := a.authSvc.CreateUser(r.Context(), req.Email, req.Password, auth.RoleAdmin)
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrUserAlreadyExists):
				a.setupState.completed = true
				a.setupState.tokenHash = [32]byte{}
				api.WriteError(w, r, http.StatusGone, "initial setup is already completed", nil)
			case errors.Is(err, auth.ErrWeakPassword):
				api.WriteValidation(w, r, map[string]string{"password": err.Error()})
			default:
				if strings.Contains(strings.ToLower(err.Error()), "email") {
					api.WriteValidation(w, r, map[string]string{"email": err.Error()})
				} else {
					api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
				}
			}
			return
		}

		if presetName != "" {
			if err := a.applySetupPreset(r.Context(), presetName); err != nil {
				if a.logger != nil {
					a.logger.Warn("setup preset copy failed", "preset", presetName, "error", err)
				}
			}
		}

		a.setupState.completed = true
		a.setupState.tokenHash = [32]byte{}

		rawSession, session, sessErr := a.authSvc.CreateSession(r.Context(), user.ID, r.UserAgent(), requestmeta.ClientIP(r), 0)
		if sessErr != nil {
			api.WriteInternalError(w, r, "failed to create admin session", sessErr)
			return
		}
		auth.SetSessionCookie(w, rawSession, session.ExpiresAt, a.cfg.Security.SecureCookies)

		if a.auditRecorder != nil {
			_ = a.auditRecorder.Record(r.Context(), "auth.setup.completed", user.ID)
		}

		api.WriteData(w, http.StatusCreated, map[string]any{
			"user": map[string]any{
				"id":     user.ID,
				"email":  user.Email,
				"role":   user.Role,
				"active": user.Active,
			},
			"preset": presetName,
		}, nil)
	}
}

// applySetupPreset copies a supported preset's content types. Callers reject
// presets whose modules/config this running server does not already have.
func (a *serveApp) applySetupPreset(ctx context.Context, presetName string) error {
	preset, err := scaffold.Lookup(presetName)
	if err != nil {
		return err
	}
	dir := a.contentTypesDirForContext(ctx)
	if err := os.MkdirAll(dir, 0o750); err != nil { // #nosec G301 -- project content-types directory
		return err
	}
	wrote := false
	for _, ctID := range preset.ContentTypes {
		data, readErr := fs.ReadFile(contenttypedata.FS, ctID+".yaml")
		if readErr != nil {
			return readErr
		}
		target := filepath.Join(dir, filepath.Base(ctID)+".yaml")
		if _, statErr := os.Stat(target); statErr == nil {
			continue
		}
		if writeErr := os.WriteFile(target, data, 0o644); writeErr != nil { // #nosec G306 -- content type YAML schema with no secrets
			return writeErr
		}
		wrote = true
	}
	if wrote && a.collectionService.Repository != nil {
		return a.syncContentTypes(ctx)
	}
	return nil
}
