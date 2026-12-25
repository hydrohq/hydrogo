package contenttypes

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/router"
)

func (a AdminAPI) noteRoutes(record string) []router.Route {
	entries := []struct {
		pattern string
		handler func(AdminAPI, http.ResponseWriter, *http.Request)
	}{
		{"GET " + record + "/notes", AdminAPI.listNotes},
		{"POST " + record + "/notes", AdminAPI.createNote},
		{"PATCH " + record + "/notes/{note_id}", AdminAPI.updateNote},
		{"DELETE " + record + "/notes/{note_id}", AdminAPI.deleteNote},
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

func (a AdminAPI) guardNoteRecord(w http.ResponseWriter, r *http.Request, write bool) (Definition, string, bool) {
	if a.Notes == nil {
		api.WriteError(w, r, http.StatusNotImplemented, "notes are not configured", nil)
		return Definition{}, "", false
	}
	definition, _, ok := a.resolve(w, r, false)
	if !ok {
		return Definition{}, "", false
	}
	if write && !a.allowed(r, definition, true, true) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return Definition{}, "", false
	}
	recordID := r.PathValue("id")
	if subject, restricted := a.restriction(r, definition); restricted && !a.owns(r.Context(), definition, subject, recordID) {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return Definition{}, "", false
	}
	if _, err := a.Service.GetRecord(r.Context(), definition.ID, recordID); err != nil {
		writeServiceError(w, r, err, collections.Schema{})
		return Definition{}, "", false
	}
	return definition, recordID, true
}

func (a AdminAPI) isNoteAdmin(r *http.Request) bool {
	if user := auth.UserFromContext(r.Context()); user != nil && user.Role == auth.RoleAdmin {
		return true
	}
	return a.Can != nil && a.Can(r, auth.PermissionContentWrite)
}

func normalizeDueAt(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", true
	}
	if t, err := time.Parse(time.RFC3339, trimmed); err == nil {
		return t.UTC().Format(time.RFC3339), true
	}
	if t, err := time.Parse("2006-01-02", trimmed); err == nil {
		return t.UTC().Format(time.RFC3339), true
	}
	return "", false
}

func (a AdminAPI) listNotes(w http.ResponseWriter, r *http.Request) {
	definition, recordID, ok := a.guardNoteRecord(w, r, false)
	if !ok {
		return
	}
	limit, offset := 50, 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 1 && v <= MaxNotesLimit {
			limit = v
		}
	}
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 && v <= collections.MaxListOffset {
			offset = v
		}
	}
	notes, total, err := a.Notes.List(r.Context(), definition.ID, recordID, limit, offset)
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "failed to load notes", nil)
		return
	}
	api.WriteData(w, http.StatusOK, notes, map[string]any{
		"total":    total,
		"has_more": offset+len(notes) < total,
	})
}

func (a AdminAPI) createNote(w http.ResponseWriter, r *http.Request) {
	definition, recordID, ok := a.guardNoteRecord(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Body          string   `json:"body"`
		Pinned        bool     `json:"pinned"`
		AssigneeID    string   `json:"assignee_id"`
		DueAt         string   `json:"due_at"`
		AttachmentIDs []string `json:"attachment_ids"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	body := strings.TrimSpace(input.Body)
	if body == "" || len([]rune(body)) > MaxNoteBodyChars {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "note body is required and must be at most 10000 characters", map[string]string{"body": "invalid"})
		return
	}
	dueAt, dueOK := normalizeDueAt(input.DueAt)
	if !dueOK {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "invalid due_at date", map[string]string{"due_at": "expected RFC3339 or YYYY-MM-DD"})
		return
	}
	assignee := strings.TrimSpace(input.AssigneeID)
	if len(assignee) > 255 {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "assignee_id too long", map[string]string{"assignee_id": "invalid"})
		return
	}

	var refs []NoteAttachmentRef
	if len(input.AttachmentIDs) > 0 {
		if a.Attachments.DB == nil {
			api.WriteError(w, r, http.StatusUnprocessableEntity, "attachments are not configured", map[string]string{"attachment_ids": "unavailable"})
			return
		}
		for _, attID := range input.AttachmentIDs {
			attID = strings.TrimSpace(attID)
			if attID == "" {
				continue
			}
			meta, err := a.Attachments.Get(r.Context(), definition.ID, recordID, attID)
			if err != nil || meta.ContentType != definition.ID || meta.RecordID != recordID {
				api.WriteError(w, r, http.StatusUnprocessableEntity, "attachment does not belong to this record", map[string]string{"attachment_ids": attID})
				return
			}
			refs = append(refs, NoteAttachmentRef{ID: meta.ID, Filename: meta.Filename})
		}
	}

	actor := a.actor(r)
	mentions := extractMentions(body)
	created, err := a.Notes.Create(r.Context(), RecordNote{
		CollectionID: definition.ID,
		RecordID:     recordID,
		AuthorActor:  actor,
		Body:         body,
		Attachments:  refs,
		Mentions:     mentions,
		Pinned:       input.Pinned,
		AssigneeID:   assignee,
		DueAt:        dueAt,
	})
	if err != nil {
		api.WriteError(w, r, http.StatusInternalServerError, "failed to create note", nil)
		return
	}

	if a.NoteEvents != nil {
		payload := map[string]any{
			"collection":  definition.ID,
			"record_id":   recordID,
			"note_id":     created.ID,
			"author":      actor,
			"mentions":    mentions,
			"assignee_id": assignee,
			"due_at":      dueAt,
		}
		_ = a.NoteEvents.EmitNoteEvent(r.Context(), "content.note_added", definition.ID+"/"+recordID, payload)
		if assignee != "" || len(mentions) > 0 {
			_ = a.NoteEvents.EmitNoteEvent(r.Context(), "content.note_assigned", definition.ID+"/"+recordID, payload)
		}
	}
	if a.Audit != nil {
		afterJSON, _ := json.Marshal(map[string]any{
			"note_id":     created.ID,
			"author":      actor,
			"pinned":      created.Pinned,
			"assignee_id": created.AssigneeID,
		})
		_ = a.Audit.RecordDetails(r.Context(), "content.note.create", definition.ID+"/"+recordID, nil, afterJSON)
	}
	api.WriteData(w, http.StatusCreated, created, nil)
}

func (a AdminAPI) updateNote(w http.ResponseWriter, r *http.Request) {
	definition, recordID, ok := a.guardNoteRecord(w, r, true)
	if !ok {
		return
	}
	noteID := r.PathValue("note_id")
	existing, err := a.Notes.Get(r.Context(), definition.ID, recordID, noteID)
	if err != nil {
		if errors.Is(err, ErrNoteNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "note not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to load note", nil)
		return
	}
	var input struct {
		Body       *string `json:"body"`
		Pinned     *bool   `json:"pinned"`
		AssigneeID *string `json:"assignee_id"`
		DueAt      *string `json:"due_at"`
		Completed  *bool   `json:"completed"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	actor := a.actor(r)
	isAuthor := actor != "" && existing.AuthorActor == actor
	isAssignee := actor != "" && existing.AssigneeID != "" && existing.AssigneeID == actor
	isAdmin := a.isNoteAdmin(r)

	editsContent := input.Body != nil || input.Pinned != nil || input.AssigneeID != nil || input.DueAt != nil
	if editsContent && !isAuthor && !isAdmin {
		api.WriteError(w, r, http.StatusForbidden, "only the author or an admin may edit this note", nil)
		return
	}
	if input.Completed != nil && !isAuthor && !isAssignee && !isAdmin {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}

	prevAssignee := existing.AssigneeID
	if input.Body != nil {
		body := strings.TrimSpace(*input.Body)
		if body == "" || len([]rune(body)) > MaxNoteBodyChars {
			api.WriteError(w, r, http.StatusUnprocessableEntity, "note body is required and must be at most 10000 characters", map[string]string{"body": "invalid"})
			return
		}
		existing.Body = body
		existing.Mentions = extractMentions(body)
	}
	if input.Pinned != nil {
		existing.Pinned = *input.Pinned
	}
	if input.AssigneeID != nil {
		existing.AssigneeID = strings.TrimSpace(*input.AssigneeID)
	}
	if input.DueAt != nil {
		dueAt, dueOK := normalizeDueAt(*input.DueAt)
		if !dueOK {
			api.WriteError(w, r, http.StatusUnprocessableEntity, "invalid due_at date", map[string]string{"due_at": "expected RFC3339 or YYYY-MM-DD"})
			return
		}
		existing.DueAt = dueAt
	}
	if input.Completed != nil {
		if *input.Completed {
			existing.CompletedAt = time.Now().UTC().Format(time.RFC3339)
		} else {
			existing.CompletedAt = ""
		}
	}

	updated, err := a.Notes.Update(r.Context(), existing)
	if err != nil {
		if errors.Is(err, ErrNoteNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "note not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to update note", nil)
		return
	}
	if a.NoteEvents != nil && updated.AssigneeID != "" && updated.AssigneeID != prevAssignee {
		_ = a.NoteEvents.EmitNoteEvent(r.Context(), "content.note_assigned", definition.ID+"/"+recordID, map[string]any{
			"collection":  definition.ID,
			"record_id":   recordID,
			"note_id":     updated.ID,
			"author":      actor,
			"mentions":    updated.Mentions,
			"assignee_id": updated.AssigneeID,
			"due_at":      updated.DueAt,
		})
	}
	api.WriteData(w, http.StatusOK, updated, nil)
}

func (a AdminAPI) deleteNote(w http.ResponseWriter, r *http.Request) {
	definition, recordID, ok := a.guardNoteRecord(w, r, true)
	if !ok {
		return
	}
	noteID := r.PathValue("note_id")
	existing, err := a.Notes.Get(r.Context(), definition.ID, recordID, noteID)
	if err != nil {
		if errors.Is(err, ErrNoteNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "note not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to load note", nil)
		return
	}
	actor := a.actor(r)
	if !(actor != "" && existing.AuthorActor == actor) && !a.isNoteAdmin(r) {
		api.WriteError(w, r, http.StatusForbidden, "only the author or an admin may delete this note", nil)
		return
	}
	if err := a.Notes.Delete(r.Context(), definition.ID, recordID, noteID); err != nil {
		if errors.Is(err, ErrNoteNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "note not found", nil)
			return
		}
		api.WriteError(w, r, http.StatusInternalServerError, "failed to delete note", nil)
		return
	}
	if a.Audit != nil {
		afterJSON, _ := json.Marshal(map[string]any{"note_id": noteID, "actor": actor})
		_ = a.Audit.RecordDetails(r.Context(), "content.note.delete", definition.ID+"/"+recordID, nil, afterJSON)
	}
	w.WriteHeader(http.StatusNoContent)
}
