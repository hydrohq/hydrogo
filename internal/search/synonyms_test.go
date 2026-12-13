package search

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
)

func TestValidateSynonymRules(t *testing.T) {
	valid := []SynonymRule{
		{Synonyms: []string{"couch", "sofa", "settee"}},
		{Locale: "tr", Term: "cep", Synonyms: []string{"telefon", "akilli telefon"}},
	}
	if err := ValidateSynonymRules(valid); err != nil {
		t.Fatalf("expected valid rules, got %v", err)
	}

	invalidCases := [][]SynonymRule{
		{{Synonyms: []string{"onlyone"}}},
		{{Term: "typo", Synonyms: []string{}}},
		{{Locale: "invalid_locale_toolong_1234567890", Term: "a", Synonyms: []string{"b"}}},
		{{Term: "bad\nterm", Synonyms: []string{"good"}}},
		{{Term: "alias", Synonyms: []string{""}}},
	}
	for i, tc := range invalidCases {
		if err := ValidateSynonymRules(tc); err == nil {
			t.Fatalf("case %d: expected validation error", i)
		}
	}
}

func TestSynonymQueryBuildersAcrossDialects(t *testing.T) {
	rules := []SynonymRule{
		{Synonyms: []string{"couch", "sofa", "settee"}},
		{Locale: "tr", Term: "koltuk", Synonyms: []string{"kanepe", "oturma grubu"}},
		{Locale: "en", Term: "cell", Synonyms: []string{"mobile phone"}},
	}

	// Global rule matches without locale, while locale rules stay scoped.
	globalDict := CompileSynonymDictionary(rules, "")
	if q := sqliteFTSQueryWithSynonyms("sofa blue", globalDict); q != `("sofa"* OR "couch"* OR "settee"*) AND "blue"*` {
		t.Fatalf("unexpected sqlite global query: %s", q)
	}
	if q, ok := postgresTSQueryWithSynonyms("sofa blue", globalDict); !ok || q != `(sofa:* | couch:* | settee:*) & blue:*` {
		t.Fatalf("unexpected postgres global query (%v): %s", ok, q)
	}
	if q, ok := mysqlFTSQueryWithSynonyms("sofa blue", globalDict); !ok || q != `+(sofa* couch* settee*) +blue*` {
		t.Fatalf("unexpected mysql global query (%v): %s", ok, q)
	}

	// Locale "tr" activates "koltuk" one-way alias + multi-word phrase, excludes "en" rule.
	trDict := CompileSynonymDictionary(rules, "tr")
	if q := sqliteFTSQueryWithSynonyms("koltuk", trDict); q != `("koltuk"* OR "kanepe"* OR ("oturma"* AND "grubu"*))` {
		t.Fatalf("unexpected sqlite tr query: %s", q)
	}
	if q, ok := postgresTSQueryWithSynonyms("koltuk", trDict); !ok || q != `(koltuk:* | kanepe:* | (oturma:* <-> grubu:*))` {
		t.Fatalf("unexpected postgres tr query (%v): %s", ok, q)
	}
	if q, ok := mysqlFTSQueryWithSynonyms("koltuk", trDict); !ok || q != `+(koltuk* kanepe* "oturma grubu")` {
		t.Fatalf("unexpected mysql tr query (%v): %s", ok, q)
	}
	if _, ok := postgresTSQueryWithSynonyms("cell", trDict); ok {
		t.Fatal("expected en-scoped rule not to expand tr query")
	}

	// Reverse lookup on one-way alias does not expand target back to alias.
	if _, ok := postgresTSQueryWithSynonyms("kanepe", trDict); ok {
		t.Fatal("expected one-way target not to reverse-expand")
	}
}

func TestSQLiteFTS5SynonymSearchIntegration(t *testing.T) {
	db := openCollectionSearchTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()

	rules := []SynonymRule{
		{Synonyms: []string{"laptop", "notebook", "ultrabook"}},
		{Term: "lptop", Synonyms: []string{"laptop"}}, // common typo -> canonical term
		{Locale: "tr", Term: "bilgisayar", Synonyms: []string{"laptop"}},
	}

	driver := SQLIndexDriver{
		DB:       db,
		Dialect:  database.SQLite,
		Synonyms: rules,
	}
	if err := driver.Upsert(ctx,
		IndexDocument{TenantID: "t1", CollectionID: "catalog", RecordID: "r1", Locale: "en", Status: "published", Title: "Pro Ultrabook 14", Body: "Lightweight workstation with 32GB memory", WeightTitle: 8, UpdatedAt: now},
		IndexDocument{TenantID: "t1", CollectionID: "catalog", RecordID: "r2", Locale: "en", Status: "published", Title: "Office Notebook", Body: "Everyday notebook computer", WeightTitle: 5, UpdatedAt: now},
		IndexDocument{TenantID: "t1", CollectionID: "catalog", RecordID: "r3", Locale: "tr", Status: "published", Title: "Pro Ultrabook TR", Body: "Hafif is istasyonu", WeightTitle: 8, UpdatedAt: now},
	); err != nil {
		t.Fatal(err)
	}

	// Bidirectional synonym search: querying "laptop" matches "Ultrabook" and "Notebook".
	res, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "laptop",
		Locale:        "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 2 || len(res.Items) != 2 {
		t.Fatalf("expected 2 synonym hits for laptop in en, got %+v", res)
	}

	// One-way typo expansion: querying "lptop" finds "Pro Ultrabook" via chained/direct synonym?
	// Note: direct one-way rule lptop->laptop matches docs containing "laptop"; verify direct target hit!
	if err := driver.Upsert(ctx,
		IndexDocument{TenantID: "t1", CollectionID: "catalog", RecordID: "r4", Locale: "en", Status: "published", Title: "Creator Laptop 16", Body: "Studio laptop display", WeightTitle: 7, UpdatedAt: now},
	); err != nil {
		t.Fatal(err)
	}
	typoRes, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "lptop",
		Locale:        "en",
	})
	if err != nil {
		t.Fatal(err)
	}
	if typoRes.Total != 1 || typoRes.Items[0].RecordID != "r4" {
		t.Fatalf("expected typo lptop to match r4, got %+v", typoRes)
	}

	// Locale-scoped rule ("tr": bilgisayar -> laptop) works in tr, excluded in en.
	if err := driver.Upsert(ctx,
		IndexDocument{TenantID: "t1", CollectionID: "catalog", RecordID: "r5", Locale: "tr", Status: "published", Title: "Ev Laptop", Body: "Uygun fiyat", WeightTitle: 6, UpdatedAt: now},
	); err != nil {
		t.Fatal(err)
	}
	trRes, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "bilgisayar",
		Locale:        "tr",
	})
	if err != nil || trRes.Total != 1 || trRes.Items[0].RecordID != "r5" {
		t.Fatalf("expected tr locale synonym hit r5, err=%v res=%+v", err, trRes)
	}
	enRes, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "bilgisayar",
		Locale:        "en",
	})
	if err != nil || enRes.Total != 0 {
		t.Fatalf("expected 0 en hits for tr-only synonym, err=%v res=%+v", err, enRes)
	}

	// Per-definition synonym conversion helper check.
	def := contenttypes.Definition{
		ID: "catalog",
		SearchSynonyms: []contenttypes.SearchSynonym{
			{Term: "ram", Synonyms: []string{"memory"}},
		},
	}
	extraRes, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "ram",
		Locale:        "en",
		Synonyms:      SynonymsFromDefinitions(def),
	})
	if err != nil || extraRes.Total != 1 || extraRes.Items[0].RecordID != "r1" {
		t.Fatalf("expected per-collection synonym match r1 for ram->memory, err=%v res=%+v", err, extraRes)
	}
}

func TestMeilisearchSynonymsSyncAndMultiSearch(t *testing.T) {
	var syncedMap map[string][]string
	var multiQueries []map[string]any
	var singleSearchCount int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/indexes/syn_idx/settings/synonyms":
			if r.Method != http.MethodPut {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			_ = json.Unmarshal(body, &syncedMap)
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"taskUid":10}`))
		case "/indexes/syn_idx/search":
			singleSearchCount++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"hits":[{"collection_id":"catalog","record_id":"r1","locale":"en","status":"published","title":"Couch","body":"Red couch","_rankingScore":0.9}],"totalHits":1}`))
		case "/multi-search":
			var req struct {
				Queries []map[string]any `json:"queries"`
			}
			_ = json.Unmarshal(body, &req)
			multiQueries = req.Queries
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"results":[
				{"hits":[{"collection_id":"catalog","record_id":"r1","locale":"en","status":"published","title":"Sofa","body":"Blue sofa","updated_at":"2026-12-12T10:00:00Z","_rankingScore":0.7}],"totalHits":1},
				{"hits":[{"collection_id":"catalog","record_id":"r2","locale":"en","status":"published","title":"Couch","body":"Linen couch","updated_at":"2026-12-12T10:00:00Z","_rankingScore":0.95},{"collection_id":"catalog","record_id":"r1","locale":"en","status":"published","title":"Sofa","body":"Blue sofa","updated_at":"2026-12-12T10:00:00Z","_rankingScore":0.85}],"totalHits":2}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	rules := []SynonymRule{
		{Synonyms: []string{"sofa", "couch"}},
		{Locale: "tr", Term: "kanepe", Synonyms: []string{"koltuk"}},
	}
	driver := MeilisearchDriver{
		BaseURL:    srv.URL,
		Index:      "syn_idx",
		HTTPClient: srv.Client(),
		Synonyms:   rules,
	}
	ctx := context.Background()

	// 1. SyncSynonyms pushes only locale-neutral synonyms to /settings/synonyms.
	if err := driver.SyncSynonyms(ctx, nil); err != nil {
		t.Fatalf("SyncSynonyms failed: %v", err)
	}
	if len(syncedMap["sofa"]) != 1 || syncedMap["sofa"][0] != "couch" {
		t.Fatalf("expected sofa->[couch] in synced map, got %+v", syncedMap)
	}
	if _, leaked := syncedMap["kanepe"]; leaked {
		t.Fatalf("locale-scoped rule leaked into global meilisearch synonyms: %+v", syncedMap)
	}

	// 2. Non-native mode uses /multi-search and merges/deduplicates highest scores.
	multiRes, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "sofa",
		Locale:        "en",
	})
	if err != nil {
		t.Fatalf("multi-search failed: %v", err)
	}
	if len(multiQueries) != 2 {
		t.Fatalf("expected 2 multi-search variant queries, got %d", len(multiQueries))
	}
	if multiRes.Total != 2 || len(multiRes.Items) != 2 || multiRes.Items[0].RecordID != "r2" || multiRes.Items[1].Score != 0.85 {
		t.Fatalf("unexpected deduplicated multi-search hits: %+v", multiRes)
	}

	// 3. NativeSynonyms=true uses single /indexes/{index}/search for global rule,
	//    but still falls back to /multi-search for locale-specific matches.
	driver.NativeSynonyms = true
	if _, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "sofa",
		Locale:        "en",
	}); err != nil {
		t.Fatalf("native search failed: %v", err)
	}
	if singleSearchCount != 1 {
		t.Fatalf("expected 1 native search request, got %d", singleSearchCount)
	}
	multiQueries = nil
	if _, err := driver.Search(ctx, CollectionQuery{
		TenantID:      "t1",
		CollectionIDs: []string{"catalog"},
		Text:          "kanepe",
		Locale:        "tr",
	}); err != nil {
		t.Fatalf("locale fallback search failed: %v", err)
	}
	if len(multiQueries) != 2 || !strings.Contains(multiQueries[1]["q"].(string), "koltuk") {
		t.Fatalf("expected locale-specific fallback via /multi-search, got %+v", multiQueries)
	}
}
