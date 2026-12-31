// Package collections stores user-defined collection schemas and records in
// bounded, pre-migrated tables. A schema never executes SQL or creates DDL.
package collections

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hydrohq/hydrogo/internal/richtext"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	ErrInvalidSchema      = errors.New("invalid collection schema")
	ErrInvalidRecord      = errors.New("record does not match collection schema")
	ErrUniqueValue        = errors.New("a unique field value already exists")
	ErrCollectionNotFound = errors.New("collection not found")
	ErrRecordNotFound     = errors.New("record not found")
	ErrVersionConflict    = errors.New("record was changed since it was loaded")
	// ErrRecordInUse means other records still point at the record, so it cannot be deleted.
	ErrRecordInUse = errors.New("record is referenced by other records")
)

// RecordInUseError indicates a record cannot be deleted because it is referenced
// by another record under an on_delete: restrict constraint.
type RecordInUseError struct {
	CollectionID          string `json:"collection_id"`
	RecordID              string `json:"record_id"`
	FieldID               string `json:"field_id"`
	ReferencingCollection string `json:"referencing_collection"`
	ReferencingRecordID   string `json:"referencing_record_id"`
}

func (e *RecordInUseError) Error() string {
	return fmt.Sprintf("%s: record %s in %s is referenced by %s in %s on field %s", ErrRecordInUse.Error(), e.RecordID, e.CollectionID, e.ReferencingRecordID, e.ReferencingCollection, e.FieldID)
}

func (e *RecordInUseError) Unwrap() error {
	return ErrRecordInUse
}

const (
	MaxCollections    = 100
	MaxFields         = 64
	MaxRecordBytes    = 64 << 10
	MaxFieldTextBytes = 16 << 10
	// DefaultMaxRecords is the per-type, per-tenant record cap used when the
	// store has no configured limit (limits.records_per_type).
	DefaultMaxRecords = 100000
	// MaxListOffset bounds ?offset= so deep paging stays cheap.
	MaxListOffset = 10000
	// MaxDecimals is the most decimal places a number field can fix.
	MaxDecimals = 8
	// maxExactDigits keeps decimal values within what a float64 holds exactly.
	maxExactDigits = 15
)

type FieldKind string

const (
	Text         FieldKind = "text"
	RichText     FieldKind = "richtext"
	Number       FieldKind = "number"
	Boolean      FieldKind = "boolean"
	DateTime     FieldKind = "datetime"
	Select       FieldKind = "select"
	MultiSelect  FieldKind = "multi_select"
	Media        FieldKind = "media"
	Attachment   FieldKind = "attachment"
	Relation     FieldKind = "relation"
	RelationMany FieldKind = "relation_many"
	// Lines is an inline master-detail child table (see lines.go).
	Lines FieldKind = "lines"
)

type Field struct {
	ID       string    `json:"id"`
	Label    string    `json:"label"`
	Kind     FieldKind `json:"kind"`
	Required bool      `json:"required,omitempty"`
	Unique   bool      `json:"unique,omitempty"`
	Min      *float64  `json:"min,omitempty"`
	Max      *float64  `json:"max,omitempty"`
	Options  []string  `json:"options,omitempty"`
	Relation string    `json:"relation,omitempty"`
	// OnDelete defines the action when the referenced record is deleted:
	// "restrict" (default), "cascade", or "set_null".
	OnDelete string `json:"on_delete,omitempty"`
	// Localized fields keep one value per locale: the default locale's value
	// in the record, the others as translations (see Service.SaveTranslation).
	// Only text, rich text, media and select fields can be localized.
	Localized bool `json:"localized,omitempty"`
	// Indexed asks the store for a database index that serves filters and
	// lookups on this field. Only PostgreSQL builds them today; the flag is
	// a hint and never changes results.
	Indexed bool `json:"indexed,omitempty"`
	// Encrypted seals the field with AES-256-GCM before DB persistence.
	Encrypted bool `json:"encrypted,omitempty"`
	// BlindIndex maintains a domain-separated HMAC-SHA256 exact-match index alongside Encrypted.
	BlindIndex bool `json:"blind_index,omitempty"`
	// Sequence makes the server number new records (see Sequence). The value
	// is assigned on create, never changes, and any client value is ignored.
	Sequence *Sequence `json:"sequence,omitempty"`
	// Decimals fixes the number of decimal places of a number field (money:
	// 2). Values with more places, or too large to be held exactly, are
	// rejected instead of being rounded.
	Decimals *int `json:"decimals,omitempty"`
	// Computed makes the server calculate the field from other number fields
	// on every save (see Expr): the value is stored, a client value is
	// ignored. Needs Decimals, which defines the rounding.
	Computed string `json:"computed,omitempty"`
	// Rollup makes the server total the records of another type that point
	// at this one (see Rollup). Needs Decimals; read-only for clients.
	Rollup *Rollup `json:"rollup,omitempty"`
	// Fields are the nested row definitions of a lines field: simple kinds
	// only, no relations and no further nesting (see lines.go).
	// Format adds semantic validation and UI presentation hints (email, phone,
	// url for text; currency, percent, rating for number).
	Format        string  `json:"format,omitempty"`
	Currency      string  `json:"currency,omitempty"`
	CurrencyField string  `json:"currency_field,omitempty"`
	Fields        []Field `json:"fields,omitempty"`
	// MinRows and MaxRows bound the rows of a lines field (max 500).
	MinRows *int `json:"min_rows,omitempty"`
	MaxRows *int `json:"max_rows,omitempty"`
	// TotalField names the nested number field that receives the exact
	// line total. QuantityField and UnitPriceField name the nested number
	// fields it reads; all three are set together.
	TotalField     string `json:"total_field,omitempty"`
	QuantityField  string `json:"quantity_field,omitempty"`
	UnitPriceField string `json:"unit_price_field,omitempty"`
	// Optional exact *big.Rat discount/VAT/withholding line inputs and outputs.
	DiscountPctField     string `json:"discount_pct_field,omitempty"`
	TaxRateField         string `json:"tax_rate_field,omitempty"`
	WithholdingRateField string `json:"withholding_rate_field,omitempty"`
	NetTotalField        string `json:"net_total_field,omitempty"`
	TaxTotalField        string `json:"tax_total_field,omitempty"`
	// RollupField names a number field on the same record that receives the
	// exact sum of the row totals (or the row count without a total field).
	RollupField            string `json:"rollup_field,omitempty"`
	NetRollupField         string `json:"net_rollup_field,omitempty"`
	TaxRollupField         string `json:"tax_rollup_field,omitempty"`
	WithholdingRollupField string `json:"withholding_rollup_field,omitempty"`
}

type Schema struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Description string  `json:"description,omitempty"`
	Fields      []Field `json:"fields"`
	// Revisions keeps a snapshot of every saved version of a record (see
	// MaxRevisionsPerRecord).
	Revisions bool `json:"revisions,omitempty"`
	// RequireVersion enforces explicit expectedVersion >= 1 on record updates.
	RequireVersion bool `json:"require_version,omitempty"`
	// Rules validate and lock records; States restricts how a select field
	// changes. See Rule and StateMachine.
	Rules  []Rule        `json:"rules,omitempty"`
	States *StateMachine `json:"states,omitempty"`
	// Actions are declarative, parameterized actions clients can run on one
	// record or on a selection (see Action).
	Actions []Action `json:"actions,omitempty"`
	// RollupParents lists the types that total this type's records; set by
	// the loader of the types (contenttypes.Schemas), not written by hand.
	RollupParents []string `json:"rollup_parents,omitempty"`
	// Calendar, when set, books records into half-open time slots per resource
	// and refuses a write that overlaps another record (see calendar.go). Set
	// by the loader of the types (contenttypes.Schemas), not written by hand.
	Calendar *CalendarGuard `json:"calendar,omitempty"`
	// FXLock configures optional multi-currency conversion and state-based FX
	// rate locking (see fx.go).
	FXLock *FXLockConfig `json:"fx_lock,omitempty" yaml:"fx_lock,omitempty"`
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

func (s Schema) Validate() error {
	if !identifier.MatchString(s.ID) || strings.TrimSpace(s.Label) == "" || len(s.Label) > 128 || len(s.Description) > 1000 || len(s.Fields) == 0 || len(s.Fields) > MaxFields {
		return ErrInvalidSchema
	}
	seen := make(map[string]struct{}, len(s.Fields))
	for _, field := range s.Fields {
		if !identifier.MatchString(field.ID) || strings.TrimSpace(field.Label) == "" || len(field.Label) > 128 {
			return ErrInvalidSchema
		}
		if _, exists := seen[field.ID]; exists {
			return ErrInvalidSchema
		}
		seen[field.ID] = struct{}{}
		switch field.Kind {
		case Text, RichText, Number, Boolean, DateTime, Select, MultiSelect, Media, Attachment:
			if field.Relation != "" || field.OnDelete != "" {
				return ErrInvalidSchema
			}
		case Relation, RelationMany:
			if !identifier.MatchString(field.Relation) {
				return ErrInvalidSchema
			}
			if field.OnDelete != "" {
				switch strings.ToLower(field.OnDelete) {
				case "restrict", "cascade":
				case "set_null":
					if field.Required {
						return ErrInvalidSchema
					}
				default:
					return ErrInvalidSchema
				}
			}
		case Lines:
			if err := s.validateLinesField(field); err != nil {
				return err
			}
		default:
			return ErrInvalidSchema
		}
		if field.Decimals != nil && (field.Kind != Number || *field.Decimals < 0 || *field.Decimals > MaxDecimals) {
			return ErrInvalidSchema
		}
		if field.Computed != "" {
			if err := s.validateComputed(field); err != nil {
				return err
			}
		}
		if field.Rollup != nil && (field.Kind != Number || field.Decimals == nil || field.Computed != "" || field.Required || field.Unique || field.Localized || field.Sequence != nil || field.Rollup.validate() != nil) {
			return ErrInvalidSchema
		}
		if field.Sequence != nil && (field.Kind != Text || field.Localized || field.Sequence.validate() != nil) {
			return ErrInvalidSchema
		}
		if field.Localized && (field.Unique || !localizable(field.Kind)) {
			return ErrInvalidSchema
		}
		if field.BlindIndex && !field.Encrypted {
			return ErrInvalidSchema
		}
		if field.Encrypted && (field.Kind != Text || field.Localized || field.Unique || field.Sequence != nil) {
			return ErrInvalidSchema
		}
		if err := s.validateFieldFormat(field); err != nil {
			return err
		}
		if field.Min != nil && math.IsNaN(*field.Min) || field.Max != nil && math.IsNaN(*field.Max) || field.Min != nil && field.Max != nil && *field.Min > *field.Max {
			return ErrInvalidSchema
		}
		if field.Kind == Select || field.Kind == MultiSelect {
			if len(field.Options) == 0 || len(field.Options) > 100 {
				return ErrInvalidSchema
			}
			options := make(map[string]struct{}, len(field.Options))
			for _, option := range field.Options {
				if strings.TrimSpace(option) == "" || len(option) > 256 {
					return ErrInvalidSchema
				}
				if _, exists := options[option]; exists {
					return ErrInvalidSchema
				}
				options[option] = struct{}{}
			}
		} else if len(field.Options) > 0 {
			return ErrInvalidSchema
		}
	}
	if err := s.validateActions(); err != nil {
		return err
	}
	if err := s.validateFXLock(); err != nil {
		return err
	}
	return s.validateRulesAndStates()
}

func (s Schema) ValidateRecord(data map[string]any) (map[string]any, error) {
	if err := s.Validate(); err != nil || len(data) > MaxFields {
		return nil, ErrInvalidRecord
	}
	allowed := make(map[string]Field, len(s.Fields))
	for _, field := range s.Fields {
		allowed[field.ID] = field
	}
	for id := range data {
		if _, ok := allowed[id]; !ok {
			return nil, fmt.Errorf("%w: unknown field %q", ErrInvalidRecord, id)
		}
	}
	clean := make(map[string]any, len(data))
	linesRollup := s.lineRollupFields()
	fxBaseField := ""
	if s.FXLock != nil {
		fxBaseField = s.FXLock.BaseAmountField
	}
	for _, field := range s.Fields {
		if field.Sequence != nil || field.Computed != "" || field.Rollup != nil || linesRollup[field.ID] || (fxBaseField != "" && field.ID == fxBaseField) || (s.States != nil && s.States.Field == field.ID) {
			// Numbered by the server on create (Service.saveRecord) or
			// calculated below.
			continue
		}
		if field.Kind == Lines {
			// Validated and calculated after the scalar fields so a computed
			// expression can read the rollup (see applyLines).
			continue
		}
		value, present := data[field.ID]
		if !present || value == nil || value == "" {
			if field.Required {
				return nil, fieldError(field.ID)
			}
			continue
		}
		if err := validateValue(field, value); err != nil {
			return nil, fieldError(field.ID)
		}
		clean[field.ID] = storedValue(field, value)
	}
	if err := s.applyLines(clean, data); err != nil {
		return nil, err
	}
	if err := s.applyComputed(clean); err != nil {
		return nil, err
	}
	if err := s.applyFXConversion(clean); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(clean)
	if err != nil || len(encoded) > MaxRecordBytes {
		return nil, ErrInvalidRecord
	}
	return clean, nil
}

// ValidateFieldValue validates a single field value against field's schema rules.
func ValidateFieldValue(field Field, value any) error {
	return validateValue(field, value)
}

// PrepareDryRun validates a create payload, applies computed fields, initializes
// state-machine fields, and checks schema assert rules without persisting.
func (s Schema) PrepareDryRun(data map[string]any) (map[string]any, error) {
	clean, err := s.ValidateRecord(data)
	if err != nil {
		return nil, err
	}
	if s.States != nil {
		clean[s.States.Field] = s.States.Initial
	}
	if err := s.checkAsserts(clean); err != nil {
		return nil, err
	}
	return clean, nil
}

func validateValue(field Field, value any) error {
	switch field.Kind {
	case Text, RichText, Media, Attachment, Relation:
		text, ok := value.(string)
		if !ok || len(text) > MaxFieldTextBytes {
			return ErrInvalidRecord
		}
		if field.Kind == Relation && !identifier.MatchString(text) {
			return ErrInvalidRecord
		}
	case Number:
		number, ok := numeric(value)
		if !ok || field.Min != nil && number < *field.Min || field.Max != nil && number > *field.Max {
			return ErrInvalidRecord
		}
		if field.Decimals != nil && !fitsDecimals(number, *field.Decimals) {
			return ErrInvalidRecord
		}
	case Boolean:
		if _, ok := value.(bool); !ok {
			return ErrInvalidRecord
		}
	case DateTime:
		text, ok := value.(string)
		if !ok {
			return ErrInvalidRecord
		}
		if _, err := time.Parse(time.RFC3339, text); err != nil {
			return ErrInvalidRecord
		}
	case Select:
		text, ok := value.(string)
		if !ok || !contains(field.Options, text) {
			return ErrInvalidRecord
		}
	case MultiSelect:
		items, ok := value.([]any)
		if !ok || len(items) > len(field.Options) {
			return ErrInvalidRecord
		}
		seen := make(map[string]struct{}, len(items))
		for _, item := range items {
			text, ok := item.(string)
			if !ok || !contains(field.Options, text) {
				return ErrInvalidRecord
			}
			if _, exists := seen[text]; exists {
				return ErrInvalidRecord
			}
			seen[text] = struct{}{}
		}
	case RelationMany:
		items, ok := value.([]any)
		if !ok || len(items) > 100 {
			return ErrInvalidRecord
		}
		seen := make(map[string]struct{}, len(items))
		for _, item := range items {
			id, ok := item.(string)
			if !ok || !identifier.MatchString(id) {
				return ErrInvalidRecord
			}
			if _, exists := seen[id]; exists {
				return ErrInvalidRecord
			}
			seen[id] = struct{}{}
		}
	default:
		return ErrInvalidRecord
	}
	return validateFormattedValue(field, value)
}

// fitsDecimals reports whether n has at most places decimal places and is
// small enough to be held exactly (at most maxExactDigits significant digits
// once scaled), so money is never silently rounded.
func fitsDecimals(n float64, places int) bool {
	text := strconv.FormatFloat(math.Abs(n), 'f', -1, 64)
	whole, fraction, _ := strings.Cut(text, ".")
	return len(fraction) <= places && len(whole)+places <= maxExactDigits
}

func numeric(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, !math.IsNaN(number) && !math.IsInf(number, 0)
	case float32:
		return float64(number), !math.IsNaN(float64(number)) && !math.IsInf(float64(number), 0)
	case int:
		return float64(number), true
	case int64:
		return float64(number), true
	default:
		return 0, false
	}
}

func fieldError(id string) error { return fmt.Errorf("%w: %s", ErrInvalidRecord, id) }
func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// storedValue is what is persisted for an already validated value. Rich text
// is sanitized on every write path (create, update, batch, CSV import,
// translations) so a public API consumer that renders it with innerHTML
// cannot be handed a script.
func storedValue(field Field, value any) any {
	if field.Kind == RichText {
		if text, ok := value.(string); ok {
			return richtext.Clean(text)
		}
	}
	if field.Kind == DateTime {
		if text, ok := value.(string); ok {
			if parsed, err := time.Parse(time.RFC3339, text); err == nil {
				return parsed.UTC().Format(time.RFC3339Nano)
			}
		}
	}
	return value
}
