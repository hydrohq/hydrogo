package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func TestAdminSchemaIncludesViewsForTheCaller(t *testing.T) {
	const board = `id: tickets
label: Tickets
title_field: subject
states:
  field: status
  initial: open
  transitions:
    - {from: open, to: doing}
views:
  tabs:
    - {id: mine, label: Mine, filter: "owner=@auth.id&status=open", icon: user}
  kanban:
    id: board
    label: Board
    field: status
    title_field: subject
    card_fields: [owner]
fields:
  - {id: subject, label: Subject, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [open, doing], filterable: true}
  - {id: owner, label: Owner, kind: text}
`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tickets.yaml"), []byte(board), 0o644); err != nil {
		t.Fatal(err)
	}
	types, err := contenttypes.LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	app := &serveApp{
		modules:        map[string]bool{"collections": true},
		contentTypes:   types,
		contentLocales: contenttypes.NewLocales(false, "en", []string{"en"}),
	}
	request := httptest.NewRequest(http.MethodGet, "/api/v1/admin/schema", nil)
	request = request.WithContext(auth.WithUser(request.Context(), &auth.User{ID: "u1", Email: "ada@example.com", Role: auth.RoleEditor, Active: true}))
	recorder := httptest.NewRecorder()
	app.adminSchema(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("schema: %d %s", recorder.Code, recorder.Body)
	}
	var body struct {
		Data adminSchema `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, resource := range body.Data.Resources {
		if resource.ID != "tickets" {
			continue
		}
		if resource.Views == nil || resource.Views.Kanban == nil || len(resource.Views.Tabs) != 1 {
			t.Fatalf("views=%+v", resource.Views)
		}
		tab := resource.Views.Tabs[0]
		if tab.Filter != "owner=@auth.id&status=open" || tab.ResolvedFilter != "owner=ada%40example.com&status=open" {
			t.Fatalf("tab=%+v", tab)
		}
		if resource.Views.Kanban.Field != "status" || resource.Views.Kanban.TitleField != "subject" {
			t.Fatalf("kanban=%+v", resource.Views.Kanban)
		}
		return
	}
	t.Fatal("tickets resource missing from the admin schema")
}
