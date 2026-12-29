package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/cache"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/updater"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/news"
	"github.com/hydrohq/hydrogo/modules/pages"
)

type pageCache interface {
	GetOrLoad(string, func() (pages.Page, error)) (pages.Page, error)
	GetOrLoadAtGeneration(string, uint64, func() (pages.Page, error)) (pages.Page, error)
	Clear()
	Stats() cache.Stats
}

type newsCache interface {
	GetOrLoad(string, func() (news.Item, error)) (news.Item, error)
	GetOrLoadAtGeneration(string, uint64, func() (news.Item, error)) (news.Item, error)
	Clear()
	Stats() cache.Stats
}

func clearPublicCaches(page pageCache, newsItems newsCache, html *server.PublicHTMLCache) {
	if page != nil {
		page.Clear()
	}
	if newsItems != nil {
		newsItems.Clear()
	}
	if html != nil {
		html.Clear()
	}
}

var (
	// version, edition, customBuild, builtPlugins, builtGoVersion, sdkVersion, and default update coordinates are overridden at release/build time via -ldflags.
	version                  = "0.23.1"
	edition                  = "core"
	customBuild              = ""
	builtPlugins             = ""
	builtGoVersion           = ""
	sdkVersion               = "1.0.0"
	buildCommit              = "unknown"
	buildTime                = "unknown"
	defaultUpdateManifestURL = updater.DefaultManifestURL
	defaultUpdatePublicKey   = "5Bs/m0R+qLXj5vOBW4kB1g17Wls0gySO1xPh/27xP0Q="
)

func isCustomBuild() bool {
	return strings.EqualFold(strings.TrimSpace(customBuild), "true") ||
		strings.EqualFold(strings.TrimSpace(edition), "custom") ||
		len(parseBuiltPluginsList(builtPlugins)) > 0
}

type versionInfo struct {
	Version         string   `json:"version"`
	Edition         string   `json:"edition,omitempty"`
	CustomBuild     bool     `json:"custom_build,omitempty"`
	Plugins         []string `json:"plugins,omitempty"`
	BuiltGoVersion  string   `json:"built_go_version,omitempty"`
	Commit          string   `json:"commit"`
	BuildTime       string   `json:"build_time"`
	GoVersion       string   `json:"go_version"`
	SchemaMigration string   `json:"schema_migration"`
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "hydro:", err)
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stderr)
		return errors.New("a command is required")
	}

	switch args[0] {
	case "icons":
		return runIconPack(args[1:], stdout, stderr)
	case "healthcheck":
		if len(args) != 1 {
			return errors.New("healthcheck takes no arguments")
		}
		address := os.Getenv("HYDRO_HEALTHCHECK_URL")
		if address == "" {
			address = "http://127.0.0.1:8080/healthz"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil) // #nosec G704 -- the healthcheck URL is the operator's own (HYDRO_HEALTHCHECK_URL)
		if err != nil {
			return err
		}
		hcClient := &http.Client{
			Timeout: 3 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := hcClient.Do(req) // #nosec G704 -- the healthcheck URL is the operator's own (HYDRO_HEALTHCHECK_URL)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("healthcheck returned %s", resp.Status)
		}
		return nil
	case "version":
		if len(args) == 1 {
			_, err := fmt.Fprintln(stdout, version)
			return err
		}
		if len(args) == 2 && args[1] == "--json" {
			info, err := currentVersionInfo()
			if err != nil {
				return err
			}
			data, err := json.Marshal(info)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, string(data))
			return err
		}
		return errors.New("version accepts only --json")
	case "content-type":
		return contentTypeCommand(args[1:], stdout, stderr)
	case "i18n":
		return i18nCommand(args[1:], stdout, stderr)
	case "new", "init":
		return newCommand(args[0], args[1:], stdin, stdout, stderr)
	case "plugin":
		return pluginCommand(args[1:], stdout, stderr)
	case "pack":
		return packCommand(args[1:], stdout, stderr)
	case "build":
		return buildCommand(args[1:], stdout, stderr)
	case "serve":
		return serve(args[1:], stderr)
	case "run", "dev":
		return devCommand(args[1:], stdout, stderr)
	case "migrate":
		return migrate(args[1:], stderr)
	case "rollback":
		return rollbackCommand(args[1:], stdout, stderr)
	case "ban":
		return ipBanCommand(args[1:], false, stdout, stderr)
	case "unban":
		return ipBanCommand(args[1:], true, stdout, stderr)
	case "migration":
		return migrationCommand(args[1:], stdout, stderr)
	case "upgrade":
		return upgrade(args[1:], stdout, stderr)
	case "audit":
		return auditCommand(args[1:], stdout, stderr)
	case "service-account":
		return serviceAccountCommand(args[1:], stdout, stderr)
	case "create-admin":
		return createAdmin(args[1:], stdin, stdout, stderr)
	case "create-user":
		return createUser(args[1:], stdin, stdout, stderr)
	case "seed-test-users":
		return seedTestUsers(args[1:], stdout, stderr)
	case "generate":
		return generateCommand(args[1:], stdout, stderr)
	case "seed-demo":
		return seedDemo(args[1:], stdout, stderr)
	case "seed":
		return seedDemo(args[1:], stdout, stderr)
	case "clean":
		return cleanDemoCommand(args[1:], stdout, stderr)
	case "sdk":
		return sdkCommand(args[1:], stdout, stderr)
	case "schema":
		return schemaCommand(args[1:], stdout, stderr)
	case "db":
		return dbCommand(args[1:], stdout, stderr)
	case "doctor":
		return doctor(args[1:], stdout, stderr)
	case "validate":
		return validateCommand(args[1:], stdout, stderr)
	case "verify":
		return verifyCommand(args[1:], stdout, stderr)
	case "test":
		return testCommand(args[1:], stdout, stderr)
	case "backup":
		return backupCommand(args[1:], stdout, stderr)
	case "restore":
		return restoreCommand(args[1:], stdout, stderr)
	case "portable":
		return portableCommand(args[1:], stdout, stderr)
	case "privacy":
		return privacyCommand(args[1:], stdout, stderr)
	case "compliance":
		return complianceCommand(args[1:], stdout, stderr)
	case "release":
		return releaseCommand(args[1:], stdout, stderr)
	case "mcp":
		return mcpCommand(args[1:], stdin, stdout, stderr)
	case "agents":
		return agentsCommand(args[1:], stdout, stderr)
	case "runtime":
		return runtimeCommand(args[1:], stdout, stderr)
	case "jobs":
		return jobsCommand(args[1:], stdout, stderr)
	case "workflow":
		return workflowCommand(args[1:], stdout, stderr)
	case "search":
		return searchCommand(args[1:], stdout, stderr)
	case "commerce":
		return commerceCommand(args[1:], stdout, stderr)
	case "tenant":
		return tenantCommand(args[1:], stdin, stdout, stderr)
	case "profile":
		return profileCommand(args[1:], stdout, stderr)
	case "events":
		return eventsCommand(args[1:], stdout)
	case "scan-links":
		return scanLinksCommand(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return nil
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

type repeatedFlag []string

func (f *repeatedFlag) String() string { return strings.Join(*f, ",") }
func (f *repeatedFlag) Set(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("repeated value cannot be empty")
	}
	*f = append(*f, value)
	return nil
}

var migrationIDPattern = regexp.MustCompile(`^[0-9]{12}_[a-z][a-z0-9_]{1,62}$`)

func currentVersionInfo() (versionInfo, error) {
	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return versionInfo{}, fmt.Errorf("read embedded migrations: %w", err)
	}
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			ids = append(ids, entry.Name())
		}
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return versionInfo{}, errors.New("no embedded migrations found")
	}
	return versionInfo{
		Version:         version,
		Edition:         edition,
		CustomBuild:     isCustomBuild(),
		Plugins:         parseBuiltPluginsList(builtPlugins),
		BuiltGoVersion:  builtGoVersion,
		Commit:          buildCommit,
		BuildTime:       buildTime,
		GoVersion:       runtime.Version(),
		SchemaMigration: ids[len(ids)-1],
	}, nil
}

func parseBuiltPluginsList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for _, item := range strings.Split(raw, ",") {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

type demoNewsSeed struct {
	id, slug, title, excerpt, takeaways, category, author, coverMediaID, tags, body string
	featured                                                                        bool
}

const (
	maxReleaseManifestBytes = 1 << 20
	maxTrustedKeyFileBytes  = 4 << 10
)
