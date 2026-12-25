package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/config"
)

func TestLoadDashboardsDirAndValidation(t *testing.T) {
	// Missing dir stays opt-in cleanly.
	loaded, err := config.LoadDashboardsDir(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(loaded) != 0 {
		t.Fatalf("missing dir got loaded=%+v err=%v", loaded, err)
	}

	dir := t.TempDir()
	validYAML := `id: finance_overview
title: Finance Overview
titles:
  en: Finance Overview
  TR: " Finans Ozeti "
description: Exact revenue & pipeline dashboard
descriptions:
  en: Exact revenue & pipeline dashboard
  tr: " Canli finans panosu "
icon: chart
default_range: 90d
date_field: issued_at
roles:
  - admin
  - editor
widgets:
  - id: total_revenue
    type: kpi
    title: Total Revenue
    titles:
      en: Total Revenue
      tr: " Toplam Ciro "
    collection: invoices
    metric: sum
    field: total
    format: currency
    currency: TRY
  - id: monthly_sales
    type: bar
    title: Monthly Sales
    span: 2
    collection: invoices
    metric: sum
    field: total
    group_by: issued_at
    date_trunc: month
    format: currency
    currency: TRY
`
	if err := os.WriteFile(filepath.Join(dir, "finance.yaml"), []byte(validYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err = config.LoadDashboardsDir(dir)
	if err != nil {
		t.Fatalf("LoadDashboardsDir failed: %v", err)
	}
	if len(loaded) != 1 || loaded[0].ID != "finance_overview" || len(loaded[0].Widgets) != 2 {
		t.Fatalf("unexpected loaded dashboards: %+v", loaded)
	}
	if loaded[0].Titles["tr"] != "Finans Ozeti" || loaded[0].Descriptions["tr"] != "Canli finans panosu" || loaded[0].Widgets[0].Titles["tr"] != "Toplam Ciro" {
		t.Fatalf("localized dashboard maps not normalized: %+v", loaded[0])
	}
	if loaded[0].Widgets[0].Span != 1 || loaded[0].Widgets[1].Span != 2 {
		t.Fatalf("unexpected default spans: %+v", loaded[0].Widgets)
	}

	invalid := []config.DashboardConfig{
		{ID: "BadID", Title: "x", Widgets: []config.DashboardWidget{{ID: "w1", Type: "kpi", Title: "t", Collection: "orders"}}},
		{ID: "empty_w", Title: "x"},
		{ID: "missing_field", Title: "x", Widgets: []config.DashboardWidget{{ID: "w1", Type: "kpi", Title: "t", Collection: "orders", Metric: "sum"}}},
		{ID: "bad_trunc", Title: "x", Widgets: []config.DashboardWidget{{ID: "w1", Type: "bar", Title: "t", Collection: "orders", DateTrunc: "month"}}},
		{ID: "bad_range", Title: "x", DefaultRange: "decade", Widgets: []config.DashboardWidget{{ID: "w1", Type: "kpi", Title: "t", Collection: "orders"}}},
	}
	for _, tc := range invalid {
		if err := config.ValidateDashboard(tc); err == nil {
			t.Fatalf("expected validation error for %+v", tc)
		}
	}
}
