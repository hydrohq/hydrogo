package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
}

func TestMCPCmdConfigFlags(t *testing.T) {
	// Streamable HTTP URL mode (e.g. Antigravity mcp_config.json)
	var urlOut, urlErr bytes.Buffer
	if err := mcpCommand([]string{"config", "--url", "http://localhost:8080/api/v1/mcp"}, strings.NewReader(""), &urlOut, &urlErr); err != nil {
		t.Fatalf("mcpCommand config --url: %v", err)
	}
	var urlParsed struct {
		MCPServers map[string]map[string]any `json:"mcpServers"`
	}
	if err := json.Unmarshal(urlOut.Bytes(), &urlParsed); err != nil {
		t.Fatalf("unmarshal url json: %v", err)
	}
	if got := urlParsed.MCPServers["hydrogo"]["url"]; got != "http://localhost:8080/api/v1/mcp" {
		t.Fatalf("expected Streamable HTTP url, got %v", got)
	}

	// Explicit --config path in stdio args
	var cfgOut, cfgErr bytes.Buffer
	cfgPath := filepath.Join(t.TempDir(), "config.yaml")
	if err := mcpCommand([]string{"config", "--config", cfgPath}, strings.NewReader(""), &cfgOut, &cfgErr); err != nil {
		t.Fatalf("mcpCommand config --config: %v", err)
	}
	var cfgParsed struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(cfgOut.Bytes(), &cfgParsed); err != nil {
		t.Fatalf("unmarshal cfg json: %v", err)
	}
	wantArgs := []string{"mcp", "--config", cfgPath}
	gotArgs := cfgParsed.MCPServers["hydrogo"].Args
	if len(gotArgs) != len(wantArgs) || gotArgs[0] != wantArgs[0] || gotArgs[1] != wantArgs[1] || gotArgs[2] != wantArgs[2] {
		t.Fatalf("expected args %v, got %v", wantArgs, gotArgs)
	}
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
