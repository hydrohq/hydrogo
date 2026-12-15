package openapi

import (
	"encoding/json"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

func TestOpenAPIGenerator(t *testing.T) {
	definitions := []contenttypes.Definition{
		{
			ID:         "product",
			Label:      "Products",
			Public:     true,
			Drafts:     true,
			OwnerField: "owner_email",
			States: &collections.StateMachine{
				Field:   "workflow_state",
				Initial: "draft",
				Transitions: []collections.Transition{
					{From: "draft", To: "review"},
					{From: "review", To: "published"},
				},
			},
			Fields: []contenttypes.Field{
				{ID: "workflow_state", Kind: "select", Options: []string{"draft", "review", "published"}},
				{ID: "title", Kind: "text", Required: true},
				{ID: "price", Kind: "number", Required: true},
				{ID: "in_stock", Kind: "boolean"},
				{ID: "status", Kind: "select", Options: []string{"available", "backorder", "discontinued"}},
				{ID: "categories", Kind: "relation", To: "category", Many: true},
				{ID: "tags", Kind: "text", List: true},
				{ID: "line_items", Kind: "lines", Fields: []contenttypes.Field{
					{ID: "sku", Kind: "text", Required: true},
					{ID: "qty", Kind: "number"},
				}},
				{ID: "consent_pdf", Kind: "attachment", Visibility: "private"},
			},
		},
		{
			ID:          "secret_note",
			Label:       "Secret Notes",
			AccessRules: &contenttypes.AccessRules{List: "admin"},
			Fields:      []contenttypes.Field{{ID: "title", Kind: "text"}},
		},
		{
			ID:     "private_internal",
			Label:  "Private Internal",
			Fields: []contenttypes.Field{{ID: "title", Kind: "text"}},
		},
	}

	docBytes, err := BuildDocument(nil, definitions)
	if err != nil {
		t.Fatalf("BuildDocument failed: %v", err)
	}

	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Parameters  []struct {
				Name string `json:"name"`
				In   string `json:"in"`
			} `json:"parameters"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]struct {
				Type       string                    `json:"type"`
				Required   []string                  `json:"required"`
				Properties map[string]map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}

	if err := json.Unmarshal(docBytes, &doc); err != nil {
		t.Fatalf("Unmarshal generated OpenAPI doc failed: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %s", doc.OpenAPI)
	}

	schema, ok := doc.Components.Schemas["ProductRecord"]
	if !ok {
		t.Fatalf("expected ProductRecord schema in components")
	}
	if schema.Properties["tags"]["type"] != "string" {
		t.Fatalf("list: true scalar field must be a string, got: %+v", schema.Properties["tags"])
	}
	if schema.Properties["categories"]["type"] != "array" {
		t.Fatalf("many relation must be an array, got: %+v", schema.Properties["categories"])
	}
	if schema.Properties["line_items"]["type"] != "array" {
		t.Fatalf("lines field must be an array, got: %+v", schema.Properties["line_items"])
	}
	if schema.Properties["consent_pdf"]["type"] != "object" {
		t.Fatalf("attachment field must be an object, got: %+v", schema.Properties["consent_pdf"])
	}
	statusEnum, _ := schema.Properties["status"]["enum"].([]any)
	if len(statusEnum) == 0 {
		t.Fatalf("expected select enum, got: %+v", schema.Properties["status"])
	}
	// Drafts publication status enum and state field enum come from def.States.
	draftsEnum, _ := schema.Properties["status"]["enum"].([]any)
	if len(draftsEnum) != 3 {
		t.Fatalf("expected status enum of 3 states, got: %+v", schema.Properties["status"])
	}
	workflowEnum, _ := schema.Properties["workflow_state"]["enum"].([]any)
	if len(workflowEnum) != 3 {
		t.Fatalf("expected workflow_state enum of 3 states, got: %+v", schema.Properties["workflow_state"])
	}

	input, ok := doc.Components.Schemas["ProductInput"]
	if !ok {
		t.Fatalf("expected ProductInput create schema")
	}
	if _, hasID := input.Properties["id"]; hasID {
		t.Fatal("create schema must not require server-generated id")
	}
	for _, required := range input.Required {
		if required == "id" || required == "version" {
			t.Fatalf("create schema required server field %q", required)
		}
	}

	for _, p := range []string{
		"/api/v1/content/product",
		"/api/v1/content/product/{id}",
		"/api/v1/content/product/batch",
		"/api/v1/content/product/{id}/attachments",
		"/api/v1/content/secret_note",
		"/api/v1/content/batch",
		"/api/v1/search/autocomplete",
		"/api/v1/realtime/events",
		"/api/v1/realtime/ws",
		"/api/v1/auth/mobile/login",
		"/api/v1/auth/mobile/refresh",
		"/api/v1/auth/mobile/logout",
		"/api/v1/mobile/auth/login",
		"/api/v1/push/devices",
		"/api/v1/push/devices/{id}",
		"/api/v1/admin/approvals",
		"/api/v1/admin/dashboards",
		"/api/v1/admin/ledger/accounts",
		"/api/v1/admin/commerce/orders",
		"/api/v1/admin/site/forms",
	} {
		if _, exists := doc.Paths[p]; !exists {
			t.Errorf("missing path %s", p)
		}
	}
	if _, exists := doc.Paths["/api/v1/content/private_internal"]; exists {
		t.Error("non-public collection without access rules must not be documented")
	}

	var names []string
	for _, param := range doc.Paths["/api/v1/content/product"]["get"].Parameters {
		names = append(names, param.Name)
	}
	wantParams := map[string]bool{"filter[field]": false, "mine": false, "aggregate": false, "group_by": false, "offset": false}
	for _, name := range names {
		if _, ok := wantParams[name]; ok {
			wantParams[name] = true
		}
	}
	for name, found := range wantParams {
		if !found {
			t.Errorf("list operation missing parameter %s", name)
		}
	}
	aggSchema, ok := doc.Components.Schemas["ProductAggregateList"]
	if !ok {
		t.Fatal("missing ProductAggregateList schema")
	}
	dataProps, _ := aggSchema.Properties["data"]["properties"].(map[string]any)
	if dataProps["items"] == nil || dataProps["aggregates"] == nil {
		t.Fatalf("aggregate response must expose items and aggregates: %+v", aggSchema)
	}
}
