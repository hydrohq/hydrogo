package contenttypes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestYAMLDeclarativeUXAndConfirm(t *testing.T) {
	dir := t.TempDir()
	yamlDoc := `id: invoices
label: Invoices
title_field: code
fields:
  - id: code
    label: Code
    kind: text
    required: true
    placeholder: INV-2026-001
    placeholders: { en: INV-2026-001, tr: FAT-2026-001 }
    help: Unique invoice number
    helps: { en: Unique invoice number, tr: Benzersiz fatura no }
  - id: currency
    label: Currency
    kind: select
    options: [TRY, USD, EUR]
    default: TRY
  - id: status
    label: Status
    kind: select
    options: [draft, approved, void]
states:
  field: status
  initial: draft
  transitions:
    - from: draft
      to: approved
      label: Approve
      labels: { en: Approve, tr: Onayla }
      style: primary
      confirm: false
    - from: approved
      to: void
      label: Void Invoice
      labels: { en: Void Invoice, tr: Faturayi Iptal Et }
      style: danger
      confirm:
        title: "Void invoice?"
        titles: { en: "Void invoice?", tr: "Fatura iptal edilsin mi?" }
        message: Irreversible operation.
        messages: { en: Irreversible operation., tr: Geri alinamaz islem. }
        button: Void
        buttons: { en: Void, tr: Iptal Et }
        style: danger
        require_text: VOID
actions:
  - id: archive
    label: Archive
    labels: { en: Archive, tr: Arsivle }
    scope: bulk
    style: danger
    workflow: archive_invoice
    confirm: true
`
	if err := os.WriteFile(filepath.Join(dir, "invoices.yaml"), []byte(yamlDoc), 0o600); err != nil {
		t.Fatal(err)
	}
	defs, err := LoadDir(dir)
	if err != nil {
		t.Fatalf("LoadDir failed: %v", err)
	}
	if len(defs) != 1 {
		t.Fatalf("expected 1 definition, got %d", len(defs))
	}
	col := defs[0].AdminCollection()
	if col.Fields[0].Placeholder != "INV-2026-001" || col.Fields[0].Placeholders["tr"] != "FAT-2026-001" {
		t.Fatalf("unexpected placeholder metadata: %+v", col.Fields[0])
	}
	if col.Fields[0].Help != "Unique invoice number" || col.Fields[0].Helps["tr"] != "Benzersiz fatura no" {
		t.Fatalf("unexpected help metadata: %+v", col.Fields[0])
	}
	if col.Fields[1].Default != "TRY" {
		t.Fatalf("expected currency default TRY, got %#v", col.Fields[1].Default)
	}
	if col.StateMachine == nil || len(col.StateMachine.Transitions) != 2 {
		t.Fatalf("unexpected state machine: %+v", col.StateMachine)
	}
	tr0 := col.StateMachine.Transitions[0]
	if tr0.Confirm == nil || tr0.Confirm.Enabled {
		t.Fatalf("expected transition 0 confirm disabled, got %+v", tr0.Confirm)
	}
	tr1 := col.StateMachine.Transitions[1]
	if tr1.Label != "Void Invoice" || tr1.Labels["tr"] != "Faturayi Iptal Et" || tr1.Style != "danger" {
		t.Fatalf("unexpected transition 1 metadata: %+v", tr1)
	}
	if tr1.Confirm == nil || !tr1.Confirm.Enabled || tr1.Confirm.RequireText != "VOID" || tr1.Confirm.Titles["tr"] != "Fatura iptal edilsin mi?" {
		t.Fatalf("unexpected transition 1 confirm: %+v", tr1.Confirm)
	}
	if len(col.BulkActions) != 1 || col.BulkActions[0].Confirm == nil || !col.BulkActions[0].Confirm.Enabled || col.BulkActions[0].Style != "danger" {
		t.Fatalf("unexpected bulk action metadata: %+v", col.BulkActions)
	}
}

func TestYAMLConfirmRejectsUnknownKeyAndBadDefaults(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "unknown confirm key",
			yaml: `id: t1
label: T1
fields:
  - {id: name, label: Name, kind: text}
actions:
  - id: run
    label: Run
    scope: record
    workflow: wf_run
    confirm:
      typo_key: true
`,
			want: "unknown field",
		},
		{
			name: "invalid action style",
			yaml: `id: t2
label: T2
fields:
  - {id: name, label: Name, kind: text}
actions:
  - id: run
    label: Run
    scope: record
    style: neon
    workflow: wf_run
`,
			want: "invalid style",
		},
		{
			name: "select default not in options",
			yaml: `id: t3
label: T3
fields:
  - {id: tier, label: Tier, kind: select, options: [free, pro], default: enterprise}
`,
			want: "not in options",
		},
		{
			name: "unique field cannot declare default",
			yaml: `id: t4
label: T4
fields:
  - {id: code, label: Code, kind: text, unique: true, default: ABC}
`,
			want: "cannot declare default",
		},
		{
			name: "link action cannot declare confirm",
			yaml: `id: t5
label: T5
fields:
  - {id: slug, label: Slug, kind: text}
actions:
  - {label: Open, href: "/t5/{slug}", confirm: true}
`,
			want: "is a link",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "test.yaml"), []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadDir(dir)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
