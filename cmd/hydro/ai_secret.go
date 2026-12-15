package main

import (
	"os"
	"strings"
)

// aiEndpointFromEnv resolves the configured AI endpoint. HYDRO_AI_ENDPOINT is
// the canonical name; HYDRO_AI_BASE_URL is kept as a backward-compatible alias.
func aiEndpointFromEnv() string {
	if endpoint := strings.TrimSpace(os.Getenv("HYDRO_AI_ENDPOINT")); endpoint != "" {
		return endpoint
	}
	return strings.TrimSpace(os.Getenv("HYDRO_AI_BASE_URL"))
}

// aiMasterSecret is the key that protects stored AI provider keys.
func (a *serveApp) aiMasterSecret() string {
	if secret := strings.TrimSpace(os.Getenv("HYDRO_AI_KEY_SECRET")); secret != "" {
		return secret
	}
	if secret := strings.TrimSpace(a.cfg.Security.MFAMasterKey); secret != "" {
		return secret
	}
	if secret := strings.TrimSpace(a.cfg.Security.PreviewSigningKey); secret != "" {
		return secret
	}
	// No implicit default: encrypting with a well-known fallback would put
	// every deployment on the same key.
	return ""
}
