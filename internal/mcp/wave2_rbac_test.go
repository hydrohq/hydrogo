package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func TestMCPRejectsOversizedBodyWith413(t *testing.T) {
	h, _ := setupTestMCP(t)
	oversized := bytes.Repeat([]byte("a"), (4<<20)+16)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewReader(oversized))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 for >4MiB body, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestMCPEnforcesSiteManageForSchemaDefinition(t *testing.T) {
	h, _ := setupTestMCP(t)
	editor := &auth.User{ID: "e1", Email: "editor@example.com", Role: auth.RoleEditor, Active: true}
	if err := h.requireScope(auth.WithUser(context.Background(), editor), "agent:schema"); err == nil {
		t.Fatal("editor without PermissionSiteManage must be denied agent:schema")
	}
	admin := &auth.User{ID: "a1", Email: "admin@example.com", Role: auth.RoleAdmin, Active: true}
	if err := h.requireScope(auth.WithUser(context.Background(), admin), "agent:schema"); err != nil {
		t.Fatalf("admin should be allowed agent:schema, got %v", err)
	}
}

func TestMCPEnforcesOwnerAccessAndFieldPermissions(t *testing.T) {
	repo := newMockRepo()
	repo.schemas["notes"] = collections.Schema{
		ID:    "notes",
		Label: "Notes",
		Fields: []collections.Field{
			{ID: "title", Label: "Title", Kind: collections.Text},
			{ID: "owner", Label: "Owner", Kind: collections.Text},
			{ID: "secret", Label: "Secret", Kind: collections.Text},
			{ID: "approved_amount", Label: "Approved Amount", Kind: collections.Number},
		},
	}
	repo.records["notes"] = []collections.Record{
		{ID: "n1", CollectionID: "notes", Version: 1, Data: map[string]any{"title": "Alice Note", "owner": "alice@example.com", "secret": "top-secret", "approved_amount": 100.0}},
		{ID: "n2", CollectionID: "notes", Version: 1, Data: map[string]any{"title": "Bob Note", "owner": "bob@example.com", "secret": "bob-secret", "approved_amount": 200.0}},
	}

	defs := []contenttypes.Definition{
		{
			ID:     "notes",
			Label:  "Notes",
			Access: &contenttypes.Access{Owner: "owner", All: "notes.all"},
			Fields: []contenttypes.Field{
				{ID: "title", Label: "Title", Kind: "text"},
				{ID: "owner", Label: "Owner", Kind: "text"},
				{ID: "secret", Label: "Secret", Kind: "text", ReadPermission: "notes.secret.read"},
				{ID: "approved_amount", Label: "Approved Amount", Kind: "number", WritePermission: "notes.amount.write"},
			},
		},
	}

	h := NewHandler(Config{
		CollectionService: collections.Service{Repository: repo},
		ContentTypes:      func() []contenttypes.Definition { return defs },
		RequireAuth:       true,
	})

	alice := &auth.User{
		ID:     "u-alice",
		Email:  "alice@example.com",
		Role:   auth.RoleEditor,
		Active: true,
	}
	ctx := auth.WithUser(context.Background(), alice)

	// Query must only return Alice's record and redact `secret`.
	qArgs, _ := json.Marshal(map[string]any{"type": "notes"})
	qRes, err := h.toolQueryCollection(ctx, qArgs)
	if err != nil || qRes.IsError {
		t.Fatalf("query failed: isErr=%v err=%v text=%v", qRes.IsError, err, qRes.Content)
	}
	text := qRes.Content[0].Text
	if !strings.Contains(text, "Alice Note") || strings.Contains(text, "Bob Note") {
		t.Fatalf("owner filter failed: %s", text)
	}
	if strings.Contains(text, "top-secret") {
		t.Fatalf("read_permission field leaked: %s", text)
	}

	// Sort on hidden field must be rejected.
	sArgs, _ := json.Marshal(map[string]any{"type": "notes", "sort": "secret"})
	sRes, _ := h.toolQueryCollection(ctx, sArgs)
	if !sRes.IsError {
		t.Fatalf("sorting on hidden field must fail: %+v", sRes)
	}

	// Mutating Bob's record must be refused.
	uBobArgs, _ := json.Marshal(map[string]any{"type": "notes", "operation": "update", "id": "n2", "data": map[string]any{"title": "Hacked"}})
	uBobRes, _ := h.toolMutateRecord(ctx, uBobArgs)
	if !uBobRes.IsError {
		t.Fatalf("updating another user's record must fail: %+v", uBobRes)
	}

	// Modifying write_permission-protected field must be refused.
	uWritePermArgs, _ := json.Marshal(map[string]any{"type": "notes", "operation": "update", "id": "n1", "data": map[string]any{"title": "Updated", "approved_amount": 999.0}})
	uWritePermRes, _ := h.toolMutateRecord(ctx, uWritePermArgs)
	if !uWritePermRes.IsError {
		t.Fatalf("modifying write_permission-protected field must fail: %+v", uWritePermRes)
	}
}
