package contenttypes

import (
	"context"
	"net/http"

	"github.com/hydrohq/hydrogo/internal/collections"
)

// Policy enforces content-type ownership (Access), PeriodLock, field-level
// read/write permissions, and line-cell permissions for non-HTTP surfaces such
// as MCP tools and the Admin AI Copilot. It delegates directly to AdminAPI's
// canonical helpers so HTTP and non-HTTP callers never drift.
type Policy struct {
	Service collections.Service
	Can     func(permission string) bool
	Subject string
}

func (p Policy) adminAPI() AdminAPI {
	var can func(*http.Request, string) bool
	if p.Can != nil {
		can = func(_ *http.Request, permission string) bool {
			return p.Can(permission)
		}
	}
	return AdminAPI{
		Service: p.Service,
		Can:     can,
		Subject: func(*http.Request) string { return p.Subject },
	}
}

func (p Policy) req(ctx context.Context) *http.Request {
	return (&http.Request{}).WithContext(ctx)
}

// IsOwnerRestricted reports whether the caller is limited to their own records
// under definition.Access.
func (p Policy) IsOwnerRestricted(definition Definition) bool {
	_, restricted := p.adminAPI().restriction(p.req(context.Background()), definition)
	return restricted
}

// OwnsRecord reports whether record is visible to the caller under
// definition.Access.
func (p Policy) OwnsRecord(definition Definition, record collections.Record) bool {
	subject, restricted := p.adminAPI().restriction(p.req(context.Background()), definition)
	if !restricted {
		return true
	}
	owner, _ := record.Data[definition.Access.Owner].(string)
	return subject != "" && owner == subject
}

// ScopeWritePayload enforces ownership on writes (empty id for create) and
// stamps the caller's Subject into definition.Access.Owner when restricted.
func (p Policy) ScopeWritePayload(ctx context.Context, definition Definition, id string, payload map[string]any) error {
	return p.adminAPI().scopePayload(p.req(ctx), definition, id, payload)
}

// GuardPeriod rejects creates, updates, and deletes touching a closed period.
func (p Policy) GuardPeriod(ctx context.Context, definition Definition, id string, next map[string]any) error {
	return p.adminAPI().guardPeriod(p.req(ctx), definition, id, next)
}

// FieldReadable reports whether the caller may read field.
func (p Policy) FieldReadable(field Field) bool {
	return p.adminAPI().fieldReadable(p.req(context.Background()), field)
}

// CheckQueryFilters rejects filters and sorts on unreadable fields so callers
// cannot infer protected values through query predicates or ordering.
func (p Policy) CheckQueryFilters(definition Definition, query collections.Query) error {
	return p.adminAPI().checkFilters(p.req(context.Background()), definition, query)
}

// GuardWriteFields enforces field-level and line-cell write permissions,
// carries over unreadable or protected stored values on updates, and returns
// the stored record version to pass to UpdateRecordVersion.
func (p Policy) GuardWriteFields(ctx context.Context, definition Definition, id string, payload map[string]any) (int, error) {
	a := p.adminAPI()
	r := p.req(ctx)
	expectedVersion := 0

	hiddenVersion, err := a.keepHidden(r, definition, id, payload)
	if err != nil {
		return 0, err
	}
	if hiddenVersion > 0 {
		expectedVersion = hiddenVersion
	}

	guardedVersion, _, preserve, err := a.checkWritePermissions(r, definition, id, payload)
	if err != nil {
		return 0, err
	}
	for k, v := range preserve {
		payload[k] = v
	}
	if guardedVersion > 0 && (expectedVersion == 0 || guardedVersion < expectedVersion) {
		expectedVersion = guardedVersion
	}

	lineVersion, err := a.checkLineWritePermissions(r, definition, id, payload)
	if err != nil {
		return 0, err
	}
	if lineVersion > 0 && (expectedVersion == 0 || lineVersion < expectedVersion) {
		expectedVersion = lineVersion
	}

	roPreserve, err := a.guardConditionalReadOnly(r, definition, id, payload)
	if err != nil {
		return 0, err
	}
	for k, v := range roPreserve {
		payload[k] = v
	}
	return expectedVersion, nil
}

// RedactRecord returns a shallow-cloned copy of record with unreadable
// top-level fields and unreadable line cells removed.
func (p Policy) RedactRecord(definition Definition, record collections.Record) collections.Record {
	cp := record
	data := make(map[string]any, len(record.Data))
	for k, v := range record.Data {
		data[k] = v
	}
	a := p.adminAPI()
	r := p.req(context.Background())
	for _, field := range a.hiddenFields(r, definition) {
		delete(data, field.ID)
	}
	a.filterLineCells(r, definition, data)
	cp.Data = data
	return cp
}
