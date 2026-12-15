package openapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

// The TypeScript SDK and the OpenAPI document must mirror what the server
// actually sends: batch operations carry `fields` (never `record`), the batch
// response wraps {results, count} inside data, and attachment lists have no
// `total` field.
func TestBatchAndAttachmentSchemasMatchServer(t *testing.T) {
	raw, err := BuildDocument(nil, []contenttypes.Definition{{
		ID:          "leads",
		Label:       "Leads",
		Public:      true,
		AccessRules: &contenttypes.AccessRules{List: "public"},
		Fields:      []contenttypes.Field{{ID: "title", Kind: "text"}},
	}})
	if err != nil {
		t.Fatalf("BuildDocument: %v", err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode document: %v", err)
	}

	batchReq, _ := json.Marshal(doc.Components.Schemas["BatchRequest"])
	item := doc.Components.Schemas["BatchRequest"]["properties"].(map[string]any)["operations"].(map[string]any)["items"].(map[string]any)["properties"].(map[string]any)
	if _, has := item["record"]; has {
		t.Fatalf("BatchRequest still offers record: %s", batchReq)
	}
	if _, has := item["fields"]; !has {
		t.Fatalf("BatchRequest lacks fields: %s", batchReq)
	}

	batchResp, _ := json.Marshal(doc.Components.Schemas["BatchResponse"])
	if !strings.Contains(string(batchResp), `"results"`) || !strings.Contains(string(batchResp), `"count"`) {
		t.Fatalf("BatchResponse is not {data:{results,count}}: %s", batchResp)
	}

	attList, _ := json.Marshal(doc.Components.Schemas["AttachmentList"])
	if strings.Contains(string(attList), `"total"`) {
		t.Fatalf("AttachmentList advertises a total the server never sends: %s", attList)
	}
	if !strings.Contains(string(attList), `"metadata"`) {
		t.Fatalf("AttachmentList lacks metadata:null: %s", attList)
	}
}
