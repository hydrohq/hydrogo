// Package adminstudio provides the metadata boundary used by generated admin
// surfaces. It describes a module without giving the UI direct database access.
package adminstudio

import (
	"errors"
	"slices"
	"sort"
	"strings"
)

var ErrInvalidCollection = errors.New("invalid admin collection")

type FieldKind string

const (
	FieldText       FieldKind = "text"
	FieldNumber     FieldKind = "number"
	FieldStatus     FieldKind = "status"
	FieldRelation   FieldKind = "relation"
	FieldBoolean    FieldKind = "boolean"
	FieldDate       FieldKind = "date"
	FieldMedia      FieldKind = "media"
	FieldAttachment FieldKind = "attachment"
	FieldRichText   FieldKind = "richtext"
	FieldSelect     FieldKind = "select"
	FieldArray      FieldKind = "array"
	FieldBlocks     FieldKind = "blocks"
)

// FieldRegistry is the provider-neutral field vocabulary used by generated
// admin metadata. A Client Edition can map these kinds to any widget system.
type FieldRegistry struct{ kinds map[FieldKind]struct{} }

func NewFieldRegistry() FieldRegistry {
	kinds := []FieldKind{FieldText, FieldNumber, FieldStatus, FieldRelation, FieldBoolean, FieldDate, FieldMedia, FieldAttachment, FieldRichText, FieldSelect, FieldArray, FieldBlocks}
	set := make(map[FieldKind]struct{}, len(kinds))
	for _, kind := range kinds {
		set[kind] = struct{}{}
	}
	return FieldRegistry{kinds: set}
}

func (r FieldRegistry) Supports(kind FieldKind) bool {
	_, ok := r.kinds[kind]
	return ok
}

type Field struct {
	ID                     string                       `json:"id"`
	Label                  string                       `json:"label"`
	Labels                 map[string]string            `json:"labels,omitempty"`
	Help                   string                       `json:"help,omitempty"`
	Helps                  map[string]string            `json:"helps,omitempty"`
	Placeholder            string                       `json:"placeholder,omitempty"`
	Placeholders           map[string]string            `json:"placeholders,omitempty"`
	Default                any                          `json:"default,omitempty"`
	Kind                   FieldKind                    `json:"kind"`
	Widget                 string                       `json:"widget,omitempty"`
	Format                 string                       `json:"format,omitempty"`
	Currency               string                       `json:"currency,omitempty"`
	CurrencyField          string                       `json:"currency_field,omitempty"`
	Required               bool                         `json:"required"`
	ReadOnly               bool                         `json:"read_only,omitempty"`
	ReadOnlyWhen           string                       `json:"read_only_when,omitempty"`
	Private                bool                         `json:"private,omitempty"`
	Localized              bool                         `json:"localized,omitempty"`
	VisibleInList          bool                         `json:"visible_in_list"`
	Searchable             bool                         `json:"searchable,omitempty"`
	Filterable             bool                         `json:"filterable,omitempty"`
	Encrypted              bool                         `json:"encrypted,omitempty"`
	BlindIndex             bool                         `json:"blind_index,omitempty"`
	ExactMatchOnly         bool                         `json:"exact_match_only,omitempty"`
	NonSortable            bool                         `json:"non_sortable,omitempty"`
	Options                []string                     `json:"options,omitempty"`
	OptionLabels           map[string]map[string]string `json:"option_labels,omitempty"`
	Relation               *RelationRef                 `json:"relation,omitempty"`
	ReadPermission         string                       `json:"read_permission,omitempty"`
	WritePermission        string                       `json:"write_permission,omitempty"`
	ConditionalField       string                       `json:"conditional_field,omitempty"`
	ConditionalValue       any                          `json:"conditional_value,omitempty"`
	Fields                 []Field                      `json:"fields,omitempty"`
	MinRows                *int                         `json:"min_rows,omitempty"`
	MaxRows                *int                         `json:"max_rows,omitempty"`
	TotalField             string                       `json:"total_field,omitempty"`
	QuantityField          string                       `json:"quantity_field,omitempty"`
	UnitPriceField         string                       `json:"unit_price_field,omitempty"`
	DiscountPctField       string                       `json:"discount_pct_field,omitempty"`
	TaxRateField           string                       `json:"tax_rate_field,omitempty"`
	WithholdingRateField   string                       `json:"withholding_rate_field,omitempty"`
	NetTotalField          string                       `json:"net_total_field,omitempty"`
	TaxTotalField          string                       `json:"tax_total_field,omitempty"`
	RollupField            string                       `json:"rollup_field,omitempty"`
	NetRollupField         string                       `json:"net_rollup_field,omitempty"`
	TaxRollupField         string                       `json:"tax_rollup_field,omitempty"`
	WithholdingRollupField string                       `json:"withholding_rollup_field,omitempty"`
}

type RelationRef struct {
	Collection  string `json:"collection"`
	Cardinality string `json:"cardinality"`
	MaxItems    int    `json:"max_items,omitempty"`
	ValueField  string `json:"value_field,omitempty"`
}

type ActionInput struct {
	ID        string   `json:"id" yaml:"id"`
	Label     string   `json:"label" yaml:"label"`
	Kind      string   `json:"kind" yaml:"kind"`
	Required  bool     `json:"required,omitempty" yaml:"required,omitempty"`
	Options   []string `json:"options,omitempty" yaml:"options,omitempty"`
	Min       *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max       *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	MaxLength int      `json:"max_length,omitempty" yaml:"max_length,omitempty"`
}

type ConfirmPrompt struct {
	Enabled     bool              `json:"enabled"`
	Title       string            `json:"title,omitempty"`
	Titles      map[string]string `json:"titles,omitempty"`
	Message     string            `json:"message,omitempty"`
	Messages    map[string]string `json:"messages,omitempty"`
	Button      string            `json:"button,omitempty"`
	Buttons     map[string]string `json:"buttons,omitempty"`
	Style       string            `json:"style,omitempty"`
	RequireText string            `json:"require_text,omitempty"`
}

type Action struct {
	Label      string            `json:"label" yaml:"label"`
	Labels     map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Href       string            `json:"href,omitempty" yaml:"href,omitempty"`
	CopyText   string            `json:"copy_text,omitempty" yaml:"copy_text,omitempty"`
	Style      string            `json:"style,omitempty" yaml:"style,omitempty"`
	ID         string            `json:"id,omitempty" yaml:"id,omitempty"`
	Scope      string            `json:"scope,omitempty" yaml:"scope,omitempty"`
	Permission string            `json:"permission,omitempty" yaml:"permission,omitempty"`
	When       string            `json:"when,omitempty" yaml:"when,omitempty"`
	Confirm    *ConfirmPrompt    `json:"confirm,omitempty" yaml:"confirm,omitempty"`
	Inputs     []ActionInput     `json:"inputs,omitempty" yaml:"inputs,omitempty"`
}

// Collection sources: a YAML content type served by the generic content API,
// or a module with its own JSON surface and admin screens.
const (
	SourceContentType = "content_type"
	SourceModule      = "module"
)

// Collection is presentation metadata only. Mutations must still go through
// the module application service and its authorization policy.
type Collection struct {
	ID           string            `json:"id"`
	Type         string            `json:"type,omitempty"`
	Label        string            `json:"label"`
	Labels       map[string]string `json:"labels,omitempty"`
	Description  string            `json:"description"`
	Descriptions map[string]string `json:"descriptions,omitempty"`
	Group        string            `json:"group,omitempty"`
	Icon         string            `json:"icon,omitempty"`
	Hidden       bool              `json:"hidden,omitempty"`
	// Source says who serves the collection (SourceContentType or
	// SourceModule) and APIPath where its admin JSON API is mounted.
	Source  string `json:"source,omitempty"`
	APIPath string `json:"api_path,omitempty"`
	// ReadPermission is the collection-level permission a caller needs to see
	// and open the collection. Content types default to admin.content.read when
	// they do not declare permissions.read.
	ReadPermission string `json:"read_permission,omitempty"`
	// WritePermission is the collection-level permission for writes when the
	// content type declares its own permissions.write (empty means the generic
	// admin.content.write). The admin UI uses it to gate saved-view sharing.
	WritePermission string    `json:"write_permission,omitempty"`
	TitleField      string    `json:"title_field,omitempty"`
	Versioned       bool      `json:"versioned,omitempty"`
	Revisions       bool      `json:"revisions,omitempty"`
	Drafts          bool      `json:"drafts,omitempty"`
	Localization    bool      `json:"localization,omitempty"`
	Workflow        *Workflow `json:"workflow,omitempty"`
	// StateMachine describes a state machine on one select field; the admin
	// offers the allowed steps as buttons (POST <api_path>/<id>/state).
	StateMachine *StateMachine `json:"state_machine,omitempty"`
	FXLock       *FXLock       `json:"fx_lock,omitempty"`
	// Views declares the list's saved filter tabs and an optional Kanban
	// board, when the collection has them.
	Views       *Views       `json:"views,omitempty"`
	Fields      []Field      `json:"fields"`
	Actions     []Action     `json:"actions,omitempty"`
	BulkActions []Action     `json:"bulk_actions,omitempty"`
	Conversions []Conversion `json:"conversions,omitempty"`
	Kits        []Kit        `json:"kits,omitempty"`
}

// Conversion exposes a declarative document conversion button to the admin UI.
type Conversion struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	Labels     map[string]string `json:"labels,omitempty"`
	Style      string            `json:"style,omitempty"`
	Confirm    *ConfirmPrompt    `json:"confirm,omitempty"`
	Target     string            `json:"target"`
	FromStates []string          `json:"from_states,omitempty"`
	Permission string            `json:"permission,omitempty"`
	When       string            `json:"when,omitempty"`
	Single     bool              `json:"single,omitempty"`
}

// AmendPolicy exposes cancel-and-amend settings to the admin UI.
type AmendPolicy struct {
	CancelState string `json:"cancel_state"`
	Permission  string `json:"permission,omitempty"`
}

// FXLock exposes multi-currency conversion and lock states to the admin UI.
type FXLock struct {
	CurrencyField   string   `json:"currency_field"`
	FXRateField     string   `json:"fx_rate_field"`
	AmountField     string   `json:"amount_field,omitempty"`
	BaseAmountField string   `json:"base_amount_field,omitempty"`
	LockStates      []string `json:"lock_states,omitempty"`
}

// StateMachine is the admin's view of a type's states: the select field that
// holds the state, where records start, and the steps between states.
type StateMachine struct {
	Field       string            `json:"field"`
	Initial     string            `json:"initial"`
	Transitions []StateTransition `json:"transitions"`
	Amend       *AmendPolicy      `json:"amend,omitempty"`
}

// StateTransition is one allowed step. Permission is informational: the
// server decides whether the caller may take it.
type StateTransition struct {
	From       string            `json:"from"`
	To         string            `json:"to"`
	Label      string            `json:"label,omitempty"`
	Labels     map[string]string `json:"labels,omitempty"`
	Style      string            `json:"style,omitempty"`
	Confirm    *ConfirmPrompt    `json:"confirm,omitempty"`
	Permission string            `json:"permission,omitempty"`
	Inputs     []ActionInput     `json:"inputs,omitempty"`
}

type Registry struct {
	collections []Collection
}

// Manifest is the build-time registry consumed by Edition Admin composition.
type Manifest struct {
	Version   string       `json:"version"`
	Resources []Collection `json:"resources"`
}

func NewRegistry(collections []Collection) (Registry, error) {
	seen := make(map[string]struct{}, len(collections))
	copyCollections := append([]Collection(nil), collections...)
	for _, collection := range copyCollections {
		if err := validateCollection(collection); err != nil {
			return Registry{}, err
		}
		if _, exists := seen[collection.ID]; exists {
			return Registry{}, ErrInvalidCollection
		}
		seen[collection.ID] = struct{}{}
	}
	sort.Slice(copyCollections, func(i, j int) bool { return copyCollections[i].ID < copyCollections[j].ID })
	return Registry{collections: copyCollections}, nil
}

func (r Registry) Collections() []Collection {
	collections := make([]Collection, len(r.collections))
	for i, collection := range r.collections {
		collections[i] = cloneCollection(collection)
	}
	return collections
}

func (r Registry) Collection(id string) (Collection, bool) {
	for _, collection := range r.collections {
		if collection.ID == id {
			return cloneCollection(collection), true
		}
	}
	return Collection{}, false
}

func validateCollection(collection Collection) error {
	if strings.TrimSpace(collection.ID) == "" || (collection.Type != "" && collection.Type != "collection" && collection.Type != "global") || strings.TrimSpace(collection.Label) == "" || len(collection.Fields) == 0 {
		return ErrInvalidCollection
	}
	if collection.Source != "" && collection.Source != SourceContentType && collection.Source != SourceModule {
		return ErrInvalidCollection
	}
	if collection.APIPath != "" && (!strings.HasPrefix(collection.APIPath, "/") || strings.HasPrefix(collection.APIPath, "//")) {
		return ErrInvalidCollection
	}
	seenFields := make(map[string]struct{}, len(collection.Fields))
	fieldRegistry := NewFieldRegistry()
	localizedFields := 0
	titleFieldFound := collection.TitleField == ""
	for _, field := range collection.Fields {
		if strings.TrimSpace(field.ID) == "" || strings.TrimSpace(field.Label) == "" || !fieldRegistry.Supports(field.Kind) {
			return ErrInvalidCollection
		}
		if field.Widget != "" && !supportedWidget(field.Widget) {
			return ErrInvalidCollection
		}
		if field.Localized {
			localizedFields++
			if !collection.Localization || field.Kind == FieldBoolean || field.Kind == FieldRelation || field.ReadOnly || field.Searchable || field.Filterable {
				return ErrInvalidCollection
			}
		}
		isRelationField := field.Kind == FieldRelation || (field.Kind == FieldText && field.Widget == "relation")
		if field.Relation != nil && (!isRelationField || field.Relation.Collection == "" || (field.Relation.Cardinality != "one" && field.Relation.Cardinality != "many") || (field.Relation.Cardinality == "one" && field.Relation.MaxItems != 0) || (field.Relation.Cardinality == "many" && (field.Relation.MaxItems < 0 || field.Relation.MaxItems > 100))) {
			return ErrInvalidCollection
		}
		if _, exists := seenFields[field.ID]; exists {
			return ErrInvalidCollection
		}
		seenFields[field.ID] = struct{}{}
		if field.ID == collection.TitleField {
			titleFieldFound = true
		}
		seenOptions := make(map[string]struct{}, len(field.Options))
		for _, option := range field.Options {
			if strings.TrimSpace(option) == "" {
				return ErrInvalidCollection
			}
			if _, exists := seenOptions[option]; exists {
				return ErrInvalidCollection
			}
			seenOptions[option] = struct{}{}
		}
	}
	if collection.Localization != (localizedFields > 0) || collection.Localization && (!collection.Versioned || !collection.Revisions) || collection.Drafts && (!collection.Revisions || collection.Workflow == nil || !slices.Contains(collection.Workflow.States, StateDraft) || !slices.Contains(collection.Workflow.States, StatePublished)) {
		return ErrInvalidCollection
	}
	if !titleFieldFound {
		return ErrInvalidCollection
	}
	if collection.Workflow != nil {
		workflow := collection.Workflow
		// A workflow needs versioned records for its compare-and-set
		// transitions; revision history is optional.
		if !collection.Versioned || workflow.StateField == "" || workflow.Validate() != nil {
			return ErrInvalidCollection
		}
		stateField, found := func() (Field, bool) {
			for _, field := range collection.Fields {
				if field.ID == workflow.StateField {
					return field, true
				}
			}
			return Field{}, false
		}()
		if !found || (stateField.Kind != FieldStatus && stateField.Kind != FieldSelect && stateField.Widget != "select") {
			return ErrInvalidCollection
		}
		if len(stateField.Options) > 0 {
			allowed := make(map[string]struct{}, len(stateField.Options))
			for _, option := range stateField.Options {
				allowed[option] = struct{}{}
			}
			for _, state := range workflow.States {
				if _, ok := allowed[string(state)]; !ok {
					return ErrInvalidCollection
				}
			}
		}
	}
	if err := ValidateKits(collection.Kits); err != nil {
		return ErrInvalidCollection
	}
	for _, action := range collection.Actions {
		if strings.TrimSpace(action.Label) == "" {
			return ErrInvalidCollection
		}
		if strings.TrimSpace(action.ID) == "" && (!strings.HasPrefix(action.Href, "/") || strings.HasPrefix(action.Href, "//")) {
			return ErrInvalidCollection
		}
	}
	for _, action := range collection.BulkActions {
		if strings.TrimSpace(action.Label) == "" {
			return ErrInvalidCollection
		}
		if strings.TrimSpace(action.ID) == "" && (!strings.HasPrefix(action.Href, "/") || strings.HasPrefix(action.Href, "//")) {
			return ErrInvalidCollection
		}
	}
	return nil
}

func supportedWidget(widget string) bool {
	switch widget {
	case "text", "textarea", "number", "boolean", "date", "datetime", "datetime-local", "select", "media", "attachment", "richtext", "block-editor", "relation", "array", "blocks", "currency", "checkbox", "hidden", "list", "lines":
		return true
	default:
		return false
	}
}

func cloneCollection(collection Collection) Collection {
	clone := collection
	clone.Fields = make([]Field, len(collection.Fields))
	for i, field := range collection.Fields {
		clone.Fields[i] = field
		clone.Fields[i].Options = append([]string(nil), field.Options...)
		clone.Fields[i].Helps = cloneMap(field.Helps)
		clone.Fields[i].Placeholders = cloneMap(field.Placeholders)
		if len(field.OptionLabels) > 0 {
			ol := make(map[string]map[string]string, len(field.OptionLabels))
			for opt, locs := range field.OptionLabels {
				inner := make(map[string]string, len(locs))
				for k, v := range locs {
					inner[k] = v
				}
				ol[opt] = inner
			}
			clone.Fields[i].OptionLabels = ol
		}
		if field.Relation != nil {
			relation := *field.Relation
			clone.Fields[i].Relation = &relation
		}
	}
	clone.Actions = append([]Action(nil), collection.Actions...)
	clone.BulkActions = append([]Action(nil), collection.BulkActions...)
	clone.Kits = append([]Kit(nil), collection.Kits...)
	if collection.Workflow != nil {
		workflow := *collection.Workflow
		workflow.States = append([]PublicationState(nil), collection.Workflow.States...)
		workflow.Transitions = make(map[PublicationState][]PublicationState, len(collection.Workflow.Transitions))
		for from, to := range collection.Workflow.Transitions {
			workflow.Transitions[from] = append([]PublicationState(nil), to...)
		}
		clone.Workflow = &workflow
	}
	return clone
}

func cloneMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
