package collections

import (
	"context"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrConversionNotAllowed is returned when a document conversion fails its
	// state, permission, or conditional guard.
	ErrConversionNotAllowed = errors.New("conversion not allowed")
	// ErrAlreadyConverted is returned when a conversion with single: true is run
	// on a source record that already produced a target record.
	ErrAlreadyConverted = errors.New("record has already been converted")
)

// AlreadyConvertedError wraps ErrAlreadyConverted with the existing target id
// so API handlers can return a helpful conflict response.
type AlreadyConvertedError struct {
	TargetCollection string
	TargetID         string
}

func (e *AlreadyConvertedError) Error() string {
	return ErrAlreadyConverted.Error()
}

func (e *AlreadyConvertedError) Unwrap() error {
	return ErrAlreadyConverted
}

// EvalCondition evaluates a declarative boolean expression against record data
// using the exact big.Rat expression engine shared by rules and transitions.
func EvalCondition(expr string, data map[string]any) (bool, error) {
	return holds(expr, data)
}

// CreateRecordWithUnique creates a record inside the caller's transaction/service
// using schema validation, sequences, exact big.Rat lines/computed/rollups,
// assertions, encryption, and additional DB-level unique constraints (used by
// single: true document conversions to prevent concurrent duplicates).
func (s Service) CreateRecordWithUnique(ctx context.Context, collectionID string, data map[string]any, targetState string, extraUnique []string) (Record, error) {
	if s.Repository == nil {
		return Record{}, ErrCollectionNotFound
	}
	schema, err := s.Repository.GetSchema(ctx, collectionID)
	if err != nil {
		return Record{}, err
	}
	clean, err := schema.ValidateRecord(data)
	if err != nil {
		return Record{}, err
	}
	if machine := schema.States; machine != nil {
		state := machine.Initial
		if targetState != "" {
			state = targetState
		}
		clean[machine.Field] = state
	}
	sequences := schema.sequenceFields()
	if err := schema.carryRollups(clean, nil); err != nil {
		return Record{}, err
	}
	if err := schema.checkAsserts(clean); err != nil {
		return Record{}, err
	}
	unique, err := s.prepareUniqueAndCheckRelations(ctx, schema, clean)
	if err != nil {
		return Record{}, err
	}
	for _, fieldID := range extraUnique {
		if fieldID != "" && !hasField(unique, fieldID) {
			unique = append(unique, Field{ID: fieldID, Unique: true})
		}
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
	if len(sequences) > 0 {
		numbers, ok := s.Repository.(SequenceRepository)
		if !ok {
			return Record{}, ErrNoTransactions
		}
		now := time.Now()
		for _, field := range sequences {
			scope := field.Sequence.Scope(now)
			n, err := numbers.NextSequence(ctx, collectionID, field.ID, scope)
			if err != nil {
				return Record{}, err
			}
			toStore[field.ID] = field.Sequence.Format(scope, n)
		}
		saved, err = s.Repository.SaveRecord(ctx, collectionID, "", toStore, append(unique, sequences...), 0)
	} else {
		saved, err = s.Repository.SaveRecord(ctx, collectionID, "", toStore, unique, 0)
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

// ForceTransitionInTx moves a record to a target state inside an existing
// transaction, verifying the state exists in the machine (used when a document
// conversion atomically advances its source record's status).
func (s Service) ForceTransitionInTx(ctx context.Context, collectionID string, stored Record, to string, can func(permission string) bool) (Record, error) {
	schema, err := s.Repository.GetSchema(ctx, collectionID)
	if err != nil {
		return Record{}, err
	}
	machine := schema.States
	if machine == nil {
		return Record{}, ErrNoStates
	}
	from, _ := stored.Data[machine.Field].(string)
	if from == "" {
		from = machine.Initial
	}
	if from == to {
		return stored, nil
	}
	var step *Transition
	for i := range machine.Transitions {
		if machine.Transitions[i].From == from && machine.Transitions[i].To == to {
			step = &machine.Transitions[i]
			break
		}
	}
	if step == nil {
		return Record{}, fmt.Errorf("%w: %s to %s", ErrTransitionNotAllowed, from, to)
	}
	if step.Permission != "" && (can == nil || !can(step.Permission)) {
		return Record{}, ErrTransitionForbidden
	}
	if step.When != "" {
		ok, err := holds(step.When, stored.Data)
		if err != nil || !ok {
			return Record{}, fmt.Errorf("%w: %s to %s condition not met", ErrTransitionNotAllowed, from, to)
		}
	}
	clean, err := schema.ValidateRecord(stored.Data)
	if err != nil {
		return Record{}, err
	}
	clean[machine.Field] = to
	return s.persist(ctx, schema, stored.ID, clean, &stored, stored.Version)
}
