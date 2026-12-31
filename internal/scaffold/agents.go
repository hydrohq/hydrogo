package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// AgentWorkspaceOptions configures the AI coding agent instructions, MCP config,
// and focused skills written into a HydroGo project workspace.
type AgentWorkspaceOptions struct {
	Dir    string
	Name   string
	Preset Preset
	Force  bool
}

// WriteAgentWorkspace generates AGENTS.md, CLAUDE.md, .mcp.json, and focused
// skill guides under .agents/skills/ for AI coding assistants (Claude Code,
// Cursor, Codex, Google Antigravity). Existing files are preserved unless opts.Force is true.
func WriteAgentWorkspace(opts AgentWorkspaceOptions) ([]string, error) {
	if strings.TrimSpace(opts.Dir) == "" {
		return nil, fmt.Errorf("project directory is required")
	}
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		abs, err := filepath.Abs(opts.Dir)
		if err != nil {
			return nil, err
		}
		name = filepath.Base(abs)
	}
	preset := opts.Preset
	if preset.Name == "" {
		p, err := Lookup("minimal")
		if err != nil {
			return nil, err
		}
		preset = p
	}

	files := map[string]string{
		"AGENTS.md": renderAgentsGuide(name, preset),
		"CLAUDE.md": "@AGENTS.md\n",
		".mcp.json": renderMCPWorkspaceConfig(),
		filepath.Join(".agents", "skills", "hydrogo-schemas", "SKILL.md"):              skillSchemas,
		filepath.Join(".agents", "skills", "hydrogo-api-and-sdk", "SKILL.md"):          skillAPIAndSDK,
		filepath.Join(".agents", "skills", "hydrogo-auth-and-security", "SKILL.md"):    skillAuthAndSecurity,
		filepath.Join(".agents", "skills", "hydrogo-databases-and-deploy", "SKILL.md"): skillDatabasesAndDeploy,
		filepath.Join(".agents", "skills", "hydrogo-mcp-and-testing", "SKILL.md"):      skillMCPAndTesting,
	}

	var written []string
	for rel, content := range files {
		target := filepath.Join(opts.Dir, rel)
		if !opts.Force {
			if _, err := os.Stat(target); err == nil {
				continue
			}
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil { // #nosec G301 -- project workspace directory
			return nil, err
		}
		if err := os.WriteFile(target, []byte(content), 0o644); err != nil { // #nosec G306 -- non-secret agent instructions
			return nil, err
		}
		written = append(written, rel)
	}
	return written, nil
}

// InitAgentWorkspace writes AI coding agent workspace files into dir using the
// named preset (defaulting to "minimal" when empty).
func InitAgentWorkspace(dir, presetName string, force bool) ([]string, error) {
	if strings.TrimSpace(dir) == "" {
		dir = "."
	}
	if strings.TrimSpace(presetName) == "" {
		presetName = "minimal"
	}
	preset, err := Lookup(presetName)
	if err != nil {
		return nil, err
	}
	return WriteAgentWorkspace(AgentWorkspaceOptions{
		Dir:    dir,
		Preset: preset,
		Force:  force,
	})
}

func renderAgentsGuide(name string, preset Preset) string {
	typesList := "none"
	if len(preset.ContentTypes) > 0 {
		typesList = strings.Join(preset.ContentTypes, ", ")
	}
	return fmt.Sprintf(`# %s — HydroGo Project Guide for AI Agents

This project is a single-binary Go headless backend powered by **HydroGo** (preset: `+"`%s`"+`).

## Project layout
- `+"`config.yaml`"+` — server, database (`+"`sqlite`"+`, `+"`postgres`"+`, or `+"`mysql`"+`), media, and enabled modules (`+"`[%s]`"+`).
- `+"`content-types/*.yaml`"+` — declarative schemas (%s). Validate changes with `+"`hydro content-type validate`"+`.
- `+"`.mcp.json`"+` — preconfigured MCP stdio server (`+"`hydro mcp --config config.yaml`"+`; for Google Antigravity `+"`~/.gemini/config/mcp_config.json`"+`, run `+"`hydro mcp config --config config.yaml`"+` or `+"`hydro mcp config --url http://localhost:8080/api/v1/mcp`"+`).
- `+"`.agents/skills/`"+` — focused HydroGo skills auto-discovered by Antigravity, Codex, Cursor, and Claude agents (schemas, REST/SDK, auth/security, databases/deploy, and MCP/E2E testing).
- `+"`e2e/`"+` — Playwright E2E harness (`+"`hydro generate tests`"+`).
- Never commit `+"`.env`"+`, `+"`data/`"+`, `+"`hydro_data/`"+`, or secrets into git; supply production secrets via `+"`HYDRO_*`"+` environment variables.

## Essential commands
- Start dev server (REST API + Admin Studio at `+"`/admin`"+` + HTTP MCP at `+"`/api/v1/mcp`"+`): `+"`hydro serve --config config.yaml`"+`
- Zero-config local boot (creates `+"`./hydro_data/hydro.db`"+` + browser setup wizard): `+"`hydro serve`"+`
- Create / validate collections: `+"`hydro content-type new <name>`"+` and `+"`hydro content-type validate`"+`
- Generate typed client & OpenAPI artifacts: `+"`hydro sdk generate --out sdk`"+`
- Migrate, verify health & audit integrity: `+"`hydro migrate --config config.yaml && hydro doctor --config config.yaml && hydro audit verify --config config.yaml`"+`
- Generate & refresh agent skills: `+"`hydro agents init`"+`
- Generate RBAC Playwright E2E tests: `+"`hydro generate tests --config config.yaml`"+`

## Focused agent skills
Read the matching skill under `+"`.agents/skills/`"+` before editing schemas, auth, API clients, or deploy config:
- `+"`.agents/skills/hydrogo-schemas/SKILL.md`"+` — `+"`content-types/*.yaml`"+`, fields, singletons, `+"`access_rules`"+`
- `+"`.agents/skills/hydrogo-api-and-sdk/SKILL.md`"+` — REST queries, SSE `+"`subscribe`"+`, `+"`@hydrohq/client`"+`, CSRF
- `+"`.agents/skills/hydrogo-auth-and-security/SKILL.md`"+` — OAuth2, RBAC, PostgreSQL forced RLS, secret boundaries
- `+"`.agents/skills/hydrogo-databases-and-deploy/SKILL.md`"+` — SQLite WAL / Postgres / MySQL, `+"`--ssl=auto`"+`, `+"`hydro backup`"+`, rollback
- `+"`.agents/skills/hydrogo-mcp-and-testing/SKILL.md`"+` — MCP tools (`+"`define_content_type`"+`, etc.) and Playwright tests

## Frontend & API guardrails
- Keep `+"`HYDRO_API_ORIGIN`"+` and admin/service-account tokens server-side in SSR loaders or backend routes.
- Mutating requests using cookie auth require CSRF: fetch `+"`GET /csrf-token`"+` first and send `+"`X-CSRF-Token`"+`.
- Full documentation index for LLMs: https://hydrogo.dev/llms-full.txt
`, name, preset.Name, strings.Join(preset.Modules, ", "), typesList)
}

func renderMCPWorkspaceConfig() string {
	return `{
  "mcpServers": {
    "hydrogo": {
      "command": "hydro",
      "args": ["mcp", "--config", "config.yaml"]
    }
  }
}
`
}

const skillSchemas = `---
name: hydrogo-schemas
description: Author, validate, and live-sync HydroGo collection schemas (content-types/*.yaml), singletons, relations, locales, and row-level access_rules.
---

# HydroGo Schemas & Access Rules

1. Keep collections declarative in ` + "`content-types/<id>.yaml`" + `. Do not invent ad-hoc SQL migrations for collection fields when HydroGo schema sync handles them.
2. Supported field kinds: ` + "`text`" + `, ` + "`textarea`" + `, ` + "`richtext`" + `, ` + "`number`" + `, ` + "`boolean`" + `, ` + "`select`" + `, ` + "`date`" + `, ` + "`datetime`" + `, ` + "`media`" + `, ` + "`relation`" + `, ` + "`lines`" + `, ` + "`attachment`" + `.
3. Set ` + "`singleton: true`" + ` for single-record objects (such as site settings), ` + "`localized: true`" + ` for multi-locale fields, and ` + "`revisions: true`" + ` when editorial revision history is needed.
4. Configure per-operation ` + "`access_rules`" + ` (` + "`list`" + `, ` + "`read`" + `, ` + "`create`" + `, ` + "`update`" + `, ` + "`delete`" + `) using ` + "`public`" + `, ` + "`authenticated`" + `, ` + "`admin`" + `, or row expressions such as ` + "`@auth.id == author_id`" + `.
5. Always validate disk edits with ` + "`hydro content-type validate`" + ` before restarting ` + "`hydro serve`" + `, or use the MCP ` + "`define_content_type`" + ` / ` + "`schema_apply`" + ` tool to provision schemas live without restarting.
`

const skillAPIAndSDK = `---
name: hydrogo-api-and-sdk
description: Query HydroGo REST APIs, SSE realtime streams, fluent @hydrohq/client TypeScript SDK, OpenAPI specs, and cookie CSRF rules.
---

# HydroGo API, Realtime & @hydrohq/client

1. Public collection endpoints (when allowed by ` + "`public`" + ` or ` + "`access_rules`" + `):
   - ` + "`GET /api/v1/content/{type}`" + ` (` + "`limit`" + `, ` + "`after`" + ` keyset cursor, ` + "`sort`" + `, ` + "`search`" + `, ` + "`locale`" + `, ` + "`expand`" + `, ` + "`filter[field]=value`" + `)
   - ` + "`GET /api/v1/content/{type}/{id}`" + `
   - ` + "`GET /api/v1/content/{type}/subscribe`" + ` (SSE realtime events supporting ` + "`Last-Event-ID`" + ` resume)
   - ` + "`GET /api/v1/pages/by-slug?locale=en&slug=<slug>`" + ` and ` + "`GET /api/v1/news?locale=en`" + `
2. Prefer the fluent ` + "`@hydrohq/client`" + ` helpers (` + "`createHydroGoClient`" + `):
   - ` + "`client.collection<T>('posts').list({ filter, expand, after, limit })`" + `, ` + "`.get(id)`" + `, ` + "`.create(data)`" + `, ` + "`.update(id, data)`" + `, ` + "`.delete(id)`" + `, ` + "`.iterate(...)`" + `, ` + "`.subscribe(...)`" + `.
3. OpenAPI 3.1 lives at ` + "`GET /api/v1/openapi.json`" + `. Generate matching typed client models with ` + "`hydro sdk generate --out sdk`" + `.
4. Cookie-authenticated mutating calls MUST obtain a token from ` + "`GET /csrf-token`" + ` and send ` + "`X-CSRF-Token`" + `. Keep admin/service tokens (` + "`hyd_...`" + `) strictly server-side.
`

const skillAuthAndSecurity = `---
name: hydrogo-auth-and-security
description: Configure HydroGo authentication, OAuth2 providers, RBAC permissions, PostgreSQL forced RLS, and tamper-evident audit logs safely.
---

# HydroGo Auth & Security Rules

1. Never store secrets, API keys, service-account tokens, or database passwords in ` + "`config.yaml`" + `, git commits, or frontend bundles. Use ` + "`HYDRO_*`" + ` environment variables.
2. OAuth2 (Google, GitHub, Apple PKCE/JWT) works in dev via env vars (` + "`HYDRO_OAUTH_GOOGLE_CLIENT_ID`" + `, ` + "`HYDRO_OAUTH_GOOGLE_CLIENT_SECRET`" + `, ` + "`HYDRO_OAUTH_GITHUB_CLIENT_ID`" + `, ` + "`HYDRO_OAUTH_GITHUB_CLIENT_SECRET`" + `) and can be toggled live in Admin Studio under **Site -> Auth & OAuth2** (` + "`/api/v1/admin/auth/oauth`" + `).
3. On PostgreSQL multi-tenant deployments, ensure the application DB role is ` + "`NOSUPERUSER NOBYPASSRLS`" + ` so row-level security (` + "`app.tenant_id`" + `) fails closed.
4. Keep ` + "`HYDRO_API_ORIGIN`" + ` and bearer tokens on the SSR/API server, never inside client-side browser JavaScript.
5. Verify hash-chained audit logs anytime with ` + "`hydro audit verify --config config.yaml`" + `.
`

const skillDatabasesAndDeploy = `---
name: hydrogo-databases-and-deploy
description: Run HydroGo across SQLite WAL, PostgreSQL, and MySQL/MariaDB, enable --ssl=auto HTTPS, and execute safe backups and upgrades.
---

# HydroGo Databases & Production Operations

1. Zero-config ` + "`hydro serve`" + ` (with no ` + "`config.yaml`" + `) initializes SQLite WAL at ` + "`./hydro_data/hydro.db`" + `, applies migrations, and prints a single-use 15-minute ` + "`/admin/setup?token=...`" + ` link.
2. Dialect switching (` + "`database.dialect`" + ` / ` + "`HYDRO_DATABASE_DIALECT`" + ` + ` + "`HYDRO_DATABASE_DSN`" + `):
   - ` + "`sqlite`" + `: single-node WAL default (` + "`data/hydro.db`" + `)
   - ` + "`postgres`" + `: high concurrency, forced multi-tenant RLS (` + "`NOSUPERUSER NOBYPASSRLS`" + `)
   - ` + "`mysql`" + `: MySQL 8+ and MariaDB with full migration parity
3. Standalone production HTTPS requires no external reverse proxy: ` + "`hydro serve --ssl=auto --domain cms.example.com --config config.yaml`" + `.
4. Before upgrades or schema cutovers, take a consistent snapshot (` + "`hydro backup auto`" + ` or ` + "`hydro backup sqlite --destination PATH`" + ` / ` + "`postgres --destination PATH`" + `), run ` + "`hydro migrate`" + `, and verify with ` + "`hydro doctor`" + `. Signed Admin UI updates keep ` + "`.prev`" + ` and roll back automatically on health failure within 60 seconds.
`

const skillMCPAndTesting = `---
name: hydrogo-mcp-and-testing
description: Use HydroGo's native MCP tools and generated Playwright E2E test harness to build and verify changes autonomously.
---

# HydroGo MCP & Autonomous Verification

1. MCP transports built into the ` + "`hydro`" + ` binary:
   - Stdio (local Google Antigravity, Cursor, Claude Code, Codex): ` + "`hydro mcp --config config.yaml`" + ` (configured in ` + "`.mcp.json`" + ` or Antigravity ` + "`~/.gemini/config/mcp_config.json`" + `)
   - Streamable HTTP (` + "`2025-03-26`" + `) + SSE: ` + "`GET /api/v1/mcp`" + ` and ` + "`POST /api/v1/mcp`" + ` (` + "`hydro mcp config --url http://localhost:8080/api/v1/mcp`" + `)
2. Available MCP tools (and aliases):
   - ` + "`list_content_types`" + ` (` + "`schema_list`" + `)
   - ` + "`define_content_type`" + ` (` + "`schema_apply`" + `) — applies schema + DB migration live
   - ` + "`query_collection`" + ` (` + "`content_query`" + `)
   - ` + "`mutate_record`" + ` (` + "`content_mutate`" + `)
   - ` + "`system_info`" + ` and ` + "`system_verify_audit`" + `
3. Generate schema-derived Playwright RBAC tests with ` + "`hydro generate tests --config config.yaml`" + ` (writes into ` + "`e2e/generated/`" + `; keep custom Playwright journeys under ` + "`e2e/custom/`" + `).
`
