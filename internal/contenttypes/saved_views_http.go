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
		if !ok || !field.Filterable || hidden[fieldID] || field.Private {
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
			if !ok || hidden[parsedSort.Field] || sf.Private || sf.Encrypted {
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
		if !ok || hidden[col] || f.Private {
			return "", SavedViewConfig{}, errors.New("invalid or unauthorized column")
		}
		seenCols[col] = true
		out.Columns = append(out.Columns, col)
	}

	return cleanName, out, nil
}

// sanitizeViewForCaller strips any filters, sort, or columns from a shared view
// that reference fields the current caller cannot read.
func (a AdminAPI) sanitizeViewForCaller(r *http.Request, definition Definition, view SavedView) SavedView {
	hidden := make(map[string]bool)
	for _, hf := range a.hiddenFields(r, definition) {
		hidden[hf.ID] = true
	}
	for _, f := range definition.Fields {
		if f.Private {
			hidden[f.ID] = true
		}
	}
	if len(hidden) == 0 {
		return view
	}
	var safeFilters []SavedViewFilterRule
	for _, rule := range view.Config.Filters {
		if !hidden[rule.Field] {
			safeFilters = append(safeFilters, rule)
		}
	}
	var safeCols []string
	for _, col := range view.Config.Columns {
		if !hidden[col] {
			safeCols = append(safeCols, col)
		}
	}
	if s := collections.ParseSort(view.Config.Sort); s != nil && hidden[s.Field] {
		view.Config.Sort = ""
	}
	view.Config.Filters = safeFilters
	view.Config.Columns = safeCols
	return view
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
	if payload.Shared && !a.allowed(r, definition, true, true) {
		api.WriteError(w, r, http.StatusForbidden, "write permission required for shared views", nil)
		return
	}
	cleanName, cleanCfg, err := a.validateSavedViewInput(r, definition, payload.Name, payload.Config)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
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
	api.WriteData(w, http.StatusOK, updated, nil)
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
