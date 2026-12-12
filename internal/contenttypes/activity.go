package contenttypes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
)

// ActivityChange is one field change on a record, with the field's label so a
// client can render "Status: draft → approved" without its own schema.
type ActivityChange struct {
	Field string `json:"field"`
	Label string `json:"label,omitempty"`
	From  any    `json:"from,omitempty"`
	To    any    `json:"to,omitempty"`
}

// ActivityEntry is one event on a record's timeline: a stored revision or an
// audit event.
type ActivityEntry struct {
	Kind    string           `json:"kind"`
	ID      string           `json:"id,omitempty"`
	Action  string           `json:"action"`
	Actor   string           `json:"actor,omitempty"`
	At      time.Time        `json:"at"`
	Version int              `json:"version,omitempty"`
	Changes []ActivityChange `json:"changes,omitempty"`
}

// ActivityReader supplies audit events for a record target ("type/id"). Its
// entries may be returned in any order; the handler sorts them. It is wired
// by the app; nil leaves the timeline revision-only.
type ActivityReader interface {
	ListRecordActivity(ctx context.Context, target string, limit, offset int) ([]ActivityEntry, int, error)
}

const (
	maxActivityLimit = 50
	// maxActivityFetch bounds how much of the timeline a single page may read.
	// The merged list is built in memory, so deeper offsets are refused rather
	// than silently returning an empty page that claims more history.
	maxActivityFetch = 400
)

// activity answers a record's unified timeline.
//
//	GET /api/v1/admin/content/{type}/{id}/activity?limit=&offset=
func (a AdminAPI) activity(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, id); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	limit, offset, ok := activityPage(r)
	if !ok {
		api.WriteError(w, r, http.StatusBadRequest, "invalid activity query", nil)
		return
	}
	entries, hasMore, err := a.recordActivity(r, definition, id, limit, offset)
	if err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	api.WriteData(w, http.StatusOK, entries, map[string]any{"has_more": hasMore})
}

func activityPage(r *http.Request) (int, int, bool) {
	limit, offset := 20, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > maxActivityLimit {
			return 0, 0, false
		}
		limit = value
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 || value > collections.MaxListOffset {
			return 0, 0, false
		}
		offset = value
	}
	// The page is cut out of an in-memory merge of at most maxActivityFetch
	// entries. An offset past that window could never be filled, so reject it
	// instead of answering an empty page with has_more set.
	if offset > maxActivityFetch-limit {
		return 0, 0, false
	}
	return limit, offset, true
}

// recordActivity merges revisions and audit events into one newest-first page.
// Changes to fields the caller may not read are dropped here, for audit and
// revision entries alike, so no field-level read permission leaks through the
// timeline.
func (a AdminAPI) recordActivity(r *http.Request, definition Definition, id string, limit, offset int) ([]ActivityEntry, bool, error) {
	fetch := offset + limit
	if fetch > maxActivityFetch {
		fetch = maxActivityFetch
	}
	var merged []ActivityEntry
	if definition.Revisions {
		revisions, err := a.Service.ListRevisions(r.Context(), definition.ID, id, collections.MaxRevisionsPerRecord)
		if err != nil {
			return nil, false, err
		}
		merged = append(merged, revisionActivity(definition, revisions)...)
	}
	auditMore := false
	if a.Activity != nil {
		events, total, err := a.Activity.ListRecordActivity(r.Context(), definition.ID+"/"+id, fetch, 0)
		if err != nil {
			return nil, false, err
		}
		merged = append(merged, events...)
		auditMore = total > len(events)
	}
	for index := range merged {
		merged[index].Changes = a.readableChanges(r, definition, merged[index].Changes)
	}
	sort.SliceStable(merged, func(i, j int) bool {
		if merged[i].At.Equal(merged[j].At) {
			return merged[i].Kind < merged[j].Kind
		}
		return merged[i].At.After(merged[j].At)
	})
	if offset >= len(merged) {
		// Every source is exhausted: this is the last page, not a truncated one.
		return []ActivityEntry{}, false, nil
	}
	end := offset + limit
	hasMore := auditMore
	if end < len(merged) {
		end = offset + limit
		hasMore = true
	} else {
		end = len(merged)
	}
	// A page that reaches the fetch window cannot be continued.
	if end >= maxActivityFetch {
		hasMore = false
	}
	return merged[offset:end], hasMore, nil
}

// readableChanges keeps only changes to fields this caller may read. Unknown
// fields are dropped too: the timeline must not become a side channel for
// values a direct record read would hide.
func (a AdminAPI) readableChanges(r *http.Request, definition Definition, changes []ActivityChange) []ActivityChange {
	if len(changes) == 0 {
		return nil
	}
	visible := make([]ActivityChange, 0, len(changes))
	for _, change := range changes {
		field, found := fieldByID(definition, change.Field)
		if !found || !a.fieldReadable(r, field) {
			continue
		}
		if change.Label == "" {
			change.Label = field.Label
		}
		visible = append(visible, change)
	}
	return visible
}

// revisionActivity turns stored revisions into timeline entries with readable
// field diffs. Revisions are newest first, so the older neighbour is the
// previous state.
func revisionActivity(definition Definition, revisions []collections.Revision) []ActivityEntry {
	entries := make([]ActivityEntry, 0, len(revisions))
	for index, revision := range revisions {
		var previous map[string]any
		if index+1 < len(revisions) {
			previous = revisions[index+1].Data
		}
		changes := diffData(definition, previous, revision.Data)
		action := "updated"
		if revision.Version <= 1 || previous == nil {
			action = "created"
		} else if definition.States != nil && changed(changes, definition.States.Field) {
			action = "state"
		}
		entries = append(entries, ActivityEntry{
			Kind: "revision", Action: action, Actor: revision.Actor, At: revision.CreatedAt,
			Version: revision.Version, Changes: changes,
		})
	}
	return entries
}

func changed(changes []ActivityChange, field string) bool {
	for _, change := range changes {
		if change.Field == field {
			return true
		}
	}
	return false
}

// diffData lists the fields whose value differs between two record snapshots.
func diffData(definition Definition, before, after map[string]any) []ActivityChange {
	keys := make(map[string]struct{}, len(before)+len(after))
	for key := range before {
		keys[key] = struct{}{}
	}
	for key := range after {
		keys[key] = struct{}{}
	}
	changes := make([]ActivityChange, 0, len(keys))
	for key := range keys {
		from, to := before[key], after[key]
		if sameValue(from, to) {
			continue
		}
		change := ActivityChange{Field: key, From: from, To: to}
		if field, found := fieldByID(definition, key); found {
			change.Label = field.Label
		}
		changes = append(changes, change)
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })
	return changes
}

func sameValue(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return fmt.Sprint(left) == fmt.Sprint(right)
	}
	return string(leftJSON) == string(rightJSON)
}
