package main

import (
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/hydrohq/hydrogo/internal/config"
)

func isInsecureSecret(val string) bool {
	v := strings.TrimSpace(val)
	return v == "" || strings.EqualFold(v, "CHANGE_ME") || strings.EqualFold(v, "CHANGEME")
}

func validateSecrets(cfg config.Config, lookup config.LookupEnv, isProd bool, logger *slog.Logger) error {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	var issues []string

	// 1. Webhook secrets
	for i, wh := range cfg.Webhooks {
		if isInsecureSecret(wh.Secret) {
			issues = append(issues, fmt.Sprintf("webhooks[%d] (%s) secret is empty or set to CHANGE_ME", i, wh.URL))
		}
	}
	if whSecret, ok := lookup("HYDRO_WEBHOOK_SECRET"); ok && isInsecureSecret(whSecret) {
		issues = append(issues, "HYDRO_WEBHOOK_SECRET is empty or set to CHANGE_ME")
	}

	// 2. OAuth state key (optional; validated when explicitly set)
	if oauthKey, ok := lookup("HYDRO_OAUTH_STATE_KEY"); ok {
		trimmed := strings.TrimSpace(oauthKey)
		if isInsecureSecret(trimmed) || len(trimmed) < 32 {
			issues = append(issues, "HYDRO_OAUTH_STATE_KEY is insecure or shorter than 32 characters")
		}
	}

	// 3. Preview signing key (optional; validated when explicitly set)
	if pk := strings.TrimSpace(cfg.Security.PreviewSigningKey); pk != "" && (isInsecureSecret(pk) || len(pk) < 32) {
		issues = append(issues, "security.preview_signing_key is insecure or shorter than 32 characters")
	}

	// 4. Secrets and settings of optional add-on modules (registered config extensions)
	issues = append(issues, config.ExtensionProductionIssues(cfg, lookup)...)

	// 8. Analytics hash key must not remain on a local/dev key
	if cfg.Analytics.NoCookieEnabled || strings.TrimSpace(cfg.Analytics.HashKey) != "" {
		if config.IsTestAnalyticsHashKey(cfg.Analytics.HashKey) {
			issues = append(issues, "analytics.hash_key is set to a development or placeholder key")
		}
	}

	if len(issues) == 0 {
		return nil
	}

	if isProd {
		return fmt.Errorf("production startup failed due to insecure secret configuration: %s", strings.Join(issues, "; "))
	}

	if logger != nil {
		logger.Info("development mode using default local secrets (set env vars for production)", "unset", strings.Join(issues, "; "))
	}
	return nil
}
