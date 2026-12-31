package main

import (
	"testing"
)

func TestDiffOpenAPISpecsBreakingAndCompatibleMax(t *testing.T) {
	if _, err := DiffOpenAPISpecs([]byte("{bad"), []byte("{}")); err == nil {
		t.Fatal("expected baseline parse error")
	}
	if _, err := DiffOpenAPISpecs([]byte("{}"), []byte("{bad")); err == nil {
		t.Fatal("expected current parse error")
	}

	base := []byte(`{
		"openapi": "3.1.0",
		"paths": {
			"/items": {
				"get": {
					"operationId": "listItems",
					"parameters": [{"name": "limit", "in": "query", "required": false}],
					"responses": {"200": {"description": "ok"}, "401": {"description": "unauth"}}
				},
				"delete": {
					"operationId": "deleteItems",
					"responses": {"204": {"description": "deleted"}}
				}
			},
			"/removed": {
				"get": {"operationId": "removed", "responses": {"200": {"description": "ok"}}}
			}
		}
	}`)
	curr := []byte(`{
		"openapi": "3.1.0",
		"paths": {
			"/items": {
				"get": {
					"operationId": "listItems",
					"parameters": [
						{"name": "limit", "in": "query", "required": true},
						{"name": "tenant", "in": "header", "required": true}
					],
					"responses": {"200": {"description": "ok"}}
				}
			}
		}
	}`)

	breaking, err := DiffOpenAPISpecs(base, curr)
	if err != nil {
		t.Fatalf("DiffOpenAPISpecs: %v", err)
	}
	if len(breaking) < 4 {
		t.Fatalf("expected >=4 breaking changes, got %v", breaking)
	}

	// Compatible diff returns empty slice.
	compat, err := DiffOpenAPISpecs(base, base)
	if err != nil || len(compat) != 0 {
		t.Fatalf("expected 0 breaking changes on identical spec, got %v err=%v", compat, err)
	}
}
