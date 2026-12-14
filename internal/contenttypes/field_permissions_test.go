package contenttypes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hydrohq/hydrogo/internal/collections"
)

const fieldPermsYAML = `id: orders
label: Orders
fields:
  - {id: title, label: Title, kind: text}
  - {id: kind, label: Kind, kind: select, options: [standard, custom]}
  - {id: secret_cost, label: Secret Cost, kind: number, decimals: 2, read_permission: orders.cost.read}
  - {id: discount, label: Discount, kind: number, decimals: 2, write_permission: orders.discount.write}
  - {id: internal_note, label: Internal Note, kind: text, read_permission: orders.note.read, write_permission: orders.note.write}
  - {id: custom_spec, label: Custom Spec, kind: text, conditional_field: kind, conditional_value: custom}
  - {id: locked_ref, label: Locked Ref, kind: text, read_only: true, read_only_when: "kind == 'standard'"}
`

func TestFieldReadAndWritePermissionsHTTP(t *testing.T) {
	service, types := newServiceFor(t, fieldPermsYAML)
	base := AdminAPIPath + "/orders"
	as := func(perms ...string) http.Handler {
		return adminMux(AdminAPI{
			Service:   service,
			Types:     types,
			Authorize: allowAll,
			Can: func(_ *http.Request, p string) bool {
				for _, x := range perms {
					if x == p {
						return true
					}
				}
				return false
			},
		})
	}
	nilCan := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: nil})
	full := as("orders.cost.read", "orders.discount.write", "orders.note.read", "orders.note.write")
	noPerms := as()
	readOnlyDiscount := as("orders.cost.read")

	// Seed a record with full permissions.
	res, body := call(t, full, http.MethodPost, base, `{"title":"Order 1","kind":"custom","secret_cost":42.5,"discount":10,"internal_note":"vip","custom_spec":"spec-a"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed create: %d %s", res.Code, res.Body)
	}
	created := data(t, body)
	id, _ := created["id"].(string)
	if created["secret_cost"] != 42.5 || created["internal_note"] != "vip" {
		t.Fatalf("authorized create should return protected fields: %v", created)
	}

	// Fail-closed when Can is nil: read omits secret_cost and internal_note; write to discount is 403.
	res, body = call(t, nilCan, http.MethodGet, base+"/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("nilCan get: %d %s", res.Code, res.Body)
	}
	got := data(t, body)
	if _, ok := got["secret_cost"]; ok {
		t.Fatalf("nilCan leaked secret_cost: %v", got)
	}
	if _, ok := got["internal_note"]; ok {
		t.Fatalf("nilCan leaked internal_note: %v", got)
	}
	if got["discount"] != 10.0 {
		t.Fatalf("readable discount missing: %v", got)
	}
	if res, _ := call(t, nilCan, http.MethodPost, base, `{"title":"Blocked","discount":5}`); res.Code != http.StatusForbidden {
		t.Fatalf("nilCan create with write_permission field = %d, want 403", res.Code)
	}

	// Unauthorized read omits read_permission fields on list and single get.
	res, body = call(t, noPerms, http.MethodGet, base, "")
	if res.Code != http.StatusOK {
		t.Fatalf("noPerms list: %d %s", res.Code, res.Body)
	}
	items := body["data"].([]any)
	item := items[0].(map[string]any)
	if _, ok := item["secret_cost"]; ok {
		t.Fatalf("list leaked secret_cost: %v", item)
	}
	if _, ok := item["internal_note"]; ok {
		t.Fatalf("list leaked internal_note: %v", item)
	}

	// CSV export omits unreadable columns.
	res, _ = call(t, noPerms, http.MethodGet, base+"/_export", "")
	if res.Code != http.StatusOK {
		t.Fatalf("export: %d %s", res.Code, res.Body)
	}
	headerLine := strings.SplitN(res.Body.String(), "\n", 2)[0]
	if strings.Contains(headerLine, "secret_cost") || strings.Contains(headerLine, "internal_note") {
		t.Fatalf("export leaked protected columns: %q", headerLine)
	}

	// Create without write_permission fields succeeds even for unprivileged user.
	res, _ = call(t, noPerms, http.MethodPost, base, `{"title":"Order 2","kind":"standard"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("create without protected fields: %d %s", res.Code, res.Body)
	}

	// Unauthorized write (POST and PUT) to write_permission field returns 403.
	if res, _ := call(t, noPerms, http.MethodPost, base, `{"title":"Bad","discount":5}`); res.Code != http.StatusForbidden {
		t.Fatalf("unauthorized POST discount = %d, want 403", res.Code)
	}
	if res, _ := call(t, readOnlyDiscount, http.MethodPut, base+"/"+id, `{"title":"Updated","discount":99}`); res.Code != http.StatusForbidden {
		t.Fatalf("unauthorized PUT modifying discount = %d, want 403", res.Code)
	}

	// Unchanged write_permission field on PUT is allowed when caller can read it.
	if res, _ := call(t, readOnlyDiscount, http.MethodPut, base+"/"+id, `{"title":"Updated","discount":10}`); res.Code != http.StatusOK {
		t.Fatalf("PUT with unchanged readable discount = %d %s, want 200", res.Code, res.Body)
	}

	// Omitting a write_permission field must keep the stored value: a replace-save
	// by a caller who cannot write it must not delete it.
	res, body = call(t, readOnlyDiscount, http.MethodPut, base+"/"+id, `{"title":"Title only","kind":"custom"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("PUT omitting protected discount = %d %s, want 200", res.Code, res.Body)
	}
	if got := data(t, body); got["title"] != "Title only" || got["discount"] != 10.0 {
		t.Fatalf("omitted protected field was not preserved: %v", got)
	}

	// Sending an unreadable & unwritable field on PUT is always 403 (even if value matches stored).
	if res, _ := call(t, readOnlyDiscount, http.MethodPut, base+"/"+id, `{"title":"Updated","internal_note":"vip"}`); res.Code != http.StatusForbidden {
		t.Fatalf("PUT with unreadable+unwritable internal_note = %d, want 403", res.Code)
	}

	// Batch operation modifying write_permission field without permission returns 403.
	if res, _ := call(t, noPerms, http.MethodPost, BatchPath, `{"operations":[{"op":"update","type":"orders","id":"`+id+`","fields":{"title":"Batch","discount":25}}]}`); res.Code != http.StatusForbidden {
		t.Fatalf("batch update discount = %d, want 403", res.Code)
	}

	// Authorized write updates discount and internal_note.
	res, body = call(t, full, http.MethodPut, base+"/"+id, `{"title":"Order 1 Final","kind":"custom","discount":15,"internal_note":"approved"}`)
	if res.Code != http.StatusOK {
		t.Fatalf("authorized PUT: %d %s", res.Code, res.Body)
	}
	updated := data(t, body)
	if updated["discount"] != 15.0 || updated["internal_note"] != "approved" {
		t.Fatalf("authorized PUT did not persist: %v", updated)
	}
}

func TestPublicAPIFailClosedFieldPermissions(t *testing.T) {
	yaml := `id: tickets
label: Tickets
access_rules:
  read: "true"
  create: "true"
  update: "true"
fields:
  - {id: title, label: Title, kind: text}
  - {id: internal_cost, label: Internal Cost, kind: number, read_permission: tickets.cost.read}
  - {id: approved_by, label: Approved By, kind: text, write_permission: tickets.approve}
`
	service, types := newServiceFor(t, yaml)
	admin := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Can:       func(*http.Request, string) bool { return true },
	})
	res, body := call(t, admin, http.MethodPost, AdminAPIPath+"/tickets", `{"title":"T1","internal_cost":99,"approved_by":"boss"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("admin seed: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)

	pub := baasPublicMux(PublicAPI{Service: service, Types: types})
	res, body = call(t, pub, http.MethodGet, "/api/v1/content/tickets/"+id, "")
	if res.Code != http.StatusOK {
		t.Fatalf("public get: %d %s", res.Code, res.Body)
	}
	if _, ok := data(t, body)["internal_cost"]; ok {
		t.Fatalf("public get leaked read_permission field: %v", data(t, body))
	}
	if res, _ := call(t, pub, http.MethodPost, "/api/v1/content/tickets", `{"title":"T2","approved_by":"attacker"}`); res.Code != http.StatusForbidden {
		t.Fatalf("public create with write_permission field = %d, want 403", res.Code)
	}
	if res, _ := call(t, pub, http.MethodPut, "/api/v1/content/tickets/"+id, `{"title":"T1","approved_by":"attacker"}`); res.Code != http.StatusForbidden {
		t.Fatalf("public update with write_permission field = %d, want 403", res.Code)
	}
}

func TestHideUnreadableFieldsAndMetadataOutput(t *testing.T) {
	_, types := newServiceFor(t, fieldPermsYAML)

	// AdminCollection metadata includes conditional and permission fields.
	cols := AdminCollections(types, false)
	raw, err := json.Marshal(cols[0])
	if err != nil {
		t.Fatalf("marshal AdminCollection: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal AdminCollection: %v", err)
	}
	fields := decoded["fields"].([]any)
	byID := map[string]map[string]any{}
	for _, f := range fields {
		m := f.(map[string]any)
		byID[m["id"].(string)] = m
	}
	if byID["secret_cost"]["read_permission"] != "orders.cost.read" {
		t.Fatalf("secret_cost metadata = %v", byID["secret_cost"])
	}
	if byID["discount"]["write_permission"] != "orders.discount.write" {
		t.Fatalf("discount metadata = %v", byID["discount"])
	}
	if byID["custom_spec"]["conditional_field"] != "kind" || byID["custom_spec"]["conditional_value"] != "custom" {
		t.Fatalf("custom_spec metadata = %v", byID["custom_spec"])
	}
	if byID["locked_ref"]["read_only"] != true || byID["locked_ref"]["read_only_when"] != "kind == 'standard'" {
		t.Fatalf("locked_ref metadata = %v", byID["locked_ref"])
	}

	// HideUnreadableFields with nil checker is fail-closed: drops read_permission fields, marks write_permission read_only.
	filtered := HideUnreadableFields(AdminCollections(types, false), types, nil)
	filteredByID := map[string]bool{}
	for _, f := range filtered[0].Fields {
		filteredByID[f.ID] = true
		if f.ID == "discount" && !f.ReadOnly {
			t.Fatalf("discount should be ReadOnly when write_permission is missing")
		}
	}
	if filteredByID["secret_cost"] || filteredByID["internal_note"] {
		t.Fatalf("nil checker did not hide read_permission fields: %v", filteredByID)
	}
	if !filteredByID["discount"] {
		t.Fatalf("readable write_permission field should remain visible as read_only")
	}

	// PermissionNames includes read_permission and write_permission.
	names := PermissionNames(types)
	nameSet := map[string]bool{}
	for _, n := range names {
		nameSet[n] = true
	}
	for _, want := range []string{"orders.cost.read", "orders.discount.write", "orders.note.read", "orders.note.write"} {
		if !nameSet[want] {
			t.Fatalf("PermissionNames missing %q: %v", want, names)
		}
	}
}

func TestConditionalAndFieldPermissionValidation(t *testing.T) {
	invalid := []struct {
		name string
		def  Definition
	}{
		{
			name: "conditional_value without conditional_field",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ConditionalValue: "yes"},
			}},
		},
		{
			name: "conditional_field self reference",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ConditionalField: "a"},
			}},
		},
		{
			name: "conditional_field unknown target",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ConditionalField: "missing"},
			}},
		},
		{
			name: "conditional_field cycle",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ConditionalField: "b"},
				{ID: "b", Label: "B", Kind: "text", ConditionalField: "a"},
			}},
		},
		{
			name: "conditional_value non-scalar",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text"},
				{ID: "b", Label: "B", Kind: "text", ConditionalField: "a", ConditionalValue: []string{"x"}},
			}},
		},
		{
			name: "read_only_when unknown field",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ReadOnlyWhen: "missing == 'x'"},
			}},
		},
		{
			name: "read_only_when bad syntax",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ReadOnlyWhen: "a =="},
			}},
		},
		{
			name: "read_permission invalid name",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", ReadPermission: "admin.secret"},
			}},
		},
		{
			name: "write_permission invalid name",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", WritePermission: "nodot"},
			}},
		},
		{
			name: "write_permission on public type",
			def: Definition{ID: "x", Label: "X", Public: true, Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", WritePermission: "x.a.write"},
			}},
		},
		{
			name: "required and conditional together",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text"},
				{ID: "b", Label: "B", Kind: "text", Required: true, ConditionalField: "a", ConditionalValue: "yes"},
			}},
		},
		{
			name: "write_permission on required field",
			def: Definition{ID: "x", Label: "X", Fields: []Field{
				{ID: "a", Label: "A", Kind: "text", Required: true, WritePermission: "x.a.write"},
			}},
		},
	}

	for _, tc := range invalid {
		if err := tc.def.Validate(); err == nil {
			t.Errorf("%s: expected validation error, got nil", tc.name)
		}
	}

	// Valid conditional_field without conditional_value (truthy check) and drafts status reference.
	valid := Definition{
		ID:     "x",
		Label:  "X",
		Drafts: true,
		Fields: []Field{
			{ID: "has_note", Label: "Has Note", Kind: "boolean"},
			{ID: "note", Label: "Note", Kind: "text", ConditionalField: "has_note"},
			{ID: "published_note", Label: "Pub Note", Kind: "text", ConditionalField: "status", ConditionalValue: "published"},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid definition failed: %v", err)
	}
}

// racingRepository simulates a concurrent authorized write landing right after
// the permission check read the record, before the guarded save runs.
type racingRepository struct {
	collections.Repository
	raced atomic.Bool
}

func (r *racingRepository) GetRecord(ctx context.Context, collectionID, id string) (collections.Record, error) {
	record, err := r.Repository.GetRecord(ctx, collectionID, id)
	if err != nil {
		return record, err
	}
	if r.raced.CompareAndSwap(false, true) {
		data := make(map[string]any, len(record.Data)+1)
		for k, v := range record.Data {
			data[k] = v
		}
		data["title"] = "Concurrent edit"
		if _, err := r.Repository.SaveRecord(ctx, collectionID, id, data, nil, record.Version); err != nil {
			return collections.Record{}, err
		}
	}
	return record, nil
}

func TestGuardedWriteReturnsConflictInsteadOfOverwritingConcurrentChange(t *testing.T) {
	service, types := newServiceFor(t, fieldPermsYAML)
	racing := &racingRepository{Repository: service.Repository}
	service.Repository = racing

	base := AdminAPIPath + "/orders"
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	readOnlyDiscount := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Can: func(_ *http.Request, p string) bool {
			return p == "orders.cost.read"
		},
	})

	res, body := call(t, full, http.MethodPost, base, `{"title":"Order 1","kind":"custom","discount":10}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed create: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)

	// The caller may keep the protected discount unchanged, but the record
	// changes underneath between the permission read and the write. The save
	// must surface a conflict rather than write the old discount/title back.
	res, _ = call(t, readOnlyDiscount, http.MethodPut, base+"/"+id, `{"title":"Stale copy","kind":"custom","discount":10}`)
	if res.Code != http.StatusConflict {
		t.Fatalf("guarded write during concurrent change = %d, want 409 (%s)", res.Code, res.Body)
	}

	stored, err := service.GetRecord(context.Background(), "orders", id)
	if err != nil {
		t.Fatalf("get stored: %v", err)
	}
	if stored.Data["title"] != "Concurrent edit" || stored.Data["discount"] != 10.0 {
		t.Fatalf("concurrent change was overwritten: %v", stored.Data)
	}
}

const hiddenOnlyYAML = `id: docs
label: Docs
fields:
  - {id: title, label: Title, kind: text}
  - {id: secret, label: Secret, kind: text, read_permission: docs.secret.read}
`

func TestHiddenFieldReadIsBoundToVersionCAS(t *testing.T) {
	service, types := newServiceFor(t, hiddenOnlyYAML)
	base := AdminAPIPath + "/docs"
	full := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll, Can: func(*http.Request, string) bool { return true }})
	hiddenCaller := adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Can:       func(*http.Request, string) bool { return false },
	})

	res, body := call(t, full, http.MethodPost, base, `{"title":"Original","secret":"s1"}`)
	if res.Code != http.StatusCreated {
		t.Fatalf("seed create: %d %s", res.Code, res.Body)
	}
	id := data(t, body)["id"].(string)

	// The caller cannot read "secret", so keepHidden reads it to carry it over.
	// A concurrent update lands right after that read; the save must not write
	// the stale snapshot back.
	racing := &racingRepository{Repository: service.Repository}
	service.Repository = racing
	hiddenCaller = adminMux(AdminAPI{
		Service:   service,
		Types:     types,
		Authorize: allowAll,
		Can:       func(*http.Request, string) bool { return false },
	})

	res, _ = call(t, hiddenCaller, http.MethodPut, base+"/"+id, `{"title":"Stale copy"}`)
	if res.Code != http.StatusConflict {
		t.Fatalf("hidden-field write during concurrent change = %d, want 409 (%s)", res.Code, res.Body)
	}

	stored, err := service.GetRecord(context.Background(), "docs", id)
	if err != nil {
		t.Fatalf("get stored: %v", err)
	}
	if stored.Data["title"] != "Concurrent edit" {
		t.Fatalf("concurrent change was overwritten: %v", stored.Data)
	}
}

// read_only_when has to hold for API callers too, not only for the Admin UI:
// once the condition is true, changing the field is a 422.
func TestReadOnlyWhenIsEnforcedOnWrite(t *testing.T) {
	service, types := newServiceFor(t, fieldPermsYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/orders"

	blocked, _ := call(t, admin, http.MethodPost, base, `{"title":"Locked","kind":"standard","locked_ref":"A"}`)
	if blocked.Code != http.StatusUnprocessableEntity {
		t.Fatalf("create with a locked field: %d %s", blocked.Code, blocked.Body)
	}
	if !strings.Contains(blocked.Body.String(), "locked_ref is read-only") {
		t.Fatalf("error should name the field and condition: %s", blocked.Body)
	}

	created, body := call(t, admin, http.MethodPost, base, `{"title":"Open","kind":"custom","locked_ref":"A"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create while editable: %d %s", created.Code, created.Body)
	}
	id, _ := data(t, body)["id"].(string)

	kept, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"title":"Open","kind":"standard","locked_ref":"A"}`)
	if kept.Code != http.StatusOK {
		t.Fatalf("unchanged locked value should save: %d %s", kept.Code, kept.Body)
	}
	changed, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"title":"Open","kind":"standard","locked_ref":"B"}`)
	if changed.Code != http.StatusUnprocessableEntity {
		t.Fatalf("update of a locked field: %d %s", changed.Code, changed.Body)
	}
	editable, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"title":"Open","kind":"custom","locked_ref":"B"}`)
	if editable.Code != http.StatusOK {
		t.Fatalf("update while editable: %d %s", editable.Code, editable.Body)
	}
}

// A save replaces the whole record, so a locked field the caller leaves out of
// the payload must keep its stored value instead of being erased (data loss on
// a kind change that locks the field).
func TestLockedFieldOmittedKeepsStoredValue(t *testing.T) {
	service, types := newServiceFor(t, fieldPermsYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/orders"

	created, body := call(t, admin, http.MethodPost, base, `{"title":"Open","kind":"custom","locked_ref":"A"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("create while editable: %d %s", created.Code, created.Body)
	}
	id, _ := data(t, body)["id"].(string)

	// The UI drops a locked field from the body; the save must carry it over.
	saved, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"title":"Open","kind":"standard"}`)
	if saved.Code != http.StatusOK {
		t.Fatalf("update without the locked field: %d %s", saved.Code, saved.Body)
	}

	stored, err := service.GetRecord(context.Background(), "orders", id)
	if err != nil {
		t.Fatalf("get stored: %v", err)
	}
	if stored.Data["locked_ref"] != "A" {
		t.Fatalf("locked field was erased: %v", stored.Data)
	}

	// The guard still rejects an actual change while the field is locked.
	changed, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"title":"Open","kind":"standard","locked_ref":"B"}`)
	if changed.Code != http.StatusUnprocessableEntity {
		t.Fatalf("update of a locked field: %d %s", changed.Code, changed.Body)
	}
}

func TestReadOnlyWhenRespectsInitialStateOnCreate(t *testing.T) {
	const statePermsYAML = `id: invoices
label: Invoices
states:
  field: status
  initial: draft
  transitions:
    - {from: draft, to: approved}
fields:
  - {id: number, label: Number, kind: text, required: true}
  - {id: status, label: Status, kind: select, options: [draft, approved]}
  - {id: locked_code, label: Locked Code, kind: text, read_only_when: "status != 'draft'"}
`
	service, types := newServiceFor(t, statePermsYAML)
	admin := adminMux(AdminAPI{Service: service, Types: types, Authorize: allowAll})
	base := AdminAPIPath + "/invoices"

	created, body := call(t, admin, http.MethodPost, base, `{"number":"INV-1","locked_code":"KOD-1"}`)
	if created.Code != http.StatusCreated {
		t.Fatalf("expected 201 when initial state draft unlocks field, got %d %s", created.Code, created.Body)
	}
	rec := data(t, body)
	id, _ := rec["id"].(string)
	ver := int(rec["version"].(float64))

	if tr, _ := call(t, admin, http.MethodPost, base+"/"+id+"/state", fmt.Sprintf(`{"to":"approved","version":%d}`, ver)); tr.Code != http.StatusOK {
		t.Fatalf("transition approved: %d %s", tr.Code, tr.Body)
	}
	if locked, _ := call(t, admin, http.MethodPut, base+"/"+id, `{"number":"INV-1","locked_code":"KOD-2"}`); locked.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 modifying locked field in approved state, got %d %s", locked.Code, locked.Body)
	}
}
