// Package contenttypes turns YAML content-type definitions into the two
// runtime shapes HydroGo needs: a collections.Schema for storage and
// validation, and an adminstudio.Collection for the generic admin screens.
//
// One file per type lives in the content-types directory:
//
//	id: faq
//	label: FAQ
//	title_field: question
//	public: true
//	drafts: true
//	revisions: true
//	fields:
//	  - {id: question, label: Question, kind: text, required: true, list: true, searchable: true}
//	  - {id: answer, label: Answer, kind: richtext, required: true, searchable: true}
//	  - {id: category, label: Category, kind: select, options: [general, billing], list: true, filterable: true}
//	  - {id: owner, label: Owner, kind: relation, to: team}
//
// Type keys: id, label, description, group, icon, title_field, fields, and:
//
//   - public: serve published records at /api/v1/content/{id}.
//   - drafts: give records a draft/published status (a "status" field the
//     admin changes with Publish and Move to draft). New records are drafts;
//     the public API never returns drafts.
//   - revisions: keep the last 50 saved versions of each record. The edit
//     page lists them; each can be compared with the current record and
//     restored (restoring saves a new version and keeps the current status).
//
// Field keys: id, label, kind, required, unique, options (select), to and
// many (relation), min and max (number), and:
//
//   - list: show the field as a column in the admin list. List columns are
//     sortable by clicking their heading.
//   - searchable: include the field in the admin list search and the public
//     API's ?search= (text, textarea, richtext, select).
//   - filterable: add a filter for the field to the admin list and allow
//     ?filter[field]= on the public API (text, textarea, select, number,
//     boolean, date, datetime and single relation fields). Beyond equality
//     the API accepts filter[field][ne|gt|gte|lt|lte|in|null|contains]=value; gt, gte,
//     lt and lte need a number or date field, in takes a comma separated
//     list (at most 50 values), contains matches substrings on text/select fields,
//     and null takes true or false.
//   - decimals: 2 fixes the decimal places of a number field (money). A
//     value with more places, or too large to be held exactly (more than 15
//     digits including the places), is rejected, never rounded.
//   - computed: "quantity * unit_price" calculates a number field on the
//     server on every save, with exact decimal arithmetic. It needs
//     decimals (the result is rounded half away from zero to that many
//     places), reads only number fields declared before it, and supports
//   - - * /, parentheses and abs, min, max and round(x, places). The
//     stored value is returned like any field, a client value is ignored,
//     and the field is read-only in the admin.
//   - sequence: {prefix: "INV-{yyyy}-", pad: 5}: number new records
//     without gaps ("INV-2026-00001", "INV-2026-00002", ...). The counter
//     restarts when the expanded prefix changes ({yyyy}, {yy} and {mm} are
//     replaced by the current UTC year and month). Text fields only; the
//     server sets the value on create, it never changes, and a value sent
//     by a client is ignored. The field is unique and read-only in the admin.
//   - localized: keep one value per site locale (text, textarea, richtext,
//     media; not together with unique, searchable or filterable). A type
//     with localized fields needs revisions: true. The record holds the
//     default locale's value; the admin edits the other locales through
//     its locale tabs, and the public API's ?locale= returns them, falling
//     back to the default locale per field. Localization is active only
//     when the site has i18n enabled with more than one locale; otherwise
//     the flag changes nothing.
//
// Rules and states (type level, next to fields):
//
//	rules:
//	  - assert: "quantity > 0"                 # every saved record must satisfy it
//	    message: "Quantity must be positive"
//	  - when: "status == 'posted'"             # ...only while the record is posted
//	    assert: "total > 0"
//	  - when: "status == 'posted'"             # a stored record matching it is locked:
//	    readonly: true                         # no edits, no delete
//	    message: "Posted invoices are locked"
//	states:
//	  field: status                            # a select field; read-only in the admin
//	  initial: draft                           # new records start here
//	  transitions:
//	    - {from: draft, to: approved, permission: invoice.approve}
//	    - {from: approved, to: posted, when: "total > 0", message: "Nothing to post"}
//	    - {from: posted, to: void}
//
// Conditions use the expression language of computed fields plus comparisons
// (== != < <= > >=), && || !, 'text', true, false and empty(field); they may
// only read fields of the type. A save can never change the state field: it
// moves along transitions with POST /api/v1/admin/content/{type}/{id}/state
// {"to": "approved", "version": n}, which needs the transition's permission
// (admins have every permission) and runs the asserts on the resulting
// record. Readonly rules do not block transitions, so a locked record can
// still be voided.
//
// Views (optional) declare the admin list's saved filters, Kanban board and
// calendar grid:
//
//	views:
//	  tabs:
//	    - {id: mine, label: Mine, filter: "owner=@auth.id&status=open"}
//	  kanban: {id: board, label: Board, field: status, title_field: subject}
//	  calendar: {id: bookings, label: Bookings, starts_at: starts_at, ends_at: ends_at, resource_field: room}
//
// A tab filter is a list query the client runs; it is validated when the type
// loads and its @auth.id, @today, @this_week and @this_month macros expand per
// caller. The tab and column badges are counted server-side (views/counts) in
// one query. A Kanban field needs states or require_version: true, and a card
// move goes through the state endpoint, so transitions, permissions and the
// expected version still apply.
//
// A calendar view shows the records on a time grid at
// GET /api/v1/admin/content/{type}/calendar?from=&to=[&resource=] and guards
// writes against overlapping slots per resource with version CAS and
// Idempotency-Key support (see calendar.go and idempotency.go).
//
// The public API also accepts ?sort=field or ?sort=-field on any field and
// on created_at and updated_at.
//
// Actions (type level, next to fields) are parameterized buttons the server
// executes. A link entry (label + href) stays a plain admin button; an entry
// with an id and a scope is declarative:
//
//	actions:
//	  - {label: "Open on site", href: "/blog/{slug}"}
//	  - id: approve
//	    label: Approve
//	    scope: record                 # record or bulk
//	    permission: order.approve     # empty keeps the type's write permission
//	    when: "status == 'draft'"     # the record must match
//	    workflow: order_approved      # or handler: orders.approve
//	    inputs:
//	      - {id: comment, label: Comment, kind: text, required: true, max_length: 500}
//
// Inputs are validated before anything runs (required, type, select options,
// number bounds, text length, unknown keys refused). POST
// /api/v1/admin/content/{type}/{id}/actions/{action} {"inputs": {...},
// "version": n} runs a record action; POST
// /api/v1/admin/content-bulk-actions/{type}/{action} {"ids": [...],
// "inputs": {...}, "version": n | "versions": {id: n}} runs a bulk action.
// The version is an optimistic check (409 when the record moved on) and an
// Idempotency-Key header makes a retry replay the first result instead of
// running twice. State transitions accept the same "inputs" object, validated
// against the step's declared inputs.
package contenttypes

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/adminstudio"
	"github.com/hydrohq/hydrogo/internal/collections"
)

var ErrInvalidDefinition = errors.New("invalid content type definition")

// reserved field IDs are added by the storage layer to every record.
// "locale" is added to public API responses.
var reserved = map[string]bool{"id": true, "version": true, "created_at": true, "updated_at": true, "locale": true}

var permissionName = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// PermissionNames lists the custom permissions the definitions declare, for
// the permission catalog (type permissions and state-step permissions).
func PermissionNames(definitions []Definition) []string {
	seen := map[string]bool{}
	var names []string
	for _, d := range definitions {
		declared := []string{d.Permissions.Read, d.Permissions.Write}
		if d.Access != nil {
			declared = append(declared, d.Access.All)
		}
		for _, field := range d.Fields {
			declared = append(declared, field.Permission, field.ReadPermission, field.WritePermission)
		}
		if d.States != nil {
			for _, step := range d.States.Transitions {
				declared = append(declared, step.Permission)
			}
			if d.States.Amend != nil {
				declared = append(declared, d.States.Amend.Permission)
			}
		}
		for _, name := range declared {
			if name != "" && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
		for _, action := range d.Actions {
			if action.Permission == "" || seen[action.Permission] {
				continue
			}
			seen[action.Permission] = true
			names = append(names, action.Permission)
		}
		for _, conv := range d.Conversions {
			if conv.Permission == "" || seen[conv.Permission] {
				continue
			}
			seen[conv.Permission] = true
			names = append(names, conv.Permission)
		}
	}
	return names
}

var identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// Definition is one content type as written in YAML.
type Definition struct {
	ID    string `json:"id" yaml:"id"`
	Label string `json:"label" yaml:"label"`
	// Labels translates Label for the admin UI, keyed by admin locale (en, tr).
	Labels       map[string]string `json:"labels,omitempty" yaml:"labels,omitempty"`
	Description  string            `json:"description,omitempty" yaml:"description,omitempty"`
	Descriptions map[string]string `json:"descriptions,omitempty" yaml:"descriptions,omitempty"`
	Group        string            `json:"group,omitempty" yaml:"group,omitempty"`
	Icon         string            `json:"icon,omitempty" yaml:"icon,omitempty"`
	TitleField   string            `json:"title_field,omitempty" yaml:"title_field,omitempty"`
	Public       bool              `json:"public" yaml:"public"`
	// Drafts adds a draft/published status to every record. New records
	// start as drafts, the admin publishes and unpublishes them, and the
	// public API only returns published records.
	Drafts bool `json:"drafts" yaml:"drafts,omitempty"`
	// OwnerField names a text field that holds the submitting member's e-mail.
	// A signed-in member can then list their own records of a drafts type,
	// drafts included, with ?mine=1 on the public API (a customer's review
	// still waiting for approval). Nobody else sees those drafts.
	OwnerField string `json:"owner_field,omitempty" yaml:"owner_field,omitempty"`
	// Revisions keeps the last collections.MaxRevisionsPerRecord saved
	// versions of each record; the admin can view and restore them.
	Revisions bool `json:"revisions" yaml:"revisions,omitempty"`
	// RequireVersion enforces explicit expectedVersion >= 1 on record updates.
	RequireVersion bool `json:"require_version,omitempty" yaml:"require_version,omitempty"`
	// Rules validate and lock records; States restricts how a select field
	// changes (see the package documentation).
	// Permissions names the permissions that guard this type in the admin API
	// instead of the generic content permissions.
	// PeriodLock refuses changes to records dated in a closed period.
	PeriodLock *PeriodLock `json:"period_lock,omitempty" yaml:"period_lock,omitempty"`
	// Hooks consult side services before changes (see Hook).
	Hooks       []Hook       `json:"hooks,omitempty" yaml:"hooks,omitempty"`
	Realtime    bool         `json:"realtime,omitempty" yaml:"realtime,omitempty"`
	Singleton   bool         `json:"singleton,omitempty" yaml:"singleton,omitempty"`
	Actions     []Action     `json:"actions,omitempty" yaml:"actions,omitempty"`
	Conversions []Conversion `json:"conversions,omitempty" yaml:"conversions,omitempty"`
	// RelatedLists declares backlink tabs: child records whose relation
	// points at this record (see RelatedList).
	RelatedLists []RelatedList             `json:"related_lists,omitempty" yaml:"related_lists,omitempty"`
	AccessRules  *AccessRules              `json:"access_rules,omitempty" yaml:"access_rules,omitempty"`
	Access       *Access                   `json:"access,omitempty" yaml:"access,omitempty"`
	Permissions  Permissions               `json:"permissions,omitempty" yaml:"permissions,omitempty"`
	Rules        []collections.Rule        `json:"rules,omitempty" yaml:"rules,omitempty"`
	States       *collections.StateMachine `json:"states,omitempty" yaml:"states,omitempty"`
	// FXLock declares exact *big.Rat multi-currency conversion and state-based
	// locking for currency and FX rate snapshot fields.
	FXLock *collections.FXLockConfig `json:"fx_lock,omitempty" yaml:"fx_lock,omitempty"`
	// Views declares saved list filter tabs, Kanban board and calendar view
	// (see views.go and calendar.go).
	Views *Views `json:"views,omitempty" yaml:"views,omitempty"`
	// RetentionDays sets automated GDPR/KVKK expiration age for collection records (0 disables).
	RetentionDays int `json:"retention_days,omitempty" yaml:"retention_days,omitempty"`
	// LegalHold blocks automated retention anonymization or deletion across the entire collection.
	LegalHold bool `json:"legal_hold,omitempty" yaml:"legal_hold,omitempty"`
	// LegalHoldField names a boolean field that exempts individual records from retention purges when true.
	LegalHoldField string `json:"legal_hold_field,omitempty" yaml:"legal_hold_field,omitempty"`
	// SearchSynonyms declares collection-scoped synonym groups and one-way typo/alias expansions.
	SearchSynonyms []SearchSynonym `json:"search_synonyms,omitempty" yaml:"search_synonyms,omitempty"`
	Fields         []Field         `json:"fields" yaml:"fields"`
}

// Permissions guards one content type: Read for lists and reads, Write for
// creating, changing, deleting and state steps. An empty name keeps the
// generic admin.content.read / admin.content.write for that direction. Admins
// hold every permission; others get a named one from a per-user override.
type Permissions struct {
	Read  string `json:"read,omitempty" yaml:"read,omitempty"`
	Write string `json:"write,omitempty" yaml:"write,omitempty"`
}

// For returns the permission that guards reads or writes ("" = generic).
func (p Permissions) For(write bool) string {
	if write {
		return p.Write
	}
	return p.Read
}

// Field kinds: text, textarea, richtext, number, boolean, date, datetime,
// select, media, relation (with to and optionally many).
type Field struct {
	ID            string                       `json:"id" yaml:"id"`
	Label         string                       `json:"label" yaml:"label"`
	Labels        map[string]string            `json:"labels,omitempty" yaml:"labels,omitempty"`
	Help          string                       `json:"help,omitempty" yaml:"help,omitempty"`
	Helps         map[string]string            `json:"helps,omitempty" yaml:"helps,omitempty"`
	Placeholder   string                       `json:"placeholder,omitempty" yaml:"placeholder,omitempty"`
	Placeholders  map[string]string            `json:"placeholders,omitempty" yaml:"placeholders,omitempty"`
	Default       any                          `json:"default,omitempty" yaml:"default,omitempty"`
	Kind          string                       `json:"kind" yaml:"kind"`
	Format        string                       `json:"format,omitempty" yaml:"format,omitempty"`
	Currency      string                       `json:"currency,omitempty" yaml:"currency,omitempty"`
	CurrencyField string                       `json:"currency_field,omitempty" yaml:"currency_field,omitempty"`
	Required      bool                         `json:"required" yaml:"required,omitempty"`
	Unique        bool                         `json:"unique" yaml:"unique,omitempty"`
	List          bool                         `json:"list" yaml:"list,omitempty"`
	Options       []string                     `json:"options,omitempty" yaml:"options,omitempty"`
	OptionLabels  map[string]map[string]string `json:"option_labels,omitempty" yaml:"option_labels,omitempty"`
	To            string                       `json:"to,omitempty" yaml:"to,omitempty"`
	Many          bool                         `json:"many,omitempty" yaml:"many,omitempty"`
	ValueField    string                       `json:"value_field,omitempty" yaml:"value_field,omitempty"`
	OnDelete      string                       `json:"on_delete,omitempty" yaml:"on_delete,omitempty"`
	// Permission hides the field from everyone without it: it is left out of
	// admin reads, ignored on writes (stored values stay), and cannot be
	// filtered, sorted, grouped or summed. Not allowed on required, unique,
	// searchable or localized fields.
	Permission string `json:"permission,omitempty" yaml:"permission,omitempty"`
	// ReadPermission restricts reading the field to callers holding the named
	// permission (fail-closed if no checker is configured).
	ReadPermission string `json:"read_permission,omitempty" yaml:"read_permission,omitempty"`
	// WritePermission restricts setting or modifying the field to callers
	// holding the named permission (rejected with 403 Forbidden otherwise).
	WritePermission string `json:"write_permission,omitempty" yaml:"write_permission,omitempty"`
	// ConditionalField and ConditionalValue declare when the field is shown
	// in the admin UI based on another field's value.
	ConditionalField string `json:"conditional_field,omitempty" yaml:"conditional_field,omitempty"`
	ConditionalValue any    `json:"conditional_value,omitempty" yaml:"conditional_value,omitempty"`
	// ReadOnly marks the field read-only in admin metadata.
	ReadOnly bool `json:"read_only,omitempty" yaml:"read_only,omitempty"`
	// ReadOnlyWhen declares an expression (same syntax as rules) under which
	// the field is read-only in the admin UI.
	ReadOnlyWhen string `json:"read_only_when,omitempty" yaml:"read_only_when,omitempty"`
	// Private keeps the value out of the public API entirely (reads, list
	// results, the response to a public create) and out of its sort. The admin
	// still sees it. Use it for what a visitor may submit but must never read
	// back, such as a reviewer's e-mail. Not allowed on unique, searchable or
	// filterable fields, which would let a caller probe the hidden value.
	Private    bool     `json:"private,omitempty" yaml:"private,omitempty"`
	Visibility string   `json:"visibility,omitempty" yaml:"visibility,omitempty"`
	Min        *float64 `json:"min,omitempty" yaml:"min,omitempty"`
	Max        *float64 `json:"max,omitempty" yaml:"max,omitempty"`
	// Decimals fixes the decimal places of a number field (money: 2);
	// values with more places are rejected, never rounded.
	Decimals *int `json:"decimals,omitempty" yaml:"decimals,omitempty"`
	// Computed calculates a number field on the server from other number
	// fields declared before it; see collections.Expr.
	Computed string `json:"computed,omitempty" yaml:"computed,omitempty"`
	// Rollup totals the records of another type that point at this one
	// (see collections.Rollup); the field is read-only.
	Rollup *collections.Rollup `json:"rollup,omitempty" yaml:"rollup,omitempty"`
	// Widget "media" turns a text field into a media-library field in the admin
	// (pick, upload, or paste an address) without changing how the value is
	// stored: a field's kind cannot change once records exist, so this is how
	// an existing URL text field gets a picker.
	Widget string `json:"widget,omitempty" yaml:"widget,omitempty"`
	// Searchable fields (text, textarea, richtext, select) are matched by
	// the admin list search box and the public API's search parameter.
	Searchable bool `json:"searchable" yaml:"searchable,omitempty"`
	// SearchWeight sets an optional relevance boost (1-10) for searchable fields
	// indexed into collection full-text search. Requires searchable: true.
	SearchWeight int `json:"search_weight,omitempty" yaml:"search_weight,omitempty"`
	// Filterable fields (see the package documentation) get a filter in
	// the admin list and accept filter[field]= on the public API.
	Filterable bool `json:"filterable" yaml:"filterable,omitempty"`
	// Localized fields (text, textarea, richtext, media) have a value per
	// site locale; see the package documentation.
	Localized bool `json:"localized" yaml:"localized,omitempty"`
	// Sequence numbers new records on the server (text fields only): see
	// collections.Sequence. The field is read-only in the admin.
	Sequence *collections.Sequence `json:"sequence,omitempty" yaml:"sequence,omitempty"`
	// Lines declares an inline master-detail child table (see the package
	// documentation and collections.Lines): the rows are stored on the parent
	// record, so a parent and its lines are saved in one transaction.
	Fields []Field `json:"fields,omitempty" yaml:"fields,omitempty"`
	// MinRows and MaxRows bound the rows of a lines field (max 500).
	MinRows *int `json:"min_rows,omitempty" yaml:"min_rows,omitempty"`
	MaxRows *int `json:"max_rows,omitempty" yaml:"max_rows,omitempty"`
	// TotalField, QuantityField and UnitPriceField make the server keep an
	// exact line total per row: quantity * unit price, rounded half away from
	// zero to the total field's decimals. Set all three or none.
	TotalField             string `json:"total_field,omitempty" yaml:"total_field,omitempty"`
	QuantityField          string `json:"quantity_field,omitempty" yaml:"quantity_field,omitempty"`
	UnitPriceField         string `json:"unit_price_field,omitempty" yaml:"unit_price_field,omitempty"`
	DiscountPctField       string `json:"discount_pct_field,omitempty" yaml:"discount_pct_field,omitempty"`
	TaxRateField           string `json:"tax_rate_field,omitempty" yaml:"tax_rate_field,omitempty"`
	WithholdingRateField   string `json:"withholding_rate_field,omitempty" yaml:"withholding_rate_field,omitempty"`
	NetTotalField          string `json:"net_total_field,omitempty" yaml:"net_total_field,omitempty"`
	TaxTotalField          string `json:"tax_total_field,omitempty" yaml:"tax_total_field,omitempty"`
	RollupField            string `json:"rollup_field,omitempty" yaml:"rollup_field,omitempty"`
	NetRollupField         string `json:"net_rollup_field,omitempty" yaml:"net_rollup_field,omitempty"`
	TaxRollupField         string `json:"tax_rollup_field,omitempty" yaml:"tax_rollup_field,omitempty"`
	WithholdingRollupField string `json:"withholding_rollup_field,omitempty" yaml:"withholding_rollup_field,omitempty"`
	// PII marks personally identifiable fields subject to retention redaction, DSAR bundles, and non-prod masking.
	PII bool `json:"pii,omitempty" yaml:"pii,omitempty"`
	// Encrypted seals the field with AES-256-GCM before storage persistence.
	Encrypted bool `json:"encrypted,omitempty" yaml:"encrypted,omitempty"`
	// BlindIndex maintains a domain-separated HMAC-SHA256 exact-match index alongside Encrypted.
	BlindIndex bool `json:"blind_index,omitempty" yaml:"blind_index,omitempty"`
}

// LoadDir reads every *.yaml file in dir. A missing directory yields no
// definitions. Unknown YAML keys are rejected so typos fail loudly.
func LoadDir(dir string) ([]Definition, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	definitions := make([]Definition, 0, len(paths))
	seen := map[string]string{}
	for _, path := range paths {
		data, err := os.ReadFile(path) // #nosec G304 -- files found by listing the operator's content-types directory
		if err != nil {
			return nil, err
		}
		var definition Definition
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&definition); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if err := definition.Validate(); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if other, dup := seen[definition.ID]; dup {
			return nil, fmt.Errorf("%s: %w: id %q is already defined in %s", path, ErrInvalidDefinition, definition.ID, other)
		}
		seen[definition.ID] = path
		definitions = append(definitions, definition)
	}
	if err := CheckPeriodLocks(definitions); err != nil {
		return nil, err
	}
	if err := checkRelatedLists(definitions); err != nil {
		return nil, err
	}
	return definitions, nil
}

// Validate checks the definition and that both derived shapes are valid.
func (d Definition) Validate() error {
	if !identifier.MatchString(d.ID) {
		return fmt.Errorf("%w: id %q must be lowercase letters, digits and underscores", ErrInvalidDefinition, d.ID)
	}
	if strings.TrimSpace(d.Label) == "" {
		return fmt.Errorf("%w: label is required", ErrInvalidDefinition)
	}
	for _, field := range d.Fields {
		if reserved[field.ID] {
			return fmt.Errorf("%w: field id %q is reserved", ErrInvalidDefinition, field.ID)
		}
		if d.Drafts && field.ID == StatusField {
			return fmt.Errorf("%w: field id %q is reserved for drafts", ErrInvalidDefinition, field.ID)
		}
		isRelationWidget := field.Kind == "text" && field.Widget == "relation"
		if (field.Kind == "relation" || isRelationWidget) && strings.TrimSpace(field.To) == "" {
			return fmt.Errorf("%w: relation field %q needs to:", ErrInvalidDefinition, field.ID)
		}
		if field.Kind != "relation" && !isRelationWidget && (field.To != "" || field.Many) {
			return fmt.Errorf("%w: only relation fields take to/many (field %q)", ErrInvalidDefinition, field.ID)
		}
		if field.ValueField != "" && !isRelationWidget {
			return fmt.Errorf("%w: value_field is only supported on text fields with widget: relation (field %q)", ErrInvalidDefinition, field.ID)
		}
		if field.Searchable && !oneOf(field.Kind, "text", "textarea", "richtext", "select") {
			return fmt.Errorf("%w: field %q of kind %s cannot be searchable", ErrInvalidDefinition, field.ID, field.Kind)
		}
		if field.SearchWeight < 0 || field.SearchWeight > 10 {
			return fmt.Errorf("%w: field %q search_weight must be between 0 and 10", ErrInvalidDefinition, field.ID)
		}
		if field.SearchWeight > 0 && !field.Searchable {
			return fmt.Errorf("%w: field %q search_weight requires searchable: true", ErrInvalidDefinition, field.ID)
		}
		if field.Filterable && (!oneOf(field.Kind, "text", "textarea", "select", "number", "boolean", "date", "datetime", "relation") || field.Many) {
			return fmt.Errorf("%w: field %q of kind %s cannot be filterable", ErrInvalidDefinition, field.ID, field.Kind)
		}
		if field.Localized && !oneOf(field.Kind, "text", "textarea", "richtext", "media") {
			return fmt.Errorf("%w: field %q of kind %s cannot be localized", ErrInvalidDefinition, field.ID, field.Kind)
		}
		if field.Decimals != nil && (field.Kind != "number" || *field.Decimals < 0 || *field.Decimals > collections.MaxDecimals) {
			return fmt.Errorf("%w: decimals needs a number field and 0 to %d places (field %q)", ErrInvalidDefinition, collections.MaxDecimals, field.ID)
		}
		if err := d.validateFieldFormat(field); err != nil {
			return err
		}
		if field.Sequence != nil && (field.Kind != "text" || field.Required || field.Localized) {
			return fmt.Errorf("%w: sequence field %q must be a plain text field (not required or localized)", ErrInvalidDefinition, field.ID)
		}
		if field.BlindIndex && !field.Encrypted {
			return fmt.Errorf("%w: field %q blind_index requires encrypted: true", ErrInvalidDefinition, field.ID)
		}
		if field.Encrypted {
			if !oneOf(field.Kind, "text", "textarea") {
				return fmt.Errorf("%w: field %q of kind %s cannot be encrypted", ErrInvalidDefinition, field.ID, field.Kind)
			}
			if field.Searchable || field.Unique || field.Localized || field.Sequence != nil {
				return fmt.Errorf("%w: encrypted field %q cannot be searchable, unique, localized, or sequenced", ErrInvalidDefinition, field.ID)
			}
			if field.Filterable && !field.BlindIndex {
				return fmt.Errorf("%w: encrypted field %q requires blind_index: true to be filterable", ErrInvalidDefinition, field.ID)
			}
		}
		for _, perm := range []struct {
			key  string
			val  string
			read bool
		}{
			{"permission", field.Permission, true},
			{"read_permission", field.ReadPermission, true},
			{"write_permission", field.WritePermission, false},
		} {
			if perm.val == "" {
				continue
			}
			if !permissionName.MatchString(perm.val) || strings.HasPrefix(perm.val, "admin.") {
				return fmt.Errorf("%w: field %q %s %q must look like crm.margin.read", ErrInvalidDefinition, field.ID, perm.key, perm.val)
			}
			if d.Public {
				return fmt.Errorf("%w: a public type cannot have field permissions (field %q); the public API has no users", ErrInvalidDefinition, field.ID)
			}
			if field.Required || field.Unique || field.Localized || field.Sequence != nil || (perm.read && field.Searchable) {
				return fmt.Errorf("%w: field %q has a permission, so it cannot be required, unique, searchable, localized or a sequence", ErrInvalidDefinition, field.ID)
			}
		}
		if field.ConditionalValue != nil && strings.TrimSpace(field.ConditionalField) == "" {
			return fmt.Errorf("%w: field %q conditional_value requires conditional_field", ErrInvalidDefinition, field.ID)
		}
		if field.ConditionalValue != nil && !isScalarConditionalValue(field.ConditionalValue) {
			return fmt.Errorf("%w: field %q conditional_value must be a scalar value", ErrInvalidDefinition, field.ID)
		}
		if d.OwnerField != "" && (!d.Drafts || (field.ID == d.OwnerField && field.Kind != "text")) {
			return fmt.Errorf("%w: owner_field needs a drafts type and a text field (%q)", ErrInvalidDefinition, d.OwnerField)
		}
		if field.Widget != "" && (field.Kind != "text" || !oneOf(field.Widget, "media", "relation", "textarea")) {
			return fmt.Errorf("%w: widget %q is only supported as media, relation or textarea on a text field (field %q)", ErrInvalidDefinition, field.Widget, field.ID)
		}
		if field.Kind == "lines" {
			if err := d.validateLinesField(field); err != nil {
				return err
			}
		}
		if field.Kind == "attachment" {
			vis := strings.ToLower(strings.TrimSpace(field.Visibility))
			if vis != "" && vis != "private" {
				return fmt.Errorf("%w: attachment field %q only supports visibility: private", ErrInvalidDefinition, field.ID)
			}
			if field.Unique || field.Searchable || field.Filterable || field.Localized {
				return fmt.Errorf("%w: attachment field %q cannot be unique, searchable, filterable or localized", ErrInvalidDefinition, field.ID)
			}
		} else if strings.TrimSpace(field.Visibility) != "" {
			return fmt.Errorf("%w: visibility is only supported on attachment fields (field %q)", ErrInvalidDefinition, field.ID)
		}
		if field.Private && (field.Unique || field.Searchable || field.Filterable) {
			return fmt.Errorf("%w: private field %q cannot be unique, searchable or filterable", ErrInvalidDefinition, field.ID)
		}
		if field.Localized && (field.Unique || field.Searchable || field.Filterable) {
			return fmt.Errorf("%w: localized field %q cannot be unique, searchable or filterable", ErrInvalidDefinition, field.ID)
		}
	}
	for _, name := range []string{d.Permissions.Read, d.Permissions.Write} {
		if name != "" && (!permissionName.MatchString(name) || strings.HasPrefix(name, "admin.")) {
			return fmt.Errorf("%w: permission %q must look like crm.deals.read and not start with admin.", ErrInvalidDefinition, name)
		}
	}
	if d.Access != nil {
		owner, found := Field{}, false
		for _, field := range d.Fields {
			if field.ID == d.Access.Owner {
				owner, found = field, true
			}
		}
		if d.Public {
			return fmt.Errorf("%w: a type with access rules cannot be public", ErrInvalidDefinition)
		}
		if !found || owner.Kind != "text" || owner.Localized {
			return fmt.Errorf("%w: access.owner must name a plain text field", ErrInvalidDefinition)
		}
		if !permissionName.MatchString(d.Access.All) || strings.HasPrefix(d.Access.All, "admin.") {
			return fmt.Errorf("%w: access.all needs a permission such as deals.read_all", ErrInvalidDefinition)
		}
	}
	if err := d.validateHooks(); err != nil {
		return err
	}
	if err := d.validateRelatedLists(); err != nil {
		return err
	}
	if err := d.validateCalendarView(); err != nil {
		return err
	}
	if err := d.validateActions(); err != nil {
		return err
	}
	if err := d.validateFieldUX(); err != nil {
		return err
	}
	if d.Localized() && !d.Revisions {
		return fmt.Errorf("%w: a type with localized fields needs revisions: true", ErrInvalidDefinition)
	}
	schema, err := d.Schema()
	if err != nil {
		return err
	}
	if err := schema.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
	}
	if err := d.validateConditionalFields(schema); err != nil {
		return err
	}
	if err := d.validateViews(schema); err != nil {
		return err
	}
	if err := d.validateConversions(schema); err != nil {
		return err
	}
	if d.AccessRules != nil {
		if err := d.validateAccessRules(schema); err != nil {
			return err
		}
	}
	if d.RetentionDays < 0 || d.RetentionDays > 36500 {
		return fmt.Errorf("%w: retention_days must be between 0 and 36500", ErrInvalidDefinition)
	}
	if strings.TrimSpace(d.LegalHoldField) != "" {
		var holdFound bool
		for _, f := range d.Fields {
			if f.ID == d.LegalHoldField && f.Kind == "boolean" {
				holdFound = true
				break
			}
		}
		if !holdFound {
			return fmt.Errorf("%w: legal_hold_field %q must reference a boolean field", ErrInvalidDefinition, d.LegalHoldField)
		}
	}
	if err := validateSearchSynonyms(d.SearchSynonyms); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
	}
	if _, err := adminstudio.NewRegistry([]adminstudio.Collection{d.AdminCollection()}); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidDefinition, err)
	}
	return nil
}

func isScalarConditionalValue(v any) bool {
	switch v.(type) {
	case string, bool, int, int64, uint64, float64:
		return true
	default:
		return false
	}
}

func (d Definition) validateConditionalFields(schema collections.Schema) error {
	fieldIDs := make(map[string]bool, len(schema.Fields))
	for _, field := range schema.Fields {
		fieldIDs[field.ID] = true
	}
	condMap := make(map[string]string)
	for _, field := range d.Fields {
		if field.ConditionalField != "" {
			if field.Required {
				return fmt.Errorf("%w: field %q cannot be required and conditional: a hidden field must not fail validation", ErrInvalidDefinition, field.ID)
			}
			if field.ConditionalField == field.ID {
				return fmt.Errorf("%w: field %q conditional_field cannot reference itself", ErrInvalidDefinition, field.ID)
			}
			if !fieldIDs[field.ConditionalField] {
				return fmt.Errorf("%w: field %q conditional_field %q does not exist", ErrInvalidDefinition, field.ID, field.ConditionalField)
			}
			condMap[field.ID] = field.ConditionalField
		}
		if field.ReadOnlyWhen != "" {
			expr, err := collections.ParseExpr(field.ReadOnlyWhen)
			if err != nil {
				return fmt.Errorf("%w: field %q read_only_when: %v", ErrInvalidDefinition, field.ID, err)
			}
			for _, name := range expr.Fields() {
				if !fieldIDs[name] {
					return fmt.Errorf("%w: field %q read_only_when references unknown field %q", ErrInvalidDefinition, field.ID, name)
				}
			}
		}
	}
	for id := range condMap {
		seen := map[string]bool{id: true}
		curr := condMap[id]
		for curr != "" {
			if seen[curr] {
				return fmt.Errorf("%w: field %q conditional_field forms a cycle", ErrInvalidDefinition, id)
			}
			seen[curr] = true
			curr = condMap[curr]
		}
	}
	return nil
}

// Schema returns the storage schema.
func (d Definition) Schema() (collections.Schema, error) {
	schema := collections.Schema{ID: d.ID, Label: d.Label, Description: d.Description, Revisions: d.Revisions, RequireVersion: d.RequireVersion, Rules: d.Rules, States: d.States, Actions: d.declarativeActions()}
	if view := d.calendarView(); view != nil {
		// The slot guard runs in the one collections save path, so every writer
		// (admin, batch, public, revisions) is protected.
		schema.Calendar = &collections.CalendarGuard{StartsAt: view.StartsAt, EndsAt: view.EndsAt, ResourceField: view.ResourceField, ReleasedStates: view.ReleasedStates}
	}
	for _, field := range d.Fields {
		kind, err := storageKind(field)
		if err != nil {
			return collections.Schema{}, err
		}
		relation := ""
		if field.Kind == "relation" {
			relation = field.To
		}
		storage := collections.Field{
			ID: field.ID, Label: field.Label, Kind: kind, Required: field.Required, Unique: field.Unique,
			Min: field.Min, Max: field.Max, Options: append([]string(nil), field.Options...), Relation: relation,
			Localized: field.Localized, Indexed: field.Filterable, Encrypted: field.Encrypted, BlindIndex: field.BlindIndex, Sequence: field.Sequence, Decimals: field.Decimals, Computed: field.Computed, Rollup: field.Rollup,
			Format: field.Format, Currency: field.Currency, CurrencyField: field.CurrencyField,
			OnDelete: strings.ToLower(field.OnDelete),
		}
		if kind == collections.Lines {
			if err := applyLinesStorage(field, &storage); err != nil {
				return collections.Schema{}, err
			}
		}
		schema.Fields = append(schema.Fields, storage)
	}
	if d.FXLock != nil {
		fxCopy := *d.FXLock
		if len(d.FXLock.LockStates) > 0 {
			fxCopy.LockStates = append([]string(nil), d.FXLock.LockStates...)
		}
		schema.FXLock = &fxCopy
	}
	if d.Drafts {
		// Not required: records written before drafts were enabled have no
		// status and count as drafts (see recordStatus).
		schema.Fields = append(schema.Fields, collections.Field{ID: StatusField, Label: "Status", Kind: collections.Select, Options: []string{StatusDraft, StatusPublished}, Indexed: true})
	}
	return schema, nil
}

// Localized reports whether any field is localized.
func (d Definition) Localized() bool {
	for _, field := range d.Fields {
		if field.Localized {
			return true
		}
	}
	return false
}

func storageKind(field Field) (collections.FieldKind, error) {
	switch field.Kind {
	case "text", "textarea":
		return collections.Text, nil
	case "richtext":
		return collections.RichText, nil
	case "number":
		return collections.Number, nil
	case "boolean":
		return collections.Boolean, nil
	case "date", "datetime":
		return collections.DateTime, nil
	case "select":
		return collections.Select, nil
	case "media":
		return collections.Media, nil
	case "attachment":
		return collections.Attachment, nil
	case "lines":
		return collections.Lines, nil
	case "relation":
		if field.Many {
			return collections.RelationMany, nil
		}
		return collections.Relation, nil
	default:
		return "", fmt.Errorf("%w: field %q has unknown kind %q", ErrInvalidDefinition, field.ID, field.Kind)
	}
}
