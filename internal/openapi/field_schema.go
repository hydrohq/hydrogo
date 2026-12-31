package openapi

import (
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

// FieldToSchema converts a contenttypes.Field into OpenAPI JSON schema definition.
// Only relation fields with many: true are arrays; list: true merely marks an
// admin list column for scalar fields.
func FieldToSchema(f contenttypes.Field) map[string]any {
	itemSchema := fieldValueSchema(f)
	if f.Many && f.Kind == "relation" {
		return map[string]any{
			"type":  "array",
			"items": itemSchema,
		}
	}
	return itemSchema
}

func fieldValueSchema(f contenttypes.Field) map[string]any {
	switch f.Kind {
	case "number":
		schema := map[string]any{"type": "number"}
		if f.Format == "rating" {
			if f.Min == nil {
				schema["minimum"] = 0
			}
			if f.Max == nil {
				schema["maximum"] = 5
			}
		}
		if f.Min != nil {
			schema["minimum"] = *f.Min
		}
		if f.Max != nil {
			schema["maximum"] = *f.Max
		}
		return schema
	case "boolean":
		return map[string]any{"type": "boolean"}
	case "date":
		return map[string]any{"type": "string", "format": "date"}
	case "datetime":
		return map[string]any{"type": "string", "format": "date-time"}
	case "select":
		if len(f.Options) > 0 {
			enums := make([]any, len(f.Options))
			for i, opt := range f.Options {
				enums[i] = opt
			}
			return map[string]any{"type": "string", "enum": enums}
		}
		return map[string]any{"type": "string"}
	case "relation":
		return map[string]any{"type": "string"}
	case "media":
		return map[string]any{"type": "string"}
	case "lines":
		properties := map[string]any{}
		required := []string{}
		for _, sub := range f.Fields {
			subSchema := FieldToSchema(sub)
			if sub.ID == f.TotalField || sub.ID == f.NetTotalField || sub.ID == f.TaxTotalField {
				subSchema["readOnly"] = true
			}
			properties[sub.ID] = subSchema
			if sub.Required && sub.ID != f.TotalField && sub.ID != f.NetTotalField && sub.ID != f.TaxTotalField {
				required = append(required, sub.ID)
			}
		}
		row := map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties":           properties,
		}
		if len(required) > 0 {
			row["required"] = required
		}
		return map[string]any{
			"type":  "array",
			"items": row,
		}
	case "attachment":
		return map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"id", "content_type", "record_id", "field_id", "filename", "mime_type", "size_bytes", "visibility", "created_at"},
			"properties": map[string]any{
				"id":           map[string]any{"type": "string"},
				"tenant_id":    map[string]any{"type": "string"},
				"content_type": map[string]any{"type": "string"},
				"record_id":    map[string]any{"type": "string"},
				"field_id":     map[string]any{"type": "string"},
				"filename":     map[string]any{"type": "string"},
				"mime_type":    map[string]any{"type": "string"},
				"size_bytes":   map[string]any{"type": "integer"},
				"visibility":   map[string]any{"type": "string", "enum": []any{"private"}},
				"created_by":   map[string]any{"type": "string"},
				"created_at":   map[string]any{"type": "string", "format": "date-time"},
			},
		}
	default: // text, textarea, richtext, etc.
		if f.Format == "email" {
			return map[string]any{"type": "string", "format": "email"}
		}
		if f.Format == "url" {
			return map[string]any{"type": "string", "format": "uri"}
		}
		return map[string]any{"type": "string"}
	}
}

func stateNames(def contenttypes.Definition) []string {
	if def.States == nil {
		return nil
	}
	seen := map[string]bool{}
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
		}
	}
	add(def.States.Initial)
	for _, t := range def.States.Transitions {
		add(t.From)
		add(t.To)
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

func schemaEnum(values []string) map[string]any {
	enums := make([]any, len(values))
	for i, v := range values {
		enums[i] = v
	}
	return map[string]any{"type": "string", "enum": enums}
}
