package main

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	backupstore "github.com/hydrohq/hydrogo/internal/backup"
	"github.com/hydrohq/hydrogo/internal/capacity"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	jobstore "github.com/hydrohq/hydrogo/internal/jobs/sqlstore"
	"github.com/hydrohq/hydrogo/internal/media"
	"github.com/hydrohq/hydrogo/internal/ops"
	"github.com/hydrohq/hydrogo/internal/release"
	securitystore "github.com/hydrohq/hydrogo/internal/security/sqlstore"
	"github.com/hydrohq/hydrogo/internal/storage"
	"github.com/hydrohq/hydrogo/migrations"
)

func doctor(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	jsonOutput := flags.Bool("json", false, "Print machine-readable diagnostics")
	fix := flags.Bool("fix", false, "Repair safe local issues and report actions")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	cfg, err := loadRuntimeConfig(flags, values)
	if err != nil {
		return err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := database.OpenWithOptions(ctx, cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile))
	if err != nil {
		return fmt.Errorf("database: %w", err)
	}
	defer db.Close()
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("database ping: %w", err)
	}
	fixes := make([]string, 0, 2)
	var warnings []string
	if err := validateProductionOrigin(cfg); err != nil {
		warnings = append(warnings, err.Error())
	}
	var contentTypesCount int
	if cfg.ContentTypesDir != "" {
		if info, err := os.Stat(cfg.ContentTypesDir); err == nil && info.IsDir() {
			defs, err := contenttypes.LoadDir(cfg.ContentTypesDir)
			if err != nil {
				return fmt.Errorf("content types schema validation (%s): %w", cfg.ContentTypesDir, err)
			}
			contentTypesCount = len(defs)
		}
	}
	portAvailable := true
	if cfg.HTTP.Address != "" {
		ln, err := net.Listen("tcp", cfg.HTTP.Address)
		if err != nil {
			portAvailable = false
			warnings = append(warnings, fmt.Sprintf("http address %s cannot be bound (port in use or permission denied): %v", cfg.HTTP.Address, err))
		} else {
			_ = ln.Close()
		}
	}
	if cfg.Database.Dialect == database.SQLite && cfg.Database.DSN != ":memory:" && !strings.HasPrefix(cfg.Database.DSN, "file::memory:") {
		dbDir := filepath.Dir(cfg.Database.DSN)
		if idx := strings.Index(dbDir, "?"); idx != -1 {
			dbDir = dbDir[:idx]
		}
		if dbDir != "" && dbDir != "." {
			if info, err := os.Stat(dbDir); err == nil && info.IsDir() {
				if err := checkDirectoryWritable(dbDir); err != nil {
					return fmt.Errorf("database directory %q is not writable: %w", dbDir, err)
				}
			}
		}
	}
	sqliteJournalMode := ""
	sqliteForeignKeyViolations := 0
	if cfg.Database.Dialect == database.SQLite {
		if err := db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&sqliteJournalMode); err != nil {
			return fmt.Errorf("database journal mode check: %w", err)
		}
		if strings.ToLower(sqliteJournalMode) != "wal" && sqliteJournalMode != "memory" {
			warnings = append(warnings, fmt.Sprintf("sqlite journal_mode is %q; 'wal' is recommended for concurrent performance", sqliteJournalMode))
		}
		var busyTimeout int
		if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err == nil {
			if busyTimeout > 0 && busyTimeout < 1000 {
				warnings = append(warnings, fmt.Sprintf("sqlite busy_timeout is %dms; recommend >= 5000ms for write contention", busyTimeout))
			}
		}
		rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
		if err != nil {
			return fmt.Errorf("database foreign key check: %w", err)
		}
		for rows.Next() {
			sqliteForeignKeyViolations++
			if sqliteForeignKeyViolations > 1000 {
				break
			}
		}
		rowsErr := rows.Err()
		_ = rows.Close()
		if rowsErr != nil {
			return fmt.Errorf("database foreign key check: %w", rowsErr)
		}
		if sqliteForeignKeyViolations != 0 {
			return fmt.Errorf("database foreign key check found violations")
		}
		if *fix {
			var integrity string
			if err := db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil {
				return fmt.Errorf("database integrity check: %w", err)
			}
			if integrity != "ok" {
				return fmt.Errorf("database integrity check found an issue")
			}
			var busy, logFrames, checkpointed int
			if err := db.QueryRowContext(ctx, "PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &logFrames, &checkpointed); err != nil {
				return fmt.Errorf("database WAL checkpoint: %w", err)
			}
			if busy != 0 {
				return fmt.Errorf("database WAL checkpoint is busy")
			}
			fixes = append(fixes, "sqlite_wal_checkpoint_passive")

			if strings.ToLower(sqliteJournalMode) != "wal" && sqliteJournalMode != "memory" {
				var newMode string
				if err := db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&newMode); err == nil && strings.ToLower(newMode) == "wal" {
					sqliteJournalMode = newMode
					fixes = append(fixes, "sqlite_journal_mode_wal")
				}
			}
		}
	}
	if err := database.CheckCompatibilityForModules(ctx, db, cfg.Database.Dialect, migrations.FS, enabledModuleSet(cfg.Modules)); err != nil {
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "schema_migrations") && (strings.Contains(lower, "no such table") || strings.Contains(lower, "does not exist") || strings.Contains(lower, "doesn't exist")) {
			return fmt.Errorf("database is not initialized yet (no schema_migrations table) — run 'hydro serve' (auto-migrates in development) or 'hydro migrate' first")
		}
		return fmt.Errorf("schema compatibility: %w", err)
	}
	if err := os.MkdirAll(cfg.Media.Dir, 0o750); err != nil {
		return fmt.Errorf("media directory: %w", err)
	}
	mediaMode := ""
	info, err := os.Stat(cfg.Media.Dir)
	if err != nil {
		return fmt.Errorf("media directory: %w", err)
	}
	mediaMode = fmt.Sprintf("%04o", info.Mode().Perm())
	if *fix {
		if info.Mode().Perm() != 0o750 {
			if err := os.Chmod(cfg.Media.Dir, 0o750); err != nil { // #nosec G302 -- a directory needs the execute bit; 0750 is the access doctor --fix restores
				return fmt.Errorf("media directory permissions: %w", err)
			}
			fixes = append(fixes, "media_directory_mode_0750")
			mediaMode = "0750"
		}
	}
	if err := checkDirectoryWritable(cfg.Media.Dir); err != nil {
		return fmt.Errorf("media directory is not writable: %w", err)
	}
	backupTools := "sqlite"
	postgresBypassRLS := false
	if cfg.Database.Dialect == database.Postgres {
		if _, err := backupstore.LocatePostgresTools(); err != nil {
			return fmt.Errorf("PostgreSQL backup tools: %w", err)
		}
		backupTools = "pg_dump,pg_restore"
		var rolSuper, rolBypassRLS bool
		if err := db.QueryRowContext(ctx, "SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user").Scan(&rolSuper, &rolBypassRLS); err == nil {
			if rolSuper || rolBypassRLS {
				postgresBypassRLS = true
				warnings = append(warnings, "PostgreSQL role has SUPERUSER or BYPASSRLS (use NOSUPERUSER NOBYPASSRLS for RLS)")
			}
		}
	} else if cfg.Database.Dialect == database.MySQL {
		if _, err := backupstore.LocateMySQLTools(); err != nil {
			return fmt.Errorf("MySQL backup tools: %w", err)
		}
		backupTools = "mysqldump,mysql"
	}
	if isProductionEnvironment() && strings.TrimSpace(cfg.HTTP.PublicOrigin) != "" && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(cfg.HTTP.PublicOrigin)), "https://") {
		warnings = append(warnings, "http.public_origin should use https:// in production")
	}
	deadLetteredLiteral := "1"
	if cfg.Database.Dialect == database.Postgres {
		deadLetteredLiteral = "TRUE"
	}
	var deadLetteredJobs int64
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM jobs WHERE dead_lettered = "+deadLetteredLiteral+" AND type <> 'ext_cron'").Scan(&deadLetteredJobs); err != nil {
		return fmt.Errorf("job diagnostics: %w", err)
	}
	alarmSnap := ops.Snapshot{
		Now:               time.Now().UTC(),
		DeadLettered:      deadLetteredJobs,
		PostgresBypassRLS: postgresBypassRLS,
	}
	if cfg.Media.MinFreeBytes > 0 {
		if freeBytes, err := storage.AvailableBytes(cfg.Media.Dir); err == nil {
			alarmSnap.DiskFreeBytes = freeBytes
			alarmSnap.DiskMinBytes = uint64(cfg.Media.MinFreeBytes)
		}
	}
	alarms := ops.Evaluate(alarmSnap)
	if *jsonOutput {
		version, err := currentVersionInfo()
		if err != nil {
			return err
		}
		data, err := json.Marshal(struct {
			Version                    string      `json:"version"`
			Commit                     string      `json:"commit"`
			BuildTime                  string      `json:"build_time"`
			SchemaMigration            string      `json:"schema_migration"`
			Profile                    string      `json:"profile"`
			Database                   string      `json:"database"`
			BackupTools                string      `json:"backup_tools"`
			CacheEntries               int         `json:"cache_entries"`
			QueueEntries               int         `json:"queue_entries"`
			WorkerConcurrency          int         `json:"worker_concurrency"`
			DeadLetteredJobs           int64       `json:"dead_lettered_jobs"`
			MediaMaxBytes              int64       `json:"media_max_bytes"`
			MediaWritable              bool        `json:"media_writable"`
			SecureCookies              bool        `json:"secure_cookies"`
			HSTS                       bool        `json:"hsts"`
			Alarms                     []ops.Alarm `json:"alarms,omitempty"`
			Fixes                      []string    `json:"fixes,omitempty"`
			Warnings                   []string    `json:"warnings,omitempty"`
			SQLiteJournalMode          string      `json:"sqlite_journal_mode,omitempty"`
			SQLiteForeignKeyViolations int         `json:"sqlite_foreign_key_violations,omitempty"`
			MediaMode                  string      `json:"media_mode"`
			ContentTypesCount          int         `json:"content_types_count"`
			PortAvailable              bool        `json:"port_available"`
		}{Version: version.Version, Commit: version.Commit, BuildTime: version.BuildTime, SchemaMigration: version.SchemaMigration, Profile: string(cfg.Profile), Database: string(cfg.Database.Dialect), BackupTools: backupTools, CacheEntries: budget.CacheEntries, QueueEntries: budget.QueueEntries, WorkerConcurrency: budget.WorkerConcurrency, DeadLetteredJobs: deadLetteredJobs, MediaMaxBytes: budget.MediaMaxBytes, MediaWritable: true, SecureCookies: cfg.Security.SecureCookies, HSTS: cfg.Security.EnableHSTS, Alarms: alarms, Fixes: fixes, Warnings: warnings, SQLiteJournalMode: sqliteJournalMode, SQLiteForeignKeyViolations: sqliteForeignKeyViolations, MediaMode: mediaMode, ContentTypesCount: contentTypesCount, PortAvailable: portAvailable})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, string(data))
		return err
	}
	_, err = fmt.Fprintf(stdout, "profile=%s database=%s sqlite_journal_mode=%s sqlite_foreign_key_violations=%d media_mode=%s backup_tools=%s cache_entries=%d queue_entries=%d worker_concurrency=%d dead_lettered_jobs=%d media_max_bytes=%d content_types=%d port_available=%t alarms=%d fixes=%s warnings=%s\n", cfg.Profile, cfg.Database.Dialect, sqliteJournalMode, sqliteForeignKeyViolations, mediaMode, backupTools, budget.CacheEntries, budget.QueueEntries, budget.WorkerConcurrency, deadLetteredJobs, budget.MediaMaxBytes, contentTypesCount, portAvailable, len(alarms), strings.Join(fixes, ","), strings.Join(warnings, ";"))
	return err
}

// validateCommand checks configuration and profile/module invariants without
// opening the database or exposing secret values. It is safe for CI and local
// editor/pre-commit workflows where dependencies may not be running yet.
func validateCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	jsonOutput := flags.Bool("json", false, "Print machine-readable validation result")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	cfg, err := loadRuntimeConfig(flags, values)
	if err != nil {
		return err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return err
	}
	modules := enabledModuleSet(cfg.Modules)
	if err := validateProductionOrigin(cfg); err != nil {
		return err
	}
	if err := validateSecrets(cfg, os.LookupEnv, isProductionEnvironment(), nil); err != nil {
		return err
	}
	if *jsonOutput {
		payload, err := json.Marshal(struct {
			Valid        bool     `json:"valid"`
			Profile      string   `json:"profile"`
			Database     string   `json:"database"`
			Modules      []string `json:"modules"`
			CacheEntries int      `json:"cache_entries"`
			QueueEntries int      `json:"queue_entries"`
		}{true, string(cfg.Profile), string(cfg.Database.Dialect), sortedModuleNames(modules), budget.CacheEntries, budget.QueueEntries})
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(stdout, string(payload))
		return err
	}
	_, err = fmt.Fprintf(stdout, "valid profile=%s database=%s modules=%s cache_entries=%d queue_entries=%d\n", cfg.Profile, cfg.Database.Dialect, strings.Join(sortedModuleNames(modules), ","), budget.CacheEntries, budget.QueueEntries)
	return err
}

// testCommand runs the repository's Go tests with a bounded context. Arguments
// are passed directly to exec.CommandContext; no shell interpolation is used.
func testCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flags.SetOutput(stderr)
	packagePattern := flags.String("package", "./...", "Go package pattern to test")
	timeout := flags.Duration("timeout", 5*time.Minute, "Maximum test duration")
	race := flags.Bool("race", false, "Run the race detector")
	count := flags.Int("count", 1, "Number of test runs")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments: %v", flags.Args())
	}
	if strings.TrimSpace(*packagePattern) == "" || *timeout <= 0 || *count <= 0 {
		return errors.New("test requires a non-empty package, positive timeout, and positive count")
	}
	commandArgs := []string{"test", "-count=" + strconv.Itoa(*count), "-timeout=" + timeout.String()}
	if *race {
		commandArgs = append(commandArgs, "-race")
	}
	commandArgs = append(commandArgs, *packagePattern)
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	command := exec.CommandContext(ctx, "go", commandArgs...) // #nosec G204 -- fixed program (go); the arguments are this command's own flags, no shell
	command.Stdout = stdout
	command.Stderr = stderr
	if err := command.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return fmt.Errorf("go tests exceeded timeout %s", timeout.String())
		}
		return fmt.Errorf("go test failed: %w", err)
	}
	return nil
}

func sortedModuleNames(modules map[string]bool) []string {
	result := make([]string, 0, len(modules))
	for name, enabled := range modules {
		if enabled {
			result = append(result, name)
		}
	}
	sort.Strings(result)
	return result
}

func jobsCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "dead-letter" {
		return errors.New("jobs requires the dead-letter subcommand")
	}
	if len(args) < 2 {
		return errors.New("jobs dead-letter requires list or requeue")
	}
	flags := flag.NewFlagSet("jobs dead-letter "+args[1], flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	switch args[1] {
	case "list":
		limit := flags.Int("limit", 50, "Maximum number of jobs to display")
		jsonOutput := flags.Bool("json", false, "Print machine-readable output")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *limit < 1 || *limit > 1000 {
			return errors.New("list requires no arguments and --limit between 1 and 1000")
		}
		cfg, budget, db, err := openJobsDatabase(flags, values)
		if err != nil {
			return err
		}
		defer db.Close()
		listed, err := (jobstore.Store{Dialect: cfg.Database.Dialect, MaxEntries: budget.QueueEntries}).ListDeadLetters(context.Background(), db, *limit)
		if err != nil {
			return fmt.Errorf("list dead-letter jobs: %w", err)
		}
		if *jsonOutput {
			type deadLetterSummary struct {
				ID          string    `json:"id"`
				Type        string    `json:"type"`
				AvailableAt time.Time `json:"available_at"`
				CreatedAt   time.Time `json:"created_at"`
				Attempts    int       `json:"attempts"`
				LastError   string    `json:"last_error"`
			}
			summaries := make([]deadLetterSummary, 0, len(listed))
			for _, job := range listed {
				summaries = append(summaries, deadLetterSummary{ID: job.ID, Type: job.Type, AvailableAt: job.AvailableAt, CreatedAt: job.CreatedAt, Attempts: job.Attempts, LastError: job.LastError})
			}
			data, err := json.Marshal(summaries)
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(stdout, string(data))
			return err
		}
		for _, job := range listed {
			if _, err := fmt.Fprintf(stdout, "dead-letter id=%s type=%s attempts=%d created=%s last_error=%q\n", job.ID, job.Type, job.Attempts, job.CreatedAt.Format(time.RFC3339), job.LastError); err != nil {
				return err
			}
		}
		return nil
	case "requeue":
		id := flags.String("id", "", "Dead-letter job ID")
		confirm := flags.Bool("confirm", false, "Confirm requeue of the selected job")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || strings.TrimSpace(*id) == "" {
			return errors.New("requeue requires --id and no positional arguments")
		}
		if !*confirm {
			return errors.New("requeue requires --confirm")
		}
		cfg, budget, db, err := openJobsDatabase(flags, values)
		if err != nil {
			return err
		}
		defer db.Close()
		if err := (jobstore.Store{Dialect: cfg.Database.Dialect, MaxEntries: budget.QueueEntries}).RequeueDeadLetter(context.Background(), db, *id, time.Now().UTC()); err != nil {
			return fmt.Errorf("requeue dead-letter job: %w", err)
		}
		_, err = fmt.Fprintf(stdout, "dead-letter-requeued id=%s\n", *id)
		return err
	case "purge":
		olderThan := flags.Duration("older-than", 0, "Delete dead-letter jobs older than this duration, for example 720h")
		limit := flags.Int("limit", 100, "Maximum number of jobs to delete")
		confirm := flags.Bool("confirm", false, "Confirm deletion of the selected jobs")
		if err := flags.Parse(args[2:]); err != nil {
			return err
		}
		if flags.NArg() != 0 || *olderThan <= 0 || *limit < 1 || *limit > 10000 {
			return errors.New("purge requires --older-than, no positional arguments, and --limit between 1 and 10000")
		}
		if !*confirm {
			return errors.New("purge requires --confirm")
		}
		cfg, budget, db, err := openJobsDatabase(flags, values)
		if err != nil {
			return err
		}
		defer db.Close()
		removed, err := (jobstore.Store{Dialect: cfg.Database.Dialect, MaxEntries: budget.QueueEntries}).PurgeDeadLetters(context.Background(), db, time.Now().UTC().Add(-*olderThan), *limit)
		if err != nil {
			return fmt.Errorf("purge dead-letter jobs: %w", err)
		}
		_, err = fmt.Fprintf(stdout, "dead-letter-purged count=%d\n", removed)
		return err
	default:
		return fmt.Errorf("unknown jobs dead-letter subcommand %q", args[1])
	}
}

func openJobsDatabase(flags *flag.FlagSet, values runtimeFlags) (config.Config, capacity.Budget, *sql.DB, error) {
	cfg, err := loadMaintenanceConfig(flags, values)
	if err != nil {
		return config.Config{}, capacity.Budget{}, nil, err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return config.Config{}, capacity.Budget{}, nil, err
	}
	db, err := database.OpenWithOptions(context.Background(), cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile))
	if err != nil {
		return config.Config{}, capacity.Budget{}, nil, fmt.Errorf("database: %w", err)
	}
	return cfg, budget, db, nil
}

func checkDirectoryWritable(directory string) error {
	probe, err := os.CreateTemp(directory, ".hydro-write-check-*")
	if err != nil {
		return err
	}
	path := probe.Name()
	if err := probe.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return os.Remove(path)
}

func ipBanCommand(args []string, remove bool, stdout, stderr io.Writer) error {
	name := "ban"
	if remove {
		name = "unban"
	}
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	duration := flags.Duration("for", 24*time.Hour, "Temporary ban duration; zero means permanent")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 1 {
		return fmt.Errorf("%s requires one IP address or CIDR", name)
	}
	value := strings.TrimSpace(flags.Arg(0))
	prefix, err := parseIPBanPrefix(value)
	if err != nil {
		return err
	}
	if *duration < 0 || *duration > 365*24*time.Hour {
		return errors.New("ban duration must be between zero and 365 days")
	}
	cfg, err := loadMaintenanceConfig(flags, values)
	if err != nil {
		return err
	}
	budget, err := capacity.Defaults(cfg.Profile)
	if err != nil {
		return err
	}
	ctx := context.Background()
	db, err := database.OpenWithOptions(ctx, cfg.Database.Dialect, cfg.Database.DSN, profileDatabaseOptions(budget, cfg.Profile))
	if err != nil {
		return err
	}
	defer db.Close()
	store := securitystore.BanStore{Dialect: cfg.Database.Dialect}
	if remove {
		err = store.Remove(ctx, db, prefix)
	} else {
		var expires time.Time
		if *duration > 0 {
			expires = time.Now().UTC().Add(*duration)
		}
		err = store.Put(ctx, db, prefix, expires)
	}
	if err != nil {
		return fmt.Errorf("update IP blocklist (run hydro migrate if this is a new database): %w", err)
	}
	verb := "banned"
	if remove {
		verb = "unbanned"
	}
	_, err = fmt.Fprintf(stdout, "ip-%s prefix=%s\n", verb, prefix)
	return err
}

func parseIPBanPrefix(value string) (netip.Prefix, error) {
	if prefix, err := netip.ParsePrefix(value); err == nil {
		return prefix.Masked(), nil
	}
	address, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Prefix{}, errors.New("invalid IP address or CIDR")
	}
	bits := 128
	if address.Is4() {
		bits = 32
	}
	return netip.PrefixFrom(address, bits), nil
}

func runIconPack(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("icons", flag.ContinueOnError)
	flags.SetOutput(stderr)
	sourcePath := flags.String("source", "", "master PNG, JPEG, GIF or WebP logo")
	outputDir := flags.String("output", "", "directory for favicon and web app icons")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *sourcePath == "" || *outputDir == "" || flags.NArg() != 0 {
		return errors.New("icons requires --source and --output")
	}
	file, err := os.Open(*sourcePath)
	if err != nil {
		return errors.New("icon source could not be opened")
	}
	defer file.Close()
	if err := media.GenerateIconPack(file, *outputDir); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "icon-pack-generated output=%s\n", *outputDir)
	return err
}

func releaseCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("release command requires a subcommand (verify)")
	}
	switch args[0] {
	case "verify":
		flags := flag.NewFlagSet("release verify", flag.ContinueOnError)
		flags.SetOutput(stderr)
		manifestPath := flags.String("manifest", "", "Path to signed release manifest file")
		publicKeyPath := flags.String("public-key", "", "Path to trusted Ed25519 public key (base64)")
		artifactRoot := flags.String("root", "", "Optional extracted artifact root to verify before execution")
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return fmt.Errorf("unexpected arguments: %v", flags.Args())
		}
		if *manifestPath == "" || *publicKeyPath == "" {
			return errors.New("--manifest and --public-key are required")
		}
		data, err := readBoundedFile(*manifestPath, maxReleaseManifestBytes)
		if err != nil {
			return fmt.Errorf("read manifest: %w", err)
		}
		var signed release.Signed
		if err := json.Unmarshal(data, &signed); err != nil {
			return fmt.Errorf("parse signed manifest: %w", err)
		}
		keyData, err := readBoundedFile(*publicKeyPath, maxTrustedKeyFileBytes)
		if err != nil {
			return fmt.Errorf("read public key: %w", err)
		}
		publicKey, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(keyData)))
		if err != nil || len(publicKey) != ed25519.PublicKeySize {
			return errors.New("invalid trusted Ed25519 public key")
		}
		if signed.PublicKey != base64.RawStdEncoding.EncodeToString(publicKey) {
			return errors.New("manifest public key does not match trusted public key")
		}
		verified, err := release.Verify(signed)
		if err != nil {
			return fmt.Errorf("verify manifest: %w", err)
		}
		verifiedArtifacts := 0
		if strings.TrimSpace(*artifactRoot) != "" {
			if err := release.VerifyArtifacts(*artifactRoot, verified); err != nil {
				return fmt.Errorf("verify release artifacts: %w", err)
			}
			verifiedArtifacts = len(verified.Artifacts)
		}
		_, err = fmt.Fprintf(stdout, "verified edition=%s core=%s sdk=%s artifacts=%d artifacts_verified=%d\n", verified.Edition, verified.CoreVersion, verified.SDKVersion, len(verified.Artifacts), verifiedArtifacts)
		return err
	default:
		return fmt.Errorf("unknown release subcommand %q", args[0])
	}
}

// runtimeCommand exposes installer-facing runtime checks while keeping the
// release namespace as the backwards-compatible implementation entrypoint.
func runtimeCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("runtime requires the verify subcommand")
	}
	if args[0] != "verify" {
		return errors.New("runtime requires the verify subcommand")
	}
	return releaseCommand(args, stdout, stderr)
}

func readVerifiedReleaseManifest(manifestPath, publicKeyPath string) (release.Manifest, error) {
	data, err := readBoundedFile(manifestPath, maxReleaseManifestBytes)
	if err != nil {
		return release.Manifest{}, err
	}
	var signed release.Signed
	if err := json.Unmarshal(data, &signed); err != nil {
		return release.Manifest{}, fmt.Errorf("parse signed manifest: %w", err)
	}
	keyData, err := readBoundedFile(publicKeyPath, maxTrustedKeyFileBytes)
	if err != nil {
		return release.Manifest{}, err
	}
	publicKey, err := base64.RawStdEncoding.DecodeString(strings.TrimSpace(string(keyData)))
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		return release.Manifest{}, errors.New("invalid trusted Ed25519 public key")
	}
	if signed.PublicKey != base64.RawStdEncoding.EncodeToString(publicKey) {
		return release.Manifest{}, errors.New("manifest public key does not match trusted public key")
	}
	return release.Verify(signed)
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path) // #nosec G304 -- operator-supplied path, read through a size limit
	if err != nil {
		return nil, err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d-byte limit", limit)
	}
	return data, nil
}

// validateProductionOrigin flags a production deployment (HYDRO_ENV/APP_ENV/
// GO_ENV=production) that never set http.public_origin: the scaffolded
// default is empty, secure_cookies/enable_hsts stay off, and nothing else
// in config.Validate catches this since an empty origin is self-consistent
// on its own. validateCommand treats it as a hard failure (it is checked
// before serve starts); doctor only warns (a running server with this gap
// is still better diagnosed than left silent).
func validateProductionOrigin(cfg config.Config) error {
	if !isProductionEnvironment() || strings.TrimSpace(cfg.HTTP.PublicOrigin) != "" {
		return nil
	}
	return errors.New("public_origin is empty in a production environment (HYDRO_ENV/APP_ENV/GO_ENV=production): session and member cookies will not get Secure, HSTS stays off, and CSRF origin checks have nothing to compare against -- set http.public_origin to the real https:// origin")
}
