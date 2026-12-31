package collections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/tenant"
)

type Record struct {
	ID           string         `json:"id"`
	CollectionID string         `json:"collection_id"`
	Data         map[string]any `json:"data"`
	Version      int            `json:"version"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
}

type Repository interface {
	ListSchemas(context.Context) ([]Schema, error)
	GetSchema(context.Context, string) (Schema, error)
	CreateSchema(context.Context, Schema) error
	UpdateSchema(context.Context, Schema) error
	DeleteSchema(context.Context, string) error
	// QueryRecords lists records matching a query already checked by
	// Schema.ValidateQuery.
	QueryRecords(ctx context.Context, collectionID string, query Query) ([]Record, error)
	// AggregateRecords computes aggregates (count, sum, avg, min, max) and optional group-by on records.
	AggregateRecords(ctx context.Context, collectionID string, query AggregateQuery) ([]map[string]any, error)
	// CountMatches counts the records matching each group in one statement
	// (see Service.CountMatches); validation happens before this call.
	CountMatches(ctx context.Context, collectionID string, base Query, groups []MatchCountGroup) ([]int, error)
	GetRecord(context.Context, string, string) (Record, error)
	// SaveRecord creates (empty id) or updates a record. When expectedVersion
	// is positive the update only applies if the stored version still matches,
	// otherwise it fails with ErrVersionConflict.
	SaveRecord(ctx context.Context, collectionID, id string, data map[string]any, unique []Field, expectedVersion int) (Record, error)
	DeleteRecord(context.Context, string, string) error
	RecordExists(context.Context, string, string) (bool, error)
}

// RecordHooks lets host extensions intercept collection record mutations
// synchronously before persistence (to validate, reject, or enrich fields) and
// react after persistence commits.
type RecordHooks struct {
	BeforeCreate func(ctx context.Context, collectionID string, data map[string]any) error
	AfterCreate  func(ctx context.Context, record Record)
	BeforeUpdate func(ctx context.Context, collectionID, id string, data map[string]any, stored *Record) error
	AfterUpdate  func(ctx context.Context, record Record)
	AfterSaveTx  func(ctx context.Context, record Record) error
	BeforeDelete func(ctx context.Context, collectionID, id string, stored *Record) error
	AfterDelete  func(ctx context.Context, collectionID, id string, stored *Record)
}

type Service struct {
	Repository Repository
	Hooks      *RecordHooks
	// KeyProvider supplies AES-256-GCM and HMAC keys for encrypted schema fields.
	KeyProvider KeyProvider
	// CalendarLocksRegistry orders calendar writers inside this process; nil
	// uses the shared registry. A test (or a host that needs isolation between
	// two logical processes) can pass its own.
	CalendarLocksRegistry *KeyedMutex
}

func contextTenantID(ctx context.Context) string {
	if scope, err := tenant.FromContext(ctx); err == nil {
		return scope.TenantID
	}
	return ""
}

func (s Service) ListSchemas(ctx context.Context) ([]Schema, error) {
	if s.Repository == nil {
		return nil, ErrCollectionNotFound
	}
	return s.Repository.ListSchemas(ctx)
}

func (s Service) GetSchema(ctx context.Context, id string) (Schema, error) {
	if s.Repository == nil {
		return Schema{}, ErrCollectionNotFound
	}
	return s.Repository.GetSchema(ctx, id)
}

func (s Service) CreateSchema(ctx context.Context, schema Schema) error {
	if s.Repository == nil {
		return ErrCollectionNotFound
	}
	if err := schema.Validate(); err != nil {
		return err
	}
	existing, err := s.Repository.ListSchemas(ctx)
	if err != nil {
		return err
	}
	if len(existing) >= MaxCollections {
		return ErrInvalidSchema
	}
	for _, other := range existing {
		if other.ID == schema.ID {
			return ErrInvalidSchema
		}
	}
	available := make(map[string]struct{}, len(existing))
	for _, other := range existing {
		available[other.ID] = struct{}{}
	}
	for _, field := range schema.Fields {
		if field.Kind == Relation || field.Kind == RelationMany {
			if field.Relation == schema.ID {
				continue
			}
			if _, ok := available[field.Relation]; !ok {
				return ErrInvalidSchema
			}
		}
	}
	return s.Repository.CreateSchema(ctx, schema)
}

func (s Service) DeleteSchema(ctx context.Context, id string) error {
	if s.Repository == nil {
		return ErrCollectionNotFound
	}
	if _, err := s.Repository.GetSchema(ctx, id); err != nil {
		return err
	}
	schemas, err := s.Repository.ListSchemas(ctx)
	if err != nil {
		return err
	}
	for _, schema := range schemas {
		if schema.ID == id {
			continue
		}
		for _, field := range schema.Fields {
			if (field.Kind == Relation || field.Kind == RelationMany) && field.Relation == id {
				return ErrInvalidSchema
			}
		}
	}
	return s.Repository.DeleteSchema(ctx, id)
}

func (s Service) ListRecords(ctx context.Context, collectionID string, limit, offset int) ([]Record, error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > MaxListOffset {
		return nil, ErrInvalidRecord
	}
	return s.QueryRecords(ctx, collectionID, Query{Limit: limit, Offset: offset})
}

// QueryRecords validates the query against the collection schema and returns
// the matching page of records. Without a sort, records come newest first.
func (s Service) QueryRecords(ctx context.Context, collectionID string, query Query) ([]Record, error) {
	schema, err := s.GetSchema(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	checked, err := schema.ValidateQuery(query)
	if err != nil {
		return nil, err
	}
	tenantID := contextTenantID(ctx)
	if HasEncryptedFields(schema) {
		checked, err = rewriteEncryptedQuery(schema, s.KeyProvider, tenantID, checked)
		if err != nil {
			return nil, err
		}
	}
	records, err := s.Repository.QueryRecords(ctx, collectionID, checked)
	if err != nil {
		return nil, err
	}
	if HasEncryptedFields(schema) {
		for i := range records {
			records[i].Data, err = DecryptRecordData(schema, s.KeyProvider, tenantID, records[i].Data)
			if err != nil {
				return nil, err
			}
		}
	}
	return records, nil
}

func (s Service) AggregateRecords(ctx context.Context, collectionID string, query AggregateQuery) ([]map[string]any, error) {
	if s.Repository == nil {
		return nil, ErrCollectionNotFound
	}
	if _, err := s.GetSchema(ctx, collectionID); err != nil {
		return nil, err
	}
	return s.Repository.AggregateRecords(ctx, collectionID, query)
}

func (s Service) GetRecord(ctx context.Context, collectionID, id string) (Record, error) {
	schema, err := s.GetSchema(ctx, collectionID)
	if err != nil {
		return Record{}, err
	}
	rec, err := s.Repository.GetRecord(ctx, collectionID, id)
	if err != nil {
		return Record{}, err
	}
	if HasEncryptedFields(schema) {
		rec.Data, err = DecryptRecordData(schema, s.KeyProvider, contextTenantID(ctx), rec.Data)
		if err != nil {
			return Record{}, err
		}
	}
	return rec, nil
}

func (s Service) CreateRecord(ctx context.Context, collectionID string, data map[string]any) (Record, error) {
	return s.saveRecord(ctx, collectionID, "", data, 0)
}

func (s Service) UpdateRecord(ctx context.Context, collectionID, id string, data map[string]any) (Record, error) {
	return s.UpdateRecordVersion(ctx, collectionID, id, data, 0)
}

// UpdateRecordVersion updates a record only if its stored version equals
// expectedVersion (optimistic locking). An expectedVersion of 0 skips the
// check unless the schema sets RequireVersion.
func (s Service) UpdateRecordVersion(ctx context.Context, collectionID, id string, data map[string]any, expectedVersion int) (Record, error) {
	if s.Repository == nil || id == "" {
		return Record{}, ErrRecordNotFound
	}
	if _, err := s.Repository.GetRecord(ctx, collectionID, id); err != nil {
		return Record{}, err
	}
	return s.saveRecord(ctx, collectionID, id, data, expectedVersion)
}

func (s Service) saveRecord(ctx context.Context, collectionID, id string, data map[string]any, expectedVersion int) (Record, error) {
	if s.Repository == nil {
		return Record{}, ErrCollectionNotFound
	}
	schema, err := s.Repository.GetSchema(ctx, collectionID)
	if err != nil {
		return Record{}, err
	}
	payload := data
	if s.Hooks != nil {
		if payload == nil {
			payload = make(map[string]any)
		} else {
			payload = maps.Clone(payload)
		}
		if id == "" {
			if s.Hooks.BeforeCreate != nil {
				if err := s.Hooks.BeforeCreate(ctx, collectionID, payload); err != nil {
					return Record{}, err
				}
			}
		} else if s.Hooks.BeforeUpdate != nil {
			existing, err := s.Repository.GetRecord(ctx, collectionID, id)
			if err != nil {
				return Record{}, err
			}
			storedCopy := existing
			storedCopy.Data = maps.Clone(existing.Data)
			if err := s.Hooks.BeforeUpdate(ctx, collectionID, id, payload, &storedCopy); err != nil {
				return Record{}, err
			}
		}
	}
	var (
		saved Record
	)
	saveInTx := func(tx Service) (Record, error) {
		txCtx := ctx
		if binder, ok := tx.Repository.(TxContextBinder); ok {
			txCtx = binder.BindTxContext(ctx)
		}
		rec, saveErr := tx.saveChecked(txCtx, schema, id, payload, expectedVersion)
		if saveErr != nil {
			return Record{}, saveErr
		}
		if tx.Hooks != nil && tx.Hooks.AfterSaveTx != nil {
			if hookErr := tx.Hooks.AfterSaveTx(txCtx, rec); hookErr != nil {
				return Record{}, hookErr
			}
		}
		return rec, nil
	}
	switch {
	case schema.Calendar != nil:
		// Every writer goes through the same slot guard here, so a batch, a
		// public mutation or a revision save cannot skip it.
		saved, err = s.saveCalendar(ctx, schema, id, payload, expectedVersion, saveInTx)
	case len(schema.RollupParents) > 0:
		saved, err = s.withRollups(ctx, schema, id, saveInTx)
	case s.Hooks != nil && s.Hooks.AfterSaveTx != nil:
		err = s.InTransaction(ctx, func(tx Service) error {
			var txErr error
			saved, txErr = saveInTx(tx)
			return txErr
		})
	default:
		saved, err = s.saveChecked(ctx, schema, id, payload, expectedVersion)
	}
	if err != nil {
		return Record{}, err
	}
	if s.Hooks != nil {
		if id == "" {
			if s.Hooks.AfterCreate != nil {
				s.Hooks.AfterCreate(ctx, saved)
			}
		} else if s.Hooks.AfterUpdate != nil {
			s.Hooks.AfterUpdate(ctx, saved)
		}
	}
	return saved, nil
}

// saveChecked validates and saves one record of schema.
func (s Service) saveChecked(ctx context.Context, schema Schema, id string, data map[string]any, expectedVersion int) (Record, error) {
	collectionID := schema.ID
	clean, err := schema.ValidateRecord(data)
	if err != nil {
		return Record{}, err
	}
	var stored *Record
	if id != "" && (len(schema.sequenceFields()) > 0 || schema.States != nil || schema.hasReadonlyRules() || len(schema.rollupFields()) > 0 || schema.FXLock != nil) {
		record, err := s.Repository.GetRecord(ctx, collectionID, id)
		if err != nil {
			return Record{}, err
		}
		if HasEncryptedFields(schema) {
			record.Data, err = DecryptRecordData(schema, s.KeyProvider, contextTenantID(ctx), record.Data)
			if err != nil {
				return Record{}, err
			}
		}
		stored = &record
		if err := schema.checkReadonly(record.Data); err != nil {
			return Record{}, err
		}
		if err := schema.checkFXLock(record.Data, clean); err != nil {
			return Record{}, err
		}
	}
	if id != "" && schema.RequiresVersion() && expectedVersion < 1 {
		return Record{}, ErrVersionConflict
	}
	if machine := schema.States; machine != nil {
		// The state is never taken from the client: new records start in
		// the initial state, updates keep the stored one (see Transition).
		clean[machine.Field] = machine.Initial
		if stored != nil {
			if value, ok := stored.Data[machine.Field]; ok {
				clean[machine.Field] = value
			}
		}
		if machine.Amend != nil {
			// amended_from is server-managed by Amend; clients cannot forge it.
			af := machine.Amend.amendedFromField()
			delete(clean, af)
			if stored != nil {
				if value, ok := stored.Data[af]; ok {
					clean[af] = value
				}
			}
		}
	}
	return s.persist(ctx, schema, id, clean, stored, expectedVersion)
}

// persist runs the asserts and writes a validated record: sequence numbers
// (kept on update), unique values, related records and the save itself.
func (s Service) persist(ctx context.Context, schema Schema, id string, clean map[string]any, stored *Record, expectedVersion int) (Record, error) {
	collectionID := schema.ID
	sequences := schema.sequenceFields()
	if stored != nil {
		// Numbers never change: keep the stored ones.
		for _, field := range sequences {
			if value, ok := stored.Data[field.ID]; ok {
				clean[field.ID] = value
			}
		}
	}
	if err := schema.carryRollups(clean, stored); err != nil {
		return Record{}, err
	}
	if err := schema.checkAsserts(clean); err != nil {
		return Record{}, err
	}
	unique, err := s.prepareUniqueAndCheckRelations(ctx, schema, clean)
	if err != nil {
		return Record{}, err
	}
	tenantID := contextTenantID(ctx)
	toStore := clean
	if HasEncryptedFields(schema) {
		toStore, err = EncryptRecordData(schema, s.KeyProvider, tenantID, clean)
		if err != nil {
			return Record{}, err
		}
	}
	var saved Record
	if len(sequences) > 0 && id == "" {
		saved, err = s.createNumbered(ctx, collectionID, toStore, unique, sequences)
	} else {
		saved, err = s.Repository.SaveRecord(ctx, collectionID, id, toStore, unique, expectedVersion)
	}
	if err != nil {
		return Record{}, err
	}
	if HasEncryptedFields(schema) {
		saved.Data, err = DecryptRecordData(schema, s.KeyProvider, tenantID, saved.Data)
		if err != nil {
			return Record{}, err
		}
	}
	return saved, nil
}

func (s Service) prepareUniqueAndCheckRelations(ctx context.Context, schema Schema, clean map[string]any) ([]Field, error) {
	unique := make([]Field, 0)
	for _, field := range schema.Fields {
		value, present := clean[field.ID]
		if !present {
			continue
		}
		if field.Unique || field.Sequence != nil {
			unique = append(unique, field)
		}
		if field.Kind != Relation && field.Kind != RelationMany {
			continue
		}
		var relationIDs []string
		if field.Kind == RelationMany {
			for _, item := range value.([]any) {
				relationIDs = append(relationIDs, item.(string))
			}
		} else {
			relationIDs = []string{value.(string)}
		}
		for _, relatedID := range relationIDs {
			exists, err := s.Repository.RecordExists(ctx, field.Relation, relatedID)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, fieldError(field.ID)
			}
		}
	}
	return unique, nil
}

// DryRunCreate validates a create payload against the collection schema, rules,
// and relation targets without writing any record or advancing sequences.
func (s Service) DryRunCreate(ctx context.Context, collectionID string, data map[string]any) (map[string]any, error) {
	if s.Repository == nil {
		return nil, ErrCollectionNotFound
	}
	schema, err := s.Repository.GetSchema(ctx, collectionID)
	if err != nil {
		return nil, err
	}
	clean, err := schema.PrepareDryRun(data)
	if err != nil {
		return nil, err
	}
	for _, field := range schema.Fields {
		value, present := clean[field.ID]
		if !present || (field.Kind != Relation && field.Kind != RelationMany) {
			continue
		}
		var relationIDs []string
		if field.Kind == RelationMany {
			for _, item := range value.([]any) {
				relationIDs = append(relationIDs, item.(string))
			}
		} else {
			relationIDs = []string{value.(string)}
		}
		for _, relatedID := range relationIDs {
			exists, err := s.Repository.RecordExists(ctx, field.Relation, relatedID)
			if err != nil {
				return nil, err
			}
			if !exists {
				return nil, fieldError(field.ID)
			}
		}
	}
	return clean, nil
}

// Transition moves a record to another state of the type's state machine. It
// fails with ErrTransitionNotAllowed when the machine has no such step from
// the current state or the step's condition does not hold, and with
// ErrTransitionForbidden when the step needs a permission can does not grant.
// A readonly rule does not block a transition, so a locked record can still be
// moved on (for example voided); the asserts apply to the record as it will be.
func (s Service) Transition(ctx context.Context, collectionID, id, to string, expectedVersion int, can func(permission string) bool) (Record, error) {
	return s.TransitionWithInputs(ctx, collectionID, id, to, expectedVersion, nil, can)
}

// TransitionWithInputs is Transition with the step's declared inputs. Inputs
// are validated against the step's schema before anything is written; a step
// with required inputs refuses a call that omits them (ErrActionInputInvalid).
func (s Service) TransitionWithInputs(ctx context.Context, collectionID, id, to string, expectedVersion int, inputs map[string]any, can func(permission string) bool) (Record, error) {
	if s.Repository == nil {
		return Record{}, ErrCollectionNotFound
	}
	schema, err := s.Repository.GetSchema(ctx, collectionID)
	if err != nil {
		return Record{}, err
	}
	machine := schema.States
	if machine == nil {
		return Record{}, ErrNoStates
	}
	stored, err := s.Repository.GetRecord(ctx, collectionID, id)
	if err != nil {
		return Record{}, err
	}
	if s.KeyProvider != nil {
		stored.Data, err = DecryptRecordData(schema, s.KeyProvider, contextTenantID(ctx), stored.Data)
		if err != nil {
			return Record{}, err
		}
	}
	// A move from an older version is a conflict whatever the target is now:
	// the step is looked up from the stored state, so reporting a missing step
	// for a record the caller has not seen yet would be misleading (and a
	// concurrent Kanban move must fail closed with ErrVersionConflict).
	if expectedVersion > 0 && stored.Version != expectedVersion {
		return Record{}, ErrVersionConflict
	}
	from, _ := stored.Data[machine.Field].(string)
	if from == "" {
		from = machine.Initial
	}
	var step *Transition
	for i := range machine.Transitions {
		if machine.Transitions[i].From == from && machine.Transitions[i].To == to {
			step = &machine.Transitions[i]
		}
	}
	if step == nil {
		return Record{}, fmt.Errorf("%w: %s to %s", ErrTransitionNotAllowed, from, to)
	}
	if step.Permission != "" && (can == nil || !can(step.Permission)) {
		return Record{}, ErrTransitionForbidden
	}
	if _, err := step.ValidateInputs(inputs); err != nil {
		return Record{}, fmt.Errorf("%w: %s", ErrTransitionInputInvalid, err)
	}
	if step.When != "" {
		ok, err := holds(step.When, stored.Data)
		if err != nil || !ok {
			message := strings.TrimSpace(step.Message)
			if message == "" {
				message = from + " to " + to + " is not possible yet"
			}
			return Record{}, fmt.Errorf("%w: %s", ErrTransitionNotAllowed, message)
		}
	}
	data := make(map[string]any, len(stored.Data))
	for key, value := range stored.Data {
		data[key] = value
	}
	clean, err := schema.ValidateRecord(data)
	if err != nil {
		return Record{}, err
	}
	if expectedVersion < 1 {
		return Record{}, ErrVersionConflict
	}
	clean[machine.Field] = to
	saveTransition := func(tx Service) (Record, error) {
		rec, saveErr := tx.persist(ctx, schema, id, clean, &stored, expectedVersion)
		if saveErr != nil {
			return Record{}, saveErr
		}
		if tx.Hooks != nil && tx.Hooks.AfterSaveTx != nil {
			txCtx := ctx
			if binder, ok := tx.Repository.(TxContextBinder); ok {
				txCtx = binder.BindTxContext(ctx)
			}
			if hookErr := tx.Hooks.AfterSaveTx(txCtx, rec); hookErr != nil {
				return Record{}, hookErr
			}
		}
		return rec, nil
	}
	var saved Record
	switch {
	case len(schema.RollupParents) > 0:
		saved, err = s.withRollups(ctx, schema, id, saveTransition)
	case s.Hooks != nil && s.Hooks.AfterSaveTx != nil:
		err = s.InTransaction(ctx, func(tx Service) error {
			var txErr error
			saved, txErr = saveTransition(tx)
			return txErr
		})
	default:
		saved, err = s.persist(ctx, schema, id, clean, &stored, expectedVersion)
	}
	if err != nil {
		return Record{}, err
	}
	if s.Hooks != nil && s.Hooks.AfterUpdate != nil {
		s.Hooks.AfterUpdate(ctx, saved)
	}
	return saved, nil
}

// createNumbered takes the next number of every sequence field and saves the
// record in one transaction, so a failed save leaves no gap.
func (s Service) createNumbered(ctx context.Context, collectionID string, clean map[string]any, unique []Field, sequences []Field) (Record, error) {
	var record Record
	err := s.InTransaction(ctx, func(tx Service) error {
		numbers, ok := tx.Repository.(SequenceRepository)
		if !ok {
			return ErrNoTransactions
		}
		now := time.Now()
		for _, field := range sequences {
			scope := field.Sequence.Scope(now)
			n, err := numbers.NextSequence(ctx, collectionID, field.ID, scope)
			if err != nil {
				return err
			}
			clean[field.ID] = field.Sequence.Format(scope, n)
		}
		var err error
		record, err = tx.Repository.SaveRecord(ctx, collectionID, "", clean, append(unique, sequences...), 0)
		return err
	})
	return record, err
}

func (s Service) DeleteRecord(ctx context.Context, collectionID, id string) error {
	if s.Repository == nil {
		return ErrCollectionNotFound
	}
	if id == "" {
		return errors.New("record id is required")
	}
	var storedSnapshot *Record
	if s.Hooks != nil && (s.Hooks.BeforeDelete != nil || s.Hooks.AfterDelete != nil) {
		stored, err := s.Repository.GetRecord(ctx, collectionID, id)
		if err != nil {
			return err
		}
		copyRec := stored
		copyRec.Data = maps.Clone(stored.Data)
		storedSnapshot = &copyRec
		if s.Hooks.BeforeDelete != nil {
			if err := s.Hooks.BeforeDelete(ctx, collectionID, id, storedSnapshot); err != nil {
				return err
			}
		}
	}
	var err error
	if schema, schemaErr := s.Repository.GetSchema(ctx, collectionID); schemaErr == nil && len(schema.RollupParents) > 0 {
		_, err = s.withRollups(ctx, schema, id, func(tx Service) (Record, error) {
			return Record{}, tx.deleteChecked(ctx, collectionID, id)
		})
	} else {
		err = s.deleteChecked(ctx, collectionID, id)
	}
	if err != nil {
		return err
	}
	if s.Hooks != nil && s.Hooks.AfterDelete != nil {
		s.Hooks.AfterDelete(ctx, collectionID, id, storedSnapshot)
	}
	return nil
}

func (s Service) deleteChecked(ctx context.Context, collectionID, id string) error {
	schema, schemaErr := s.Repository.GetSchema(ctx, collectionID)
	if schemaErr != nil || !schema.hasReadonlyRules() {
		return s.Repository.DeleteRecord(ctx, collectionID, id)
	}
	return s.InTransaction(ctx, func(tx Service) error {
		stored, err := tx.Repository.GetRecord(ctx, collectionID, id)
		if err != nil {
			return err
		}
		if err := schema.checkReadonly(stored.Data); err != nil {
			return err
		}
		return tx.Repository.DeleteRecord(ctx, collectionID, id)
	})
}
