package sqlstore

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/hydrohq/hydrogo/internal/collections"
)

type relationOwnerKey struct {
	collectionID string
	recordID     string
}

// RepointIncomingRelations atomically rewires every incoming single or many
// relation pointing to (targetCollectionID, fromID) so it points to toID
// instead. Self-references created by merging into a referencing record are
// dropped cleanly, and multi-relations are deduplicated.
func (s Store) RepointIncomingRelations(ctx context.Context, targetCollectionID, fromID, toID string) (int, error) {
	repointed := 0
	err := s.within(ctx, func(tx Store) error {
		tenantID, err := tx.scope(ctx)
		if err != nil {
			return err
		}
		rows, err := tx.rows(ctx,
			`SELECT DISTINCT source_collection_id, source_record_id, field_id FROM hydro_collection_relations WHERE tenant_id=`+tx.p(1)+` AND target_collection_id=`+tx.p(2)+` AND target_record_id=`+tx.p(3),
			tenantID, targetCollectionID, fromID,
		)
		if err != nil {
			return err
		}
		type refEntry struct {
			sourceCollectionID string
			sourceRecordID     string
			fieldID            string
		}
		var refs []refEntry
		for rows.Next() {
			var r refEntry
			if scanErr := rows.Scan(&r.sourceCollectionID, &r.sourceRecordID, &r.fieldID); scanErr != nil {
				_ = rows.Close()
				return scanErr
			}
			refs = append(refs, r)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(refs) == 0 {
			return nil
		}

		grouped := make(map[relationOwnerKey][]string)
		order := make([]relationOwnerKey, 0)
		for _, r := range refs {
			k := relationOwnerKey{collectionID: r.sourceCollectionID, recordID: r.sourceRecordID}
			if _, exists := grouped[k]; !exists {
				order = append(order, k)
			}
			if !slices.Contains(grouped[k], r.fieldID) {
				grouped[k] = append(grouped[k], r.fieldID)
			}
		}

		schemaCache := make(map[string]collections.Schema)
		getSchema := func(collectionID string) (collections.Schema, error) {
			if sc, ok := schemaCache[collectionID]; ok {
				return sc, nil
			}
			sc, sErr := tx.GetSchema(ctx, collectionID)
			if sErr != nil {
				return collections.Schema{}, sErr
			}
			schemaCache[collectionID] = sc
			return sc, nil
		}

		for _, owner := range order {
			schema, err := getSchema(owner.collectionID)
			if err != nil {
				return err
			}
			var rawJSON string
			var version int
			err = tx.row(ctx,
				`SELECT data_json, version FROM hydro_collection_records WHERE tenant_id=`+tx.p(1)+` AND collection_id=`+tx.p(2)+` AND id=`+tx.p(3),
				tenantID, owner.collectionID, owner.recordID,
			).Scan(&rawJSON, &version)
			if err != nil {
				return err
			}
			data := make(map[string]any)
			if err := json.Unmarshal([]byte(rawJSON), &data); err != nil {
				return err
			}
			isSelfTarget := owner.collectionID == targetCollectionID && owner.recordID == toID
			changed := false
			for _, fieldID := range grouped[owner] {
				var field collections.Field
				found := false
				for _, f := range schema.Fields {
					if f.ID == fieldID {
						field = f
						found = true
						break
					}
				}
				if !found {
					continue
				}
				switch field.Kind {
				case collections.Relation:
					if str, ok := data[fieldID].(string); ok && str == fromID {
						if isSelfTarget {
							delete(data, fieldID)
						} else {
							data[fieldID] = toID
						}
						changed = true
					}
				case collections.RelationMany:
					rawList, ok := data[fieldID].([]any)
					if !ok {
						continue
					}
					next := make([]any, 0, len(rawList))
					seen := make(map[string]bool, len(rawList))
					fieldChanged := false
					for _, item := range rawList {
						str, ok := item.(string)
						if !ok {
							next = append(next, item)
							continue
						}
						if str == fromID {
							fieldChanged = true
							if isSelfTarget {
								continue
							}
							str = toID
						}
						if !seen[str] {
							seen[str] = true
							next = append(next, str)
						} else if str == toID {
							fieldChanged = true
						}
					}
					if fieldChanged {
						data[fieldID] = next
						changed = true
					}
				}
			}
			if !changed {
				continue
			}
			var unique []collections.Field
			for _, f := range schema.Fields {
				if f.Unique || f.Sequence != nil {
					unique = append(unique, f)
				}
			}
			if _, err := tx.SaveRecord(ctx, owner.collectionID, owner.recordID, data, unique, version); err != nil {
				return err
			}
			repointed++
		}
		return nil
	})
	return repointed, err
}
