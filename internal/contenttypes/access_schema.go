package contenttypes

import "github.com/hydrohq/hydrogo/internal/adminstudio"

// HideUnreadableFields drops from the admin schema the fields that name a
// read permission the caller lacks (can reports whether they hold it), so forms
// and lists do not show a label for a value the API never sends. Fields with a
// write permission the caller lacks are marked read_only. Fail-closed when can
// is nil. Collections that do not come from definitions pass through (respecting
// any permissions declared directly on their fields); the slice is changed in place.
func HideUnreadableFields(collections []adminstudio.Collection, definitions []Definition, can func(permission string) bool) []adminstudio.Collection {
	type fieldPerms struct {
		read  []string
		write string
	}
	restricted := map[string]map[string]fieldPerms{}
	for _, definition := range definitions {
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
	}
	return collections
}
