package plugintemplate

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo"
)

func init() {
	hydrogo.Register(func(app *hydrogo.App) {
		if err := register(app); err != nil {
			panic(err)
		}
	})
}

type createItemRequest struct {
	Title string `json:"title"`
}

// NewApp wires a standalone Go plugin without forking HydroGo core:
//   - RegisterMigration registers dialect-complete SQLite/Postgres/MySQL DDL
//   - OnBeforeRecordCreate enforces server-side business invariants
//   - Route attaches a member-authenticated HTTP endpoint
func NewApp() (*hydrogo.App, error) {
	app := hydrogo.New()
	if err := register(app); err != nil {
		return nil, err
	}
	return app, nil
}

func register(app *hydrogo.App) error {
	if err := app.RegisterMigration("starter_demo", []hydrogo.MigrationStep{{
		ID:     "0001_init_items",
		SQLite: "CREATE TABLE IF NOT EXISTS ext_starter_demo_items (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, title TEXT NOT NULL, created_at TEXT NOT NULL);",
		Postgres: `CREATE TABLE IF NOT EXISTS ext_starter_demo_items (
			id TEXT PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			title TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		);
		ALTER TABLE ext_starter_demo_items ENABLE ROW LEVEL SECURITY;
		ALTER TABLE ext_starter_demo_items FORCE ROW LEVEL SECURITY;`,
		MySQL: "CREATE TABLE IF NOT EXISTS ext_starter_demo_items (id VARCHAR(64) PRIMARY KEY, tenant_id VARCHAR(64) NOT NULL, title VARCHAR(255) NOT NULL, created_at VARCHAR(64) NOT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;",
	}}); err != nil {
		return err
	}

	app.OnBeforeRecordCreate("custom_items", func(_ context.Context, event *hydrogo.RecordEvent) error {
		title, _ := event.Data["title"].(string)
		if strings.TrimSpace(title) == "" {
			return errors.New("title must not be blank")
		}
		return nil
	})

	if err := app.Route("POST /api/v1/ext/starter-demo/ping", hydrogo.RequireMember(), func(w http.ResponseWriter, r *http.Request) {
		member, ok := hydrogo.MemberFromContext(r.Context())
		if !ok {
			hydrogo.WriteError(w, r, http.StatusUnauthorized, "member session required", nil)
			return
		}
		var req createItemRequest
		if !hydrogo.DecodeJSON(w, r, &req, 64<<10) {
			return
		}
		hydrogo.WriteData(w, http.StatusOK, map[string]any{
			"member_id": member.ID,
			"title":     strings.TrimSpace(req.Title),
		}, nil)
	}); err != nil {
		return err
	}

	return nil
}
