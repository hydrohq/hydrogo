package main

import (
	"testing"
)

func TestSBOMBuildDocumentAndModuleGraphMax(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	doc := buildDocument([]module{
		{Path: "github.com/hydrohq/hydrogo", Main: true},
		{Path: "golang.org/x/sys", Version: "v0.30.0"},
	})
	if doc.SPDXVersion != "SPDX-2.3" || len(doc.Packages) != 2 || len(doc.Relationships) != 2 {
		t.Fatalf("unexpected doc: %+v", doc)
	}
	if len(doc.Packages[1].ExternalRefs) != 1 {
		t.Fatalf("expected purl external ref, got %+v", doc.Packages[1])
	}
	if doc.CreationInfo.Created != "2023-11-14T22:13:20Z" {
		t.Fatalf("unexpected SOURCE_DATE_EPOCH timestamp: %q", doc.CreationInfo.Created)
	}

	mods, err := moduleGraph()
	if err != nil {
		t.Fatalf("moduleGraph: %v", err)
	}
	if len(mods) == 0 {
		t.Fatal("expected non-empty module graph")
	}
}
