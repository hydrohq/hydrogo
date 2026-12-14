package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

func TestAdminDashboardsYAMLSchemaPermissionsAndAggregate(t *testing.T) {
	root := t.TempDir()
	ctDir := filepath.Join(root, "content-types")
	dashDir := filepath.Join(root, "dashboards")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dashDir, 0o750); err != nil {
		t.Fatal(err)
	}

	dealsYAML := `id: deals
label: Deals
fields:
  - {id: stage, label: Stage, kind: select, options: [lead, won], filterable: true}
  - {id: closed_at, label: Closed At, kind: date, filterable: true}
  - {id: amount, label: Amount, kind: number, decimals: 2}
  - {id: margin, label: Margin, kind: number, decimals: 2, read_permission: finance.margin}
`
	if err := os.WriteFile(filepath.Join(ctDir, "deals.yaml"), []byte(dealsYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	salesDashYAML := `id: sales_ops
title: Sales Operations
description: Revenue and stage metrics
icon: chart
default_range: 30d
date_field: closed_at
widgets:
  - id: deal_count
    type: kpi
    title: Deal Count
    collection: deals
    metric: count
  - id: revenue_by_stage
    type: bar
    title: Revenue by Stage
    collection: deals
    metric: sum
    field: amount
    group_by: stage
    format: currency
    currency: USD
  - id: secret_margin
    type: kpi
    title: Net Margin
    collection: deals
    metric: sum
    field: margin
    format: currency
    currency: USD
`
	if err := os.WriteFile(filepath.Join(dashDir, "sales_ops.yaml"), []byte(salesDashYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Profile:         "compact",
		HTTP:            config.HTTP{Address: "127.0.0.1:0"},
		Database:        config.Database{Dialect: database.SQLite, DSN: filepath.Join(root, "dash.sqlite")},
		Media:           config.Media{Dir: filepath.Join(root, "media")},
		ContentTypesDir: ctDir,
		DashboardsDir:   dashDir,
		Modules:         []string{"auth", "collections"},
		I18N:            config.I18N{Enabled: true, DefaultLocale: "en", Locales: []string{"en"}},
		AdminApp: config.AdminApp{
			AppMode:      true,
			DefaultRoute: "/dashboards/sales_ops",
			Dashboards: []config.DashboardConfig{{
				ID:      "exec_only",
				Title:   "Executive Board",
				Roles:   []string{"admin"},
				Widgets: []config.DashboardWidget{{ID: "exec_deals", Type: "kpi", Title: "Deals", Collection: "deals", Metric: "count"}},
			}},
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	app := &serveApp{
		ctx:     ctx,
		stop:    cancel,
		cfg:     cfg,
		devMode: true,
		modules: enabledModuleSet(cfg.Modules),
		logger:  newServeLogger(nil),
		extApp:  hydrogo.New(),
	}
	t.Cleanup(func() { _ = app.close() })

	testdb.Copy(t, cfg.Database.DSN)
	for _, step := range []func() error{
		app.openDatabase,
		app.initAuth,
		app.initOptionalModules,
		app.initMedia,
		app.initAdminStudio,
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	routes, err := app.routes()
	if err != nil {
		t.Fatal(err)
	}
	sc, err := app.serverConfig(routes)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(server.NewHandler(sc))
	t.Cleanup(ts.Close)
	client := ts.Client()

	viewer, _ := app.authSvc.CreateUser(context.Background(), "dash-viewer@example.com", "Amber-River7!Cedar", auth.RoleViewer)
	admin, _ := app.authSvc.CreateUser(context.Background(), "dash-admin@example.com", "Amber-River7!Cedar", auth.RoleAdmin)
	viewerTok, _, _ := app.authSvc.CreateSession(context.Background(), viewer.ID, "ua", "127.0.0.1", time.Hour)
	adminTok, _, _ := app.authSvc.CreateSession(context.Background(), admin.ID, "ua", "127.0.0.1", time.Hour)

	// Seed two deals.
	for _, body := range []string{
		`{"stage":"lead","closed_at":"2026-12-01","amount":120.25,"margin":20.00}`,
		`{"stage":"won","closed_at":"2026-12-10","amount":300.50,"margin":80.00}`,
	} {
		resp := doStaffRequest(t, client, http.MethodPost, ts.URL+"/api/v1/admin/content/deals", adminTok, body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("seed deal status=%d", resp.StatusCode)
		}
	}

	// Admin sees both dashboards and all 3 widgets on sales_ops.
	aDashResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/dashboards/sales_ops", adminTok, "")
	var aDash struct {
		Data struct {
			Dashboard config.DashboardConfig `json:"dashboard"`
		} `json:"data"`
	}
	_ = json.NewDecoder(aDashResp.Body).Decode(&aDash)
	aDashResp.Body.Close()
	if aDashResp.StatusCode != http.StatusOK || len(aDash.Data.Dashboard.Widgets) != 3 {
		t.Fatalf("admin sales_ops status=%d widgets=%d", aDashResp.StatusCode, len(aDash.Data.Dashboard.Widgets))
	}

	// Viewer sees only sales_ops (not exec_only), and secret_margin widget is stripped fail-closed.
	vListResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/dashboards", viewerTok, "")
	var vList struct {
		Data struct {
			Dashboards []adminDashboardSummary `json:"dashboards"`
		} `json:"data"`
	}
	_ = json.NewDecoder(vListResp.Body).Decode(&vList)
	vListResp.Body.Close()
	if len(vList.Data.Dashboards) != 1 || vList.Data.Dashboards[0].ID != "sales_ops" || vList.Data.Dashboards[0].WidgetCount != 2 {
		t.Fatalf("viewer dashboards = %+v", vList.Data.Dashboards)
	}

	vExecResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/dashboards/exec_only", viewerTok, "")
	vExecResp.Body.Close()
	if vExecResp.StatusCode != http.StatusForbidden {
		t.Fatalf("viewer exec_only status = %d, want 403", vExecResp.StatusCode)
	}

	// Schema exposes visible dashboards inside app_shell.
	vSchemaResp := doStaffRequest(t, client, http.MethodGet, ts.URL+"/api/v1/admin/schema", viewerTok, "")
	var vSchema struct {
		Data struct {
			AppShell *adminAppShell `json:"app_shell"`
		} `json:"data"`
	}
	_ = json.NewDecoder(vSchemaResp.Body).Decode(&vSchema)
	vSchemaResp.Body.Close()
	if vSchema.Data.AppShell == nil || len(vSchema.Data.AppShell.Dashboards) != 1 || vSchema.Data.AppShell.Dashboards[0].Path != "/dashboards/sales_ops" {
		t.Fatalf("schema app_shell dashboards = %+v", vSchema.Data.AppShell)
	}
}
