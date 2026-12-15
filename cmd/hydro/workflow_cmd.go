package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
)

func workflowCommand(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: hydro workflow validate|list|runs [options]")
	}
	switch args[0] {
	case "validate":
		return workflowValidateCommand(args[1:], stdout, stderr)
	case "list":
		return workflowListCommand(args[1:], stdout, stderr)
	case "runs":
		return workflowRunsCommand(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown workflow subcommand %q (expected validate, list, or runs)", args[0])
	}
}

func workflowValidateCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("workflow validate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "workflows YAML directory (default: workflows_dir from config, or workflows)")
	configPath := flags.String("config", "", "path to config.yaml (uses its workflows_dir)")
	jsonOutput := flags.Bool("json", false, "output JSON format")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: hydro workflow validate [--dir workflows] [--config config.yaml] [--json]")
	}
	wfDir, err := resolveWorkflowCLIDir(*dir, *configPath)
	if err != nil {
		return err
	}
	defs, err := workflows.LoadDir(wfDir)
	if err != nil {
		if *jsonOutput {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"valid":   false,
				"error":   "validation_failed",
				"details": err.Error(),
			})
		}
		return err
	}
	if defs == nil {
		defs = []workflows.Definition{}
	}
	if *jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"valid":     true,
			"count":     len(defs),
			"workflows": defs,
		})
	}
	for _, d := range defs {
		if _, err := fmt.Fprintf(stdout, "ok  %s (%d steps)\n", d.ID, len(d.Steps)); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintf(stdout, "%d workflows valid in %s\n", len(defs), wfDir)
	return err
}

func workflowListCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("workflow list", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "workflows YAML directory (default: workflows_dir from config, or workflows)")
	configPath := flags.String("config", "", "path to config.yaml (uses its workflows_dir)")
	jsonOutput := flags.Bool("json", false, "output JSON format")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("usage: hydro workflow list [--dir workflows] [--config config.yaml] [--json]")
	}
	wfDir, err := resolveWorkflowCLIDir(*dir, *configPath)
	if err != nil {
		return err
	}
	defs, err := workflows.LoadDir(wfDir)
	if err != nil {
		if *jsonOutput {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"error": "load_failed", "details": err.Error()})
		}
		return err
	}
	if defs == nil {
		defs = []workflows.Definition{}
	}
	if *jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(defs)
	}
	for _, d := range defs {
		if _, err := fmt.Fprintf(stdout, "%-24s trigger=%-20s steps=%d enabled=%v\n", d.ID, formatWorkflowTrigger(d.Trigger), len(d.Steps), d.IsEnabled()); err != nil {
			return err
		}
	}
	return nil
}

func workflowRunsCommand(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("workflow runs", flag.ContinueOnError)
	flags.SetOutput(stderr)
	values := addRuntimeFlags(flags)
	workflowID := flags.String("workflow", "", "filter by workflow ID")
	status := flags.String("status", "", "filter by status (pending|running|waiting|completed|failed)")
	limit := flags.Int("limit", 50, "maximum number of runs to display")
	tenantID := flags.String("tenant-id", "", "tenant ID when tenancy is enabled")
	jsonOutput := flags.Bool("json", false, "output JSON format")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *limit < 1 || *limit > 500 {
		return errors.New("runs requires no positional arguments and --limit between 1 and 500")
	}

	cfg, _, db, err := openJobsDatabase(flags, values)
	if err != nil {
		return err
	}
	defer db.Close()

	ctx := context.Background()
	if cfg.Tenancy.Enabled {
		trimmedTenant := strings.TrimSpace(*tenantID)
		if trimmedTenant == "" {
			return errors.New("--tenant-id is required when tenancy is enabled")
		}
		ctx = tenant.WithScope(ctx, tenant.Scope{TenantID: trimmedTenant})
	}

	store := workflowstore.Store{
		DB:                 db,
		Dialect:            cfg.Database.Dialect,
		RequireTenantScope: cfg.Tenancy.Enabled,
	}
	runs, err := store.ListRuns(ctx, workflows.ListRunsFilter{
		WorkflowID: strings.TrimSpace(*workflowID),
		Status:     workflows.Status(strings.TrimSpace(*status)),
		Limit:      *limit,
	})
	if err != nil {
		return fmt.Errorf("list workflow runs: %w", err)
	}
	if runs == nil {
		runs = []workflows.Run{}
	}
	if *jsonOutput {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(runs)
	}
	for _, run := range runs {
		if _, err := fmt.Fprintf(stdout, "run id=%s workflow=%s status=%s step=%s(%d) attempts=%d updated=%s\n",
			run.ID, run.WorkflowID, run.Status, run.CurrentStepID, run.CurrentStepIndex, run.Attempts, run.UpdatedAt.Format(time.RFC3339)); err != nil {
			return err
		}
	}
	return nil
}

func formatWorkflowTrigger(tr workflows.Trigger) string {
	var parts []string
	if strings.TrimSpace(tr.Event) != "" {
		parts = append(parts, "event:"+strings.TrimSpace(tr.Event))
	}
	if strings.TrimSpace(tr.Cron) != "" {
		parts = append(parts, "cron:"+strings.TrimSpace(tr.Cron))
	}
	if tr.Manual {
		parts = append(parts, "manual")
	}
	if len(parts) == 0 {
		return "-"
	}
	return strings.Join(parts, ",")
}

// resolveWorkflowCLIDir picks the workflows directory for the workflow validate
// and list commands: an explicit --dir wins; otherwise --config uses the
// project's workflows_dir resolved against the config file's directory; with
// neither, ./workflows is used as before.
func resolveWorkflowCLIDir(dir, configPath string) (string, error) {
	if strings.TrimSpace(dir) != "" {
		return strings.TrimSpace(dir), nil
	}
	if strings.TrimSpace(configPath) == "" {
		return "workflows", nil
	}
	cfg, err := config.Load(configPath, os.LookupEnv, config.Overrides{SkipDeliverySecrets: true})
	if err != nil {
		return "", err
	}
	wfDir := strings.TrimSpace(cfg.WorkflowsDir)
	if wfDir == "" {
		wfDir = "workflows"
	}
	// HYDRO_WORKFLOWS_DIR is a caller/environment path. config.Load already
	// applied it; keep its working-directory semantics instead of rebasing it
	// onto the config file's directory.
	if strings.TrimSpace(os.Getenv("HYDRO_WORKFLOWS_DIR")) != "" {
		return wfDir, nil
	}
	if !filepath.IsAbs(wfDir) {
		wfDir = filepath.Join(filepath.Dir(configPath), wfDir)
	}
	return wfDir, nil
}
