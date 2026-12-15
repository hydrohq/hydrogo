package contenttypes

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
)

const (
	maxSavedViewBodyBytes = 32 << 10 // 32 KiB
	maxSavedViewRules     = 16
	maxSavedViewColumns   = 64
	maxSavedViewNameRunes = 80
)

type savedViewPayload struct {
	Name   string          `json:"name"`
	Shared bool            `json:"shared"`
	Config SavedViewConfig `json:"config"`
}

func (a AdminAPI) viewActor(r *http.Request) (string, bool) {
	if a.Actor == nil {
		return "_default", true
	}
	actor := strings.TrimSpace(a.Actor(r))
	return actor, actor != ""
}

func (a AdminAPI) validateSavedViewInput(r *http.Request, definition Definition, name string, cfg SavedViewConfig) (string, SavedViewConfig, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || utf8.RuneCountInString(cleanName) > maxSavedViewNameRunes {
		return "", SavedViewConfig{}, errors.New("view name must be 1 to 80 characters")
	}
	if len(cfg.Filters) > maxSavedViewRules {
		return "", SavedViewConfig{}, errors.New("too many filter rules")
	}
	if len(cfg.Columns) > maxSavedViewColumns {
		return "", SavedViewConfig{}, errors.New("too many columns")
	}
	fields := make(map[string]Field, len(definition.Fields))
	for _, f := range definition.Fields {
		fields[f.ID] = f
	}
	hidden := make(map[string]bool)
	for _, hf := range a.hiddenFields(r, definition) {
		hidden[hf.ID] = true
	}
	schema, schemaErr := definition.Schema()
	if schemaErr != nil {
		return "", SavedViewConfig{}, schemaErr
	}

	out := SavedViewConfig{
		Status: strings.TrimSpace(cfg.Status),
		Sort:   strings.TrimSpace(cfg.Sort),
	}
	if out.Status != "" {
		if !definition.Drafts || (out.Status != StatusDraft && out.Status != StatusPublished) {
			return "", SavedViewConfig{}, errors.New("invalid status filter")
		}
	}

	var conds []collections.Condition
	for _, rule := range cfg.Filters {
		fieldID := strings.TrimSpace(rule.Field)
		opName := strings.TrimSpace(rule.Op)
		if opName == "" {
			opName = "eq"
		}
		field, ok := fields[fieldID]
		if !ok || !field.Filterable || hidden[fieldID] || field.Private || a.lineRollupHidden(r, definition, fieldID) {
			return "", SavedViewConfig{}, errors.New("invalid or unauthorized filter field")
		}
		op, opOK := filterOperators[opName]
		if !opOK {
			return "", SavedViewConfig{}, errors.New("unsupported filter operator")
		}
		if len(rule.Value) > collections.MaxQueryValueBytes {
			return "", SavedViewConfig{}, errors.New("filter value too long")
		}
		out.Filters = append(out.Filters, SavedViewFilterRule{
			Field: fieldID,
			Op:    opName,
			Value: rule.Value,
		})
		conds = append(conds, collections.Condition{Field: fieldID, Op: op, Value: rule.Value})
	}

	if out.Sort != "" {
		parsedSort := collections.ParseSort(out.Sort)
		if parsedSort == nil {
			return "", SavedViewConfig{}, errors.New("invalid sort")
		}
		if parsedSort.Field != collections.SortCreatedAt && parsedSort.Field != collections.SortUpdatedAt {
			sf, ok := fields[parsedSort.Field]
			if !ok || hidden[parsedSort.Field] || sf.Private || sf.Encrypted || a.lineRollupHidden(r, definition, parsedSort.Field) {
				return "", SavedViewConfig{}, errors.New("invalid or unauthorized sort field")
			}
		}
	}

	if len(conds) > 0 || out.Sort != "" {
		q := collections.Query{
			Limit: 1,
			Where: conds,
			Sort:  collections.ParseSort(out.Sort),
		}
		if _, err := schema.ValidateQuery(q); err != nil {
			return "", SavedViewConfig{}, errors.New("invalid filter or sort specification")
		}
	}

	seenCols := make(map[string]bool, len(cfg.Columns))
	for _, rawCol := range cfg.Columns {
		col := strings.TrimSpace(rawCol)
		if col == "" || seenCols[col] {
			continue
		}
		f, ok := fields[col]
		if !ok || hidden[col] || f.Private || a.lineRollupHidden(r, definition, col) {
			return "", SavedViewConfig{}, errors.New("invalid or unauthorized column")
		}
		seenCols[col] = true
		out.Columns = append(out.Columns, col)
	}

	return cleanName, out, nil
}

// sanitizeViewForCaller strips filters, sort, columns, and status from a saved
// view that the current caller may not use: fields hidden from them (by read
// permission or private), rollups derived from unreadable line cells, and
// entries left stale by a schema change (removed/non-filterable fields or an
// operator the field no longer accepts). The returned config is always safe
// to apply against the current definition.
func (a AdminAPI) sanitizeViewForCaller(r *http.Request, definition Definition, view SavedView) SavedView {
	fields := make(map[string]Field, len(definition.Fields))
	for _, f := range definition.Fields {
		fields[f.ID] = f
	}
	hidden := make(map[string]bool)
	for _, hf := range a.hiddenFields(r, definition) {
		hidden[hf.ID] = true
	}
	for _, f := range definition.Fields {
		if f.Private {
			hidden[f.ID] = true
		}
	}
	unreadable := func(fieldID string) bool {
		return hidden[fieldID] || a.lineRollupHidden(r, definition, fieldID)
	}
	schema, schemaErr := definition.Schema()
	ruleValid := func(rule SavedViewFilterRule) bool {
		fieldID := strings.TrimSpace(rule.Field)
		opName := strings.TrimSpace(rule.Op)
		if opName == "" {
			opName = "eq"
		}
		field, ok := fields[fieldID]
		if !ok || !field.Filterable || unreadable(fieldID) {
			return false
		}
		op, opOK := filterOperators[opName]
		if !opOK || len(rule.Value) > collections.MaxQueryValueBytes {
			return false
		}
		if schemaErr != nil {
			return false
		}
		if _, err := schema.ValidateQuery(collections.Query{Limit: 1, Where: []collections.Condition{{Field: fieldID, Op: op, Value: rule.Value}}}); err != nil {
			return false
		}
		return true
	}

	if view.Config.Status != "" {
		if !definition.Drafts || (view.Config.Status != StatusDraft && view.Config.Status != StatusPublished) {
			view.Config.Status = ""
		}
	}

	var safeFilters []SavedViewFilterRule
	for _, rule := range view.Config.Filters {
		if !ruleValid(rule) {
			continue
		}
		if strings.TrimSpace(rule.Op) == "" {
			rule.Op = "eq"
		}
		rule.Field = strings.TrimSpace(rule.Field)
		safeFilters = append(safeFilters, rule)
	}
	view.Config.Filters = safeFilters

	if view.Config.Sort != "" {
		sortValid := false
		if parsed := collections.ParseSort(view.Config.Sort); parsed != nil {
			fieldID := parsed.Field
			if fieldID == collections.SortCreatedAt || fieldID == collections.SortUpdatedAt {
				sortValid = true
			} else if sf, ok := fields[fieldID]; ok && !unreadable(fieldID) && !sf.Private && !sf.Encrypted {
				sortValid = true
			}
			if sortValid && schemaErr == nil {
				if _, err := schema.ValidateQuery(collections.Query{Limit: 1, Sort: parsed}); err != nil {
					sortValid = false
				}
			}
		}
		if !sortValid {
			view.Config.Sort = ""
		}
	}

	var safeCols []string
	seenCols := make(map[string]bool)
	for _, rawCol := range view.Config.Columns {
		col := strings.TrimSpace(rawCol)
		if col == "" || seenCols[col] {
			continue
		}
		if _, ok := fields[col]; !ok || unreadable(col) {
			continue
		}
		seenCols[col] = true
		safeCols = append(safeCols, col)
	}
	view.Config.Columns = safeCols
	return view
}

// preservedViewConfig keeps stored filters/sort/columns that reference fields
// the caller cannot read (or line rollups derived from hidden line cells) while
// replacing everything else with the submitted config. Without this, an owner
// who lost a field permission would permanently delete those entries from the
// database just by renaming their view, because the API sanitizes their reads.
func (a AdminAPI) preservedViewConfig(r *http.Request, definition Definition, stored, submitted SavedViewConfig) SavedViewConfig {
	fields := make(map[string]Field, len(definition.Fields))
	for _, f := range definition.Fields {
		fields[f.ID] = f
	}
	hidden := make(map[string]bool)
	for _, hf := range a.hiddenFields(r, definition) {
		hidden[hf.ID] = true
	}
	for _, f := range definition.Fields {
		if f.Private {
			hidden[f.ID] = true
		}
	}
	restricted := func(fieldID string) bool { return hidden[fieldID] || a.lineRollupHidden(r, definition, fieldID) }
	schema, schemaErr := definition.Schema()
	ruleExists := func(rule SavedViewFilterRule) bool {
		fieldID := strings.TrimSpace(rule.Field)
		opName := strings.TrimSpace(rule.Op)
		if opName == "" {
			opName = "eq"
		}
		field, ok := fields[fieldID]
		if !ok || !field.Filterable || schemaErr != nil {
			return false
		}
		op, opOK := filterOperators[opName]
		if !opOK || len(rule.Value) > collections.MaxQueryValueBytes {
			return false
		}
		_, err := schema.ValidateQuery(collections.Query{Limit: 1, Where: []collections.Condition{{Field: fieldID, Op: op, Value: rule.Value}}})
		return err == nil
	}
	containsRule := func(list []SavedViewFilterRule, rule SavedViewFilterRule) bool {
		for _, existing := range list {
			if existing.Field == rule.Field && existing.Op == rule.Op && existing.Value == rule.Value {
				return true
			}
		}
		return false
	}
	merged := submitted
	for _, rule := range stored.Filters {
		if !restricted(strings.TrimSpace(rule.Field)) || !ruleExists(rule) {
			continue
		}
		if strings.TrimSpace(rule.Op) == "" {
			rule.Op = "eq"
		}
		rule.Field = strings.TrimSpace(rule.Field)
		if !containsRule(merged.Filters, rule) {
			merged.Filters = append(merged.Filters, rule)
		}
	}
	if merged.Sort == "" && stored.Sort != "" {
		if parsed := collections.ParseSort(stored.Sort); parsed != nil {
			fid := parsed.Field
			if restricted(fid) && schemaErr == nil {
				if _, ok := fields[fid]; ok {
					if _, err := schema.ValidateQuery(collections.Query{Limit: 1, Sort: parsed}); err == nil {
						merged.Sort = stored.Sort
					}
				}
			}
		}
	}
	seenCols := make(map[string]bool, len(merged.Columns))
	for _, col := range merged.Columns {
		seenCols[col] = true
	}
	for _, rawCol := range stored.Columns {
		col := strings.TrimSpace(rawCol)
		if col == "" || seenCols[col] || !restricted(col) {
			continue
		}
		if _, ok := fields[col]; !ok {
			continue
		}
		seenCols[col] = true
		merged.Columns = append(merged.Columns, col)
	}
	return merged
}

// ownedSavedView returns the caller's own saved view by id from the store.
func (a AdminAPI) ownedSavedView(r *http.Request, definition Definition, actor, viewID string) (SavedView, bool) {
	views, err := a.SavedViews.List(r.Context(), definition.ID, actor)
	if err != nil {
		return SavedView{}, false
	}
	for _, v := range views {
		if v.ID == viewID && v.IsOwner {
			return v, true
		}
	}
	return SavedView{}, false
}

func (a AdminAPI) listSavedViews(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	if a.SavedViews == nil || a.SavedViews.DB == nil {
		api.WriteData(w, http.StatusOK, []SavedView{}, nil)
		return
	}
	actor, _ := a.viewActor(r)
	views, err := a.SavedViews.List(r.Context(), definition.ID, actor)
	if err != nil {
		api.WriteInternalError(w, r, "list saved views failed", err)
		return
	}
	for i := range views {
		views[i] = a.sanitizeViewForCaller(r, definition, views[i])
	}
	api.WriteData(w, http.StatusOK, views, nil)
}

func (a AdminAPI) createSavedView(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	if a.SavedViews == nil || a.SavedViews.DB == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "saved views storage is not configured", nil)
		return
	}
	actor, actorOK := a.viewActor(r)
	if !actorOK {
		api.WriteError(w, r, http.StatusForbidden, "authenticated user required", nil)
		return
	}
	var payload savedViewPayload
	if err := decodeLimitedJSON(w, r, maxSavedViewBodyBytes, &payload); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid saved view payload", nil)
		return
	}
	if payload.Shared && !a.allowed(r, definition, true, true) {
		api.WriteError(w, r, http.StatusForbidden, "write permission required for shared views", nil)
		return
	}
	cleanName, cleanCfg, err := a.validateSavedViewInput(r, definition, payload.Name, payload.Config)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	created, err := a.SavedViews.Create(r.Context(), SavedView{
		CollectionID: definition.ID,
		OwnerActor:   actor,
		Name:         cleanName,
		Shared:       payload.Shared,
		Config:       cleanCfg,
	})
	if errors.Is(err, ErrSavedViewLimit) {
		api.WriteError(w, r, http.StatusConflict, "saved view limit reached", nil)
		return
	}
	if err != nil {
		api.WriteInternalError(w, r, "create saved view failed", err)
		return
	}
	api.WriteData(w, http.StatusCreated, created, nil)
}

func (a AdminAPI) updateSavedView(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	if a.SavedViews == nil || a.SavedViews.DB == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "saved views storage is not configured", nil)
		return
	}
	actor, actorOK := a.viewActor(r)
	if !actorOK {
		api.WriteError(w, r, http.StatusForbidden, "authenticated user required", nil)
		return
	}
	viewID := strings.TrimSpace(r.PathValue("view_id"))
	if viewID == "" {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	var payload savedViewPayload
	if err := decodeLimitedJSON(w, r, maxSavedViewBodyBytes, &payload); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid saved view payload", nil)
		return
	}
	current, hasCurrent := a.ownedSavedView(r, definition, actor, viewID)
	if payload.Shared && !a.allowed(r, definition, true, true) {
		// Losing write permission must not force an existing shared view to be
		// silently downgraded; keep its existing shared state, but never allow
		// turning a personal view shared without write permission.
		if !hasCurrent || !current.Shared {
			api.WriteError(w, r, http.StatusForbidden, "write permission required for shared views", nil)
			return
		}
		payload.Shared = true
	}
	cleanName, cleanCfg, err := a.validateSavedViewInput(r, definition, payload.Name, payload.Config)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if hasCurrent {
		cleanCfg = a.preservedViewConfig(r, definition, current.Config, cleanCfg)
	}
	updated, err := a.SavedViews.Update(r.Context(), viewID, definition.ID, actor, cleanName, payload.Shared, cleanCfg)
	if errors.Is(err, ErrSavedViewNotFound) {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if err != nil {
		api.WriteInternalError(w, r, "update saved view failed", err)
		return
	}
	api.WriteData(w, http.StatusOK, a.sanitizeViewForCaller(r, definition, updated), nil)
}

func (a AdminAPI) deleteSavedView(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	if a.SavedViews == nil || a.SavedViews.DB == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "saved views storage is not configured", nil)
		return
	}
	actor, actorOK := a.viewActor(r)
	if !actorOK {
		api.WriteError(w, r, http.StatusForbidden, "authenticated user required", nil)
		return
	}
	viewID := strings.TrimSpace(r.PathValue("view_id"))
	if viewID == "" {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	err := a.SavedViews.Delete(r.Context(), viewID, definition.ID, actor)
	if errors.Is(err, ErrSavedViewNotFound) {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if err != nil {
		api.WriteInternalError(w, r, "delete saved view failed", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeLimitedJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}
