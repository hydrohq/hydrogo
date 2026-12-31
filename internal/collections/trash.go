package collections

import (
	"context"
	"errors"
	"time"
)

// TrashRetention is how long soft-deleted collection records remain restorable.
const TrashRetention = 30 * 24 * time.Hour

// ErrTrashNotFound indicates a trashed record does not exist or has expired.
var ErrTrashNotFound = errors.New("trashed record not found")

// ErrTrashConflict indicates a record with the same ID already exists in the collection.
var ErrTrashConflict = errors.New("a record with this id already exists")

// TrashedRecord is the metadata summary returned by trash listings.
type TrashedRecord struct {
	ID           string    `json:"id"`
	CollectionID string    `json:"collection_id"`
	Label        string    `json:"label"`
	Version      int       `json:"version"`
	CreatedAt    time.Time `json:"created_at"`
	DeletedAt    time.Time `json:"deleted_at"`
	DeletedBy    string    `json:"deleted_by,omitempty"`
}

// TrashedSnapshot includes the stored JSON data map for restoring a record.
type TrashedSnapshot struct {
	TrashedRecord
	Data map[string]any
}

// TrashRepository is optionally implemented by Repository backends that support
// soft-deleting collection records into hydro_collection_trash.
type TrashRepository interface {
	ListTrashedRecords(ctx context.Context, collectionID string, cutoff time.Time, limit int) ([]TrashedRecord, error)
	GetTrashedRecord(ctx context.Context, collectionID, id string, cutoff time.Time) (TrashedSnapshot, error)
	PurgeTrashedRecord(ctx context.Context, collectionID, id string) error
}

// ListTrashedRecords lists restorable soft-deleted records for a collection.
func (s Service) ListTrashedRecords(ctx context.Context, collectionID string, limit int) ([]TrashedRecord, error) {
	if s.Repository == nil {
		return nil, ErrCollectionNotFound
	}
	repo, ok := s.Repository.(TrashRepository)
	if !ok {
		return []TrashedRecord{}, nil
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	cutoff := time.Now().UTC().Add(-TrashRetention)
	return repo.ListTrashedRecords(ctx, collectionID, cutoff, limit)
}

// GetTrashedSnapshot loads a single restorable trashed record (decrypting any
// encrypted fields) so callers can check ownership or period locks before restore.
func (s Service) GetTrashedSnapshot(ctx context.Context, collectionID, id string) (TrashedSnapshot, error) {
	if s.Repository == nil || id == "" {
		return TrashedSnapshot{}, ErrTrashNotFound
	}
	repo, ok := s.Repository.(TrashRepository)
	if !ok {
		return TrashedSnapshot{}, ErrTrashNotFound
	}
	cutoff := time.Now().UTC().Add(-TrashRetention)
	snap, err := repo.GetTrashedRecord(ctx, collectionID, id, cutoff)
	if err != nil {
		return TrashedSnapshot{}, err
	}
	if schema, sErr := s.Repository.GetSchema(ctx, collectionID); sErr == nil && HasEncryptedFields(schema) {
		snap.Data, err = DecryptRecordData(schema, s.KeyProvider, contextTenantID(ctx), snap.Data)
		if err != nil {
			return TrashedSnapshot{}, err
		}
	}
	return snap, nil
}

// PurgeTrashedRecord permanently removes a trashed record from hydro_collection_trash.
func (s Service) PurgeTrashedRecord(ctx context.Context, collectionID, id string) error {
	if s.Repository == nil || id == "" {
		return ErrTrashNotFound
	}
	repo, ok := s.Repository.(TrashRepository)
	if !ok {
		return ErrTrashNotFound
	}
	return repo.PurgeTrashedRecord(ctx, collectionID, id)
}

// RestoreTrashedRecord validates and restores a soft-deleted record with its original ID,
// preserving sequence and state-machine values while enforcing unique constraints,
// calendar slot guards, and parent rollups inside a single transaction.
func (s Service) RestoreTrashedRecord(ctx context.Context, collectionID, id string) (Record, error) {
	if s.Repository == nil || id == "" {
		return Record{}, ErrTrashNotFound
	}
	var restored Record
	err := s.InTransaction(ctx, func(tx Service) error {
		repo, ok := tx.Repository.(TrashRepository)
		if !ok {
			return ErrTrashNotFound
		}
		cutoff := time.Now().UTC().Add(-TrashRetention)
		snap, err := repo.GetTrashedRecord(ctx, collectionID, id, cutoff)
		if err != nil {
			return err
		}
		exists, err := tx.Repository.RecordExists(ctx, collectionID, id)
		if err != nil {
			return err
		}
		if exists {
			return ErrTrashConflict
		}
		schema, err := tx.Repository.GetSchema(ctx, collectionID)
		if err != nil {
			return err
		}
		data := snap.Data
		if HasEncryptedFields(schema) {
			data, err = DecryptRecordData(schema, tx.KeyProvider, contextTenantID(ctx), data)
			if err != nil {
				return err
			}
		}
		// Validate against current schema while preserving server-managed sequence & state fields.
		clean, err := schema.ValidateRecord(data)
		if err != nil {
			return err
		}
		for _, field := range schema.sequenceFields() {
			if v, ok := data[field.ID]; ok && v != nil && v != "" {
				clean[field.ID] = v
			}
		}
		if schema.States != nil {
			if v, ok := data[schema.States.Field]; ok && v != nil && v != "" {
				clean[schema.States.Field] = v
			} else {
				clean[schema.States.Field] = schema.States.Initial
			}
		}
		if err := schema.carryRollups(clean, nil); err != nil {
			return err
		}
		if err := schema.checkAsserts(clean); err != nil {
			return err
		}
		unique, err := tx.prepareUniqueAndCheckRelations(ctx, schema, clean)
		if err != nil {
			return err
		}
		if schema.Calendar != nil {
			if _, _, resource, sErr := schema.Calendar.slot(clean); sErr == nil {
				if locker, ok := tx.Repository.(AdvisoryLocker); ok {
					release, lErr := locker.AdvisoryLock(ctx, schema.Calendar.lockKey(ctx, schema.ID, resource))
					if lErr != nil {
						return lErr
					}
					defer release()
				}
			}
			if err := tx.checkCalendarSlot(ctx, schema, id, clean); err != nil {
				return err
			}
		}
		toStore := clean
		if HasEncryptedFields(schema) {
			toStore, err = EncryptRecordData(schema, tx.KeyProvider, contextTenantID(ctx), clean)
			if err != nil {
				return err
			}
		}
		saveFn := func(inner Service) (Record, error) {
			return inner.Repository.SaveRecord(ctx, collectionID, id, toStore, unique, 0)
		}
		var saveErr error
		if len(schema.RollupParents) > 0 {
			restored, saveErr = tx.withRollups(ctx, schema, "", saveFn)
		} else {
			restored, saveErr = saveFn(tx)
		}
		if saveErr != nil {
			return saveErr
		}
		if err := repo.PurgeTrashedRecord(ctx, collectionID, id); err != nil {
			return err
		}
		if HasEncryptedFields(schema) {
			restored.Data, err = DecryptRecordData(schema, tx.KeyProvider, contextTenantID(ctx), restored.Data)
			if err != nil {
				return err
			}
		}
		if tx.Hooks != nil && tx.Hooks.AfterSaveTx != nil {
			if err := tx.Hooks.AfterSaveTx(ctx, restored); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil && s.Hooks != nil && s.Hooks.AfterCreate != nil {
		s.Hooks.AfterCreate(ctx, restored)
	}
	return restored, err
}
