package plugintemplate

import (
	"context"
	"testing"

	"github.com/hydrohq/hydrogo"
)

func TestPluginTemplateWiring(t *testing.T) {
	app, err := NewApp()
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}

	migrations := app.RegisteredMigrations()
	if len(migrations) != 1 || migrations[0].Namespace != "starter_demo" {
		t.Fatalf("unexpected registered migrations: %+v", migrations)
	}

	if err := app.RunBeforeRecordCreate(context.Background(), &hydrogo.RecordEvent{
		Collection: "custom_items",
		Data:       map[string]any{"title": "   "},
	}); err == nil {
		t.Fatal("expected blank title hook rejection")
	}

	if err := app.RunBeforeRecordCreate(context.Background(), &hydrogo.RecordEvent{
		Collection: "custom_items",
		Data:       map[string]any{"title": "Valid Item"},
	}); err != nil {
		t.Fatalf("expected valid item to pass hook: %v", err)
	}

	if len(app.Routes()) != 1 {
		t.Fatalf("expected 1 custom route, got %d", len(app.Routes()))
	}
}
