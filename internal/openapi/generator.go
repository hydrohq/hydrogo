package openapi

import (
	"encoding/json"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

// ToPascalCase converts snake_case or kebab-case identifiers to PascalCase.
func ToPascalCase(s string) string {
	parts := strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	for i, part := range parts {
		if len(part) > 0 {
			parts[i] = strings.ToUpper(part[:1]) + strings.ToLower(part[1:])
		}
	}
	res := strings.Join(parts, "")
	if len(res) > 0 && res[0] >= '0' && res[0] <= '9' {
		res = "Type" + res
	}
	return res
}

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
			properties[sub.ID] = FieldToSchema(sub)
			if sub.Required {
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

func errorResponses() map[string]any {
	return map[string]any{
		"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
		"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
		"403": map[string]any{"$ref": "#/components/responses/Forbidden"},
		"404": map[string]any{"$ref": "#/components/responses/NotFound"},
	}
}

func jsonContent(schema any) map[string]any {
	return map[string]any{"application/json": map[string]any{"schema": schema}}
}

func jsonRef(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

func queryParam(name, typ string, required bool) map[string]any {
	return map[string]any{"name": name, "in": "query", "required": required, "schema": map[string]any{"type": typ}}
}

func pathParam(name string) map[string]any {
	return map[string]any{"name": name, "in": "path", "required": true, "schema": map[string]any{"type": "string"}}
}

func headerParam(name string) map[string]any {
	return map[string]any{"name": name, "in": "header", "required": false, "schema": map[string]any{"type": "string"}}
}

func okResponse(description string, schema any) map[string]any {
	return map[string]any{"description": description, "content": jsonContent(schema)}
}

func ensureBaseResponses(components map[string]any) {
	responses, _ := components["responses"].(map[string]any)
	if responses == nil {
		responses = map[string]any{}
		components["responses"] = responses
	}
	errSchema := map[string]any{"$ref": "#/components/schemas/ErrorResponse"}
	for name, desc := range map[string]string{
		"InvalidRequest": "Invalid request.",
		"Unauthorized":   "Authentication is required.",
		"Forbidden":      "Insufficient permissions.",
		"NotFound":       "Resource not found.",
	} {
		if _, exists := responses[name]; !exists {
			responses[name] = map[string]any{"description": desc, "content": jsonContent(errSchema)}
		}
	}
}

// BuildDocument merges content type definitions into an OpenAPI 3.1 JSON document.
func BuildDocument(baseSpec []byte, definitions []contenttypes.Definition) ([]byte, error) {
	doc := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "HydroGo API",
			"version":     "1.0.0",
			"description": "HydroGo CMS API",
		},
		"servers": []any{
			map[string]any{"url": "/"},
		},
		"paths": map[string]any{},
		"components": map[string]any{
			"schemas":   map[string]any{},
			"responses": map[string]any{},
		},
	}

	if len(baseSpec) > 0 {
		var parsed map[string]any
		if err := json.Unmarshal(baseSpec, &parsed); err == nil {
			doc = parsed
		}
	}

	paths, _ := doc["paths"].(map[string]any)
	if paths == nil {
		paths = map[string]any{}
		doc["paths"] = paths
	}

	components, _ := doc["components"].(map[string]any)
	if components == nil {
		components = map[string]any{}
		doc["components"] = components
	}

	schemas, _ := components["schemas"].(map[string]any)
	if schemas == nil {
		schemas = map[string]any{}
		components["schemas"] = schemas
	}

	if _, exists := schemas["ErrorResponse"]; !exists {
		schemas["ErrorResponse"] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"code", "message", "request_id"},
			"properties": map[string]any{
				"code":       map[string]any{"type": "string"},
				"message":    map[string]any{"type": "string"},
				"fields":     map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}},
				"request_id": map[string]any{"type": "string"},
			},
		}
	}
	ensureBaseResponses(components)
	schemas["Attachment"] = map[string]any{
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
	schemas["AttachmentList"] = map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"data", "metadata"},
		"properties": map[string]any{
			"data":     map[string]any{"type": "array", "items": jsonRef("Attachment")},
			"metadata": map[string]any{"type": []any{"object", "null"}},
		},
	}
	schemas["BatchRequest"] = map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"operations"},
		"properties": map[string]any{
			"operations": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"op", "type"},
					"properties": map[string]any{
						"op":      map[string]any{"type": "string", "enum": []any{"create", "update", "delete"}},
						"type":    map[string]any{"type": "string"},
						"id":      map[string]any{"type": "string"},
						"version": map[string]any{"type": "integer"},
						"fields":  map[string]any{"type": "object", "additionalProperties": true},
					},
				},
			},
		},
	}
	schemas["BatchResponse"] = map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"data"},
		"properties": map[string]any{
			"data": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"results", "count"},
				"properties": map[string]any{
					"results": map[string]any{"type": "array", "items": map[string]any{"type": "object", "additionalProperties": true}},
					"count":   map[string]any{"type": "integer"},
				},
			},
		},
	}

	// Public / access-ruled content types only.
	var publicDefs []contenttypes.Definition
	for _, def := range definitions {
		if def.Public || def.AccessRules != nil {
			publicDefs = append(publicDefs, def)
		}
	}

	for _, def := range publicDefs {
		pascal := ToPascalCase(def.ID)
		recordName := pascal + "Record"
		createName := pascal + "Input"
		listName := pascal + "List"
		aggListName := pascal + "AggregateList"

		states := stateNames(def)
		if len(states) == 0 && def.Drafts {
			states = []string{"draft", "published"}
		}

		// 1. Read record schema
		properties := map[string]any{
			"id":         map[string]any{"type": "string"},
			"version":    map[string]any{"type": "integer"},
			"locale":     map[string]any{"type": "string"},
			"created_at": map[string]any{"type": "string", "format": "date-time"},
			"updated_at": map[string]any{"type": "string", "format": "date-time"},
		}
		requiredFields := []string{"id"}
		createProperties := map[string]any{}
		createRequired := []string{}

		if def.Drafts {
			properties["status"] = schemaEnum(states)
		}
		if def.States != nil && def.States.Field != "" && len(states) > 0 {
			if _, declared := properties[def.States.Field]; !declared {
				properties[def.States.Field] = schemaEnum(states)
			}
		}

		for _, field := range def.Fields {
			fieldSchema := FieldToSchema(field)
			if def.States != nil && field.ID == def.States.Field && len(states) > 0 {
				fieldSchema = schemaEnum(states)
			}
			properties[field.ID] = fieldSchema
			if field.Required {
				requiredFields = append(requiredFields, field.ID)
			}
			if field.ReadOnly || field.Computed != "" || field.Rollup != nil || field.Sequence != nil {
				continue
			}
			createProperties[field.ID] = fieldSchema
			if field.Required {
				createRequired = append(createRequired, field.ID)
			}
		}

		schemas[createName] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"properties":           createProperties,
		}
		if len(createRequired) > 0 {
			schemas[createName].(map[string]any)["required"] = createRequired
		}
		schemas[recordName] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             requiredFields,
			"properties":           properties,
		}

		// 2. List schemas
		metadata := map[string]any{
			"type":     "object",
			"required": []string{"limit", "has_more"},
			"properties": map[string]any{
				"limit":       map[string]any{"type": "integer"},
				"offset":      map[string]any{"type": "integer"},
				"total":       map[string]any{"type": "integer"},
				"has_more":    map[string]any{"type": "boolean"},
				"next_cursor": map[string]any{"type": "string"},
				"locale":      map[string]any{"type": "string"},
			},
		}
		schemas[listName] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"data", "metadata"},
			"properties": map[string]any{
				"data":     map[string]any{"type": "array", "items": jsonRef(recordName)},
				"metadata": metadata,
			},
		}
		schemas[aggListName] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"data", "metadata"},
			"properties": map[string]any{
				"data": map[string]any{
					"type":                 "object",
					"additionalProperties": false,
					"required":             []string{"items", "aggregates"},
					"properties": map[string]any{
						"items":      map[string]any{"type": "array", "items": jsonRef(recordName)},
						"aggregates": map[string]any{"type": "object", "additionalProperties": true},
					},
				},
				"metadata": metadata,
			},
		}

		// 3. Register paths
		collectionPath := "/api/v1/content/" + def.ID
		recordPath := collectionPath + "/{id}"

		listParams := []any{
			queryParam("locale", "string", false),
			queryParam("limit", "integer", false),
			queryParam("offset", "integer", false),
			queryParam("after", "string", false),
			queryParam("sort", "string", false),
			queryParam("search", "string", false),
			queryParam("expand", "string", false),
			queryParam("filter[field]", "string", false),
			queryParam("aggregate", "string", false),
			queryParam("metrics", "string", false),
			queryParam("group_by", "string", false),
			queryParam("date_trunc", "string", false),
		}
		if def.Drafts && def.OwnerField != "" {
			listParams = append(listParams, queryParam("mine", "boolean", false))
		}
		listResponses := map[string]any{
			"200": map[string]any{
				"description": "List of " + def.Label,
				"content": jsonContent(map[string]any{
					"oneOf": []any{jsonRef(listName), jsonRef(aggListName)},
				}),
			},
		}
		for k, v := range errorResponses() {
			listResponses[k] = v
		}
		paths[collectionPath] = map[string]any{
			"get": map[string]any{
				"operationId": "list" + pascal,
				"summary":     "List " + def.Label,
				"parameters":  listParams,
				"responses":   listResponses,
			},
			"post": map[string]any{
				"operationId": "create" + pascal,
				"summary":     "Create " + def.Label,
				"parameters":  []any{headerParam("Idempotency-Key")},
				"requestBody": map[string]any{
					"required": true,
					"content":  jsonContent(jsonRef(createName)),
				},
				"responses": map[string]any{
					"201": okResponse("Created "+def.Label, map[string]any{
						"type": "object", "required": []string{"data"},
						"properties": map[string]any{"data": jsonRef(recordName)},
					}),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
					"401": map[string]any{"$ref": "#/components/responses/Unauthorized"},
					"403": map[string]any{"$ref": "#/components/responses/Forbidden"},
				},
			},
		}

		updateResponses := map[string]any{
			"200": okResponse("Updated "+def.Label, map[string]any{
				"type": "object", "required": []string{"data"},
				"properties": map[string]any{"data": jsonRef(recordName)},
			}),
		}
		for k, v := range errorResponses() {
			updateResponses[k] = v
		}
		paths[recordPath] = map[string]any{
			"get": map[string]any{
				"operationId": "get" + pascal,
				"summary":     "Get " + def.Label + " by ID",
				"parameters": []any{
					pathParam("id"),
					queryParam("locale", "string", false),
					queryParam("expand", "string", false),
				},
				"responses": map[string]any{
					"200": okResponse(def.Label, map[string]any{
						"type": "object", "required": []string{"data"},
						"properties": map[string]any{"data": jsonRef(recordName)},
					}),
					"404": map[string]any{"$ref": "#/components/responses/NotFound"},
				},
			},
			"put": map[string]any{
				"operationId": "update" + pascal,
				"summary":     "Update " + def.Label,
				"parameters": []any{
					pathParam("id"),
					headerParam("Idempotency-Key"),
				},
				"requestBody": map[string]any{
					"required": true,
					"content":  jsonContent(jsonRef(createName)),
				},
				"responses": updateResponses,
			},
			"delete": map[string]any{
				"operationId": "delete" + pascal,
				"summary":     "Delete " + def.Label,
				"parameters": []any{
					pathParam("id"),
					headerParam("Idempotency-Key"),
				},
				"responses": map[string]any{
					"204": map[string]any{"description": "Deleted " + def.Label},
					"404": map[string]any{"$ref": "#/components/responses/NotFound"},
				},
			},
		}

		// Batch and attachment endpoints
		paths[collectionPath+"/batch"] = map[string]any{
			"post": map[string]any{
				"operationId": "batch" + pascal,
				"summary":     "Batch mutate " + def.Label,
				"parameters":  []any{headerParam("Idempotency-Key")},
				"requestBody": map[string]any{"required": true, "content": jsonContent(jsonRef("BatchRequest"))},
				"responses": map[string]any{
					"200": okResponse("Batch result", jsonRef("BatchResponse")),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				},
			},
		}
		attachmentsPath := recordPath + "/attachments"
		attachmentPath := attachmentsPath + "/{att_id}"
		paths[attachmentsPath] = map[string]any{
			"get": map[string]any{
				"operationId": "list" + pascal + "Attachments",
				"summary":     "List attachments for " + def.Label,
				"parameters":  []any{pathParam("id")},
				"responses": map[string]any{
					"200": okResponse("Attachments", jsonRef("AttachmentList")),
					"404": map[string]any{"$ref": "#/components/responses/NotFound"},
				},
			},
			"post": map[string]any{
				"operationId": "upload" + pascal + "Attachment",
				"summary":     "Upload an attachment for " + def.Label,
				"parameters":  []any{pathParam("id")},
				"responses": map[string]any{
					"201": okResponse("Attachment uploaded", map[string]any{
						"type": "object", "required": []string{"data"},
						"properties": map[string]any{"data": jsonRef("Attachment")},
					}),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				},
			},
		}
		paths[attachmentPath] = map[string]any{
			"get": map[string]any{
				"operationId": "download" + pascal + "Attachment",
				"summary":     "Download an attachment for " + def.Label,
				"parameters":  []any{pathParam("id"), pathParam("att_id")},
				"responses": map[string]any{
					"200": map[string]any{"description": "Attachment bytes", "content": map[string]any{"application/octet-stream": map[string]any{"schema": map[string]any{"type": "string", "format": "binary"}}}},
					"404": map[string]any{"$ref": "#/components/responses/NotFound"},
				},
			},
			"delete": map[string]any{
				"operationId": "delete" + pascal + "Attachment",
				"summary":     "Delete an attachment for " + def.Label,
				"parameters":  []any{pathParam("id"), pathParam("att_id")},
				"responses": map[string]any{
					"204": map[string]any{"description": "Attachment deleted"},
					"404": map[string]any{"$ref": "#/components/responses/NotFound"},
				},
			},
		}

		if def.Realtime {
			paths[collectionPath+"/subscribe"] = map[string]any{
				"get": map[string]any{
					"operationId": "subscribe" + pascal,
					"summary":     "Subscribe to " + def.Label + " realtime events",
					"parameters": []any{
						queryParam("last_event_id", "string", false),
					},
					"responses": map[string]any{
						"200": map[string]any{
							"description": "Server-Sent Events stream for " + def.Label,
							"content": map[string]any{
								"text/event-stream": map[string]any{
									"schema": map[string]any{"type": "string"},
								},
							},
						},
					},
				},
			}
		}
	}

	// Generic batch endpoint
	if _, exists := paths["/api/v1/content/batch"]; !exists {
		paths["/api/v1/content/batch"] = map[string]any{
			"post": map[string]any{
				"operationId": "batchContent",
				"summary":     "Batch mutate records across content types",
				"parameters":  []any{headerParam("Idempotency-Key")},
				"requestBody": map[string]any{"required": true, "content": jsonContent(jsonRef("BatchRequest"))},
				"responses": map[string]any{
					"200": okResponse("Batch result", jsonRef("BatchResponse")),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				},
			},
		}
	}

	if len(publicDefs) > 0 {
		if _, exists := paths["/api/v1/search"]; !exists {
			schemas["SearchHit"] = map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"collection_id", "record_id", "status", "score", "title", "updated_at"},
				"properties": map[string]any{
					"collection_id": map[string]any{"type": "string"},
					"record_id":     map[string]any{"type": "string"},
					"locale":        map[string]any{"type": "string"},
					"status":        map[string]any{"type": "string"},
					"score":         map[string]any{"type": "number"},
					"title":         map[string]any{"type": "string"},
					"snippet":       map[string]any{"type": "string"},
					"updated_at":    map[string]any{"type": "string", "format": "date-time"},
				},
			}
			schemas["SearchResponse"] = map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"data", "metadata"},
				"properties": map[string]any{
					"data": map[string]any{
						"type":  "array",
						"items": jsonRef("SearchHit"),
					},
					"metadata": map[string]any{
						"type":     "object",
						"required": []string{"total", "limit", "offset"},
						"properties": map[string]any{
							"total":  map[string]any{"type": "integer"},
							"limit":  map[string]any{"type": "integer"},
							"offset": map[string]any{"type": "integer"},
						},
					},
				},
			}
			paths["/api/v1/search"] = map[string]any{
				"get": map[string]any{
					"operationId": "searchContent",
					"summary":     "Search across content collections",
					"parameters": []any{
						queryParam("q", "string", true),
						queryParam("collections", "string", false),
						queryParam("locale", "string", false),
						queryParam("limit", "integer", false),
						queryParam("offset", "integer", false),
						queryParam("include_drafts", "boolean", false),
					},
					"responses": map[string]any{
						"200": okResponse("Search results", jsonRef("SearchResponse")),
					},
				},
			}
		}
	}

	// Search autocomplete and realtime endpoints are always present.
	if _, exists := paths["/api/v1/search/autocomplete"]; !exists {
		schemas["AutocompleteSuggestion"] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"title", "kind", "locale", "slug"},
			"properties": map[string]any{
				"title":  map[string]any{"type": "string"},
				"kind":   map[string]any{"type": "string"},
				"locale": map[string]any{"type": "string"},
				"slug":   map[string]any{"type": "string"},
			},
		}
		schemas["AutocompleteResponse"] = map[string]any{
			"type":                 "object",
			"additionalProperties": false,
			"required":             []string{"items"},
			"properties": map[string]any{
				"items": map[string]any{"type": "array", "items": jsonRef("AutocompleteSuggestion")},
			},
		}
		paths["/api/v1/search/autocomplete"] = map[string]any{
			"get": map[string]any{
				"operationId": "searchAutocomplete",
				"summary":     "Autocomplete pages and news",
				"parameters": []any{
					queryParam("q", "string", true),
					queryParam("locale", "string", false),
				},
				"responses": map[string]any{
					"200": okResponse("Suggestions", jsonRef("AutocompleteResponse")),
					"400": map[string]any{"$ref": "#/components/responses/InvalidRequest"},
				},
			},
		}
	}
	schemas["RealtimeEvent"] = map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"id", "topic", "time"},
		"properties": map[string]any{
			"id":    map[string]any{"type": "string"},
			"topic": map[string]any{"type": "string"},
			"time":  map[string]any{"type": "string", "format": "date-time"},
			"data":  map[string]any{"additionalProperties": true},
		},
	}
	realtimeParams := []any{
		queryParam("channels", "string", true),
		queryParam("last_event_id", "string", false),
	}
	paths["/api/v1/realtime/events"] = map[string]any{
		"get": map[string]any{
			"operationId": "subscribeRealtimeEvents",
			"summary":     "Realtime Server-Sent Events stream",
			"parameters":  realtimeParams,
			"responses": map[string]any{
				"200": map[string]any{
					"description": "Server-Sent Events stream",
					"content":     map[string]any{"text/event-stream": map[string]any{"schema": map[string]any{"type": "string"}}},
				},
			},
		},
	}
	paths["/api/v1/realtime/ws"] = map[string]any{
		"get": map[string]any{
			"operationId": "subscribeRealtimeWebSocket",
			"summary":     "Realtime WebSocket upgrade",
			"parameters":  realtimeParams,
			"responses": map[string]any{
				"101": map[string]any{"description": "WebSocket upgrade"},
				"200": map[string]any{"description": "Realtime status"},
			},
		},
	}

	addMobileAndPushPaths(paths, schemas)
	addAdminV015Paths(paths, schemas)

	return json.MarshalIndent(doc, "", "  ")
}
