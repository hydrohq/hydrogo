package verify

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditProjectDetectsSecurityUXAndDashboardIssues(t *testing.T) {
	dir := t.TempDir()
	ctDir := filepath.Join(dir, "content-types")
	dashDir := filepath.Join(dir, "dashboards")
	if err := os.MkdirAll(ctDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dashDir, 0o750); err != nil {
		t.Fatal(err)
	}

	ctYAML := `id: leads
label: Leads
public: true
fields:
  - {id: name, label: Name, kind: text, required: true}
  - {id: email, label: Email, kind: text, pii: true}
  - {id: status, label: Status, kind: select, options: [new, won, orphan]}
states:
  field: status
  initial: new
  transitions:
    - {from: new, to: won}
actions:
  - id: nuke
    label: Nuke
    scope: record
    style: danger
    workflow: nuke_lead
`
	if err := os.WriteFile(filepath.Join(ctDir, "leads.yaml"), []byte(ctYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	dashYAML := `id: sales
title: Sales
widgets:
  - {id: bad_sum, type: kpi, title: Bad, collection: leads, metric: sum, field: name}
  - {id: bad_col, type: kpi, title: Missing, collection: ghosts, metric: count}
`
	if err := os.WriteFile(filepath.Join(dashDir, "sales.yaml"), []byte(dashYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	report, defs, err := AuditProject(ProjectOptions{
		ContentTypesDir: ctDir,
		DashboardsDir:   dashDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(defs) != 1 || report.Errors != 2 || report.Warnings != 3 {
		t.Fatalf("unexpected report: %+v", report)
	}
	rules := map[string]bool{}
	for _, f := range report.Findings {
		rules[f.Rule] = true
	}
	for _, want := range []string{
		"security.public_pii",
		"ux.danger_without_confirm",
		"states.unreachable",
		"dashboard.non_numeric_metric",
		"dashboard.unknown_collection",
	} {
		if !rules[want] {
			t.Errorf("expected finding rule %q, got %+v", want, report.Findings)
		}
	}
	_ = strings.Contains
}
