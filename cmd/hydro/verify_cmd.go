package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/security"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/verify"
	"github.com/hydrohq/hydrogo/migrations"
	_ "modernc.org/sqlite"
)

type verifyOutput struct {
	Static verify.StaticReport `json:"static"`
	Live   *verify.LiveReport  `json:"live,omitempty"`
}

func verifyCommand(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	configPath := fs.String("config", "", "path to config.yaml")
	ctDir := fs.String("dir", "", "path to content-types directory")
	wfDir := fs.String("workflows-dir", "", "path to workflows directory")
	dashDir := fs.String("dashboards-dir", "", "path to dashboards directory")
	live := fs.Bool("live", false, "boot ephemeral SQLite server and run synthesized contract tests (no Node/Playwright required)")
	strict := fs.Bool("strict", false, "exit non-zero on warnings as well as errors")
	asJSON := fs.Bool("json", false, "output JSON report")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfgFile := strings.TrimSpace(*configPath)
	if cfgFile == "" {
		if _, err := os.Stat("config.yaml"); err == nil {
			cfgFile = "config.yaml"
		}
	}

	staticRep, defs, err := verify.AuditProject(verify.ProjectOptions{
		ConfigPath:      cfgFile,
		ContentTypesDir: *ctDir,
		WorkflowsDir:    *wfDir,
		DashboardsDir:   *dashDir,
	})
	if err != nil {
		return err
	}

	out := verifyOutput{Static: staticRep}
	if *live && staticRep.Errors == 0 && len(defs) > 0 {
		resolvedCTDir := strings.TrimSpace(*ctDir)
		if resolvedCTDir == "" {
			if cfgFile != "" {
				cand := "content-types"
				if loadedCfg, cfgErr := config.Load(cfgFile, os.LookupEnv, config.Overrides{}); cfgErr == nil && strings.TrimSpace(loadedCfg.ContentTypesDir) != "" {
					cand = strings.TrimSpace(loadedCfg.ContentTypesDir)
				}
				if !filepath.IsAbs(cand) {
					joined := filepath.Join(filepath.Dir(cfgFile), cand)
					if info, statErr := os.Stat(joined); statErr == nil && info.IsDir() {
						cand = joined
					}
				}
				resolvedCTDir = cand
			} else {
				resolvedCTDir = "content-types"
			}
		}
		liveRep, err := runEphemeralLiveVerify(resolvedCTDir, defs)
		if err != nil {
			return fmt.Errorf("live verify: %w", err)
		}
		out.Live = &liveRep
	}

	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(out); err != nil {
			return err
		}
	} else {
		fmt.Fprintf(stdout, "verify static: %d content-type(s), %d workflow(s), %d dashboard(s) — %d error(s), %d warning(s)\n",
			out.Static.ContentTypes, out.Static.Workflows, out.Static.Dashboards, out.Static.Errors, out.Static.Warnings)
		for _, f := range out.Static.Findings {
			fmt.Fprintf(stdout, "  [%s] %s (%s): %s\n", strings.ToUpper(string(f.Severity)), f.Rule, f.Target, f.Message)
		}
		if out.Live != nil {
			fmt.Fprintf(stdout, "verify live: %d/%d case(s) passed (%d failed)\n", out.Live.Passed, out.Live.TotalCases, out.Live.Failed)
			for _, cr := range out.Live.Collections {
				fmt.Fprintf(stdout, "  %-20s %d passed, %d failed\n", cr.ID, cr.Passed, cr.Failed)
			}
			for _, fl := range out.Live.Failures {
				fmt.Fprintf(stdout, "  FAIL [%s] %s: expected %s, got %s\n", fl.Collection, fl.Case, fl.Expected, fl.Actual)
			}
		}
	}

	if out.Static.Errors > 0 || (out.Live != nil && out.Live.Failed > 0) {
		return errors.New("verification failed")
	}
	if *strict && out.Static.Warnings > 0 {
		return errors.New("verification failed in strict mode (warnings present)")
	}
	return nil
}

func runEphemeralLiveVerify(contentTypesDir string, defs interface{}) (verify.LiveReport, error) {
	tmpRoot, err := os.MkdirTemp("", "hydro-verify-*")
	if err != nil {
		return verify.LiveReport{}, err
	}
	defer os.RemoveAll(tmpRoot)

	dsn := filepath.Join(tmpRoot, "verify.sqlite")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Migrate fresh ephemeral SQLite database.
	db, err := database.Open(ctx, database.SQLite, dsn)
	if err != nil {
		return verify.LiveReport{}, err
	}
	if err := database.ApplyMigrationsForModules(ctx, db, database.SQLite, migrations.FS, nil); err != nil {
		_ = db.Close()
		return verify.LiveReport{}, err
	}
	_ = db.Close()

	cfg := config.Config{
		Profile: "compact",
		HTTP:    config.HTTP{Address: "127.0.0.1:0"},
		Database: config.Database{
			Dialect: database.SQLite,
			DSN:     dsn,
		},
		Media:           config.Media{Dir: filepath.Join(tmpRoot, "media")},
		ContentTypesDir: contentTypesDir,
		WorkflowsDir:    filepath.Join(tmpRoot, "workflows"),
		Modules:         []string{"collections"},
		I18N:            config.I18N{Enabled: true, DefaultLocale: "en", Locales: []string{"en", "tr"}},
	}

	app := &serveApp{
		ctx:     ctx,
		stop:    cancel,
		cfg:     cfg,
		devMode: true,
		modules: enabledModuleSet(cfg.Modules),
		logger:  newServeLogger(nil),
	}
	defer func() { _ = app.close() }()

	for _, step := range []func() error{
		app.openDatabase,
		app.initAuth,
		app.initOptionalModules,
		app.initMedia,
		app.initAdminStudio,
		app.initWorkflows,
	} {
		if err := step(); err != nil {
			return verify.LiveReport{}, err
		}
	}

	routes, err := app.routes()
	if err != nil {
		return verify.LiveReport{}, err
	}
	sc, err := app.serverConfig(routes)
	if err != nil {
		return verify.LiveReport{}, err
	}
	ts := httptest.NewServer(server.NewHandler(sc))
	defer ts.Close()

	makeSess := func(name, email string, role auth.Role) (verify.Session, error) {
		u, err := app.authSvc.CreateUser(ctx, email, "Amber-River7!Cedar", role)
		if err != nil {
			return verify.Session{}, err
		}
		tok, _, err := app.authSvc.CreateSession(ctx, u.ID, "hydro-verify", "127.0.0.1", time.Hour)
		if err != nil {
			return verify.Session{}, err
		}
		csrf, err := security.GenerateCSRFToken()
		if err != nil {
			return verify.Session{}, err
		}
		return verify.Session{
			Name:       name,
			CookieName: auth.SessionCookieName,
			CookieVal:  tok,
			CSRFToken:  csrf,
		}, nil
	}

	adminSess, err := makeSess("admin", "verify-admin@example.com", auth.RoleAdmin)
	if err != nil {
		return verify.LiveReport{}, err
	}
	editorSess, err := makeSess("editor", "verify-editor@example.com", auth.RoleEditor)
	if err != nil {
		return verify.LiveReport{}, err
	}
	viewerSess, err := makeSess("viewer", "verify-viewer@example.com", auth.RoleViewer)
	if err != nil {
		return verify.LiveReport{}, err
	}

	_ = defs
	loaded, err := verify.LoadContentTypes(contentTypesDir)
	if err != nil {
		return verify.LiveReport{}, err
	}
	return verify.RunLive(loaded, verify.LiveOptions{
		BaseURL: ts.URL,
		Client:  ts.Client(),
		Admin:   adminSess,
		Editor:  editorSess,
		Viewer:  viewerSess,
		Anon:    verify.Session{Name: "anonymous"},
	}), nil
}
