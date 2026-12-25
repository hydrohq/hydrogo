package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestI18nCheckCommand(t *testing.T) {
	dir := t.TempDir()
	ctDir := filepath.Join(dir, "content-types")
	dashDir := filepath.Join(dir, "dashboards")
	if err := os.MkdirAll(ctDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dashDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := `i18n:
  enabled: true
  default_locale: en
  locales: [en, tr]
content_types_dir: content-types
dashboards_dir: dashboards
admin_app:
  workspaces:
    - id: ops
      label: Operations
      labels: { en: Operations, tr: Operasyon }
`
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	completeCT := `id: invoices
label: Invoices
labels: { en: Invoices, tr: Faturalar }
description: Customer invoices
descriptions: { en: Customer invoices, tr: Musteri faturalari }
title_field: code
fields:
  - id: code
    label: Code
    labels: { en: Code, tr: Kod }
    kind: text
    required: true
    list: true
  - id: status
    label: Status
    labels: { en: Status, tr: Durum }
    kind: select
    help: Current invoice state
    helps: { en: Current invoice state, tr: Guncel fatura durumu }
    options: [draft, paid]
    option_labels:
      draft: { en: Draft, tr: Taslak }
      paid: { en: Paid, tr: Odendi }
    list: true
states:
  field: status
  initial: draft
  transitions:
    - from: draft
      to: paid
      label: Mark Paid
      labels: { en: Mark Paid, tr: Odendi Isaretle }
      confirm:
        title: "Mark paid?"
        titles: { en: "Mark paid?", tr: "Odendi isaretlensin mi?" }
actions:
  - id: archive
    label: Archive
    labels: { en: Archive, tr: Arsivle }
    scope: bulk
    workflow: archive_inv
views:
  tabs:
    - id: paid_tab
      label: Paid
      labels: { en: Paid, tr: Odenenler }
      filter: status=paid
`
	if err := os.WriteFile(filepath.Join(ctDir, "invoices.yaml"), []byte(completeCT), 0o600); err != nil {
		t.Fatal(err)
	}

	completeDash := `id: ops_overview
title: Ops Overview
titles: { en: Ops Overview, tr: Operasyon Ozeti }
description: Live metrics
descriptions: { en: Live metrics, tr: Canli metrikler }
widgets:
  - id: inv_count
    type: kpi
    title: Invoices
    titles: { en: Invoices, tr: Faturalar }
    collection: invoices
    metric: count
`
	if err := os.WriteFile(filepath.Join(dashDir, "ops.yaml"), []byte(completeDash), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if err := i18nCommand([]string{"check", "--config", cfgPath, "--strict", "--json"}, &out, &errBuf); err != nil {
		t.Fatalf("expected complete i18n check to pass, got err=%v stderr=%s stdout=%s", err, errBuf.String(), out.String())
	}
	var report i18nCheckReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if len(report.Missing) != 0 {
		t.Fatalf("expected 0 missing translations, got %+v", report.Missing)
	}
	if report.Total != 15 {
		t.Fatalf("expected 15 checkable keys, got %d", report.Total)
	}

	// Now drop Turkish title on dashboard widget and verify --strict fails and reports exact key.
	incompleteDash := `id: ops_overview
title: Ops Overview
titles: { en: Ops Overview, tr: Operasyon Ozeti }
description: Live metrics
descriptions: { en: Live metrics, tr: Canli metrikler }
widgets:
  - id: inv_count
    type: kpi
    title: Invoices
    titles: { en: Invoices }
    collection: invoices
    metric: count
`
	if err := os.WriteFile(filepath.Join(dashDir, "ops.yaml"), []byte(incompleteDash), 0o600); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errBuf.Reset()
	if err := i18nCommand([]string{"check", "--config", cfgPath, "--strict", "--json"}, &out, &errBuf); err == nil {
		t.Fatalf("expected --strict to fail on missing Turkish widget title")
	}
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode incomplete report: %v", err)
	}
	if len(report.Missing) != 1 || report.Missing[0].Locale != "tr" || report.Missing[0].Path != "dashboards.ops_overview.widgets.inv_count.title" {
		t.Fatalf("unexpected missing entries: %+v", report.Missing)
	}
}
