package contenttypes

import (
	"github.com/hydrohq/hydrogo/internal/adminstudio"
)

// HideUnreadableFields drops from the admin schema the fields that name a
// read permission the caller lacks (can reports whether they hold it), so forms
// and lists do not show a label for a value the API never sends. Fields with a
// write permission the caller lacks are marked read_only. Fail-closed when can
// is nil. Collections that do not come from definitions pass through (respecting
// any permissions declared directly on their fields); the slice is changed in place.
//
// Views follow the same rule: a saved tab whose filter reads a hidden field is
// dropped, and a Kanban board whose grouping field is hidden disappears. A
// board that keeps its field loses the card fields and the title field the
// caller may not read, because a card would otherwise label a value the API
// never sends. Only collections backed by a definition carry views, so the
// declared fields are the only source of the permission check.
func HideUnreadableFields(collections []adminstudio.Collection, definitions []Definition, can func(permission string) bool) []adminstudio.Collection {
	type fieldPerms struct {
		read  []string
		write string
	}
	restricted := map[string]map[string]fieldPerms{}
	byDefinition := make(map[string]Definition, len(definitions))
	for _, definition := range definitions {
		byDefinition[definition.ID] = definition
		for _, field := range definition.Fields {
			var reads []string
			if field.Permission != "" {
				reads = append(reads, field.Permission)
			}
			if field.ReadPermission != "" {
				reads = append(reads, field.ReadPermission)
			}
			if len(reads) == 0 && field.WritePermission == "" {
				continue
			}
			if restricted[definition.ID] == nil {
				restricted[definition.ID] = map[string]fieldPerms{}
			}
			restricted[definition.ID][field.ID] = fieldPerms{read: reads, write: field.WritePermission}
		}
	}
	canHold := func(permission string) bool {
		return permission == "" || (can != nil && can(permission))
	}
	for index, collection := range collections {
		byField := restricted[collection.ID]
		unreadable := map[string]bool{}
		kept := make([]adminstudio.Field, 0, len(collection.Fields))
		for _, field := range collection.Fields {
			perms := byField[field.ID]
			reads := perms.read
			if field.ReadPermission != "" {
				reads = append(append([]string(nil), reads...), field.ReadPermission)
			}
			readable := true
			for _, perm := range reads {
				if !canHold(perm) {
					readable = false
					break
				}
			}
			if !readable {
				unreadable[field.ID] = true
				if collection.TitleField == field.ID {
					collections[index].TitleField = ""
				}
				continue
			}
			writePerm := perms.write
			if writePerm == "" {
				writePerm = field.WritePermission
			}
			if writePerm != "" && !canHold(writePerm) {
				field.ReadOnly = true
			}
			if len(field.Fields) > 0 {
				keptCells := make([]adminstudio.Field, 0, len(field.Fields))
				for _, cell := range field.Fields {
					if cell.ReadPermission != "" && !canHold(cell.ReadPermission) {
						continue
					}
					if cell.WritePermission != "" && !canHold(cell.WritePermission) {
						cell.ReadOnly = true
					}
					keptCells = append(keptCells, cell)
				}
				field.Fields = keptCells
			}
			kept = append(kept, field)
		}
		collections[index].Fields = kept
		if definition, found := byDefinition[collection.ID]; found {
			collections[index].Views = hideUnreadableViews(collection.Views, definition, unreadable)
		}
	}
	return collections
}

// hideUnreadableViews keeps only what a caller may read: tabs whose filter
// names no hidden field, and a Kanban board grouped by a readable field with
// its unreadable card and title fields removed. A filter that no longer parses
// is dropped, fail-closed.
func hideUnreadableViews(views *adminstudio.Views, definition Definition, unreadable map[string]bool) *adminstudio.Views {
	if views == nil {
		return nil
	}
	kept := &adminstudio.Views{}
	for _, tab := range views.Tabs {
		plan, err := parseViewFilter(definition, tab.Filter)
		if err != nil || plan.references(unreadable) {
			continue
		}
		kept.Tabs = append(kept.Tabs, tab)
	}
	if kanban := views.Kanban; kanban != nil && !unreadable[kanban.Field] {
		board := *kanban
		board.CardFields = nil
		for _, id := range kanban.CardFields {
			if !unreadable[id] {
				board.CardFields = append(board.CardFields, id)
			}
		}
		if unreadable[board.TitleField] {
			board.TitleField = ""
		}
		kept.Kanban = &board
	}
	if cal := views.Calendar; cal != nil && !unreadable[cal.StartsAt] && !unreadable[cal.EndsAt] {
		c := *cal
		if unreadable[c.ResourceField] {
			c.ResourceField = ""
		}
		if unreadable[c.TitleField] {
			c.TitleField = ""
		}
		kept.Calendar = &c
	}
	if len(kept.Tabs) == 0 && kept.Kanban == nil && kept.Calendar == nil {
		return nil
	}
	return kept
}
