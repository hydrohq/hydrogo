package collections

import (
	"errors"
	"fmt"
	"math/big"
)

// ErrFXLocked is returned when an update attempts to change the currency or FX
// rate of a document whose state is listed in FXLockConfig.LockStates.
var ErrFXLocked = errors.New("currency and fx_rate are locked in the current state")

// FXLockConfig declares exact *big.Rat multi-currency conversion and
// state-based locking for currency and FX rate snapshot fields on a record.
type FXLockConfig struct {
	CurrencyField   string   `json:"currency_field" yaml:"currency_field"`
	FXRateField     string   `json:"fx_rate_field" yaml:"fx_rate_field"`
	AmountField     string   `json:"amount_field,omitempty" yaml:"amount_field,omitempty"`
	BaseAmountField string   `json:"base_amount_field,omitempty" yaml:"base_amount_field,omitempty"`
	LockStates      []string `json:"lock_states,omitempty" yaml:"lock_states,omitempty"`
}

func (s Schema) validateFXLock() error {
	fx := s.FXLock
	if fx == nil {
		return nil
	}
	cur, ok := s.fieldByID(fx.CurrencyField)
	if !ok || (cur.Kind != Text && cur.Kind != Select) {
		return ErrInvalidSchema
	}
	rate, ok := s.fieldByID(fx.FXRateField)
	if !ok || rate.Kind != Number || rate.Decimals == nil {
		return ErrInvalidSchema
	}
	if fx.CurrencyField == fx.FXRateField {
		return ErrInvalidSchema
	}
	if fx.BaseAmountField != "" {
		if fx.AmountField == "" || fx.AmountField == fx.BaseAmountField || fx.BaseAmountField == fx.FXRateField {
			return ErrInvalidSchema
		}
		amt, ok := s.fieldByID(fx.AmountField)
		if !ok || amt.Kind != Number {
			return ErrInvalidSchema
		}
		base, ok := s.fieldByID(fx.BaseAmountField)
		if !ok || base.Kind != Number || base.Decimals == nil || base.Required || base.Computed != "" || base.Rollup != nil || base.Sequence != nil || s.lineRollupFields()[fx.BaseAmountField] {
			return ErrInvalidSchema
		}
	} else if fx.AmountField != "" {
		return ErrInvalidSchema
	}
	if len(fx.LockStates) > 0 {
		if s.States == nil {
			return ErrInvalidSchema
		}
		stateField, ok := s.fieldByID(s.States.Field)
		if !ok {
			return ErrInvalidSchema
		}
		allowed := make(map[string]bool, len(stateField.Options))
		for _, opt := range stateField.Options {
			allowed[opt] = true
		}
		for _, st := range fx.LockStates {
			if st == "" || !allowed[st] {
				return ErrInvalidSchema
			}
		}
	}
	return nil
}

// applyFXConversion rejects non-positive fx_rate values and computes the exact
// BaseAmountField = AmountField * FXRateField using *big.Rat.
func (s Schema) applyFXConversion(clean map[string]any) error {
	fx := s.FXLock
	if fx == nil {
		return nil
	}
	rawRate, hasRate := clean[fx.FXRateField]
	if !hasRate || rawRate == nil {
		return nil
	}
	rate, ok := ExactNumber(rawRate)
	if !ok || rate.Cmp(ratZero) <= 0 {
		return fieldError(fx.FXRateField)
	}
	if fx.BaseAmountField == "" || fx.AmountField == "" {
		return nil
	}
	rawAmt, hasAmt := clean[fx.AmountField]
	if !hasAmt || rawAmt == nil {
		return nil
	}
	amt, ok := ExactNumber(rawAmt)
	if !ok {
		return fieldError(fx.AmountField)
	}
	baseField, _ := s.fieldByID(fx.BaseAmountField)
	converted := new(big.Rat).Mul(amt, rate)
	val, err := ratValue(converted, *baseField.Decimals)
	if err != nil {
		return fieldError(fx.BaseAmountField)
	}
	clean[fx.BaseAmountField] = val
	return nil
}

// checkFXLock refuses updates that alter CurrencyField or FXRateField while
// the stored record sits in one of FXLockConfig.LockStates.
func (s Schema) checkFXLock(stored, next map[string]any) error {
	fx := s.FXLock
	if fx == nil || len(fx.LockStates) == 0 || s.States == nil || stored == nil {
		return nil
	}
	curState, _ := stored[s.States.Field].(string)
	locked := false
	for _, st := range fx.LockStates {
		if st == curState {
			locked = true
			break
		}
	}
	if !locked {
		return nil
	}
	if !sameFXValue(stored[fx.CurrencyField], next[fx.CurrencyField]) || !sameFXValue(stored[fx.FXRateField], next[fx.FXRateField]) {
		return ErrFXLocked
	}
	return nil
}

func sameFXValue(a, b any) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	if ar, aok := ExactNumber(a); aok {
		if br, bok := ExactNumber(b); bok {
			return ar.Cmp(br) == 0
		}
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}
