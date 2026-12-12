package sdkdist_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/openapi"
	"github.com/hydrohq/hydrogo/internal/sdkdist"
)

var updateGolden = flag.Bool("update", false, "update golden files in testdata/")

func TestTypeScriptClientGolden(t *testing.T) {
	defs := []contenttypes.Definition{
		{
			ID:       "product",
			Label:    "Products",
			Public:   true,
			Drafts:   true,
			Realtime: true,
			Fields: []contenttypes.Field{
				{ID: "title", Kind: "text", Required: true, Searchable: true},
				{ID: "price", Kind: "number", Required: true, Filterable: true},
				{ID: "in_stock", Kind: "boolean"},
				{ID: "availability", Kind: "select", Options: []string{"in_stock", "backorder"}},
				{ID: "category", Kind: "relation", To: "category"},
				{ID: "tags", Kind: "text", List: true},
			},
		},
	}

	spec, err := openapi.BuildDocument(nil, defs)
	if err != nil {
		t.Fatalf("BuildDocument: %v", err)
	}

	out := t.TempDir()
	if _, err := sdkdist.GenerateOpenAPISDKFromBytes(spec, out, sdkdist.SDKTypeScript); err != nil {
		t.Fatalf("GenerateOpenAPISDKFromBytes: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(out, "typescript", "client.ts"))
	if err != nil {
		t.Fatalf("read generated client.ts: %v", err)
	}

	goldenPath := filepath.Join("testdata", "client.ts.golden")
	if *updateGolden {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("read golden file %s: %v", goldenPath, err)
	}

	if !bytes.Equal(got, want) {
		t.Fatalf("generated TypeScript client does not match %s (run `go test ./internal/sdkdist -run TestTypeScriptClientGolden -update` to refresh)", goldenPath)
	}

	text := string(got)
	if regexp.MustCompile(`\bany\b`).MatchString(text) {
		t.Fatal("generated TypeScript client must not contain `any`")
	}
	for _, needle := range []string{
		"export class HydroAPIError extends Error",
		"readonly request_id: string;",
		"readonly fields: Record<string, string>;",
		"idempotencyKey?: string;",
		`headers.set("Idempotency-Key", idempotencyKey);`,
		`readonly content: { [K in keyof HydroCollections]: HydroCollectionClient<HydroCollections[K]> };`,
		`"product": ProductRecord;`,
		"search(query: HydroSearchQuery, options?: HydroRequestOptions): Promise<HydroSearchResponse>",
		"readonly realtime: {",
		"subscribeProduct(",
		"searchContent(",
		"export function createHydroClient(",
	} {
		if !strings.Contains(text, needle) {
			t.Errorf("generated TypeScript client missing %q", needle)
		}
	}
}

func TestSSEOperationsGenerateSubscriptionsNotBufferedRequests(t *testing.T) {
	defs := []contenttypes.Definition{{
		ID:       "product",
		Label:    "Products",
		Public:   true,
		Realtime: true,
		Fields:   []contenttypes.Field{{ID: "title", Kind: "text"}},
	}}
	spec, err := openapi.BuildDocument(nil, defs)
	if err != nil {
		t.Fatalf("BuildDocument: %v", err)
	}
	out := t.TempDir()
	if _, err := sdkdist.GenerateOpenAPISDKFromBytes(spec, out, sdkdist.SDKTypeScript); err != nil {
		t.Fatalf("GenerateOpenAPISDKFromBytes: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(out, "typescript", "client.ts"))
	if err != nil {
		t.Fatal(err)
	}
	client := string(got)
	if !strings.Contains(client, "subscribeProduct(onEvent: (event: HydroContentEvent) => void") {
		t.Fatalf("expected a typed SSE subscription for subscribeProduct")
	}
	start := strings.Index(client, "subscribeProduct(")
	end := strings.Index(client[start:], "\n  }")
	if start < 0 || end < 0 {
		t.Fatalf("subscribeProduct method not found")
	}
	method := client[start : start+end]
	if strings.Contains(method, "transport.request") || strings.Contains(method, "Promise<") {
		t.Fatalf("SSE operation must not be generated as a buffered request(): %s", method)
	}
	if !strings.Contains(client, "subscribeSSE<HydroContentEvent>(this.transport, this.baseUrl, this.token, path, onEvent, options)") {
		t.Fatalf("expected SSE subscription to use the stream helper")
	}
}
