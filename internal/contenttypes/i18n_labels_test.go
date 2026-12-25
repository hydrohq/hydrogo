package contenttypes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestYAMLMultiLanguageSchemaPropagation(t *testing.T) {
	dir := t.TempDir()
	spec := `id: tickets
label: Tickets
labels: { en: Tickets, tr: Talepler }
description: Support tickets
descriptions: { en: Support tickets, tr: Destek talepleri }
title_field: title
require_version: true
fields:
  - id: title
    label: Title
    labels: { en: Title, tr: Baslik }
    kind: text
    required: true
    list: true
  - id: status
    label: Status
    labels: { en: Status, tr: Durum }
    kind: select
    options: [open, closed]
    option_labels:
      open: { en: Open, tr: Acik }
      closed: { en: Closed, tr: Kapali }
    list: true
  - id: starts_at
    label: Starts At
    kind: datetime
  - id: ends_at
    label: Ends At
    kind: datetime
views:
  tabs:
    - id: open_tab
      label: Open
      labels: { en: Open, tr: Aciklar }
      filter: status=open
  kanban:
    id: board
    label: Board
    labels: { en: Board, tr: Pano }
    field: status
  calendar:
    id: cal
    label: Calendar
    labels: { en: Calendar, tr: Takvim }
    starts_at: starts_at
    ends_at: ends_at
`
	if err := os.WriteFile(filepath.Join(dir, "tickets.yaml"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	defs, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	if len(defs) != 1 {
		t.Fatalf("expected 1 def, got %d", len(defs))
	}
	col := defs[0].AdminCollection()
	if col.Descriptions["tr"] != "Destek talepleri" {
		t.Fatalf("descriptions not propagated: %+v", col.Descriptions)
	}
	var foundStatus bool
	for _, f := range col.Fields {
		if f.ID == "status" {
			foundStatus = true
			if f.OptionLabels["open"]["tr"] != "Acik" || f.OptionLabels["closed"]["tr"] != "Kapali" {
				t.Fatalf("option_labels not propagated: %+v", f.OptionLabels)
			}
		}
	}
	if !foundStatus {
		t.Fatalf("status field missing")
	}
	if col.Views == nil || col.Views.Tabs[0].Labels["tr"] != "Aciklar" {
		t.Fatalf("tab labels not propagated: %+v", col.Views)
	}
	if col.Views.Kanban == nil || col.Views.Kanban.Labels["tr"] != "Pano" {
		t.Fatalf("kanban labels not propagated: %+v", col.Views.Kanban)
	}
	if col.Views.Calendar == nil || col.Views.Calendar.Labels["tr"] != "Takvim" {
		t.Fatalf("calendar labels not propagated: %+v", col.Views.Calendar)
	}
}
