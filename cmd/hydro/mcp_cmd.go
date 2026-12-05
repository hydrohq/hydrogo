package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/hydrohq/hydrogo/internal/audit"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/mcp"
)

func mcpCommand(args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "config" {
		return mcpConfigCommand(args[1:], stdout, stderr)
	}

	flags := flag.NewFlagSet("mcp", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	contentTypesDir := flags.String("content-types-dir", "", "content-types directory")

	if err := flags.Parse(args); err != nil {
		return err
	}

	if *values.configPath == "" {
		if info, err := os.Stat("config.yaml"); err == nil && !info.IsDir() {
			*values.configPath = "config.yaml"
		}
	}

	var configDir string
	if *values.configPath != "" {
		if absCfg, err := filepath.Abs(*values.configPath); err == nil {
			configDir = filepath.Dir(absCfg)
		}
	}

	cfg, err := loadRuntimeConfig(flags, values)
	if err != nil {
		if *values.configPath == "" {
			cfg.Database.Dialect = database.SQLite
			cfg.ContentTypesDir = "content-types"
		} else {
			return fmt.Errorf("load config: %w", err)
		}
	}
	if configDir != "" && cfg.Database.Dialect == database.SQLite && cfg.Database.DSN != "" &&
		cfg.Database.DSN != ":memory:" && !strings.HasPrefix(cfg.Database.DSN, "file:") &&
		!strings.Contains(cfg.Database.DSN, "mode=memory") && !filepath.IsAbs(cfg.Database.DSN) {
		cfg.Database.DSN = filepath.Join(configDir, cfg.Database.DSN)
	}
	if cfg.Database.DSN == "" {
		cfg.Database.Dialect = database.SQLite
		hydroDataDB := filepath.Join("hydro_data", "hydro.db")
		if info, statErr := os.Stat(hydroDataDB); statErr == nil && !info.IsDir() {
			cfg.Database.DSN = "file:" + hydroDataDB + "?_busy_timeout=5000&_journal_mode=WAL"
		} else {
			_ = os.MkdirAll("data", 0o750)
			cfg.Database.DSN = "file:data/hydro.db?_busy_timeout=5000&_journal_mode=WAL"
		}
	}
	if *contentTypesDir != "" {
		cfg.ContentTypesDir = *contentTypesDir
	} else if cfg.ContentTypesDir == "" {
		cfg.ContentTypesDir = "content-types"
	} else if configDir != "" && !filepath.IsAbs(cfg.ContentTypesDir) {
		cfg.ContentTypesDir = filepath.Join(configDir, cfg.ContentTypesDir)
	}
	_ = os.MkdirAll(cfg.ContentTypesDir, 0o750)

	ctx := context.Background()
	db, err := database.Open(ctx, cfg.Database.Dialect, cfg.Database.DSN)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	colService := collections.Service{
		Repository: sqlstore.Store{
			DB:      db,
			Dialect: cfg.Database.Dialect,
		},
	}

	var loadedTypes []contenttypes.Definition
	if cfg.ContentTypesDir != "" {
		if defs, err := contenttypes.LoadDir(cfg.ContentTypesDir); err == nil {
			loadedTypes = defs
		}
	}

	syncFn := func(ctx context.Context, def contenttypes.Definition) error {
		schemas, err := contenttypes.Schemas([]contenttypes.Definition{def})
		if err != nil {
			return err
		}
		return colService.SyncSchemas(ctx, schemas)
	}

	var detailRecorder audit.DetailRecorder
	rec := newAuditRecorder(db, cfg.Database.Dialect, false)
	if dr, ok := any(rec).(audit.DetailRecorder); ok {
		detailRecorder = dr
	}

	handler := mcp.NewHandler(mcp.Config{
		CollectionService: colService,
		ContentTypesDir:   cfg.ContentTypesDir,
		ContentTypes: func() []contenttypes.Definition {
			return loadedTypes
		},
		SyncSchema: syncFn,
		AuditStore: detailRecorder,
		DB:         db,
	})

	return handler.ServeStdio(ctx, stdin, stdout)
}

func mcpConfigCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("mcp config", flag.ContinueOnError)
	flags.SetOutput(stderr)
	urlFlag := flags.String("url", "", "Streamable HTTP MCP endpoint URL (e.g. http://localhost:8080/api/v1/mcp); omit for a stdio config")
	configFlag := flags.String("config", "", "YAML config file")
	if err := flags.Parse(args); err != nil {
		return err
	}

	binPath, err := os.Executable()
	if err != nil {
		binPath = "hydro"
	}
	binPath, _ = filepath.Abs(binPath)

	mcpArgs := []string{"mcp"}
	selectedCfg := strings.TrimSpace(*configFlag)
	if selectedCfg == "" {
		if info, statErr := os.Stat("config.yaml"); statErr == nil && !info.IsDir() {
			selectedCfg = "config.yaml"
		}
	}
	if selectedCfg != "" {
		if absCfg, absErr := filepath.Abs(selectedCfg); absErr == nil {
			mcpArgs = append(mcpArgs, "--config", absCfg)
		} else {
			mcpArgs = append(mcpArgs, "--config", selectedCfg)
		}
	} else if info, statErr := os.Stat(filepath.Join("hydro_data", "hydro.db")); statErr == nil && !info.IsDir() {
		if absDB, absErr := filepath.Abs(filepath.Join("hydro_data", "hydro.db")); absErr == nil {
			mcpArgs = append(mcpArgs, "--database-dialect", "sqlite", "--database-dsn", absDB)
		}
		if absCT, absErr := filepath.Abs("content-types"); absErr == nil {
			mcpArgs = append(mcpArgs, "--content-types-dir", absCT)
		}
	}

	serverCfg := map[string]any{"command": binPath, "args": mcpArgs}
	if endpoint := strings.TrimSpace(*urlFlag); endpoint != "" {
		serverCfg = map[string]any{"url": endpoint}
	}
	configSnippet := map[string]any{
		"mcpServers": map[string]any{
			"hydrogo": serverCfg,
		},
	}

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(configSnippet)
}
