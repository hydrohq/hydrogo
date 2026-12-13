package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	collectionstore "github.com/hydrohq/hydrogo/internal/collections/sqlstore"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/search"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

func newCollectionSearchDriver(cfg config.Config, db database.QueryExecutor) search.IndexDriver {
	synonyms := synonymsFromConfig(cfg.Search.Synonyms)
	if strings.EqualFold(strings.TrimSpace(cfg.Search.Driver), "meilisearch") {
		return search.MeilisearchDriver{
			BaseURL:  cfg.Search.URL,
			APIKey:   cfg.Search.APIKey,
			Index:    cfg.Search.Index,
			Synonyms: synonyms,
		}
	}
	return search.SQLIndexDriver{
		DB:                 db,
		Dialect:            cfg.Database.Dialect,
		RequireTenantScope: cfg.Tenancy.Enabled,
		Synonyms:           synonyms,
	}
}

func synonymsFromConfig(items []config.SearchSynonym) []search.SynonymRule {
	if len(items) == 0 {
		return nil
	}
	out := make([]search.SynonymRule, 0, len(items))
	for _, item := range items {
		out = append(out, search.SynonymRule{
			Locale:   item.Locale,
			Term:     item.Term,
			Synonyms: append([]string(nil), item.Synonyms...),
		})
	}
	return out
}

func (a *serveApp) initCollectionSearch() {
	if a == nil || a.db == nil || !a.modules["collections"] {
		return
	}
	a.searchDriver = newCollectionSearchDriver(a.cfg, a.db)
	if syncer, ok := a.searchDriver.(search.SynonymSyncer); ok {
		merged := search.MergeSynonymRules(synonymsFromConfig(a.cfg.Search.Synonyms), search.SynonymsFromDefinitions(a.contentTypes...))
		if len(merged) > 0 {
			if err := syncer.SyncSynonyms(context.Background(), merged); err != nil && a.logger != nil {
				a.logger.Warn("collection search synonym sync failed", "error", err)
			}
		}
	}
}

func (a *serveApp) syncCollectionSearchUpsert(ctx context.Context, rec collections.Record) {
	if a == nil || a.searchDriver == nil {
		return
	}
	def, ok := a.findContentType(ctx, rec.CollectionID)
	if !ok || !search.HasSearchableFields(def) {
		return
	}
	tenantID := tenantIDFromContext(ctx)
	doc, indexed := search.BuildDocument(def, tenantID, rec, a.cfg.I18N.DefaultLocale)
	if !indexed {
		if err := a.searchDriver.Delete(ctx, tenantID, rec.CollectionID, rec.ID); err != nil && a.logger != nil {
			a.logger.WarnContext(ctx, "collection search delete failed", "collection", rec.CollectionID, "record_id", rec.ID, "error", err)
		}
		return
	}
	if err := a.searchDriver.Upsert(ctx, doc); err != nil && a.logger != nil {
		a.logger.WarnContext(ctx, "collection search index failed", "collection", rec.CollectionID, "record_id", rec.ID, "error", err)
	}
}

func (a *serveApp) syncCollectionSearchDelete(ctx context.Context, collectionID, recordID string) {
	if a == nil || a.searchDriver == nil {
		return
	}
	tenantID := tenantIDFromContext(ctx)
	if err := a.searchDriver.Delete(ctx, tenantID, collectionID, recordID); err != nil && a.logger != nil {
		a.logger.WarnContext(ctx, "collection search delete failed", "collection", collectionID, "record_id", recordID, "error", err)
	}
}

func (a *serveApp) findContentType(ctx context.Context, id string) (contenttypes.Definition, bool) {
	for _, def := range a.contentTypesForContext(ctx) {
		if def.ID == id {
			return def, true
		}
	}
	return contenttypes.Definition{}, false
}

func tenantIDFromContext(ctx context.Context) string {
	scope, err := tenant.FromContext(ctx)
	if err != nil {
		return ""
	}
	return scope.TenantID
}

func (a *serveApp) resolveEffectivePrincipal(r *http.Request) contenttypes.Principal {
	principal := a.resolveContentPrincipal(r)
	if !principal.Anonymous || a.authSvc == nil {
		return principal
	}
	if credential, isToken := auth.APITokenFromRequest(r); isToken {
		if user, token, err := a.authSvc.ValidateAPIToken(r.Context(), credential); err == nil && user != nil && user.Active {
			if token.Kind == auth.APITokenKey {
				return contenttypes.Principal{ID: user.ID, Email: user.Email, Role: "api_key", IsAdmin: false}
			}
			return contenttypes.Principal{ID: user.ID, Email: user.Email, Role: string(user.Role), IsAdmin: user.Role == auth.RoleAdmin}
		}
		return principal
	}
	if cookie, err := r.Cookie(auth.SessionCookieName); err == nil && cookie.Value != "" {
		if _, user, err := a.authSvc.ValidateSession(r.Context(), cookie.Value); err == nil && user != nil && user.Active {
			return contenttypes.Principal{
				ID:      user.ID,
				Email:   user.Email,
				Role:    string(user.Role),
				IsAdmin: user.Role == auth.RoleAdmin,
			}
		}
	}
	return principal
}

func (a *serveApp) handlePublicCollectionSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		api.WriteError(w, r, http.StatusMethodNotAllowed, "method not allowed", nil)
		return
	}
	if a.searchDriver == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "collection search unavailable", nil)
		return
	}
	tenantID := ""
	if a.requireTenantScope {
		scope, err := tenant.Require(r.Context())
		if err != nil {
			api.WriteError(w, r, http.StatusForbidden, "tenant scope required", nil)
			return
		}
		tenantID = scope.TenantID
	}

	text := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(text) == 0 || len(text) > search.MaxQueryLength {
		api.WriteError(w, r, http.StatusBadRequest, "search query q must contain between 1 and 256 characters", nil)
		return
	}
	limit := search.DefaultCollectionSearchLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > search.MaxLimit {
			api.WriteError(w, r, http.StatusBadRequest, "invalid limit parameter", nil)
			return
		}
		limit = parsed
	}
	offset := 0
	if rawOffset := strings.TrimSpace(r.URL.Query().Get("offset")); rawOffset != "" {
		parsed, err := strconv.Atoi(rawOffset)
		if err != nil || parsed < 0 || parsed > search.MaxOffset {
			api.WriteError(w, r, http.StatusBadRequest, "invalid offset parameter", nil)
			return
		}
		offset = parsed
	}
	locale := strings.TrimSpace(r.URL.Query().Get("locale"))
	if err := (search.Query{Text: text, Locale: locale, Limit: limit, Offset: offset}).Validate(); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid search parameters", nil)
		return
	}

	requested := splitCSV(r.URL.Query().Get("collections"))
	principal := a.resolveEffectivePrincipal(r)
	includeDrafts := principal.IsAdmin && parseTruthyFlag(r.URL.Query().Get("include_drafts"))

	definitions := a.contentTypesForContext(r.Context())
	allowedIDs, rowRules, hasAuthScoped := filterSearchableCollections(definitions, requested, principal)
	if len(allowedIDs) == 0 {
		w.Header().Set("Cache-Control", "private, no-store")
		api.WriteData(w, http.StatusOK, []search.CollectionHit{}, map[string]any{"total": 0, "limit": limit, "offset": offset})
		return
	}

	querySynonyms := search.MergeSynonymRules(
		synonymsFromConfig(a.cfg.Search.Synonyms),
		search.SynonymsFromDefinitions(selectDefinitionsByID(definitions, allowedIDs)...),
	)
	resp, err := a.searchDriver.Search(r.Context(), search.CollectionQuery{
		TenantID:      tenantID,
		CollectionIDs: allowedIDs,
		Text:          text,
		Locale:        locale,
		IncludeDrafts: includeDrafts,
		Limit:         limit,
		Offset:        offset,
		Synonyms:      querySynonyms,
	})
	if err != nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "collection search failed", nil)
		return
	}

	// Verify row-level dynamic access rules before exposing hits when the caller
	// is not an admin.
	if !principal.IsAdmin && len(rowRules) > 0 && a.collectionService.Repository != nil {
		filtered := make([]search.CollectionHit, 0, len(resp.Items))
		dropped := 0
		for _, hit := range resp.Items {
			rule, needsRowCheck := rowRules[hit.CollectionID]
			if !needsRowCheck {
				filtered = append(filtered, hit)
				continue
			}
			rec, err := a.collectionService.GetRecord(r.Context(), hit.CollectionID, hit.RecordID)
			if err != nil {
				dropped++
				continue
			}
			allowed, err := contenttypes.EvaluateRule(rule, principal, rec.Data, true)
			if err != nil || !allowed {
				dropped++
				continue
			}
			filtered = append(filtered, hit)
		}
		resp.Items = filtered
		if resp.Total >= dropped {
			resp.Total -= dropped
		}
	}

	if !principal.Anonymous || hasAuthScoped {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=15")
	}
	api.WriteData(w, http.StatusOK, resp.Items, map[string]any{
		"total":  resp.Total,
		"limit":  limit,
		"offset": offset,
	})
}

func filterSearchableCollections(defs []contenttypes.Definition, requested []string, principal contenttypes.Principal) ([]string, map[string]string, bool) {
	reqSet := make(map[string]bool, len(requested))
	for _, id := range requested {
		reqSet[id] = true
	}
	allowed := make([]string, 0, len(defs))
	rowRules := make(map[string]string)
	authScoped := false

	for _, def := range defs {
		if !search.HasSearchableFields(def) {
			continue
		}
		if len(reqSet) > 0 && !reqSet[def.ID] {
			continue
		}
		if principal.IsAdmin {
			allowed = append(allowed, def.ID)
			continue
		}
		if !def.Public && def.AccessRules == nil {
			continue
		}
		rule := collectionSearchReadRule(def)
		if rule == "" {
			if def.Public {
				allowed = append(allowed, def.ID)
			}
			continue
		}
		if ruleAllowsCollectionPrecheck(rule, principal) {
			allowed = append(allowed, def.ID)
			if isRowExpressionRule(rule) {
				rowRules[def.ID] = rule
			}
			if ruleDependsOnAuth(rule) {
				authScoped = true
			}
		}
	}
	return allowed, rowRules, authScoped
}

func collectionSearchReadRule(def contenttypes.Definition) string {
	if def.AccessRules == nil {
		return ""
	}
	if r := strings.TrimSpace(def.AccessRules.List); r != "" {
		return r
	}
	return strings.TrimSpace(def.AccessRules.Read)
}

func ruleAllowsCollectionPrecheck(rule string, principal contenttypes.Principal) bool {
	switch strings.ToLower(strings.TrimSpace(rule)) {
	case "false", "admin":
		return false
	case "public", "true":
		return true
	case "member", "authenticated":
		return !principal.Anonymous && (principal.IsMember || principal.IsAdmin)
	}
	if strings.Contains(rule, "@auth.") && !strings.Contains(rule, "empty(@auth.") && principal.Anonymous {
		return false
	}
	return true
}

func isRowExpressionRule(rule string) bool {
	switch strings.ToLower(strings.TrimSpace(rule)) {
	case "", "public", "true", "false", "admin", "member", "authenticated":
		return false
	default:
		return true
	}
}

func ruleDependsOnAuth(rule string) bool {
	lower := strings.ToLower(strings.TrimSpace(rule))
	return lower == "member" || lower == "authenticated" || strings.Contains(lower, "@auth.")
}

func splitCSV(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		trimmed := strings.TrimSpace(p)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func parseTruthyFlag(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes":
		return true
	default:
		return false
	}
}

func selectDefinitionsByID(defs []contenttypes.Definition, ids []string) []contenttypes.Definition {
	if len(ids) == 0 || len(defs) == 0 {
		return nil
	}
	idSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		idSet[id] = true
	}
	out := make([]contenttypes.Definition, 0, len(ids))
	for _, def := range defs {
		if idSet[def.ID] {
			out = append(out, def)
		}
	}
	return out
}

func reindexCollections(ctx context.Context, db *sql.DB, cfg config.Config, definitions []contenttypes.Definition, collectionFilter string, tenantIDs []string) (int, error) {
	if db == nil {
		return 0, errors.New("database handle is required")
	}
	driver := newCollectionSearchDriver(cfg, db)
	if syncer, ok := driver.(search.SynonymSyncer); ok {
		merged := search.MergeSynonymRules(synonymsFromConfig(cfg.Search.Synonyms), search.SynonymsFromDefinitions(definitions...))
		if len(merged) > 0 {
			if err := syncer.SyncSynonyms(ctx, merged); err != nil {
				return 0, err
			}
		}
	}
	store := collectionstore.Store{DB: db, Dialect: cfg.Database.Dialect, RequireTenantScope: cfg.Tenancy.Enabled, MaxRecords: cfg.Limits.RecordsPerType}

	if len(tenantIDs) == 0 {
		tenantIDs = []string{""}
	}
	const pageSize = 200
	indexedTotal := 0

	for _, tid := range tenantIDs {
		scopedCtx := ctx
		if cfg.Tenancy.Enabled && tid != "" {
			scopedCtx = tenant.WithScope(ctx, tenant.Scope{TenantID: tid, Slug: tid})
		}
		for _, def := range definitions {
			if collectionFilter != "" && def.ID != collectionFilter {
				continue
			}
			if !search.HasSearchableFields(def) {
				continue
			}
			if err := driver.ResetCollection(scopedCtx, tid, def.ID); err != nil {
				return indexedTotal, err
			}
			offset := 0
			for {
				records, err := store.QueryRecords(scopedCtx, def.ID, collections.Query{Limit: pageSize, Offset: offset})
				if err != nil {
					if errors.Is(err, collections.ErrCollectionNotFound) {
						break
					}
					return indexedTotal, err
				}
				if len(records) == 0 {
					break
				}
				docs := make([]search.IndexDocument, 0, len(records))
				for _, rec := range records {
					if doc, ok := search.BuildDocument(def, tid, rec, cfg.I18N.DefaultLocale); ok {
						docs = append(docs, doc)
					}
				}
				if len(docs) > 0 {
					if err := driver.Upsert(scopedCtx, docs...); err != nil {
						return indexedTotal, err
					}
					indexedTotal += len(docs)
				}
				if len(records) < pageSize {
					break
				}
				offset += len(records)
			}
		}
	}
	return indexedTotal, nil
}
