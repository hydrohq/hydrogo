package contenttypes

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/router"
)

// CommunicationEntry is a redacted outbound notification tied to a record.
type CommunicationEntry struct {
	ID              string `json:"id"`
	Channel         string `json:"channel"`
	Direction       string `json:"direction,omitempty"`
	Status          string `json:"status"`
	RecipientMasked string `json:"recipient_masked"`
	Subject         string `json:"subject,omitempty"`
	Snippet         string `json:"snippet,omitempty"`
	TemplateKey     string `json:"template_key,omitempty"`
	Category        string `json:"category,omitempty"`
	Attempts        int    `json:"attempts"`
	LastError       string `json:"last_error,omitempty"`
	Timestamp       string `json:"timestamp"`
	CanRetry        bool   `json:"can_retry"`
}

// CommunicationStore lists and retries outbound notifications correlated with a
// collection record. Implemented in cmd/hydro over internal/notify.OutboxStore.
type CommunicationStore interface {
	ListRecordCommunications(ctx context.Context, collectionID, recordID string, limit, offset int) ([]CommunicationEntry, int, error)
	RetryRecordCommunication(ctx context.Context, collectionID, recordID, id string) error
}

func (a AdminAPI) commRoutes(record string) []router.Route {
	entries := []struct {
		pattern string
		handler func(AdminAPI, http.ResponseWriter, *http.Request)
	}{
		{"GET " + record + "/communications", AdminAPI.listCommunications},
		{"POST " + record + "/communications/{comm_id}/retry", AdminAPI.retryCommunication},
	}
	routes := make([]router.Route, 0, len(entries))
	for _, entry := range entries {
		fn := entry.handler
		routes = append(routes, router.Route{
			Pattern: entry.pattern,
			Access:  router.Protected,
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				fn(a.forRequest(r), w, r)
			}),
		})
	}
	return routes
}

func (a AdminAPI) listCommunications(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	recordID := r.PathValue("id")
	if subject, restricted := a.restriction(r, definition); restricted && !a.owns(r.Context(), definition, subject, recordID) {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, recordID); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if a.Communications == nil {
		api.WriteData(w, http.StatusOK, []CommunicationEntry{}, map[string]any{"total": 0, "has_more": false})
		return
	}
	limit, offset := 20, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= 100 {
			limit = v
		}
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= collections.MaxListOffset {
			offset = v
		}
	}
	items, total, err := a.Communications.ListRecordCommunications(r.Context(), definition.ID, recordID, limit, offset)
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "failed to load communications", nil)
		return
	}
	if items == nil {
		items = []CommunicationEntry{}
	}
	api.WriteData(w, http.StatusOK, items, map[string]any{
		"total":    total,
		"has_more": offset+len(items) < total,
	})
}

func (a AdminAPI) retryCommunication(w http.ResponseWriter, r *http.Request) {
	definition, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	recordID := r.PathValue("id")
	commID := r.PathValue("comm_id")
	if subject, restricted := a.restriction(r, definition); restricted && !a.owns(r.Context(), definition, subject, recordID) {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return
	}
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, recordID); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return
	}
	if a.Communications == nil {
		api.WriteError(w, r, http.StatusNotImplemented, "communications are not configured", nil)
		return
	}
	if err := a.Communications.RetryRecordCommunication(r.Context(), definition.ID, recordID, commID); err != nil {
		api.WriteError(w, r, http.StatusNotFound, "communication not found or not retryable", nil)
		return
	}
	if a.Audit != nil {
		afterJSON, _ := json.Marshal(map[string]any{
			"comm_id": commID,
			"actor":   a.actor(r),
			"at":      time.Now().UTC().Format(time.RFC3339Nano),
		})
		_ = a.Audit.RecordDetails(r.Context(), "content.communication.retry", definition.ID+"/"+recordID, nil, afterJSON)
	}
	api.WriteData(w, http.StatusOK, map[string]any{"id": commID, "status": "queued"}, nil)
}
