package contenttypes

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
)

func TestHideUnreadableFieldsFollowsFieldPermissions(t *testing.T) {
	_, types := newServiceFor(t, `id: margins
label: Margins
fields:
  - {id: name, label: Name, kind: text}
  - {id: margin, label: Margin, kind: number, permission: crm.margin.read}
`)
	collections := func() int {
		return len(AdminCollections(types, false)[0].Fields)
	}
	if collections() != 2 {
		t.Fatalf("fields = %d", collections())
	}
	hidden := HideUnreadableFields(AdminCollections(types, false), types, func(string) bool { return false })
	if len(hidden[0].Fields) != 1 || hidden[0].Fields[0].ID != "name" {
		t.Fatalf("without the permission: %+v", hidden[0].Fields)
	}
	shown := HideUnreadableFields(AdminCollections(types, false), types, func(p string) bool { return p == "crm.margin.read" })
	if len(shown[0].Fields) != 2 {
		t.Fatalf("with the permission: %+v", shown[0].Fields)
	}
}

// viewsWithRestrictedFields is a board whose card and filter fields carry read
// permissions, so the metadata endpoint has to hide them per caller.
func viewsWithRestrictedFields() Definition {
	return Definition{
		ID: "tickets", Label: "Tickets", TitleField: "subject", RequireVersion: true,
		Views: &Views{
			Tabs: []ViewTab{
				{ID: "open", Label: "Open", Filter: "status=open"},
				{ID: "mine", Label: "Mine", Filter: "owner=@auth.id"},
				{ID: "secret", Label: "Secret", Filter: "salary=100"},
				{ID: "staged", Label: "Staged", Filter: "stage=open"},
			},
			Kanban: &KanbanView{
				ID: "board", Label: "Board", Field: "status", TitleField: "salary",
				CardFields: []string{"subject", "salary"}, Columns: []string{"open", "done"},
			},
		},
		Fields: []Field{
			{ID: "subject", Label: "Subject", Kind: "text"},
			{ID: "status", Label: "Status", Kind: "select", Options: []string{"open", "done"}, Filterable: true},
			{ID: "owner", Label: "Owner", Kind: "text"},
			{ID: "salary", Label: "Salary", Kind: "number", ReadPermission: "payroll.read"},
			{ID: "stage", Label: "Stage", Kind: "select", Options: []string{"open", "done"}, Filterable: true, ReadPermission: "board.read"},
		},
	}
}

func TestHideUnreadableFieldsHidesViews(t *testing.T) {
	definition := viewsWithRestrictedFields()
	schema := func(can func(string) bool) *adminstudio.Views {
		return HideUnreadableFields(AdminCollections([]Definition{definition}, false), []Definition{definition}, can)[0].Views
	}

	// Without the permissions: the restricted tabs are gone, and the board
	// keeps only the fields the caller may read.
	hidden := schema(nil)
	if hidden == nil || hidden.Kanban == nil {
		t.Fatalf("board dropped: %+v", hidden)
	}
	if len(hidden.Tabs) != 2 || hidden.Tabs[0].ID != "open" || hidden.Tabs[1].ID != "mine" {
		t.Fatalf("tabs=%+v", hidden.Tabs)
	}
	if hidden.Kanban.TitleField != "" || len(hidden.Kanban.CardFields) != 1 || hidden.Kanban.CardFields[0] != "subject" {
		t.Fatalf("kanban=%+v", hidden.Kanban)
	}

	// The metadata carries no id of a value the caller cannot read.
	encoded, err := json.Marshal(hidden)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "salary") || strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "staged") {
		t.Fatalf("unreadable ids leaked: %s", encoded)
	}

	// A board grouped by a field the caller may not read disappears whole.
	grouped := viewsWithRestrictedFields()
	grouped.Views.Kanban.Field = "stage"
	grouped.Views.Kanban.Columns = nil
	dropped := HideUnreadableFields(AdminCollections([]Definition{grouped}, false), []Definition{grouped}, nil)[0].Views
	if dropped == nil || dropped.Kanban != nil {
		t.Fatalf("board over a hidden field survived: %+v", dropped)
	}

	// With the permissions everything is back.
	granted := schema(func(permission string) bool { return permission == "payroll.read" || permission == "board.read" })
	if len(granted.Tabs) != 4 || granted.Kanban == nil || granted.Kanban.TitleField != "salary" || len(granted.Kanban.CardFields) != 2 {
		t.Fatalf("granted views=%+v", granted)
	}
}
