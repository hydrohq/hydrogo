package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

func normalizeDefinitionMeta(id string, def workflows.Definition, enabled bool) workflows.Definition {
	def.ID = strings.TrimSpace(id)
	def.Name = strings.TrimSpace(def.Name)
	def.Description = strings.TrimSpace(def.Description)
	enabledCopy := enabled
	def.Enabled = &enabledCopy
	return def
}

func scanStoredDefinition(scanner rowScanner, out *workflows.StoredDefinition) error {
	var draftRaw string
	var publishedRaw sql.NullString
	var created, updated, publishedAt any
	if err := scanner.Scan(
		&out.TenantID, &out.ID, &out.Name, &out.Description, &out.Enabled,
		&draftRaw, &publishedRaw, &out.PublishedVersion, &out.DraftVersion, &out.UpdatedBy,
		&created, &updated, &publishedAt,
	); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(draftRaw), &out.Draft); err != nil {
		return err
	}
	out.Draft.ID = out.ID
	if publishedRaw.Valid && strings.TrimSpace(publishedRaw.String) != "" {
		var pub workflows.Definition
		if err := json.Unmarshal([]byte(publishedRaw.String), &pub); err != nil {
			return err
		}
		pub.ID = out.ID
		enabledCopy := out.Enabled
		pub.Enabled = &enabledCopy
		out.Published = &pub
	}
	var err error
	if out.CreatedAt, err = parseDBTime(created); err != nil {
		return err
	}
	if out.UpdatedAt, err = parseDBTime(updated); err != nil {
		return err
	}
	if out.PublishedAt, err = parseNullableDBTime(publishedAt); err != nil {
		return err
	}
	return nil
}

func scanDefinitionVersion(scanner rowScanner, out *workflows.DefinitionVersion) error {
	var raw string
	var created any
	if err := scanner.Scan(
		&out.ID, &out.TenantID, &out.WorkflowID, &out.Version, &raw, &out.PublishedBy, &created,
	); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(raw), &out.Definition); err != nil {
		return err
	}
	out.Definition.ID = out.WorkflowID
	var err error
	out.CreatedAt, err = parseDBTime(created)
	return err
}

func (s Store) loadDefinitionTx(ctx context.Context, qExec database.QueryExecutor, tenantID, id string) (workflows.StoredDefinition, error) {
	var out workflows.StoredDefinition
	q := `SELECT tenant_id, id, name, description, enabled, draft_json, published_json, published_version, draft_version, updated_by, created_at, updated_at, published_at
		FROM workflow_definitions
		WHERE tenant_id = ` + s.p(1) + ` AND id = ` + s.p(2)
	err := scanStoredDefinition(qExec.QueryRowContext(ctx, q, tenantID, strings.TrimSpace(id)), &out)
	if errors.Is(err, sql.ErrNoRows) {
		return workflows.StoredDefinition{}, workflows.ErrDefinitionNotFound
	}
	return out, err
}

func (s Store) ListDefinitions(ctx context.Context) ([]workflows.StoredDefinition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	var items []workflows.StoredDefinition
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT tenant_id, id, name, description, enabled, draft_json, published_json, published_version, draft_version, updated_by, created_at, updated_at, published_at
			FROM workflow_definitions
			WHERE tenant_id = ` + s.p(1) + `
			ORDER BY updated_at DESC, id ASC`
		rows, qErr := qExec.QueryContext(ctx, q, tenantID)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var item workflows.StoredDefinition
			if sErr := scanStoredDefinition(rows, &item); sErr != nil {
				return sErr
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}

func (s Store) ListPublishedDefinitions(ctx context.Context) ([]workflows.Definition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	var defs []workflows.Definition
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, enabled, published_json
			FROM workflow_definitions
			WHERE tenant_id = ` + s.p(1) + ` AND published_version > 0 AND published_json IS NOT NULL
			ORDER BY id ASC`
		rows, qErr := qExec.QueryContext(ctx, q, tenantID)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var (
				id      string
				enabled bool
				raw     string
				def     workflows.Definition
			)
			if sErr := rows.Scan(&id, &enabled, &raw); sErr != nil {
				return sErr
			}
			if uErr := json.Unmarshal([]byte(raw), &def); uErr != nil {
				return uErr
			}
			def = normalizeDefinitionMeta(id, def, enabled)
			defs = append(defs, def)
		}
		return rows.Err()
	})
	return defs, err
}

func (s Store) GetDefinition(ctx context.Context, id string) (workflows.StoredDefinition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}
	var out workflows.StoredDefinition
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		var lErr error
		out, lErr = s.loadDefinitionTx(ctx, qExec, tenantID, id)
		return lErr
	})
	return out, err
}

func (s Store) GetPublishedDefinition(ctx context.Context, id string) (workflows.Definition, bool, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.Definition{}, false, err
	}
	var (
		out   workflows.Definition
		found bool
	)
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT enabled, published_json
			FROM workflow_definitions
			WHERE tenant_id = ` + s.p(1) + ` AND id = ` + s.p(2) + ` AND published_version > 0 AND published_json IS NOT NULL`
		var (
			enabled bool
			raw     string
		)
		qErr := qExec.QueryRowContext(ctx, q, tenantID, strings.TrimSpace(id)).Scan(&enabled, &raw)
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		if qErr != nil {
			return qErr
		}
		if uErr := json.Unmarshal([]byte(raw), &out); uErr != nil {
			return uErr
		}
		out = normalizeDefinitionMeta(id, out, enabled)
		found = true
		return nil
	})
	return out, found, err
}

func (s Store) CreateDefinition(ctx context.Context, def workflows.Definition, actor string, now time.Time) (workflows.StoredDefinition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}
	def = normalizeDefinitionMeta(def.ID, def, false)
	if err := workflows.ValidateDraft(def); err != nil {
		return workflows.StoredDefinition{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	rawBytes, err := json.Marshal(def)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}

	var out workflows.StoredDefinition
	err = s.within(ctx, func(exec database.Executor) error {
		q := `INSERT INTO workflow_definitions
			(tenant_id, id, name, description, enabled, draft_json, published_json, published_version, draft_version, updated_by, created_at, updated_at, published_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,NULL,0,1,` + s.p(7) + `,` + s.p(8) + `,` + s.p(9) + `,NULL)`
		if _, iErr := exec.ExecContext(ctx, q,
			tenantID, def.ID, def.Name, def.Description, s.dbBool(false), string(rawBytes),
			strings.TrimSpace(actor), s.dbTime(now), s.dbTime(now),
		); iErr != nil {
			if database.IsUniqueViolation(iErr) {
				return workflows.ErrDefinitionConflict
			}
			return iErr
		}
		qExec := exec.(database.QueryExecutor)
		var lErr error
		out, lErr = s.loadDefinitionTx(ctx, qExec, tenantID, def.ID)
		return lErr
	})
	return out, err
}

func (s Store) UpdateDraft(ctx context.Context, id string, def workflows.Definition, expectedVersion int, actor string, now time.Time) (workflows.StoredDefinition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}
	id = strings.TrimSpace(id)
	def = normalizeDefinitionMeta(id, def, false)
	if err := workflows.ValidateDraft(def); err != nil {
		return workflows.StoredDefinition{}, err
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	rawBytes, err := json.Marshal(def)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}

	var out workflows.StoredDefinition
	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)
		existing, lErr := s.loadDefinitionTx(ctx, qExec, tenantID, id)
		if lErr != nil {
			return lErr
		}
		if expectedVersion > 0 && existing.DraftVersion != expectedVersion {
			return workflows.ErrDefinitionVersionConflict
		}
		q := `UPDATE workflow_definitions
			SET name = ` + s.p(1) + `, description = ` + s.p(2) + `, draft_json = ` + s.p(3) + `,
				draft_version = draft_version + 1, updated_by = ` + s.p(4) + `, updated_at = ` + s.p(5) + `
			WHERE tenant_id = ` + s.p(6) + ` AND id = ` + s.p(7) + ` AND draft_version = ` + s.p(8)
		res, uErr := exec.ExecContext(ctx, q,
			def.Name, def.Description, string(rawBytes),
			strings.TrimSpace(actor), s.dbTime(now),
			tenantID, id, existing.DraftVersion,
		)
		if uErr != nil {
			return uErr
		}
		affected, aErr := res.RowsAffected()
		if aErr != nil {
			return aErr
		}
		if affected != 1 {
			return workflows.ErrDefinitionVersionConflict
		}
		out, lErr = s.loadDefinitionTx(ctx, qExec, tenantID, id)
		return lErr
	})
	return out, err
}

func (s Store) PublishDefinition(ctx context.Context, id string, expectedVersion int, actor string, now time.Time) (workflows.StoredDefinition, workflows.DefinitionVersion, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.StoredDefinition{}, workflows.DefinitionVersion{}, err
	}
	id = strings.TrimSpace(id)
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var (
		outDef workflows.StoredDefinition
		outVer workflows.DefinitionVersion
	)
	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)
		existing, lErr := s.loadDefinitionTx(ctx, qExec, tenantID, id)
		if lErr != nil {
			return lErr
		}
		if expectedVersion > 0 && existing.DraftVersion != expectedVersion {
			return workflows.ErrDefinitionVersionConflict
		}
		defToPublish := normalizeDefinitionMeta(id, existing.Draft, true)
		if vErr := workflows.ValidateDefinition(defToPublish); vErr != nil {
			return vErr
		}
		pubBytes, mErr := json.Marshal(defToPublish)
		if mErr != nil {
			return mErr
		}
		nextVer := existing.PublishedVersion + 1

		qUpd := `UPDATE workflow_definitions
			SET published_json = ` + s.p(1) + `, published_version = ` + s.p(2) + `,
				enabled = ` + s.p(3) + `, updated_by = ` + s.p(4) + `, published_at = ` + s.p(5) + `, updated_at = ` + s.p(6) + `
			WHERE tenant_id = ` + s.p(7) + ` AND id = ` + s.p(8) + ` AND published_version = ` + s.p(9)
		res, uErr := exec.ExecContext(ctx, qUpd,
			string(pubBytes), nextVer, s.dbBool(true), strings.TrimSpace(actor), s.dbTime(now), s.dbTime(now),
			tenantID, id, existing.PublishedVersion,
		)
		if uErr != nil {
			return uErr
		}
		affected, aErr := res.RowsAffected()
		if aErr != nil {
			return aErr
		}
		if affected != 1 {
			return workflows.ErrDefinitionVersionConflict
		}

		verID := newApprovalID("wfv_")
		qVer := `INSERT INTO workflow_definition_versions
			(id, tenant_id, workflow_id, version, definition_json, published_by, created_at)
			VALUES (` + s.p(1) + `,` + s.p(2) + `,` + s.p(3) + `,` + s.p(4) + `,` + s.p(5) + `,` + s.p(6) + `,` + s.p(7) + `)`
		if _, iErr := exec.ExecContext(ctx, qVer,
			verID, tenantID, id, nextVer, string(pubBytes), strings.TrimSpace(actor), s.dbTime(now),
		); iErr != nil {
			return iErr
		}

		outDef, lErr = s.loadDefinitionTx(ctx, qExec, tenantID, id)
		if lErr != nil {
			return lErr
		}
		outVer = workflows.DefinitionVersion{
			ID:          verID,
			TenantID:    tenantID,
			WorkflowID:  id,
			Version:     nextVer,
			Definition:  defToPublish,
			PublishedBy: strings.TrimSpace(actor),
			CreatedAt:   now,
		}
		return nil
	})
	return outDef, outVer, err
}

func (s Store) SetEnabled(ctx context.Context, id string, enabled bool, actor string, now time.Time) (workflows.StoredDefinition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}
	id = strings.TrimSpace(id)
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var out workflows.StoredDefinition
	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)
		existing, lErr := s.loadDefinitionTx(ctx, qExec, tenantID, id)
		if lErr != nil {
			return lErr
		}
		if enabled && (existing.PublishedVersion == 0 || existing.Published == nil) {
			return workflows.ErrDefinitionNotPublished
		}
		q := `UPDATE workflow_definitions
			SET enabled = ` + s.p(1) + `, updated_by = ` + s.p(2) + `, updated_at = ` + s.p(3) + `
			WHERE tenant_id = ` + s.p(4) + ` AND id = ` + s.p(5)
		if _, uErr := exec.ExecContext(ctx, q, s.dbBool(enabled), strings.TrimSpace(actor), s.dbTime(now), tenantID, id); uErr != nil {
			return uErr
		}
		out, lErr = s.loadDefinitionTx(ctx, qExec, tenantID, id)
		return lErr
	})
	return out, err
}

func (s Store) ListVersions(ctx context.Context, id string, limit int) ([]workflows.DefinitionVersion, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	var out []workflows.DefinitionVersion
	err = s.withinQuery(ctx, func(qExec database.QueryExecutor) error {
		q := `SELECT id, tenant_id, workflow_id, version, definition_json, published_by, created_at
			FROM workflow_definition_versions
			WHERE tenant_id = ` + s.p(1) + ` AND workflow_id = ` + s.p(2) + `
			ORDER BY version DESC LIMIT ` + s.p(3)
		rows, qErr := qExec.QueryContext(ctx, q, tenantID, strings.TrimSpace(id), limit)
		if qErr != nil {
			return qErr
		}
		defer rows.Close()
		for rows.Next() {
			var v workflows.DefinitionVersion
			if sErr := scanDefinitionVersion(rows, &v); sErr != nil {
				return sErr
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

func (s Store) RestoreVersion(ctx context.Context, id string, version int, actor string, now time.Time) (workflows.StoredDefinition, error) {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return workflows.StoredDefinition{}, err
	}
	id = strings.TrimSpace(id)
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	var out workflows.StoredDefinition
	err = s.within(ctx, func(exec database.Executor) error {
		qExec := exec.(database.QueryExecutor)
		if _, lErr := s.loadDefinitionTx(ctx, qExec, tenantID, id); lErr != nil {
			return lErr
		}
		qVer := `SELECT id, tenant_id, workflow_id, version, definition_json, published_by, created_at
			FROM workflow_definition_versions
			WHERE tenant_id = ` + s.p(1) + ` AND workflow_id = ` + s.p(2) + ` AND version = ` + s.p(3)
		var ver workflows.DefinitionVersion
		if sErr := scanDefinitionVersion(qExec.QueryRowContext(ctx, qVer, tenantID, id, version), &ver); sErr != nil {
			if errors.Is(sErr, sql.ErrNoRows) {
				return workflows.ErrDefinitionNotFound
			}
			return sErr
		}
		restored := normalizeDefinitionMeta(id, ver.Definition, false)
		rawBytes, mErr := json.Marshal(restored)
		if mErr != nil {
			return mErr
		}
		qUpd := `UPDATE workflow_definitions
			SET name = ` + s.p(1) + `, description = ` + s.p(2) + `, draft_json = ` + s.p(3) + `,
				draft_version = draft_version + 1, updated_by = ` + s.p(4) + `, updated_at = ` + s.p(5) + `
			WHERE tenant_id = ` + s.p(6) + ` AND id = ` + s.p(7)
		if _, uErr := exec.ExecContext(ctx, qUpd, restored.Name, restored.Description, string(rawBytes), strings.TrimSpace(actor), s.dbTime(now), tenantID, id); uErr != nil {
			return uErr
		}
		var lErr error
		out, lErr = s.loadDefinitionTx(ctx, qExec, tenantID, id)
		return lErr
	})
	return out, err
}

func (s Store) DeleteDefinition(ctx context.Context, id string) error {
	tenantID, err := s.tenantID(ctx)
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	return s.within(ctx, func(exec database.Executor) error {
		qDelVer := `DELETE FROM workflow_definition_versions WHERE tenant_id = ` + s.p(1) + ` AND workflow_id = ` + s.p(2)
		if _, dErr := exec.ExecContext(ctx, qDelVer, tenantID, id); dErr != nil {
			return dErr
		}
		qDel := `DELETE FROM workflow_definitions WHERE tenant_id = ` + s.p(1) + ` AND id = ` + s.p(2)
		res, dErr := exec.ExecContext(ctx, qDel, tenantID, id)
		if dErr != nil {
			return dErr
		}
		affected, aErr := res.RowsAffected()
		if aErr != nil {
			return aErr
		}
		if affected == 0 {
			return workflows.ErrDefinitionNotFound
		}
		return nil
	})
}
