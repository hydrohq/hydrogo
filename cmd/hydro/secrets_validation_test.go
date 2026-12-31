package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
)

func TestValidateSecretsInProduction(t *testing.T) {
	validCfg := config.Config{
		Webhooks: []config.Webhook{
			{URL: "https://hook.example.com", Secret: "valid-hook-secret"},
		},
	}

	validLookup := func(key string) (string, bool) {
		return "", false
	}

	// 1. All valid secrets in production: should pass
	if err := validateSecrets(validCfg, validLookup, true, nil); err != nil {
		t.Fatalf("expected valid secrets to pass in production, got: %v", err)
	}

	// 2. Explicit insecure HYDRO_OAUTH_STATE_KEY in production: must fail
	badOAuthLookup := func(key string) (string, bool) {
		if key == "HYDRO_OAUTH_STATE_KEY" {
			return "CHANGE_ME", true
		}
		return validLookup(key)
	}
	if err := validateSecrets(validCfg, badOAuthLookup, true, nil); err == nil || !strings.Contains(err.Error(), "HYDRO_OAUTH_STATE_KEY") {
		t.Fatalf("expected error for CHANGE_ME HYDRO_OAUTH_STATE_KEY, got: %v", err)
	}

	// 3. Explicit short HYDRO_OAUTH_STATE_KEY in production: must fail
	shortOAuthLookup := func(key string) (string, bool) {
		if key == "HYDRO_OAUTH_STATE_KEY" {
			return "too-short", true
		}
		return validLookup(key)
	}
	if err := validateSecrets(validCfg, shortOAuthLookup, true, nil); err == nil || !strings.Contains(err.Error(), "HYDRO_OAUTH_STATE_KEY") {
		t.Fatalf("expected error for short HYDRO_OAUTH_STATE_KEY, got: %v", err)
	}

	// 4. Explicit insecure preview_signing_key in production: must fail
	badPreviewCfg := validCfg
	badPreviewCfg.Security.PreviewSigningKey = "CHANGE_ME"
	if err := validateSecrets(badPreviewCfg, validLookup, true, nil); err == nil || !strings.Contains(err.Error(), "preview_signing_key") {
		t.Fatalf("expected error for CHANGE_ME preview_signing_key, got: %v", err)
	}

	// 5. Insecure webhook secret in production: must fail
	badWebhookCfg := validCfg
	badWebhookCfg.Webhooks = []config.Webhook{
		{URL: "https://hook.example.com", Secret: "change_me"},
	}
	if err := validateSecrets(badWebhookCfg, validLookup, true, nil); err == nil || !strings.Contains(err.Error(), "webhooks[0]") {
		t.Fatalf("expected error for CHANGE_ME webhook secret, got: %v", err)
	}

	// 6. Analytics local-dev-key in production: must fail
	badAnalyticsCfg := validCfg
	badAnalyticsCfg.Analytics = config.Analytics{
		NoCookieEnabled: true,
		HashKey:         "acme-analytics-hash-secret-2026-local-dev-key",
	}
	if err := validateSecrets(badAnalyticsCfg, validLookup, true, nil); err == nil || !strings.Contains(err.Error(), "analytics.hash_key") {
		t.Fatalf("expected error for local-dev analytics.hash_key, got: %v", err)
	}
}

func TestValidateSecretsInDevelopmentWarnsInsteadOfFailing(t *testing.T) {
	insecureCfg := config.Config{
		Webhooks: []config.Webhook{
			{URL: "https://hook.example.com", Secret: "CHANGE_ME"},
		},
	}

	emptyLookup := func(key string) (string, bool) {
		if key == "HYDRO_OAUTH_STATE_KEY" {
			return "CHANGE_ME", true
		}
		return "", false
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))

	// In development (isProd = false), must return nil error and log warnings
	err := validateSecrets(insecureCfg, emptyLookup, false, logger)
	if err != nil {
		t.Fatalf("expected development environment to allow startup with warnings, got error: %v", err)
	}

	logOutput := buf.String()
	if !strings.Contains(logOutput, "webhooks[0]") || !strings.Contains(logOutput, "HYDRO_OAUTH_STATE_KEY") {
		t.Fatalf("expected warning log about insecure secrets, got: %s", logOutput)
	}
}
