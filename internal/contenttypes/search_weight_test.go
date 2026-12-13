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

func TestDefinitionValidate_SearchSynonyms(t *testing.T) {
	base := Definition{
		ID:     "catalog",
		Label:  "Catalog",
		Public: true,
		Fields: []Field{{ID: "title", Label: "Title", Kind: "text", Searchable: true}},
		SearchSynonyms: []SearchSynonym{
			{Synonyms: []string{"laptop", "notebook"}},
			{Locale: "tr", Term: "cep", Synonyms: []string{"telefon"}},
		},
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("expected valid search_synonyms, got %v", err)
	}

	singleItem := base
	singleItem.SearchSynonyms = []SearchSynonym{{Synonyms: []string{"laptop"}}}
	if err := singleItem.Validate(); err == nil {
		t.Fatal("expected single-term synonym group to fail")
	}

	emptyOneWay := base
	emptyOneWay.SearchSynonyms = []SearchSynonym{{Term: "typo"}}
	if err := emptyOneWay.Validate(); err == nil {
		t.Fatal("expected one-way synonym without targets to fail")
	}
}
