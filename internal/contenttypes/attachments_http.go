package contenttypes

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/tenant"
)

const maxAttachmentBytes int64 = 25 << 20 // 25 MiB

func (a AdminAPI) ListAttachments(w http.ResponseWriter, r *http.Request) {
	def, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(r.PathValue("id"))
	if _, err := a.Service.GetRecord(r.Context(), def.ID, recordID); err != nil {
		schema, _ := def.Schema()
		writeServiceError(w, r, err, schema)
		return
	}
	listAttachmentsCommon(w, r, a.Attachments, def, recordID, func(f Field) bool {
		return a.fieldReadable(r, f)
	})
}

func (a AdminAPI) UploadAttachment(w http.ResponseWriter, r *http.Request) {
	def, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(r.PathValue("id"))
	if _, err := a.Service.GetRecord(r.Context(), def.ID, recordID); err != nil {
		schema, _ := def.Schema()
		writeServiceError(w, r, err, schema)
		return
	}
	actor := ""
	if a.Actor != nil {
		actor = a.Actor(r)
	}
	uploadAttachmentCommon(w, r, a.Attachments, a.AttachmentBlobs, def, recordID, actor, func(f Field) bool {
		return a.fieldWritable(r, f)
	})
}

func (a AdminAPI) DownloadAttachment(w http.ResponseWriter, r *http.Request) {
	def, _, ok := a.resolve(w, r, false)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(r.PathValue("id"))
	if _, err := a.Service.GetRecord(r.Context(), def.ID, recordID); err != nil {
		schema, _ := def.Schema()
		writeServiceError(w, r, err, schema)
		return
	}
	downloadAttachmentCommon(w, r, a.Attachments, a.AttachmentBlobs, def, recordID, func(f Field) bool {
		return a.fieldReadable(r, f)
	})
}

func (a AdminAPI) DeleteAttachment(w http.ResponseWriter, r *http.Request) {
	def, _, ok := a.resolve(w, r, true)
	if !ok {
		return
	}
	recordID := strings.TrimSpace(r.PathValue("id"))
	if _, err := a.Service.GetRecord(r.Context(), def.ID, recordID); err != nil {
		schema, _ := def.Schema()
		writeServiceError(w, r, err, schema)
		return
	}
	deleteAttachmentCommon(w, r, a.Attachments, a.AttachmentBlobs, def, recordID, func(f Field) bool {
		return a.fieldWritable(r, f)
	})
}

// Public-route equivalents (/api/v1/content/{type}/{id}/attachments...):
// Never unauthenticated; requires configured access_rules + authorized principal.

func (p PublicAPI) authorizeAttachmentAccess(w http.ResponseWriter, r *http.Request, write bool) (Definition, collections.Record, Principal, bool) {
	p = p.forRequest(r)
	def, ok := p.definition(r.PathValue("type"))
	if !ok {
		api.WriteError(w, r, http.StatusNotFound, "not found", nil)
		return Definition{}, collections.Record{}, Principal{}, false
	}
	principal := p.principal(r)
	if principal.Anonymous {
		api.WriteError(w, r, http.StatusUnauthorized, "authentication required", nil)
		return Definition{}, collections.Record{}, Principal{}, false
	}
	if def.AccessRules == nil && !principal.IsAdmin {
		api.WriteError(w, r, http.StatusForbidden, "private attachments require access rules", nil)
		return Definition{}, collections.Record{}, Principal{}, false
	}
	recordID := strings.TrimSpace(r.PathValue("id"))
	rec, err := p.Service.GetRecord(r.Context(), def.ID, recordID)
	if err != nil {
		schema, _ := def.Schema()
		writeServiceError(w, r, err, schema)
		return Definition{}, collections.Record{}, Principal{}, false
	}
	if !principal.IsAdmin {
		rule := ""
		if def.AccessRules != nil {
			if write {
				rule = def.AccessRules.Update
			} else {
				rule = def.AccessRules.Read
			}
		}
		allowed, ruleErr := EvaluateRule(rule, principal, rec.Data, false)
		if ruleErr != nil || !allowed {
			api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
			return Definition{}, collections.Record{}, Principal{}, false
		}
	}
	return def, rec, principal, true
}

func (p PublicAPI) ListAttachments(w http.ResponseWriter, r *http.Request) {
	def, rec, principal, ok := p.authorizeAttachmentAccess(w, r, false)
	if !ok {
		return
	}
	listAttachmentsCommon(w, r, p.Attachments, def, rec.ID, func(f Field) bool {
		return publicFieldReadable(principal, f)
	})
}

func (p PublicAPI) UploadAttachment(w http.ResponseWriter, r *http.Request) {
	def, rec, principal, ok := p.authorizeAttachmentAccess(w, r, true)
	if !ok {
		return
	}
	actor := principal.Email
	if actor == "" {
		actor = principal.ID
	}
	uploadAttachmentCommon(w, r, p.Attachments, p.AttachmentBlobs, def, rec.ID, actor, func(f Field) bool {
		return publicFieldWritable(principal, f)
	})
}

func (p PublicAPI) DownloadAttachment(w http.ResponseWriter, r *http.Request) {
	def, rec, principal, ok := p.authorizeAttachmentAccess(w, r, false)
	if !ok {
		return
	}
	downloadAttachmentCommon(w, r, p.Attachments, p.AttachmentBlobs, def, rec.ID, func(f Field) bool {
		return publicFieldReadable(principal, f)
	})
}

func (p PublicAPI) DeleteAttachment(w http.ResponseWriter, r *http.Request) {
	def, rec, principal, ok := p.authorizeAttachmentAccess(w, r, true)
	if !ok {
		return
	}
	deleteAttachmentCommon(w, r, p.Attachments, p.AttachmentBlobs, def, rec.ID, func(f Field) bool {
		return publicFieldWritable(principal, f)
	})
}

func publicFieldReadable(principal Principal, f Field) bool {
	if principal.IsAdmin {
		return true
	}
	perm := strings.TrimSpace(f.ReadPermission)
	if perm == "" {
		perm = strings.TrimSpace(f.Permission)
	}
	if perm == "" {
		return true
	}
	return strings.TrimSpace(principal.Role) != "" && strings.EqualFold(strings.TrimSpace(principal.Role), perm)
}

func publicFieldWritable(principal Principal, f Field) bool {
	if f.ReadOnly {
		return false
	}
	if principal.IsAdmin {
		return true
	}
	perm := strings.TrimSpace(f.WritePermission)
	if perm == "" {
		perm = strings.TrimSpace(f.Permission)
	}
	if perm == "" {
		return true
	}
	return strings.TrimSpace(principal.Role) != "" && strings.EqualFold(strings.TrimSpace(principal.Role), perm)
}

func findAttachmentField(def Definition, fieldID string) (Field, bool) {
	for _, f := range def.Fields {
		if f.ID == fieldID && f.Kind == "attachment" {
			return f, true
		}
	}
	return Field{}, false
}

func listAttachmentsCommon(w http.ResponseWriter, r *http.Request, store AttachmentStore, def Definition, recordID string, canRead func(Field) bool) {
	if store.DB == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "attachments storage is not configured", nil)
		return
	}
	all, err := store.ListByRecord(r.Context(), def.ID, recordID)
	if err != nil {
		api.WriteInternalError(w, r, "list attachments failed", err)
		return
	}
	fieldFilter := strings.TrimSpace(r.URL.Query().Get("field_id"))
	visible := make([]Attachment, 0, len(all))
	for _, item := range all {
		if fieldFilter != "" && item.FieldID != fieldFilter {
			continue
		}
		f, ok := findAttachmentField(def, item.FieldID)
		if !ok || !canRead(f) {
			continue
		}
		visible = append(visible, item)
	}
	api.WriteData(w, http.StatusOK, visible, nil)
}

func uploadAttachmentCommon(w http.ResponseWriter, r *http.Request, store AttachmentStore, blobs AttachmentBlobStore, def Definition, recordID, actor string, canWrite func(Field) bool) {
	if store.DB == nil || blobs == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "attachments storage is not configured", nil)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentBytes+4096)
	// #nosec G120 -- r.Body is bounded on the line above via http.MaxBytesReader
	if err := r.ParseMultipartForm(maxAttachmentBytes); err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "invalid or oversized multipart attachment", nil)
		return
	}
	fieldID := strings.TrimSpace(r.FormValue("field_id"))
	if fieldID == "" {
		fieldID = strings.TrimSpace(r.URL.Query().Get("field_id"))
	}
	field, ok := findAttachmentField(def, fieldID)
	if !ok {
		api.WriteValidation(w, r, map[string]string{"field_id": "must name an attachment field"})
		return
	}
	if !canWrite(field) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		api.WriteValidation(w, r, map[string]string{"file": "required"})
		return
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxAttachmentBytes+1))
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, "failed to read attachment", nil)
		return
	}
	if int64(len(data)) > maxAttachmentBytes || len(data) == 0 {
		api.WriteError(w, r, http.StatusBadRequest, "attachment size out of bounds", nil)
		return
	}
	safeName := sanitizeAttachmentFilename(header.Filename)
	mimeType := http.DetectContentType(data)
	attID := newAttachmentID()
	tid := "default"
	if sc, scErr := tenant.FromContext(r.Context()); scErr == nil && strings.TrimSpace(sc.TenantID) != "" {
		tid = sc.TenantID
	}
	storageKey := "attachments/" + tid + "/" + def.ID + "/" + recordID + "/" + attID + "_" + safeName
	if err := blobs.Put(r.Context(), storageKey, bytes.NewReader(data), int64(len(data)), mimeType); err != nil {
		api.WriteInternalError(w, r, "store attachment blob failed", err)
		return
	}
	saved, err := store.Create(r.Context(), Attachment{
		ID:          attID,
		ContentType: def.ID,
		RecordID:    recordID,
		FieldID:     fieldID,
		StorageKey:  storageKey,
		Filename:    safeName,
		MimeType:    mimeType,
		SizeBytes:   int64(len(data)),
		Visibility:  "private",
		CreatedBy:   actor,
	})
	if err != nil {
		if delErr := blobs.Delete(context.WithoutCancel(r.Context()), storageKey); delErr != nil {
			slog.Default().WarnContext(r.Context(), "cleanup orphaned attachment blob failed", slog.String("key", storageKey), slog.Any("error", delErr))
		}
		api.WriteInternalError(w, r, "save attachment metadata failed", err)
		return
	}
	api.WriteData(w, http.StatusCreated, saved, nil)
}

func downloadAttachmentCommon(w http.ResponseWriter, r *http.Request, store AttachmentStore, blobs AttachmentBlobStore, def Definition, recordID string, canRead func(Field) bool) {
	if store.DB == nil || blobs == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "attachments storage is not configured", nil)
		return
	}
	attID := strings.TrimSpace(r.PathValue("att_id"))
	att, err := store.Get(r.Context(), def.ID, recordID, attID)
	if err != nil {
		if errors.Is(err, ErrAttachmentNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "attachment not found", nil)
			return
		}
		api.WriteInternalError(w, r, "load attachment failed", err)
		return
	}
	field, ok := findAttachmentField(def, att.FieldID)
	if !ok || !canRead(field) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	reader, err := blobs.Get(r.Context(), att.StorageKey)
	if err != nil {
		api.WriteError(w, r, http.StatusNotFound, "attachment blob not found", nil)
		return
	}
	defer reader.Close()

	w.Header().Set("Content-Type", att.MimeType)
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": att.Filename}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	if _, copyErr := io.Copy(w, reader); copyErr != nil {
		slog.Default().WarnContext(r.Context(), "stream attachment failed", slog.Any("error", copyErr))
	}
}

func deleteAttachmentCommon(w http.ResponseWriter, r *http.Request, store AttachmentStore, blobs AttachmentBlobStore, def Definition, recordID string, canWrite func(Field) bool) {
	if store.DB == nil || blobs == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "attachments storage is not configured", nil)
		return
	}
	attID := strings.TrimSpace(r.PathValue("att_id"))
	existing, err := store.Get(r.Context(), def.ID, recordID, attID)
	if err != nil {
		if errors.Is(err, ErrAttachmentNotFound) {
			api.WriteError(w, r, http.StatusNotFound, "attachment not found", nil)
			return
		}
		api.WriteInternalError(w, r, "load attachment failed", err)
		return
	}
	field, ok := findAttachmentField(def, existing.FieldID)
	if !ok || !canWrite(field) {
		api.WriteError(w, r, http.StatusForbidden, "forbidden", nil)
		return
	}
	if _, err := store.Delete(r.Context(), def.ID, recordID, attID); err != nil {
		api.WriteInternalError(w, r, "delete attachment failed", err)
		return
	}
	if delErr := blobs.Delete(r.Context(), existing.StorageKey); delErr != nil {
		slog.Default().WarnContext(r.Context(), "delete attachment blob failed", slog.String("key", existing.StorageKey), slog.Any("error", delErr))
	}
	w.WriteHeader(http.StatusNoContent)
}

func sanitizeAttachmentFilename(name string) string {
	base := filepath.Base(strings.TrimSpace(name))
	base = strings.NewReplacer("/", "_", "\\", "_", "..", "_", "\"", "", "\r", "", "\n", "").Replace(base)
	if base == "" || base == "." {
		return "attachment.bin"
	}
	return base
}
