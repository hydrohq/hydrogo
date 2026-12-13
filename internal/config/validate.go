package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/canonical"
	"github.com/hydrohq/hydrogo/internal/cron"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/eventcatalog"
	"github.com/hydrohq/hydrogo/internal/requestmeta"
)

var hookID = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)

func (c Config) Validate() error {
	if !validTokenTTL(c.Security.PasswordResetTTL, []time.Duration{15 * time.Minute, time.Hour, 24 * time.Hour}) || !validTokenTTL(c.Security.InvitationTTL, []time.Duration{24 * time.Hour, 72 * time.Hour, 7 * 24 * time.Hour}) {
		return errors.New("security token lifetimes must be one of the supported choices")
	}
	if len(c.GeoIP.TrustedProxyCIDRs) > 256 || strings.ContainsAny(c.GeoIP.DatabasePath, "\x00\r\n") || len(c.GeoIP.DatabasePath) > 4096 {
		return errors.New("invalid GeoIP configuration")
	}
	for _, value := range c.GeoIP.TrustedProxyCIDRs {
		if _, _, err := net.ParseCIDR(strings.TrimSpace(value)); err != nil {
			return errors.New("invalid GeoIP trusted proxy CIDR")
		}
	}
	if c.Security.PreviewSigningKey != "" && len(c.Security.PreviewSigningKey) < 32 {
		return errors.New("preview signing key must contain at least 32 bytes")
	}
	if c.Backup.Enabled {
		hasS3 := c.Media.S3Endpoint != "" && c.Media.S3Bucket != "" && c.Media.S3AccessKey != "" && c.Media.S3SecretKey != ""
		hasLocal := strings.TrimSpace(c.Backup.LocalDir) != ""
		if !hasS3 && !hasLocal {
			return errors.New("scheduled backup requires configured S3-compatible storage credentials or a local backup directory")
		}
	}
	if c.Backup.Enabled && (c.Backup.RetentionDays < 1 || c.Backup.RetentionDays > 3650 || c.Backup.HourUTC < 0 || c.Backup.HourUTC > 23 || strings.ContainsAny(c.Backup.Prefix, "..\\")) {
		return errors.New("invalid scheduled backup retention, UTC hour, or prefix")
	}
	if c.Security.PublicContentRatePerMinute < 0 {
		return errors.New("security.public_content_rate_per_minute must not be negative")
	}
	if err := validateSecurityFenceConfig(c.Security); err != nil {
		return err
	}
	if err := validateSandboxConfig(c.Sandbox); err != nil {
		return err
	}
	if err := validateResidencyConfig(c.Residency); err != nil {
		return err
	}
	if err := validateUpdateConfig(c.Update); err != nil {
		return err
	}
	if err := validateExtensions(c); err != nil {
		return err
	}
	if err := validateSiteSettings(c.SiteSettings, c.SiteSettingsEnv); err != nil {
		return err
	}
	if err := validateAdminTheme(c.AdminTheme); err != nil {
		return err
	}
	if err := validateAdminExtensionIntegrity(c.AdminExtensionIntegrity); err != nil {
		return err
	}
	if err := validateAdminApp(c.AdminApp); err != nil {
		return err
	}
	if err := validateSearchConfig(c.Search); err != nil {
		return err
	}
	if err := validatePrintConfig(c.Print); err != nil {
		return err
	}
	if (c.Notifications.Telegram.BotToken == "") != (c.Notifications.Telegram.ChatID == "") {
		return errors.New("Telegram notifications require both a bot token and a chat id")
	}
	for _, hook := range []struct {
		name string
		raw  string
	}{
		{name: "Slack", raw: c.Notifications.Slack.WebhookURL},
		{name: "Discord", raw: c.Notifications.Discord.WebhookURL},
	} {
		if strings.TrimSpace(hook.raw) == "" {
			continue
		}
		if strings.ContainsAny(hook.raw, "\r\n\x00") {
			return fmt.Errorf("%s notification webhook_url is invalid", hook.name)
		}
		parsed, err := url.Parse(strings.TrimSpace(hook.raw))
		if err != nil || parsed.Host == "" || parsed.User != nil {
			return fmt.Errorf("%s notification webhook_url is invalid", hook.name)
		}
		host := parsed.Hostname()
		isLocal := host == "127.0.0.1" || host == "localhost" || host == "::1"
		if parsed.Scheme != "https" && !(isLocal && parsed.Scheme == "http") {
			return fmt.Errorf("%s notification webhook_url must use https", hook.name)
		}
	}
	if c.Commerce.Tax.Rate < 0 || c.Commerce.Tax.Rate >= 1 {
		return errors.New("commerce tax rate must be 0 (disabled) or a fraction below 1")
	}
	if c.Commerce.MaxLineQuantity < 1 || c.Commerce.MaxLineQuantity > 1000 {
		return errors.New("commerce.max_line_quantity must be between 1 and 1000")
	}
	if c.Commerce.MaxPendingOrdersPerIP < 0 || c.Commerce.MaxPendingOrdersPerIP > 100000 {
		return errors.New("commerce.max_pending_orders_per_ip must be between 0 and 100000")
	}
	if c.Commerce.Shipping.FlatRateCents < 0 || c.Commerce.Shipping.FreeAboveCents < 0 {
		return errors.New("commerce shipping rates cannot be negative")
	}
	for _, currency := range c.Commerce.Currencies.Display {
		if c.Commerce.Currencies.Default == "" {
			return errors.New("commerce display currencies require a default currency")
		}
		if rate, ok := c.Commerce.Currencies.Rates[currency]; !ok || rate <= 0 {
			return fmt.Errorf("commerce display currency %q needs a positive rate", currency)
		}
	}
	if c.Backup.SigningSeed != "" {
		seed, err := hex.DecodeString(strings.TrimSpace(c.Backup.SigningSeed))
		if err != nil || len(seed) != 32 {
			return errors.New("backup signing seed must be 64 hexadecimal characters")
		}
	}
	if len(c.HTTP.TrustedProxies) > 64 {
		return errors.New("http.trusted_proxies allows at most 64 entries")
	}
	if c.HTTP.TrustCFConnectingIP && !c.HTTP.BehindProxy {
		return errors.New("http.trust_cf_connecting_ip requires http.behind_proxy to be true")
	}
	if _, err := requestmeta.NewIPExtractor(c.HTTP.BehindProxy, c.HTTP.TrustedProxies, c.HTTP.TrustCFConnectingIP); err != nil {
		return err
	}
	if c.HTTP.AutoTLS {
		if c.HTTP.BehindProxy {
			return errors.New("automatic TLS cannot run behind a reverse proxy")
		}
		if strings.TrimSpace(c.HTTP.Domain) == "" || strings.ContainsAny(c.HTTP.Domain, "/:* ") {
			return errors.New("automatic TLS requires one valid domain")
		}
	}
	if err := c.Profile.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.I18N.DefaultLocale) == "" {
		return errors.New("i18n default locale cannot be empty")
	}
	if len(c.I18N.Locales) == 0 || len(c.I18N.Locales) > 64 {
		return errors.New("i18n locale list must contain 1-64 locales")
	}
	seenLocales := make(map[string]struct{}, len(c.I18N.Locales))
	defaultLocale := strings.ToLower(strings.TrimSpace(c.I18N.DefaultLocale))
	for _, locale := range c.I18N.Locales {
		locale = strings.TrimSpace(locale)
		key := strings.ToLower(locale)
		if !localePattern.MatchString(locale) {
			return fmt.Errorf("invalid i18n locale %q", locale)
		}
		if _, exists := seenLocales[key]; exists {
			return fmt.Errorf("i18n locale %q is configured more than once", locale)
		}
		seenLocales[key] = struct{}{}
	}
	if _, ok := seenLocales[defaultLocale]; !ok {
		return fmt.Errorf("i18n default locale %q is not enabled", c.I18N.DefaultLocale)
	}
	seenModules := make(map[string]struct{}, len(c.Modules))
	for _, module := range c.Modules {
		module = strings.TrimSpace(module)
		if module == "" {
			return errors.New("module name cannot be empty")
		}
		if _, exists := seenModules[module]; exists {
			return fmt.Errorf("module %q is configured more than once", module)
		}
		seenModules[module] = struct{}{}
	}
	if c.Tenancy.Enabled {
		if len(c.Tenancy.Hosts) == 0 || len(c.Tenancy.Hosts) > 4096 {
			return errors.New("enabled tenancy requires 1-4096 host mappings")
		}
		for host, tenantID := range c.Tenancy.Hosts {
			host = strings.ToLower(strings.TrimSpace(host))
			if host == "" || strings.ContainsAny(host, " /\\:") || !validConfigComponent(tenantID) {
				return fmt.Errorf("invalid tenancy host mapping %q", host)
			}
		}
		c.Tenancy.RequireHost = true
	}
	seenHooks := map[string]bool{}
	for _, hook := range c.Hooks {
		if !hookID.MatchString(hook.ID) || seenHooks[hook.ID] {
			return fmt.Errorf("hook id %q must be unique lowercase letters, digits, dashes or underscores", hook.ID)
		}
		seenHooks[hook.ID] = true
		parsed, err := url.Parse(strings.TrimSpace(hook.URL))
		if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return fmt.Errorf("invalid URL for hook %q", hook.ID)
		}
		if strings.TrimSpace(hook.SecretEnv) == "" || len(hook.Secret) < 16 {
			return fmt.Errorf("hook %q needs secret_env naming an environment variable with a secret of at least 16 characters", hook.ID)
		}
		if hook.Timeout != "" {
			if timeout, err := time.ParseDuration(hook.Timeout); err != nil || timeout < 100*time.Millisecond || timeout > 10*time.Second {
				return fmt.Errorf("hook %q timeout must be between 100ms and 10s", hook.ID)
			}
		}
	}
	for _, hook := range c.Hooks {
		if len(hook.Schedules) > 20 {
			return fmt.Errorf("hook %q has more than 20 schedules", hook.ID)
		}
		names := map[string]bool{}
		for _, schedule := range hook.Schedules {
			if !hookID.MatchString(schedule.Name) || names[schedule.Name] {
				return fmt.Errorf("hook %q schedule name %q must be unique lowercase letters, digits, dashes or underscores", hook.ID, schedule.Name)
			}
			names[schedule.Name] = true
			if _, err := cron.Parse(schedule.Cron); err != nil {
				return fmt.Errorf("hook %q schedule %q: %w", hook.ID, schedule.Name, err)
			}
		}
	}
	for _, webhook := range c.Webhooks {
		if strings.TrimSpace(webhook.ID) == "" || strings.TrimSpace(webhook.URL) == "" || strings.TrimSpace(webhook.Secret) == "" {
			return errors.New("webhook id, url and environment secret are required")
		}
		parsed, err := url.Parse(strings.TrimSpace(webhook.URL))
		if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.User != nil || parsed.Opaque != "" || parsed.Fragment != "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return fmt.Errorf("invalid webhook URL %q", webhook.URL)
		}
		if len(webhook.Topics) > 64 {
			return errors.New("webhook topics exceed limit")
		}
		seenTopics := make(map[string]struct{}, len(webhook.Topics))
		for _, topic := range webhook.Topics {
			topic = strings.TrimSpace(topic)
			if topic == "" {
				return errors.New("webhook topic cannot be empty")
			}
			if _, exists := seenTopics[topic]; exists {
				return fmt.Errorf("webhook topic %q is configured more than once", topic)
			}
			seenTopics[topic] = struct{}{}
			known, pii := eventcatalog.TopicPolicy(topic)
			if !known {
				return fmt.Errorf("webhook topic %q is not published in the event catalog", topic)
			}
			if pii && !webhook.AllowPII {
				return fmt.Errorf("webhook topic %q requires explicit allow_pii", topic)
			}
		}
	}
	if _, _, err := net.SplitHostPort(c.HTTP.Address); err != nil {
		return fmt.Errorf("invalid HTTP address %q: %w", c.HTTP.Address, err)
	}
	var publicOrigin *url.URL
	if strings.TrimSpace(c.HTTP.PublicOrigin) != "" {
		parsed, err := url.Parse(c.HTTP.PublicOrigin)
		if err != nil || !isHTTPOrigin(parsed) {
			return fmt.Errorf("invalid public origin %q", c.HTTP.PublicOrigin)
		}
		publicOrigin = parsed
	}
	if strings.TrimSpace(c.HTTP.SiteURL) != "" {
		parsed, err := url.Parse(strings.TrimSpace(c.HTTP.SiteURL))
		if err != nil || !parsed.IsAbs() || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return fmt.Errorf("invalid site URL %q: must be an absolute http or https URL", c.HTTP.SiteURL)
		}
	}
	if c.Security.EnableHSTS && (publicOrigin == nil || publicOrigin.Scheme != "https") {
		return errors.New("HSTS requires an HTTPS public origin")
	}
	if c.Security.EnableHSTS && !c.Security.SecureCookies {
		return errors.New("HSTS requires secure cookies")
	}
	if preset := strings.ToLower(strings.TrimSpace(c.Security.HeadersPreset)); preset != "" && preset != "strict" && preset != "standard" && preset != "relaxed" {
		return errors.New("security headers preset must be strict, standard or relaxed")
	}
	if len(c.Security.AnomalyBypassPaths) > 32 {
		return errors.New("security anomaly bypass path list exceeds limit")
	}
	if c.AdminSupport.Enabled {
		if strings.TrimSpace(c.AdminSupport.AgencyName) == "" || len(c.AdminSupport.AgencyName) > 120 || len(c.AdminSupport.SLABadge) > 80 {
			return errors.New("admin support requires an agency name and bounded label")
		}
		if c.AdminSupport.Email != "" {
			address, err := mail.ParseAddress(strings.TrimSpace(c.AdminSupport.Email))
			if err != nil || address.Address != strings.TrimSpace(c.AdminSupport.Email) {
				return errors.New("invalid admin support email")
			}
		}
		if strings.ContainsAny(c.AdminSupport.Phone, "<>\"'") || len(c.AdminSupport.Phone) > 40 {
			return errors.New("invalid admin support phone")
		}
		if c.AdminSupport.Email == "" && c.AdminSupport.Phone == "" && c.AdminSupport.WhatsAppURL == "" {
			return errors.New("admin support requires at least one contact method")
		}
	}
	for _, raw := range []string{c.AdminSupport.WhatsAppURL, c.AdminSupport.GuideURL} {
		if raw == "" {
			continue
		}
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
			return errors.New("admin support links must be valid HTTPS URLs")
		}
	}
	for _, path := range c.Security.AnomalyBypassPaths {
		if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "?#\\") {
			return fmt.Errorf("invalid security anomaly bypass path %q", path)
		}
	}
	if len(c.Security.MFARequiredRoles) > 3 {
		return errors.New("MFA required role list exceeds limit")
	}
	for _, role := range c.Security.MFARequiredRoles {
		if role != "admin" && role != "editor" && role != "viewer" {
			return fmt.Errorf("invalid MFA required role %q", role)
		}
	}
	if c.Security.SecureCookies && (publicOrigin == nil || publicOrigin.Scheme != "https") {
		return errors.New("secure cookies require an HTTPS public origin")
	}
	if publicOrigin != nil && publicOrigin.Scheme == "https" && !c.Security.SecureCookies {
		return errors.New("HTTPS public origin requires secure cookies")
	}
	seenOrigins := make(map[string]struct{}, len(c.Security.PublicAPIOrigins))
	if len(c.Security.PublicAPIOrigins) > 32 {
		return errors.New("public API origin allowlist exceeds limit")
	}
	for _, origin := range c.Security.PublicAPIOrigins {
		parsed, err := url.Parse(strings.TrimSpace(origin))
		if err != nil || !isHTTPOrigin(parsed) {
			return fmt.Errorf("invalid public API origin %q", origin)
		}
		key := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(origin)), "/")
		if _, exists := seenOrigins[key]; exists {
			return fmt.Errorf("public API origin %q is configured more than once", origin)
		}
		seenOrigins[key] = struct{}{}
	}
	switch c.Database.Dialect {
	case database.SQLite, database.Postgres, database.MySQL:
	default:
		return fmt.Errorf("unsupported database dialect %q", c.Database.Dialect)
	}
	if err := database.ValidateDialectAvailable(c.Database.Dialect); err != nil {
		return err
	}
	if strings.TrimSpace(c.Database.DSN) == "" {
		return errors.New("database DSN is required")
	}
	if strings.TrimSpace(c.Media.Dir) == "" {
		return errors.New("media directory is required")
	}
	if c.Media.MinFreeBytes > 1<<50 {
		return errors.New("media minimum free space exceeds limit")
	}
	if c.Media.WatermarkText != "" {
		position := c.Media.WatermarkPosition
		if position != "" && position != "bottom-right" && position != "bottom-left" && position != "top-right" && position != "center" {
			return errors.New("invalid media watermark position")
		}
		if c.Media.WatermarkOpacity != 0 && (c.Media.WatermarkOpacity < .1 || c.Media.WatermarkOpacity > 1) {
			return errors.New("media watermark opacity must be between 0.1 and 1")
		}
		if c.Media.WatermarkMargin < 0 || c.Media.WatermarkMargin > 1000 {
			return errors.New("invalid media watermark margin")
		}
	}
	for _, host := range c.Media.AllowedRefererHosts {
		host = strings.TrimSpace(host)
		if host == "" || strings.ContainsAny(host, "/\\@:") {
			return errors.New("invalid media referer host")
		}
		parsed, err := url.Parse("https://" + host)
		if err != nil || parsed.Hostname() == "" || parsed.Host != host {
			return errors.New("invalid media referer host")
		}
	}
	if c.Media.StorageDriver == "" {
		c.Media.StorageDriver = "local"
	}
	if c.Media.StorageDriver != "local" && c.Media.StorageDriver != "s3" {
		return fmt.Errorf("unsupported media storage driver %q", c.Media.StorageDriver)
	}
	if err := validateMediaStorageBuild(c.Media.StorageDriver); err != nil {
		return err
	}
	if err := validateRedisBuild(c.Redis.URL); err != nil {
		return err
	}
	if c.Media.StorageDriver == "s3" && (strings.TrimSpace(c.Media.S3Endpoint) == "" || strings.TrimSpace(c.Media.S3Bucket) == "") {
		return errors.New("s3 media storage requires endpoint and bucket")
	}
	if c.Media.CDNBaseURL != "" {
		parsed, err := url.Parse(c.Media.CDNBaseURL)
		if err != nil || !isHTTPBaseURL(parsed) {
			return fmt.Errorf("invalid media CDN base URL %q", c.Media.CDNBaseURL)
		}
	}
	if c.License.Required {
		if strings.TrimSpace(c.License.File) == "" || strings.TrimSpace(c.License.ProjectID) == "" || strings.TrimSpace(c.License.Edition) == "" {
			return errors.New("required license needs file, project_id and edition")
		}
		if len(c.License.Features) > 64 {
			return errors.New("license feature list exceeds limit")
		}
	}
	mailProvider := strings.ToLower(strings.TrimSpace(c.Mail.Provider))
	switch mailProvider {
	case "", "smtp":
		if c.Mail.Host == "" {
			if c.Mail.Username != "" || c.Mail.Password != "" {
				return errors.New("mail username and password require an SMTP host")
			}
		}
		if c.Mail.Host != "" {
			if strings.TrimSpace(c.Mail.From) == "" {
				return errors.New("mail from is required when SMTP is configured")
			}
			if c.Mail.Port <= 0 || c.Mail.Port > 65535 {
				return errors.New("mail port is invalid")
			}
			if c.Mail.Username == "" && c.Mail.Password != "" {
				return errors.New("mail password requires username")
			}
			if c.Mail.Username != "" && !c.Mail.StartTLS {
				return errors.New("mail SMTP AUTH requires STARTTLS")
			}
		}
	case "resend", "postmark":
		if strings.TrimSpace(c.Mail.APIKey) == "" || strings.ContainsAny(c.Mail.APIKey, "\r\n\x00") {
			return errors.New("mail api_key is required for HTTP mail providers")
		}
		if strings.TrimSpace(c.Mail.From) == "" {
			return errors.New("mail from is required for HTTP mail providers")
		}
		if strings.TrimSpace(c.Mail.EndpointURL) != "" {
			parsed, err := url.Parse(strings.TrimSpace(c.Mail.EndpointURL))
			if err != nil || !isHTTPBaseURL(parsed) {
				return errors.New("mail endpoint_url is invalid")
			}
		}
	default:
		return errors.New("mail provider must be smtp, resend, or postmark")
	}
	if c.Mail.From != "" {
		from := strings.TrimSpace(c.Mail.From)
		parsed, err := mail.ParseAddress(from)
		if err != nil || parsed.Address != from || strings.ContainsAny(from, "\r\n") {
			return errors.New("mail from is invalid")
		}
	}
	if c.Mail.MaxPerSecond < 0 || c.Mail.MaxPerSecond > 3600 || c.Mail.MaxPerHour < 0 || c.Mail.MaxPerHour > 100_000 {
		return errors.New("SMTP rate limits are invalid")
	}
	if (c.Forms.TurnstileSiteKey == "") != (c.Forms.TurnstileSecretKey == "") {
		return errors.New("Turnstile site key and secret key must be configured together")
	}
	if len(c.Forms.TurnstileSiteKey) > 256 || len(c.Forms.TurnstileSecretKey) > 512 || strings.ContainsAny(c.Forms.TurnstileSiteKey+c.Forms.TurnstileSecretKey, "\r\n") {
		return errors.New("Turnstile configuration is invalid")
	}
	if len(c.SEO.OGCacheDir) > 4096 || len(c.SEO.FontsDir) > 4096 || strings.ContainsAny(c.SEO.OGCacheDir+c.SEO.FontsDir, "\r\n\x00") {
		return errors.New("SEO asset directory is invalid")
	}
	if len(c.Analytics.HashKey) > 4096 || strings.ContainsAny(c.Analytics.HashKey, "\r\n\x00") {
		return errors.New("analytics hash key is invalid")
	}
	if len(c.Observability.SentryDSN) > 4096 || strings.ContainsAny(c.Observability.SentryDSN, "\r\n\x00") {
		return errors.New("Sentry configuration is invalid")
	}
	if c.Analytics.NoCookieEnabled {
		analyticsModule := false
		for _, module := range c.Modules {
			if module == "analytics" {
				analyticsModule = true
				break
			}
		}
		if !analyticsModule {
			return errors.New("no-cookie analytics requires the analytics module")
		}
		if len(c.Analytics.HashKey) < 32 {
			return errors.New("no-cookie analytics requires an analytics hash key of at least 32 bytes")
		}
	}
	if publicOrigin != nil && publicOrigin.Scheme == "https" {
		if strings.TrimSpace(c.Analytics.HashKey) != "" && IsTestAnalyticsHashKey(c.Analytics.HashKey) {
			return errors.New("analytics.hash_key contains a development/placeholder key under an HTTPS public origin")
		}
	}
	return nil
}

func validatePrintConfig(p PrintConfig) error {
	if strings.ContainsAny(p.TemplatesDir, "\x00\r\n") || len(p.TemplatesDir) > 4096 {
		return errors.New("print.templates_dir is invalid")
	}
	if !p.PDFSidecar.Enabled {
		return nil
	}
	endpoint := strings.TrimSpace(p.PDFSidecar.Endpoint)
	if endpoint == "" || strings.ContainsAny(endpoint, "\x00\r\n") {
		return errors.New("print.pdf_sidecar.endpoint is required when pdf_sidecar is enabled")
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return errors.New("print.pdf_sidecar.endpoint must be a valid http or https URL")
	}
	if p.PDFSidecar.TimeoutSeconds < 0 || p.PDFSidecar.TimeoutSeconds > 120 {
		return errors.New("print.pdf_sidecar.timeout_seconds must be between 0 and 120")
	}
	return nil
}

func validateUpdateConfig(u UpdateConfig) error {
	rawURL := strings.TrimSpace(u.ManifestURL)
	if rawURL != "" {
		if strings.ContainsAny(rawURL, "\x00\r\n") {
			return errors.New("update.manifest_url contains invalid control characters")
		}
		parsed, err := url.Parse(rawURL)
		if err != nil || parsed.User != nil {
			return errors.New("update.manifest_url must be a valid URL without embedded credentials")
		}
		switch strings.ToLower(parsed.Scheme) {
		case "https", "http":
			if parsed.Host == "" {
				return errors.New("update.manifest_url http/https URL requires a host")
			}
		case "file":
			if strings.TrimSpace(parsed.Path) == "" {
				return errors.New("update.manifest_url file URL requires a file path")
			}
		default:
			return fmt.Errorf("unsupported update.manifest_url scheme %q (expected https, http or file)", parsed.Scheme)
		}
	}
	if len(u.PublicKey) > 256 || strings.ContainsAny(u.PublicKey, "\x00\r\n") {
		return errors.New("update.public_key exceeds 256 bytes or contains control characters")
	}
	return nil
}

func validateResidencyConfig(r ResidencyConfig) error {
	code := strings.TrimSpace(r.CountryCode)
	if code != "" && (len(code) != 2 || code[0] < 'A' || (code[0] > 'Z' && code[0] < 'a') || code[0] > 'z' || code[1] < 'A' || (code[1] > 'Z' && code[1] < 'a') || code[1] > 'z') {
		return fmt.Errorf("invalid residency.country_code %q (expected 2-letter ISO code)", r.CountryCode)
	}
	for _, field := range []struct {
		name string
		val  string
	}{
		{"residency.region", r.Region},
		{"residency.datacenter", r.Datacenter},
		{"residency.node_id", r.NodeID},
		{"residency.storage_region", r.StorageRegion},
		{"residency.backup_region", r.BackupRegion},
	} {
		if len(field.val) > 64 || strings.ContainsAny(field.val, "\x00\r\n") {
			return fmt.Errorf("%s contains invalid characters or exceeds 64 bytes", field.name)
		}
	}
	return nil
}

func validateSandboxConfig(s SandboxConfig) error {
	if s.ResetIntervalMinutes != 0 && (s.ResetIntervalMinutes < 5 || s.ResetIntervalMinutes > 1440) {
		return errors.New("sandbox.reset_interval_minutes must be 0 or between 5 and 1440")
	}
	if len(s.BannerMessage) > 280 || strings.ContainsAny(s.BannerMessage, "\x00\r\n") {
		return errors.New("sandbox.banner_message exceeds 280 bytes or contains control characters")
	}
	return nil
}

func validateSecurityFenceConfig(s Security) error {
	mode := strings.ToLower(strings.TrimSpace(s.Egress.Mode))
	switch mode {
	case "", "open", "airgapped":
	case "allowlist":
		if len(s.Egress.AllowedHosts) == 0 || len(s.Egress.AllowedHosts) > 256 {
			return errors.New("security.egress.allowed_hosts requires 1..256 entries in allowlist mode")
		}
	default:
		return fmt.Errorf("unsupported security.egress.mode %q (expected open, allowlist or airgapped)", s.Egress.Mode)
	}
	if len(s.Egress.AllowedHosts) > 256 {
		return errors.New("security.egress.allowed_hosts must not exceed 256 entries")
	}
	for _, entry := range s.Egress.AllowedHosts {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" || len(trimmed) > 255 || strings.ContainsAny(trimmed, " \t\r\n\x00/\\?#@") {
			return fmt.Errorf("invalid security.egress.allowed_hosts entry %q", entry)
		}
		if host, port, err := net.SplitHostPort(trimmed); err == nil {
			if host == "" || port == "" {
				return fmt.Errorf("invalid security.egress.allowed_hosts entry %q", entry)
			}
		}
	}
	if len(s.AdminAllowedCIDRs) > 256 {
		return errors.New("security.admin_allowed_cidrs must not exceed 256 entries")
	}
	for _, raw := range s.AdminAllowedCIDRs {
		trimmed := strings.TrimSpace(raw)
		if _, err := netip.ParsePrefix(trimmed); err != nil {
			if _, addrErr := netip.ParseAddr(trimmed); addrErr != nil {
				return fmt.Errorf("invalid security.admin_allowed_cidrs entry %q", raw)
			}
		}
	}
	if len(s.AdminAllowedCountries) > 256 {
		return errors.New("security.admin_allowed_countries must not exceed 256 entries")
	}
	for _, code := range s.AdminAllowedCountries {
		trimmed := strings.TrimSpace(code)
		if len(trimmed) != 2 || trimmed[0] < 'A' || (trimmed[0] > 'Z' && trimmed[0] < 'a') || trimmed[0] > 'z' || trimmed[1] < 'A' || (trimmed[1] > 'Z' && trimmed[1] < 'a') || trimmed[1] > 'z' {
			return fmt.Errorf("invalid ISO country code %q in security.admin_allowed_countries", code)
		}
	}
	if len(s.NodeID) > 64 || strings.ContainsAny(s.NodeID, "\x00\r\n") {
		return errors.New("security.node_id contains invalid characters or exceeds 64 bytes")
	}
	if len(s.Region) > 64 || strings.ContainsAny(s.Region, "\x00\r\n") {
		return errors.New("security.region contains invalid characters or exceeds 64 bytes")
	}
	return nil
}

func validateSearchConfig(s Search) error {
	if err := validateSearchSynonymsConfig(s.Synonyms); err != nil {
		return err
	}
	driver := strings.ToLower(strings.TrimSpace(s.Driver))
	switch driver {
	case "", "sql":
		return nil
	case "meilisearch":
		if strings.TrimSpace(s.URL) == "" || strings.ContainsAny(s.URL, "\r\n\x00") {
			return errors.New("search.url is required for the meilisearch driver")
		}
		parsed, err := url.Parse(strings.TrimSpace(s.URL))
		if err != nil || parsed.Host == "" || parsed.User != nil {
			return errors.New("search.url must be a valid http or https URL without embedded credentials")
		}
		if parsed.Scheme != "http" && parsed.Scheme != "https" {
			return errors.New("search.url must use http or https")
		}
		if strings.ContainsAny(s.Index, "\r\n\x00") {
			return errors.New("search.index contains invalid control characters")
		}
		return nil
	default:
		return fmt.Errorf("unsupported search.driver %q (expected sql or meilisearch)", s.Driver)
	}
}

func validateSearchSynonymsConfig(rules []SearchSynonym) error {
	if len(rules) > 256 {
		return errors.New("search.synonyms exceeds maximum of 256 rules")
	}
	for i, rule := range rules {
		if strings.ContainsAny(rule.Locale, "\r\n\x00") || strings.ContainsAny(rule.Term, "\r\n\x00") {
			return fmt.Errorf("search.synonyms[%d] contains invalid control characters", i)
		}
		if trimmedLocale := strings.TrimSpace(rule.Locale); trimmedLocale != "" {
			loc := canonical.Locale(trimmedLocale)
			if len(loc) < 2 || len(loc) > 16 || strings.ContainsAny(loc, "_ ") {
				return fmt.Errorf("search.synonyms[%d] has invalid locale %q", i, rule.Locale)
			}
		}
		if len(rule.Synonyms) > 16 {
			return fmt.Errorf("search.synonyms[%d] exceeds maximum of 16 synonyms", i)
		}
		seen := make(map[string]bool, len(rule.Synonyms))
		for _, syn := range rule.Synonyms {
			if strings.ContainsAny(syn, "\r\n\x00") {
				return fmt.Errorf("search.synonyms[%d] contains invalid control characters", i)
			}
			norm := strings.ToLower(strings.TrimSpace(syn))
			if norm == "" {
				return fmt.Errorf("search.synonyms[%d] contains an empty synonym", i)
			}
			seen[norm] = true
		}
		if strings.TrimSpace(rule.Term) != "" {
			if len(seen) < 1 {
				return fmt.Errorf("search.synonyms[%d] requires at least 1 synonym for term %q", i, rule.Term)
			}
		} else if len(seen) < 2 {
			return fmt.Errorf("search.synonyms[%d] equivalence group requires at least 2 distinct synonyms", i)
		}
	}
	return nil
}

// IsPlaceholderText reports whether a config value still holds a template or TODO marker.
func IsPlaceholderText(val string) bool {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" {
		return false
	}
	upper := strings.ToUpper(trimmed)
	return upper == "CHANGE_ME" || upper == "CHANGEME" || strings.Contains(upper, "CHANGE_ME") || strings.Contains(upper, "TODO")
}

// IsTestAnalyticsHashKey reports whether an analytics hash key contains local/dev placeholder markers.
func IsTestAnalyticsHashKey(val string) bool {
	lower := strings.ToLower(strings.TrimSpace(val))
	if lower == "" {
		return false
	}
	return strings.Contains(lower, "local-dev") || strings.Contains(lower, "dev-key") || IsPlaceholderText(val)
}
