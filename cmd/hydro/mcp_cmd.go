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

	if err := flags.Parse(args); err != nil {
		return err
	}

	if *values.configPath == "" {
		if _, err := os.Stat("config.yaml"); err == nil {
			*values.configPath = "config.yaml"
		}
	}

	cfg, err := loadRuntimeConfig(flags, values)
	if err != nil {
		if *values.configPath == "" {
			cfg.Database.Dialect = database.SQLite
			cfg.Database.DSN = "file:data/hydro.db?_busy_timeout=5000&_journal_mode=WAL"
			cfg.ContentTypesDir = "content-types"
		} else {
			return fmt.Errorf("load config: %w", err)
		}
	}
	if cfg.Database.DSN == "" {
		cfg.Database.Dialect = database.SQLite
		cfg.Database.DSN = "file:data/hydro.db?_busy_timeout=5000&_journal_mode=WAL"
	}
	if cfg.ContentTypesDir == "" {
		cfg.ContentTypesDir = "content-types"
	}
	_ = os.MkdirAll("data", 0o750)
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
	urlFlag := flags.String("url", "", "Streamable HTTP MCP endpoint URL (e.g. http://localhost:8080/api/v1/mcp)")
	cfgFlag := flags.String("config", "", "config.yaml path to include in stdio arguments")
	if err := flags.Parse(args); err != nil {
		return err
	}

	var serverCfg map[string]any
	if endpoint := strings.TrimSpace(*urlFlag); endpoint != "" {
		serverCfg = map[string]any{
			"url": endpoint,
		}
	} else {
		binPath, err := os.Executable()
		if err != nil {
			binPath = "hydro"
		}
		binPath, _ = filepath.Abs(binPath)

		cmdArgs := []string{"mcp"}
		cfgPath := strings.TrimSpace(*cfgFlag)
		if cfgPath == "" {
			if _, err := os.Stat("config.yaml"); err == nil {
				cfgPath = "config.yaml"
			}
		}
		if cfgPath != "" {
			if absCfg, err := filepath.Abs(cfgPath); err == nil {
				cfgPath = absCfg
			}
			cmdArgs = append(cmdArgs, "--config", cfgPath)
		}

		serverCfg = map[string]any{
			"command": binPath,
			"args":    cmdArgs,
		}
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
