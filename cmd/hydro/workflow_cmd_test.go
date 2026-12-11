package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestWorkflowCommandValidateListAndRuns(t *testing.T) {
	root := t.TempDir()
	wfDir := filepath.Join(root, "workflows")
	if err := os.MkdirAll(wfDir, 0o750); err != nil {
		t.Fatal(err)
	}
	validYAML := `id: welcome-email
name: Welcome Email
trigger:
  event: member.registered
  manual: true
steps:
  - id: wait
    action: delay
    duration: 5m
`
	if err := os.WriteFile(filepath.Join(wfDir, "welcome.yaml"), []byte(validYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	// validate (text + json)
	var out, errBuf bytes.Buffer
	if err := run([]string{"workflow", "validate", "--dir", wfDir}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("workflow validate failed: %v (stderr=%s)", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "welcome-email") || !strings.Contains(out.String(), "1 workflows valid") {
		t.Fatalf("unexpected validate output: %s", out.String())
	}

	out.Reset()
	if err := run([]string{"workflow", "validate", "--dir", wfDir, "--json"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("workflow validate --json failed: %v", err)
	}
	var valRes struct {
		Valid bool                   `json:"valid"`
		Count int                    `json:"count"`
		List  []workflows.Definition `json:"workflows"`
	}
	if err := json.Unmarshal(out.Bytes(), &valRes); err != nil {
		t.Fatal(err)
	}
	if !valRes.Valid || valRes.Count != 1 || len(valRes.List) != 1 || valRes.List[0].ID != "welcome-email" {
		t.Fatalf("unexpected validate --json result: %+v", valRes)
	}

	// list (text + json)
	out.Reset()
	if err := run([]string{"workflow", "list", "--dir", wfDir}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("workflow list failed: %v", err)
	}
	if !strings.Contains(out.String(), "welcome-email") || !strings.Contains(out.String(), "event:member.registered") {
		t.Fatalf("unexpected list output: %s", out.String())
	}

	out.Reset()
	if err := run([]string{"workflow", "list", "--dir", wfDir, "--json"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("workflow list --json failed: %v", err)
	}
	var listed []workflows.Definition
	if err := json.Unmarshal(out.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != "welcome-email" {
		t.Fatalf("unexpected list --json: %+v", listed)
	}

	// invalid YAML triggers error
	badDir := filepath.Join(root, "bad-workflows")
	if err := os.MkdirAll(badDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(badDir, "bad.yaml"), []byte("id: bad\nsteps: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"workflow", "validate", "--dir", badDir, "--json"}, strings.NewReader(""), &out, &errBuf); err == nil {
		t.Fatal("expected error for invalid workflow YAML")
	}
	if !strings.Contains(out.String(), `"valid": false`) {
		t.Fatalf("expected JSON validation error output, got %s", out.String())
	}

	// runs subcommand against migrated SQLite database
	dbPath := filepath.Join(root, "cli-wf.sqlite")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(context.Background(), db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	store := workflowstore.Store{DB: db, Dialect: database.SQLite}
	if _, _, err := store.CreateRun(context.Background(), workflows.Run{
		ID:            "wfr_cli_1",
		WorkflowID:    "welcome-email",
		TriggerTopic:  "manual",
		Status:        workflows.StatusCompleted,
		PayloadJSON:   `{"email":"cli@example.com"}`,
		StateJSON:     "{}",
		CurrentStepID: "",
		NextRunAt:     now,
		CreatedAt:     now,
		UpdatedAt:     now,
	}); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := run([]string{"workflow", "runs", "--database-dialect", "sqlite", "--database-dsn", dbPath, "--workflow", "welcome-email", "--json"}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("workflow runs --json failed: %v (stderr=%s)", err, errBuf.String())
	}
	var runs []workflows.Run
	if err := json.Unmarshal(out.Bytes(), &runs); err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != "wfr_cli_1" {
		t.Fatalf("unexpected runs output: %+v", runs)
	}

	out.Reset()
	if err := run([]string{"workflow", "runs", "--database-dialect", "sqlite", "--database-dsn", dbPath}, strings.NewReader(""), &out, &errBuf); err != nil {
		t.Fatalf("workflow runs failed: %v", err)
	}
	if !strings.Contains(out.String(), "wfr_cli_1") || !strings.Contains(out.String(), "welcome-email") {
		t.Fatalf("unexpected runs text output: %s", out.String())
	}
}
