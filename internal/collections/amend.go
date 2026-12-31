package collections

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AmendResult holds both records produced by Service.Amend: the cancelled
// source record and the newly created linked draft.
type AmendResult struct {
	Cancelled Record `json:"cancelled"`
	Amended   Record `json:"amended"`
}

var revisionSuffixPattern = regexp.MustCompile(`^(.*)-v([1-9][0-9]*)$`)

// NextRevisionNumber appends "-v2" to a document number or increments an
// existing "-vN" suffix ("INV-001" -> "INV-001-v2" -> "INV-001-v3").
func NextRevisionNumber(current string) string {
	if current == "" {
		return ""
	}
	if match := revisionSuffixPattern.FindStringSubmatch(current); len(match) == 3 {
		n, err := strconv.Atoi(match[2])
		if err == nil {
			return fmt.Sprintf("%s-v%d", match[1], n+1)
		}
	}
	return current + "-v2"
}

// Amend atomically cancels a locked/approved record (moving it to
// States.Amend.CancelState if not already there) and clones its fields into a
// new draft record linked via amended_from with an incremented "-vN" number
// suffix. Concurrent calls on the same record are serialized/guarded by CAS
// and a unique constraint on amended_from so at most one succeeds and others
// fail with ErrVersionConflict or ErrAlreadyAmended.
func (s Service) Amend(ctx context.Context, collectionID, id string, expectedVersion int, can func(permission string) bool) (AmendResult, error) {
	if s.Repository == nil {
		return AmendResult{}, ErrCollectionNotFound
	}
	if id == "" {
		return AmendResult{}, ErrRecordNotFound
	}
	schema, err := s.Repository.GetSchema(ctx, collectionID)
	if err != nil {
		return AmendResult{}, err
	}
	machine := schema.States
	if machine == nil || machine.Amend == nil {
		return AmendResult{}, ErrNoAmend
	}
	amend := machine.Amend
	if amend.Permission != "" && (can == nil || !can(amend.Permission)) {
		return AmendResult{}, ErrTransitionForbidden
	}

	// An amend writes a new record into the source record's slot, so it takes
	// the same guard as any other calendar write: the process lock (the lock key
	// needs the stored resource), the transaction advisory lock, and the
	// overlap check on the new draft.
	unlock := func() {}
	var sessionUnlock func()
	if schema.Calendar != nil {
		if stored, err := s.Repository.GetRecord(ctx, collectionID, id); err == nil {
			if _, _, resource, err := schema.Calendar.slot(stored.Data); err == nil {
				lockKey := schema.Calendar.lockKey(ctx, schema.ID, resource)
				unlock = s.calendarLocks().Lock(lockKey)
				if sessionLocker, ok := s.Repository.(SessionAdvisoryLocker); ok {
					release, held, lockErr := sessionLocker.AdvisoryLockSession(ctx, lockKey)
					if lockErr != nil {
						unlock()
						return AmendResult{}, lockErr
					}
					if held {
						sessionUnlock = release
					}
				}
			}
		}
	}
	defer unlock()
	defer func() {
		if sessionUnlock != nil {
			sessionUnlock()
		}
	}()

	var result AmendResult
	var cancelledChanged bool
	err = s.InTransaction(ctx, func(tx Service) error {
		stored, err := tx.Repository.GetRecord(ctx, collectionID, id)
		if err != nil {
			return err
		}
		if tx.KeyProvider != nil {
			stored.Data, err = DecryptRecordData(schema, tx.KeyProvider, contextTenantID(ctx), stored.Data)
			if err != nil {
				return err
			}
		}
		if schema.Calendar != nil && sessionUnlock == nil {
			_, _, resource, _ := schema.Calendar.slot(stored.Data)
			if locker, ok := tx.Repository.(AdvisoryLocker); ok {
				release, err := locker.AdvisoryLock(ctx, schema.Calendar.lockKey(ctx, schema.ID, resource))
				if err != nil {
					return err
				}
				defer release()
			}
		}
		if expectedVersion > 0 && stored.Version != expectedVersion {
			return ErrVersionConflict
		}
		from, _ := stored.Data[machine.Field].(string)
		if from == "" {
			from = machine.Initial
		}
		if from == machine.Initial {
			return fmt.Errorf("%w: draft records cannot be amended; edit directly", ErrAmendNotAllowed)
		}

		afName := amend.amendedFromField()
		existing, err := tx.Repository.QueryRecords(ctx, collectionID, Query{
			Where: []Condition{{Field: afName, Op: Equals, Value: id, Typed: id}},
			Limit: 1,
		})
		if err != nil {
			return err
		}
		if len(existing) > 0 {
			return ErrAlreadyAmended
		}

		cancelled := stored
		if from != amend.CancelState {
			cancelled, err = tx.cancelForAmend(ctx, schema, stored, from, amend.CancelState, can)
			if err != nil {
				return err
			}
			cancelledChanged = true
		}

		draftData := maps.Clone(stored.Data)
		if draftData == nil {
			draftData = make(map[string]any)
		}
		numField := amend.NumberField
		if numField == "" {
			if seqs := schema.sequenceFields(); len(seqs) > 0 {
				numField = seqs[0].ID
			}
		}
		clean, err := schema.ValidateRecord(draftData)
		if err != nil {
			return err
		}
		if numField != "" {
			if numStr, ok := stored.Data[numField].(string); ok && numStr != "" {
				clean[numField] = NextRevisionNumber(numStr)
			}
		}
		now := time.Now()
		for _, seq := range schema.sequenceFields() {
			if seq.ID == numField {
				continue
			}
			numbers, ok := tx.Repository.(SequenceRepository)
			if !ok {
				return ErrNoTransactions
			}
			scope := seq.Sequence.Scope(now)
			n, err := numbers.NextSequence(ctx, collectionID, seq.ID, scope)
			if err != nil {
				return err
			}
			clean[seq.ID] = seq.Sequence.Format(scope, n)
		}
		clean[machine.Field] = machine.Initial
		clean[afName] = id
		if err := schema.carryRollups(clean, nil); err != nil {
			return err
		}
		if err := schema.checkAsserts(clean); err != nil {
			return err
		}
		// The draft replaces the source in the same slot; checking with the
		// source id keeps the superseded record from conflicting with itself
		// while still refusing a slot another record holds.
		if err := tx.checkCalendarSlot(ctx, schema, id, clean); err != nil {
			return err
		}
		unique, err := tx.prepareUniqueAndCheckRelations(ctx, schema, clean)
		if err != nil {
			return err
		}
		if !hasField(unique, afName) {
			unique = append(unique, Field{ID: afName, Unique: true})
		}
		toStore := maps.Clone(clean)
		if tx.KeyProvider != nil {
			toStore, err = EncryptRecordData(schema, tx.KeyProvider, contextTenantID(ctx), toStore)
			if err != nil {
				return err
			}
		}
		saveDraft := func(inner Service) (Record, error) {
			return inner.Repository.SaveRecord(ctx, collectionID, "", toStore, unique, 0)
		}
		var amended Record
		if len(schema.RollupParents) > 0 {
			amended, err = tx.withRollups(ctx, schema, "", saveDraft)
		} else {
			amended, err = saveDraft(tx)
		}
		if err != nil {
			if errors.Is(err, ErrUniqueValue) {
				if dup, qErr := tx.Repository.QueryRecords(ctx, collectionID, Query{
					Where: []Condition{{Field: afName, Op: Equals, Value: id, Typed: id}},
					Limit: 1,
				}); qErr == nil && len(dup) > 0 {
					return ErrAlreadyAmended
				}
			}
			return err
		}
		amended.Data = clean
		if tx.Hooks != nil && tx.Hooks.AfterSaveTx != nil {
			if err := tx.Hooks.AfterSaveTx(ctx, amended); err != nil {
				return err
			}
		}
		result = AmendResult{Cancelled: cancelled, Amended: amended}
		return nil
	})
	if err != nil {
		return AmendResult{}, err
	}
	if s.Hooks != nil {
		if cancelledChanged && s.Hooks.AfterUpdate != nil {
			s.Hooks.AfterUpdate(ctx, result.Cancelled)
		}
		if s.Hooks.AfterCreate != nil {
			s.Hooks.AfterCreate(ctx, result.Amended)
		}
	}
	return result, nil
}

func (s Service) cancelForAmend(ctx context.Context, schema Schema, stored Record, from, to string, can func(permission string) bool) (Record, error) {
	machine := schema.States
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
			message := strings.TrimSpace(step.Message)
			if message == "" {
				message = from + " to " + to + " is not possible yet"
			}
			return Record{}, fmt.Errorf("%w: %s", ErrTransitionNotAllowed, message)
		}
	}
	data := maps.Clone(stored.Data)
	clean, err := schema.ValidateRecord(data)
	if err != nil {
		return Record{}, err
	}
	clean[machine.Field] = to
	return s.persist(ctx, schema, stored.ID, clean, &stored, stored.Version)
}

func hasField(fields []Field, id string) bool {
	for _, field := range fields {
		if field.ID == id {
			return true
		}
	}
	return false
}
