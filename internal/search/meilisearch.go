package search

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/canonical"
)

const (
	defaultMeiliIndex   = "hydrogo_collections"
	maxMeiliRespBytes   = 4 << 20
	meiliRequestTimeout = 10 * time.Second
)

// MeilisearchDriver connects collection search indexing and querying to an
// operator-configured Meilisearch instance using only stdlib net/http.
type MeilisearchDriver struct {
	BaseURL        string
	APIKey         string
	Index          string
	HTTPClient     *http.Client
	Synonyms       []SynonymRule
	NativeSynonyms bool
}

type meiliDocPayload struct {
	ID           string `json:"id"`
	TenantID     string `json:"tenant_id"`
	CollectionID string `json:"collection_id"`
	RecordID     string `json:"record_id"`
	Locale       string `json:"locale"`
	Status       string `json:"status"`
	Title        string `json:"title"`
	Body         string `json:"body"`
	WeightTitle  int    `json:"weight_title"`
	UpdatedAt    string `json:"updated_at"`
}

func (m MeilisearchDriver) indexName() string {
	if trimmed := strings.TrimSpace(m.Index); trimmed != "" {
		return trimmed
	}
	return defaultMeiliIndex
}

func (m MeilisearchDriver) client() *http.Client {
	if m.HTTPClient != nil {
		return m.HTTPClient
	}
	return &http.Client{Timeout: meiliRequestTimeout}
}

func (m MeilisearchDriver) Upsert(ctx context.Context, docs ...IndexDocument) error {
	if len(docs) == 0 {
		return nil
	}
	payload := make([]meiliDocPayload, 0, len(docs))
	for _, doc := range docs {
		if strings.TrimSpace(doc.CollectionID) == "" || strings.TrimSpace(doc.RecordID) == "" {
			continue
		}
		updated := doc.UpdatedAt
		if updated.IsZero() {
			updated = time.Now().UTC()
		}
		status := strings.TrimSpace(doc.Status)
		if status == "" {
			status = "published"
		}
		payload = append(payload, meiliDocPayload{
			ID:           doc.DocumentID(),
			TenantID:     doc.TenantID,
			CollectionID: doc.CollectionID,
			RecordID:     doc.RecordID,
			Locale:       canonical.Locale(doc.Locale),
			Status:       status,
			Title:        doc.Title,
			Body:         doc.Body,
			WeightTitle:  clampSearchWeight(doc.WeightTitle),
			UpdatedAt:    updated.UTC().Format(time.RFC3339),
		})
	}
	if len(payload) == 0 {
		return nil
	}
	endpoint := fmt.Sprintf("%s/indexes/%s/documents?primaryKey=id", strings.TrimRight(m.BaseURL, "/"), url.PathEscape(m.indexName()))
	return m.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
}

func (m MeilisearchDriver) Delete(ctx context.Context, tenantID, collectionID, recordID string) error {
	filter := fmt.Sprintf("tenant_id = %q AND collection_id = %q AND record_id = %q", tenantID, collectionID, recordID)
	endpoint := fmt.Sprintf("%s/indexes/%s/documents/delete", strings.TrimRight(m.BaseURL, "/"), url.PathEscape(m.indexName()))
	return m.doJSON(ctx, http.MethodPost, endpoint, map[string]string{"filter": filter}, nil)
}

func (m MeilisearchDriver) ResetCollection(ctx context.Context, tenantID, collectionID string) error {
	filter := fmt.Sprintf("tenant_id = %q AND collection_id = %q", tenantID, collectionID)
	endpoint := fmt.Sprintf("%s/indexes/%s/documents/delete", strings.TrimRight(m.BaseURL, "/"), url.PathEscape(m.indexName()))
	return m.doJSON(ctx, http.MethodPost, endpoint, map[string]string{"filter": filter}, nil)
}

// SyncSynonyms updates the Meilisearch index's native synonym dictionary via
// PUT /indexes/{index}/settings/synonyms for locale-neutral global/collection rules.
func (m MeilisearchDriver) SyncSynonyms(ctx context.Context, rules []SynonymRule) error {
	synMap := MeilisearchSynonymsMap(MergeSynonymRules(m.Synonyms, rules), "")
	if synMap == nil {
		synMap = map[string][]string{}
	}
	endpoint := fmt.Sprintf("%s/indexes/%s/settings/synonyms", strings.TrimRight(m.BaseURL, "/"), url.PathEscape(m.indexName()))
	return m.doJSON(ctx, http.MethodPut, endpoint, synMap, nil)
}

func (m MeilisearchDriver) Search(ctx context.Context, q CollectionQuery) (CollectionResponse, error) {
	text := strings.TrimSpace(q.Text)
	if text == "" || len(text) > MaxQueryLength {
		return CollectionResponse{}, errors.New("search query must contain between 1 and 256 characters")
	}
	if len(q.CollectionIDs) == 0 {
		return CollectionResponse{Items: []CollectionHit{}, Total: 0}, nil
	}
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultCollectionSearchLimit
	}
	if limit > MaxLimit {
		limit = MaxLimit
	}
	offset := q.Offset
	if offset < 0 {
		offset = 0
	}
	if offset > MaxOffset {
		return CollectionResponse{}, errors.New("search offset exceeds limit")
	}

	colFilters := make([]string, 0, len(q.CollectionIDs))
	for _, cid := range q.CollectionIDs {
		colFilters = append(colFilters, fmt.Sprintf("%q", cid))
	}
	filters := []string{
		fmt.Sprintf("tenant_id = %q", q.TenantID),
		fmt.Sprintf("collection_id IN [%s]", strings.Join(colFilters, ", ")),
	}
	if !q.IncludeDrafts {
		filters = append(filters, `status = "published"`)
	}
	if locale := canonical.Locale(q.Locale); locale != "" {
		filters = append(filters, fmt.Sprintf("locale = %q", locale))
	}
	filterExpr := strings.Join(filters, " AND ")

	dict := CompileSynonymDictionary(MergeSynonymRules(m.Synonyms, q.Synonyms), q.Locale)
	variants, localeMatched := ExpandQueryStrings(text, dict, MaxExpandedQueryStrings)
	if len(variants) > 1 && (!m.NativeSynonyms || localeMatched) {
		return m.searchMultiVariants(ctx, variants, filterExpr, limit, offset, text)
	}

	body := map[string]any{
		"q":                    text,
		"filter":               filterExpr,
		"limit":                limit,
		"offset":               offset,
		"showRankingScore":     true,
		"attributesToRetrieve": []string{"collection_id", "record_id", "locale", "status", "title", "body", "updated_at"},
	}

	var decoded meiliSearchResult
	endpoint := fmt.Sprintf("%s/indexes/%s/search", strings.TrimRight(m.BaseURL, "/"), url.PathEscape(m.indexName()))
	if err := m.doJSON(ctx, http.MethodPost, endpoint, body, &decoded); err != nil {
		return CollectionResponse{}, err
	}
	return decoded.toCollectionResponse(tokenize(text)), nil
}

type meiliSearchResult struct {
	Hits []struct {
		CollectionID string  `json:"collection_id"`
		RecordID     string  `json:"record_id"`
		Locale       string  `json:"locale"`
		Status       string  `json:"status"`
		Title        string  `json:"title"`
		Body         string  `json:"body"`
		UpdatedAt    string  `json:"updated_at"`
		RankingScore float64 `json:"_rankingScore"`
	} `json:"hits"`
	EstimatedTotalHits int `json:"estimatedTotalHits"`
	TotalHits          int `json:"totalHits"`
}

func (r meiliSearchResult) toCollectionResponse(terms []string) CollectionResponse {
	hits := make([]CollectionHit, 0, len(r.Hits))
	for _, h := range r.Hits {
		parsedTime, _ := time.Parse(time.RFC3339, h.UpdatedAt)
		hits = append(hits, CollectionHit{
			CollectionID: h.CollectionID,
			RecordID:     h.RecordID,
			Locale:       h.Locale,
			Status:       h.Status,
			Score:        h.RankingScore,
			Title:        h.Title,
			Snippet:      snippet(h.Body, terms),
			UpdatedAt:    parsedTime,
		})
	}
	total := r.TotalHits
	if total == 0 {
		total = r.EstimatedTotalHits
	}
	if total < len(hits) {
		total = len(hits)
	}
	return CollectionResponse{Items: hits, Total: total}
}

func (m MeilisearchDriver) searchMultiVariants(ctx context.Context, variants []string, filterExpr string, limit, offset int, originalText string) (CollectionResponse, error) {
	fetchLimit := limit + offset
	if fetchLimit > MaxLimit {
		fetchLimit = MaxLimit
	}
	queries := make([]map[string]any, 0, len(variants))
	for _, variant := range variants {
		queries = append(queries, map[string]any{
			"indexUid":             m.indexName(),
			"q":                    variant,
			"filter":               filterExpr,
			"limit":                fetchLimit,
			"offset":               0,
			"showRankingScore":     true,
			"attributesToRetrieve": []string{"collection_id", "record_id", "locale", "status", "title", "body", "updated_at"},
		})
	}
	var multiResp struct {
		Results []meiliSearchResult `json:"results"`
	}
	endpoint := fmt.Sprintf("%s/multi-search", strings.TrimRight(m.BaseURL, "/"))
	if err := m.doJSON(ctx, http.MethodPost, endpoint, map[string]any{"queries": queries}, &multiResp); err != nil {
		return CollectionResponse{}, err
	}

	terms := tokenize(originalText)
	byKey := make(map[string]CollectionHit)
	for _, res := range multiResp.Results {
		for _, hit := range res.toCollectionResponse(terms).Items {
			key := hit.CollectionID + "\x00" + hit.RecordID + "\x00" + hit.Locale
			prev, exists := byKey[key]
			if !exists || hit.Score > prev.Score {
				byKey[key] = hit
			}
		}
	}
	merged := make([]CollectionHit, 0, len(byKey))
	for _, hit := range byKey {
		merged = append(merged, hit)
	}
	sortCollectionHits(merged)
	total := len(merged)
	if offset >= len(merged) {
		return CollectionResponse{Items: []CollectionHit{}, Total: total}, nil
	}
	end := offset + limit
	if end > len(merged) {
		end = len(merged)
	}
	return CollectionResponse{Items: merged[offset:end], Total: total}, nil
}

func (m MeilisearchDriver) doJSON(ctx context.Context, method, endpoint string, body any, out any) error {
	if strings.TrimSpace(m.BaseURL) == "" {
		return errors.New("meilisearch URL is not configured")
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(m.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(m.APIKey))
	}
	resp, err := m.client().Do(req) // #nosec G107 G704 -- endpoint derives strictly from validated operator search.url configuration
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxMeiliRespBytes))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("meilisearch HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}
	if out != nil && len(respBody) > 0 {
		return json.Unmarshal(respBody, out)
	}
	return nil
}
