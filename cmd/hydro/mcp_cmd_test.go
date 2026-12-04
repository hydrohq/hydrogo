package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/migrations"
)

func TestMCPCmdConfig(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := mcpCommand([]string{"config"}, strings.NewReader(""), &stdout, &stderr)
	if err != nil {
		t.Fatalf("mcpCommand config: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal json: %v", err)
	}

	servers, ok := parsed["mcpServers"].(map[string]any)
	if !ok {
		t.Fatalf("missing mcpServers: %v", parsed)
	}
	hydro, ok := servers["hydrogo"].(map[string]any)
	if !ok {
		t.Fatalf("missing hydrogo server config: %v", servers)
	}
	if hydro["command"] == "" {
		t.Errorf("empty command")
	}

	t.Run("includes absolute --config when config.yaml exists in cwd", func(t *testing.T) {
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("profile: compact\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(wd) })
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}

		var out, errBuf bytes.Buffer
		if err := mcpCommand([]string{"config"}, strings.NewReader(""), &out, &errBuf); err != nil {
			t.Fatalf("mcpCommand config: %v", err)
		}
		var doc struct {
			MCPServers map[string]struct {
				Args []string `json:"args"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		args := doc.MCPServers["hydrogo"].Args
		expectedCfg := filepath.Join(cwd, "config.yaml")
		if len(args) != 3 || args[0] != "mcp" || args[1] != "--config" || args[2] != expectedCfg {
			t.Fatalf("args = %v, want [mcp --config %s]", args, expectedCfg)
		}
	})

	t.Run("includes absolute zero-config db when hydro_data/hydro.db exists", func(t *testing.T) {
		wd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "hydro_data"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "hydro_data", "hydro.db"), []byte("stub"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chdir(dir); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chdir(wd) })
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}

		var out, errBuf bytes.Buffer
		if err := mcpCommand([]string{"config"}, strings.NewReader(""), &out, &errBuf); err != nil {
			t.Fatalf("mcpCommand config: %v", err)
		}
		var doc struct {
			MCPServers map[string]struct {
				Args []string `json:"args"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatal(err)
		}
		args := doc.MCPServers["hydrogo"].Args
		expectedDB := filepath.Join(cwd, "hydro_data", "hydro.db")
		if !slices.Contains(args, "--database-dsn") || !slices.Contains(args, expectedDB) {
			t.Fatalf("expected --database-dsn and %s in args, got: %v", expectedDB, args)
		}
	})
}

func TestMCPCmdStdio(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := database.ApplyMigrations(context.Background(), db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	cfgContent := `
database:
  dialect: sqlite
  dsn: ` + dbPath + `
content_types_dir: ` + filepath.Join(tempDir, "content-types") + `
`
	cfgPath := filepath.Join(tempDir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tempDir, "content-types"), 0o750); err != nil {
		t.Fatal(err)
	}

	stdin := strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2024-11-05\"}}\n")
	var stdout, stderr bytes.Buffer

	err = mcpCommand([]string{"--config", cfgPath}, stdin, &stdout, &stderr)
	if err != nil {
		t.Fatalf("mcpCommand: %v", err)
	}

	outStr := strings.TrimSpace(stdout.String())
	var resp map[string]any
	if err := json.Unmarshal([]byte(outStr), &resp); err != nil {
		t.Fatalf("unmarshal response %q: %v", outStr, err)
	}
	if resp["id"] != float64(1) {
		t.Errorf("expected id 1, got %v", resp["id"])
	}
}

func TestMCPCmdStdioResolvesRelativeConfigPaths(t *testing.T) {
	projectDir := t.TempDir()
	otherCwd := t.TempDir()
	dbPath := filepath.Join(projectDir, "rel.db")
	db, err := database.Open(context.Background(), database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(context.Background(), db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	cfgContent := "database:\n  dialect: sqlite\n  dsn: rel.db\ncontent_types_dir: custom-types\n"
	cfgPath := filepath.Join(projectDir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(projectDir, "custom-types"), 0o750); err != nil {
		t.Fatal(err)
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(otherCwd); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })

	stdin := strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"initialize\",\"params\":{\"protocolVersion\":\"2024-11-05\"}}\n")
	var stdout, stderr bytes.Buffer
	if err := mcpCommand([]string{"--config", cfgPath}, stdin, &stdout, &stderr); err != nil {
		t.Fatalf("mcpCommand: %v", err)
	}
	if _, err := os.Stat(filepath.Join(otherCwd, "data")); err == nil {
		t.Fatalf("unexpectedly created data dir in unrelated cwd")
	}
}
