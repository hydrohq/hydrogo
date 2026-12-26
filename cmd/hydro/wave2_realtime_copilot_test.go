package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	aicore "github.com/hydrohq/hydrogo/internal/ai"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/testdb"
)

func TestRealtimeSSERowLevelAccessRulesAndDraftFiltering(t *testing.T) {
	hub := &realtime.Hub{}
	app := &serveApp{
		realtimeHub: hub,
		contentTypes: []contenttypes.Definition{
			{
				ID:       "articles",
				Public:   true,
				Drafts:   true,
				Realtime: true,
				AccessRules: &contenttypes.AccessRules{
					Read: "visibility == 'public'",
				},
			},
		},
	}

	httpHandler := server.NewHandler(server.Config{Routes: app.realtimeRoutes()})
	srv := httptest.NewServer(httpHandler)
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/realtime/events?channels=content:articles", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}

	reader := bufio.NewReader(resp.Body)
	if line, err := reader.ReadString('\n'); err != nil || !strings.Contains(line, ": connected") {
		t.Fatalf("expected connected comment, got %q err=%v", line, err)
	}

	publish := func(payload contenttypes.RealtimePayload) {
		raw, _ := json.Marshal(payload)
		if err := hub.Publish(context.Background(), realtime.Event{Topic: "content:articles", Time: time.Now().UTC(), Data: raw}); err != nil {
			t.Fatal(err)
		}
	}

	// 1. Draft record must be filtered out.
	publish(contenttypes.RealtimePayload{Action: "update", Type: "articles", Record: map[string]any{"id": "draft-1", "status": "draft", "visibility": "public"}})
	// 2. Published private record failing access rule must be filtered out.
	publish(contenttypes.RealtimePayload{Action: "update", Type: "articles", Record: map[string]any{"id": "priv-1", "status": "published", "visibility": "internal"}})
	// 3. Published public record passing access rule must be delivered.
	publish(contenttypes.RealtimePayload{Action: "update", Type: "articles", Record: map[string]any{"id": "pub-1", "status": "published", "visibility": "public"}})

	var seen strings.Builder
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE stream: %v (seen: %s)", err, seen.String())
		}
		seen.WriteString(line)
		if strings.Contains(line, `"pub-1"`) {
			break
		}
	}
	if strings.Contains(seen.String(), "draft-1") || strings.Contains(seen.String(), "priv-1") {
		t.Fatalf("SSE leaked unauthorized records: %s", seen.String())
	}
}

func TestCopilotExecuteAndUndoEnforceContentPolicy(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "copilot-rbac.sqlite")
	testdb.Copy(t, dbPath)
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	colSvc := collections.Service{
		Repository: collectionstore.Store{DB: db, Dialect: database.SQLite},
	}
	defs := []contenttypes.Definition{
		{
			ID:     "deals",
			Label:  "Deals",
			Access: &contenttypes.Access{Owner: "owner", All: "deals.all"},
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text", Required: true},
				{ID: "owner", Label: "Owner", Kind: "text"},
				{ID: "approved_margin", Label: "Margin", Kind: "number", WritePermission: "deals.margin.write"},
			},
		},
	}
	schemas, err := contenttypes.Schemas(defs)
	if err != nil {
		t.Fatal(err)
	}
	if err := colSvc.SyncSchemas(ctx, schemas); err != nil {
		t.Fatal(err)
	}
	bobDeal, err := colSvc.CreateRecord(ctx, "deals", map[string]any{"title": "Bob Deal", "owner": "bob@example.com", "approved_margin": 10.0})
	if err != nil {
		t.Fatal(err)
	}
	aliceDeal, err := colSvc.CreateRecord(ctx, "deals", map[string]any{"title": "Alice Deal", "owner": "alice@example.com", "approved_margin": 20.0})
	if err != nil {
		t.Fatal(err)
	}

	app := &serveApp{db: db, collectionService: colSvc, contentTypes: defs}
	aliceCtx := auth.WithUser(ctx, &auth.User{ID: "u-alice", Email: "alice@example.com", Role: auth.RoleEditor, Active: true})

	// Updating Bob's deal must be blocked.
	if _, err := app.executeCopilotOperations(aliceCtx, []aicore.CopilotOperation{
		{Op: "update", CollectionID: "deals", RecordID: bobDeal.ID, Data: map[string]any{"title": "Hijacked"}},
	}); err == nil {
		t.Fatal("expected copilot update on another user's deal to fail")
	}

	// Updating a write_permission field on Alice's own deal must be blocked.
	if _, err := app.executeCopilotOperations(aliceCtx, []aicore.CopilotOperation{
		{Op: "update", CollectionID: "deals", RecordID: aliceDeal.ID, Data: map[string]any{"approved_margin": 99.0}},
	}); err == nil {
		t.Fatal("expected copilot update on write_permission field to fail")
	}

	// Undoing an operation on Bob's deal must be blocked.
	if err := app.undoCopilotOperations(aliceCtx, []aicore.CopilotOperation{
		{Op: "update", CollectionID: "deals", RecordID: bobDeal.ID, BeforeData: map[string]any{"title": "Orig", "owner": "bob@example.com"}},
	}); err == nil {
		t.Fatal("expected copilot undo on another user's deal to fail")
	}
}
