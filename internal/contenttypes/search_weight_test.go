package contenttypes

import "testing"

func TestDefinitionValidate_SearchWeight(t *testing.T) {
	valid := Definition{
		ID:     "articles",
		Label:  "Articles",
		Public: true,
		Fields: []Field{
			{ID: "title", Label: "Title", Kind: "text", Searchable: true, SearchWeight: 10},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid search_weight to pass, got %v", err)
	}

	outOfRange := valid
	outOfRange.Fields = []Field{{ID: "title", Label: "Title", Kind: "text", Searchable: true, SearchWeight: 11}}
	if err := outOfRange.Validate(); err == nil {
		t.Fatal("expected search_weight > 10 to fail validation")
	}

	withoutSearchable := valid
	withoutSearchable.Fields = []Field{{ID: "title", Label: "Title", Kind: "text", Searchable: false, SearchWeight: 3}}
	if err := withoutSearchable.Validate(); err == nil {
		t.Fatal("expected search_weight without searchable: true to fail validation")
	}
}
