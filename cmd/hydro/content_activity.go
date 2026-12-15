package main

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	auditstore "github.com/hydrohq/hydrogo/internal/audit/sqlstore"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

// contentTimelineOptions wires the audit trail into a record's activity
// timeline.
type contentTimelineOptions struct {
	Activity contenttypes.ActivityReader
}

// contentActivityReader joins the audit trail into a record's activity
// timeline. It reads the same tenant-scoped store as the audit screen.
type contentActivityReader struct {
	app *serveApp
}

// ListRecordActivity returns audit events for one record target. before/after
// JSON becomes readable field changes.
func (r contentActivityReader) ListRecordActivity(ctx context.Context, target string, limit, offset int) ([]contenttypes.ActivityEntry, int, error) {
	if r.app == nil {
		return nil, 0, nil
	}
	store := auditstore.Store{DB: r.app.db, Dialect: r.app.cfg.Database.Dialect, RequireTenantScope: r.app.requireTenantScope}
	result, err := store.Explore(ctx, auditstore.ExplorerFilter{
		Target: target, Limit: limit, Offset: offset,
		// The request middleware logs every admin write as admin.request
		// with HTTP status details. Those rows are request noise on a record
		// timeline (and their "status" is an HTTP code, not the record
		// field), so the timeline shows revisions and meaningful audit events.
		ExcludeAction: "admin.request",
	})
	if err != nil {
		return nil, 0, err
	}
	entries := make([]contenttypes.ActivityEntry, 0, len(result.Events))
	for _, event := range result.Events {
		if event.Action == "admin.request" {
			continue
		}
		actor := strings.TrimSpace(event.ActorEmail)
		if actor == "" {
			actor = strings.TrimSpace(event.ActorID)
		}
		entries = append(entries, contenttypes.ActivityEntry{
			Kind: "audit", ID: event.ID, Action: event.Action, Actor: actor,
			At: parseActivityTime(event.CreatedAt), Changes: auditChanges(event.BeforeJSON, event.AfterJSON),
		})
	}
	return entries, result.Total, nil
}

// auditChanges compares the before/after snapshots of one audit event.
func auditChanges(beforeJSON, afterJSON string) []contenttypes.ActivityChange {
	before := decodeActivityData(beforeJSON)
	after := decodeActivityData(afterJSON)
	keys := make(map[string]struct{}, len(before)+len(after))
	for key := range before {
		keys[key] = struct{}{}
	}
	for key := range after {
		keys[key] = struct{}{}
	}
	changes := make([]contenttypes.ActivityChange, 0, len(keys))
	for key := range keys {
		from, to := before[key], after[key]
		fromJSON, _ := json.Marshal(from)
		toJSON, _ := json.Marshal(to)
		if string(fromJSON) == string(toJSON) {
			continue
		}
		changes = append(changes, contenttypes.ActivityChange{Field: key, From: from, To: to})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Field < changes[j].Field })
	return changes
}

func decodeActivityData(raw string) map[string]any {
	data := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return data
	}
	_ = json.Unmarshal([]byte(raw), &data)
	return data
}

// parseActivityTime accepts the timestamp shapes the drivers return.
func parseActivityTime(raw string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05", "2006-01-02 15:04:05.999999999"} {
		if parsed, err := time.Parse(layout, strings.TrimSpace(raw)); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}

// registerContentActivity returns the timeline option for the admin content
// API, wired to the audit trail.
func (a *serveApp) contentTimeline() contentTimelineOptions {
	return contentTimelineOptions{Activity: contentActivityReader{app: a}}
}
