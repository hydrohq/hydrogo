package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/pprof" // #nosec G108 -- handlers are mounted on a private mux bound to loopback only and gated by HYDRO_DEBUG_PPROF_ADDR
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"gopkg.in/yaml.v3"
)

// serveOptions are the serve-only command-line switches; everything else
// comes from config.Config.
type serveOptions struct {
	cgi            bool
	fastCGI        bool
	fastCGIAddress string
	dev            bool
	zeroConfig     bool
	runtime        runtimeFlags
}

// parseServeArgs parses the serve flags and loads the runtime configuration,
// applying the standalone HTTPS switches.
func parseServeArgs(args []string, stderr io.Writer) (serveOptions, config.Config, error) {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	cgiMode := flags.Bool("cgi", false, "handle one request from a CGI web server")
	fastCGIMode := flags.Bool("fastcgi", false, "serve FastCGI requests (via standard input or listener)")
	fastCGIAddress := flags.String("fastcgi-address", "", "FastCGI listener address (loopback like 127.0.0.1:9001; if empty, uses standard input / mod_fcgid)")
	sslMode := flags.String("ssl", "", "enable standalone HTTPS with --ssl=auto")
	sslDomain := flags.String("domain", "", "hostname for standalone HTTPS")
	devFlag := flags.Bool("dev", false, "development mode: relaxed headers, demo frontend and Redis fallback; requires a loopback --address")
	values := addRuntimeFlags(flags)
	if err := flags.Parse(args); err != nil {
		return serveOptions{}, config.Config{}, err
	}
	if flags.NArg() != 0 {
		return serveOptions{}, config.Config{}, fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if *cgiMode && *fastCGIMode {
		return serveOptions{}, config.Config{}, errors.New("--cgi and --fastcgi cannot be combined")
	}

	set := make(map[string]bool)
	flags.Visit(func(item *flag.Flag) { set[item.Name] = true })
	explicitConfig := set["config"] || strings.TrimSpace(*values.configPath) != ""
	explicitDSN := set["database-dsn"] || strings.TrimSpace(*values.databaseDSN) != "" || strings.TrimSpace(os.Getenv("HYDRO_DATABASE_DSN")) != ""
	explicitDialect := strings.TrimSpace(os.Getenv("HYDRO_DATABASE_DIALECT"))
	if set["database-dialect"] {
		explicitDialect = strings.TrimSpace(*values.databaseDialect)
	}
	nonSQLiteDialect := explicitDialect != "" && !strings.EqualFold(explicitDialect, string(database.SQLite))
	_, configStatErr := os.Stat("config.yaml")
	zeroConfig := !explicitConfig && !explicitDSN && !nonSQLiteDialect && !isProductionEnvironment() && errors.Is(configStatErr, os.ErrNotExist)

	opts := serveOptions{cgi: *cgiMode, fastCGI: *fastCGIMode, fastCGIAddress: *fastCGIAddress, dev: *devFlag, zeroConfig: zeroConfig, runtime: values}
	if zeroConfig {
		for _, dir := range []string{"hydro_data", filepath.Join("hydro_data", "media"), "content-types"} {
			if err := os.MkdirAll(dir, 0o750); err != nil { // #nosec G301 -- local zero-config runtime directories
				return serveOptions{}, config.Config{}, fmt.Errorf("create zero-config directory %s: %w", dir, err)
			}
		}
	}

	cfg, err := loadRuntimeConfigWithZeroConfig(flags, values, zeroConfig)
	if err != nil {
		return serveOptions{}, config.Config{}, err
	}
	if zeroConfig {
		if strings.TrimSpace(os.Getenv("HYDRO_MEDIA_DIR")) == "" {
			cfg.Media.Dir = filepath.Join(".", "hydro_data", "media")
		}
		if strings.TrimSpace(os.Getenv("HYDRO_CONTENT_TYPES_DIR")) == "" {
			cfg.ContentTypesDir = "content-types"
		}
		// Config files without an i18n block keep the historical "tr" default (live
		// deployments rely on it); a zero-config start is new, so it speaks English.
		if strings.TrimSpace(os.Getenv("HYDRO_DEFAULT_LOCALE")) == "" && strings.TrimSpace(os.Getenv("HYDRO_LOCALES")) == "" {
			cfg.I18N.DefaultLocale = "en"
			cfg.I18N.Locales = []string{"en"}
		}
	}
	if (zeroConfig || opts.dev) && !isProductionEnvironment() && len(cfg.Security.PublicAPIOrigins) == 0 {
		cfg.Security.PublicAPIOrigins = []string{
			"http://localhost:3000",
			"http://127.0.0.1:3000",
			"http://localhost:5173",
			"http://127.0.0.1:5173",
			"http://localhost:4321",
			"http://127.0.0.1:4321",
		}
	}
	if *sslMode != "" {
		if *sslMode != "auto" || strings.TrimSpace(*sslDomain) == "" {
			return serveOptions{}, config.Config{}, errors.New("--ssl=auto requires --domain")
		}
		if cfg.HTTP.BehindProxy {
			return serveOptions{}, config.Config{}, errors.New("standalone automatic TLS cannot run behind a reverse proxy")
		}
		cfg.HTTP.AutoTLS, cfg.HTTP.Domain = true, strings.TrimSpace(*sslDomain)
		if cfg.HTTP.PublicOrigin == "" {
			cfg.HTTP.PublicOrigin = "https://" + cfg.HTTP.Domain
		}
		cfg.Security.EnableHSTS = true
		cfg.Security.SecureCookies = true
	}
	if cfg.HTTP.AutoTLS {
		if cfg.HTTP.PublicOrigin == "" {
			cfg.HTTP.PublicOrigin = "https://" + cfg.HTTP.Domain
		}
		cfg.Security.EnableHSTS, cfg.Security.SecureCookies = true, true
		if err := cfg.Validate(); err != nil {
			return serveOptions{}, config.Config{}, err
		}
	}
	return opts, cfg, nil
}

// isPlatformMode reports whether the platform / multi-tenant store factory
// or tenancy mode is active for this configuration.
func isPlatformMode(cfg config.Config) bool {
	return cfg.Tenancy.Enabled || strings.TrimSpace(cfg.Factory.BaseDomain) != "" || strings.TrimSpace(os.Getenv("HYDRO_BASE_DOMAIN")) != ""
}

func (a *serveApp) isPlatformMode() bool {
	return isPlatformMode(a.cfg)
}

func (a *serveApp) resolvedSiteURL() string {
	if s := strings.TrimSpace(a.cfg.HTTP.SiteURL); s != "" {
		return s
	}
	return strings.TrimSpace(a.cfg.HTTP.PublicOrigin)
}

// configureTenancy builds the host resolver and the sorted list of tenant
// scopes when tenancy is enabled.
func configureTenancy(cfg config.Config) (*tenant.HostResolver, []tenant.Scope, error) {
	var tenantResolver *tenant.HostResolver
	var tenantScopes []tenant.Scope
	if isPlatformMode(cfg) {
		hostScopes := make(map[string]tenant.Scope, len(cfg.Tenancy.Hosts))
		hostNames := make([]string, 0, len(cfg.Tenancy.Hosts))
		for host := range cfg.Tenancy.Hosts {
			hostNames = append(hostNames, host)
		}
		sort.Strings(hostNames)
		seenTenants := make(map[string]bool)
		for _, host := range hostNames {
			tenantID := cfg.Tenancy.Hosts[host]
			scope, scopeErr := tenant.NewScope(tenantID, tenantID)
			if scopeErr != nil {
				return nil, nil, fmt.Errorf("tenancy host %q: %w", host, scopeErr)
			}
			hostScopes[host] = scope
			if !seenTenants[tenantID] {
				seenTenants[tenantID] = true
				tenantScopes = append(tenantScopes, scope)
			}
		}
		requireHost := cfg.Tenancy.RequireHost
		if !cfg.Tenancy.Enabled {
			requireHost = false
		}
		resolver := tenant.NewHostResolver(hostScopes, requireHost)
		tenantResolver = &resolver
	}
	return tenantResolver, tenantScopes, nil
}

// enableDevMode turns on development mode for --dev or HYDRO_DEV_MODE=1. The
// returned restore function unsets HYDRO_DEV_MODE again when serve set it.
func enableDevMode(address string, devFlag bool, stderr io.Writer) (bool, func(), error) {
	restore := func() {}
	devModeEnv := strings.TrimSpace(os.Getenv("HYDRO_DEV_MODE")) == "1"
	devMode := devFlag || devModeEnv
	if devMode {
		if !devModeEnv {
			// Other packages read HYDRO_DEV_MODE; scope it to this serve call.
			_ = os.Setenv("HYDRO_DEV_MODE", "1")
			restore = func() { _ = os.Unsetenv("HYDRO_DEV_MODE") }
		}
		if err := enforceDevModeLocalBind(address); err != nil {
			restore()
			return false, func() {}, err
		}
		printDevModeWarning(stderr)
	}
	return devMode, restore, nil
}

// startDebugPprof serves net/http/pprof on HYDRO_DEBUG_PPROF_ADDR (loopback
// only) and returns a function that stops it.
func startDebugPprof() (func(), error) {
	addr := strings.TrimSpace(os.Getenv("HYDRO_DEBUG_PPROF_ADDR"))
	if addr == "" {
		return func() {}, nil
	}
	if host, _, splitErr := net.SplitHostPort(addr); splitErr != nil || (host != "127.0.0.1" && host != "localhost") {
		return nil, errors.New("HYDRO_DEBUG_PPROF_ADDR must bind to 127.0.0.1 or localhost")
	}
	// Its own mux, so the profiling endpoints exist only on this loopback
	// listener and never on http.DefaultServeMux.
	mux := http.NewServeMux()
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)
	pprofSrv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = pprofSrv.ListenAndServe() }()
	return func() { _ = pprofSrv.Close() }, nil
}

// enforceDevModeLocalBind requires --dev/HYDRO_DEV_MODE to bind only to a
// loopback address, so a development server is never reachable from outside
// the local machine.
func enforceDevModeLocalBind(address string) error {
	host, _, err := net.SplitHostPort(strings.TrimSpace(address))
	if err != nil {
		return fmt.Errorf("--dev/HYDRO_DEV_MODE requires a valid --address host:port, got %q: %w", address, err)
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return fmt.Errorf("--dev/HYDRO_DEV_MODE refused: server must bind to 127.0.0.1, localhost or ::1 (got %q)", host)
	}
	return nil
}

// printDevModeWarning prints a banner so a dev-mode server is never mistaken
// for a production one.
func printDevModeWarning(stderr io.Writer) {
	fmt.Fprint(stderr, `
################################################################
#   DEV MODE - NOT FOR PRODUCTION                              #
#   Enabled via --dev/HYDRO_DEV_MODE; bound to loopback only.  #
################################################################
`)
}

type runtimeFlags struct {
	capacityProfile *string
	configPath      *string
	address         *string
	databaseDialect *string
	databaseDSN     *string
	safeMode        *bool
}

func addRuntimeFlags(flags *flag.FlagSet) runtimeFlags {
	return runtimeFlags{
		capacityProfile: flags.String("capacity-profile", "", "compact, standard or distributed"),
		configPath:      flags.String("config", "", "YAML config file"),
		address:         flags.String("address", "", "HTTP listen address"),
		databaseDialect: flags.String("database-dialect", "", "sqlite, postgres, or mysql"),
		databaseDSN:     flags.String("database-dsn", "", "database connection string"),
		safeMode:        flags.Bool("safe-mode", false, "suppress external integrations and non-essential workers"),
	}
}

// loadMaintenanceConfig is loadRuntimeConfig for commands that never deliver to
// a hook or webhook, so they do not need those secrets in their environment.
func loadMaintenanceConfig(flags *flag.FlagSet, values runtimeFlags) (config.Config, error) {
	return loadConfig(flags, values, true, false)
}

func loadRuntimeConfig(flags *flag.FlagSet, values runtimeFlags) (config.Config, error) {
	return loadConfig(flags, values, false, false)
}

func loadRuntimeConfigWithZeroConfig(flags *flag.FlagSet, values runtimeFlags, zeroConfig bool) (config.Config, error) {
	return loadConfig(flags, values, false, zeroConfig)
}

func loadConfig(flags *flag.FlagSet, values runtimeFlags, skipDeliverySecrets, zeroConfig bool) (config.Config, error) {
	set := make(map[string]bool)
	flags.Visit(func(item *flag.Flag) { set[item.Name] = true })
	configPath := strings.TrimSpace(*values.configPath)
	if !set["config"] && configPath == "" {
		if info, err := os.Stat("config.yaml"); err == nil && !info.IsDir() {
			configPath = "config.yaml"
		}
	}
	overrides := config.Overrides{SkipDeliverySecrets: skipDeliverySecrets}
	if set["capacity-profile"] {
		overrides.CapacityProfile = values.capacityProfile
	}
	if set["address"] {
		overrides.HTTPAddress = values.address
	}
	usingHydroData := false
	if set["database-dialect"] {
		overrides.DatabaseDialect = values.databaseDialect
	} else if zeroConfig {
		sqliteDialect := string(database.SQLite)
		overrides.DatabaseDialect = &sqliteDialect
	} else if configPath == "" && !set["database-dsn"] && strings.TrimSpace(os.Getenv("HYDRO_DATABASE_DSN")) == "" && !isProductionEnvironment() {
		if info, err := os.Stat(filepath.Join("hydro_data", "hydro.db")); err == nil && !info.IsDir() {
			sqliteDialect := string(database.SQLite)
			overrides.DatabaseDialect = &sqliteDialect
			defaultDSN := filepath.Join(".", "hydro_data", "hydro.db")
			overrides.DatabaseDSN = &defaultDSN
			usingHydroData = true
		}
	}
	if set["database-dsn"] {
		overrides.DatabaseDSN = values.databaseDSN
	} else if zeroConfig {
		defaultDSN := filepath.Join(".", "hydro_data", "hydro.db")
		overrides.DatabaseDSN = &defaultDSN
	}
	if set["safe-mode"] {
		overrides.SafeMode = values.safeMode
	}
	cfg, err := config.Load(configPath, os.LookupEnv, overrides)
	if err != nil {
		return cfg, err
	}
	resolveConfigRelativePaths(&cfg, configPath, set)
	if usingHydroData {
		if strings.TrimSpace(os.Getenv("HYDRO_MEDIA_DIR")) == "" && (cfg.Media.Dir == "" || cfg.Media.Dir == "data/media" || cfg.Media.Dir == "media") {
			if info, statErr := os.Stat(filepath.Join("hydro_data", "media")); statErr == nil && info.IsDir() {
				cfg.Media.Dir = filepath.Join(".", "hydro_data", "media")
			}
		}
		if strings.TrimSpace(os.Getenv("HYDRO_CONTENT_TYPES_DIR")) == "" && cfg.ContentTypesDir == "" {
			cfg.ContentTypesDir = "content-types"
		}
	}
	return cfg, nil
}

func profileDatabaseOptions(budget capacity.Budget, profile capacity.Profile) database.OpenOptions {
	sqliteProfile := database.SQLiteCompactProfile
	switch profile {
	case capacity.Distributed:
		sqliteProfile = database.SQLitePerformanceProfile
	case capacity.Standard:
		sqliteProfile = database.SQLiteVPSProfile
	default:
		sqliteProfile = database.SQLiteCompactProfile
	}
	return database.OpenOptions{
		MaxOpenConns:  budget.DBMaxOpenConns,
		MaxIdleConns:  budget.DBMaxIdleConns,
		SQLiteProfile: sqliteProfile,
	}
}

func moduleEnabled(modules []string, wanted string) bool {
	wanted = strings.ToLower(strings.TrimSpace(wanted))
	for _, module := range modules {
		if strings.ToLower(strings.TrimSpace(module)) == wanted {
			return true
		}
	}
	return false
}

func enabledModuleSet(modules []string) map[string]bool {
	result := make(map[string]bool, len(modules))
	for _, module := range modules {
		name := strings.ToLower(strings.TrimSpace(module))
		if name != "" {
			result[name] = true
		}
	}
	return result
}

func demoFrontendEnabled() bool {
	if strings.TrimSpace(os.Getenv("HYDRO_DEV_MODE")) == "1" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HYDRO_ENABLE_DEMO_FRONTEND"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// resolveConfigRelativePaths makes relative paths written in a config file
// (database.dsn for SQLite, media dir, content type/workflow/dashboard dirs,
// print templates, backup dir, ...) relative to that config file's directory,
// not the caller's working directory. Values supplied through environment
// variables or CLI flags keep the caller's working-directory semantics.
func resolveConfigRelativePaths(cfg *config.Config, configPath string, explicitlySet map[string]bool) {
	if cfg == nil || strings.TrimSpace(configPath) == "" {
		return
	}
	baseDir := filepath.Dir(configPath)
	if baseDir == "" || baseDir == "." {
		return
	}
	// Only keys actually written in the YAML file are file-relative. Defaults
	// filled in by config.Load and values coming from env/flags keep their
	// working-directory semantics.
	explicit := explicitConfigPaths(configPath)
	resolve := func(value string) string {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" || filepath.IsAbs(trimmed) {
			return value
		}
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, ":memory:") || strings.Contains(lower, "://") || strings.HasPrefix(lower, "/") {
			return value
		}
		return filepath.Join(baseDir, trimmed)
	}
	envSet := func(names ...string) bool {
		for _, name := range names {
			if name != "" && os.Getenv(name) != "" {
				return true
			}
		}
		return false
	}
	resolveField := func(key, value string, envNames ...string) string {
		if !explicit[key] || envSet(envNames...) {
			return value
		}
		return resolve(value)
	}
	if !explicitlySet["content-types-dir"] {
		cfg.ContentTypesDir = resolveField("content_types_dir", cfg.ContentTypesDir, "HYDRO_CONTENT_TYPES_DIR")
	}
	cfg.WorkflowsDir = resolveField("workflows_dir", cfg.WorkflowsDir, "HYDRO_WORKFLOWS_DIR")
	cfg.DashboardsDir = resolveField("dashboards_dir", cfg.DashboardsDir, "HYDRO_DASHBOARDS_DIR")
	if explicit["database.dsn"] && !explicitlySet["database-dsn"] && !envSet("HYDRO_DATABASE_DSN") && !explicitlySet["database-dialect"] && !envSet("HYDRO_DATABASE_DIALECT") {
		if cfg.Database.Dialect == "" || cfg.Database.Dialect == database.SQLite {
			trimmed := strings.TrimSpace(cfg.Database.DSN)
			if trimmed != "" && !filepath.IsAbs(trimmed) && !strings.HasPrefix(strings.ToLower(trimmed), "file:") && trimmed != ":memory:" && !strings.Contains(strings.ToLower(trimmed), "://") {
				filePart, query, hasQuery := strings.Cut(trimmed, "?")
				resolved := resolve(filePart)
				if hasQuery {
					cfg.Database.DSN = resolved + "?" + query
				} else {
					cfg.Database.DSN = resolved
				}
			}
		}
	}
	cfg.Media.Dir = resolveField("media.dir", cfg.Media.Dir, "HYDRO_MEDIA_DIR")
	cfg.Backup.LocalDir = resolveField("backup.local_dir", cfg.Backup.LocalDir, "HYDRO_BACKUP_DIR")
	cfg.AdminExtensions.ManifestDir = resolveField("admin_extensions.manifest_dir", cfg.AdminExtensions.ManifestDir, "HYDRO_ADMIN_EXTENSION_MANIFEST_DIR")
	cfg.AdminExtensions.TrustedKeysFile = resolveField("admin_extensions.trusted_keys_file", cfg.AdminExtensions.TrustedKeysFile, "HYDRO_ADMIN_EXTENSION_TRUSTED_KEYS_FILE")
	cfg.SEO.OGCacheDir = resolveField("seo.og_cache_dir", cfg.SEO.OGCacheDir, "HYDRO_SEO_OG_CACHE_DIR")
	cfg.SEO.FontsDir = resolveField("seo.fonts_dir", cfg.SEO.FontsDir, "HYDRO_SEO_FONTS_DIR")
	cfg.GeoIP.DatabasePath = resolveField("geoip.database_path", cfg.GeoIP.DatabasePath)
	cfg.License.File = resolveField("license.file", cfg.License.File, "HYDRO_LICENSE_FILE")
	cfg.Print.TemplatesDir = resolveField("print.templates_dir", cfg.Print.TemplatesDir)
	cfg.AdminTheme.CustomCSS = resolveField("admin_theme.custom_css", cfg.AdminTheme.CustomCSS)
	cfg.Storefront.External.Dir = resolveField("storefront.external.dir", cfg.Storefront.External.Dir, "HYDRO_STOREFRONT_EXTERNAL_DIR")
	cfg.Storefront.External.StaticDir = resolveField("storefront.external.static_dir", cfg.Storefront.External.StaticDir, "HYDRO_STOREFRONT_EXTERNAL_STATIC_DIR")
	cfg.Storefront.External.EnvFile = resolveField("storefront.external.env_file", cfg.Storefront.External.EnvFile, "HYDRO_STOREFRONT_EXTERNAL_ENV_FILE")
}

// explicitConfigPaths lists the dotted YAML keys actually present in the
// config file. Missing or unreadable files yield an empty set.
func explicitConfigPaths(configPath string) map[string]bool {
	out := make(map[string]bool)
	raw, err := os.ReadFile(configPath) // #nosec G304 -- the operator's config file path
	if err != nil {
		return out
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return out
	}
	var walk func(prefix string, value any)
	walk = func(prefix string, value any) {
		switch node := value.(type) {
		case map[string]any:
			for key, child := range node {
				full := key
				if prefix != "" {
					full = prefix + "." + key
				}
				if _, isMap := child.(map[string]any); isMap {
					walk(full, child)
				} else {
					out[full] = true
				}
			}
		case map[any]any:
			for key, child := range node {
				name := fmt.Sprint(key)
				full := name
				if prefix != "" {
					full = prefix + "." + name
				}
				if _, isMap := child.(map[string]any); isMap {
					walk(full, child)
				} else {
					out[full] = true
				}
			}
		}
	}
	walk("", doc)
	return out
}
