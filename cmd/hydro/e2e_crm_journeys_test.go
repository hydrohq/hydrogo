package main

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
)

func TestEndToEndCRMJourneys(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	appointmentsYAML := `id: appointments
label: Appointments
group: CRM
title_field: title
fields:
  - {id: title, label: Title, kind: text, required: true, list: true}
  - {id: room, label: Room, kind: select, options: [room_a, room_b], required: true, list: true, filterable: true}
  - {id: starts_at, label: Starts At, kind: datetime, required: true, list: true}
  - {id: ends_at, label: Ends At, kind: datetime, required: true, list: true}
views:
  calendar:
    id: bookings
    label: Room Bookings
    starts_at: starts_at
    ends_at: ends_at
    resource_field: room
    title_field: title
`
	env := newE2EEnv(t,
		[]string{"collections"},
		func(ctDir, _ string) {
			copyPackYAML(t, filepath.Join("..", "..", "examples", "packs", "crm-core", "content-types"), ctDir)
			e2eWriteFile(t, ctDir, "appointments.yaml", appointmentsYAML)
		},
	)

	// 1. Seed accounts & deals, test state transitions, invalid jump, CAS conflict.
	code, body, _ := env.req(http.MethodPost, "/api/v1/admin/content/accounts", &env.admin, map[string]any{
		"name": "Northstar Ltd", "industry": "saas", "tier": "enterprise",
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create primary account: %d %s", code, body)
	}
	accPrimary, _ := e2eDataMap(t, body)["id"].(string)

	code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/accounts", &env.admin, map[string]any{
		"name": "Northstar Duplicate", "industry": "saas", "tier": "standard",
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create duplicate account: %d %s", code, body)
	}
	accDup, _ := e2eDataMap(t, body)["id"].(string)

	makeDeal := func(title, accID string, amount float64) (string, int) {
		c, b, _ := env.req(http.MethodPost, "/api/v1/admin/content/deals", &env.editor, map[string]any{
			"title": title, "account": accID, "amount": amount, "currency": "USD",
		}, nil)
		if c != http.StatusCreated {
			t.Fatalf("create deal %s: %d %s", title, c, b)
		}
		m := e2eDataMap(t, b)
		return m["id"].(string), int(m["version"].(float64))
	}
	d1, d1Ver := makeDeal("Northstar Renewal Alpha", accPrimary, 10000.50)
	d2, _ := makeDeal("Northstar Expansion Beta", accDup, 20000.25)
	d3, _ := makeDeal("Other Deal Gamma", accDup, 5000.00)

	// Disallowed direct jump discovery -> won must fail.
	code, _, _ = env.req(http.MethodPost, "/api/v1/admin/content/deals/"+d1+"/state", &env.editor, map[string]any{
		"to": "won", "version": d1Ver,
	}, nil)
	if code == http.StatusOK {
		t.Fatalf("disallowed transition discovery->won unexpectedly succeeded")
	}

	// Valid transition discovery -> proposal.
	code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/deals/"+d1+"/state", &env.editor, map[string]any{
		"to": "proposal", "version": d1Ver,
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("transition discovery->proposal: %d %s", code, body)
	}
	nextVer := int(e2eDataMap(t, body)["version"].(float64))

	// Stale version CAS conflict must return 409.
	code, _, _ = env.req(http.MethodPost, "/api/v1/admin/content/deals/"+d1+"/state", &env.editor, map[string]any{
		"to": "negotiation", "version": d1Ver,
	}, nil)
	if code != http.StatusConflict {
		t.Fatalf("stale version expected 409, got %d", code)
	}

	// 2. Compound filters, Saved Views CRUD, and exact-decimal Aggregates.
	t.Run("filters_saved_views_and_aggregates", func(t *testing.T) {
		code, body, _ := env.req(http.MethodGet, "/api/v1/admin/content/deals?filter[amount][gte]=10000", &env.editor, nil, nil)
		if code != http.StatusOK || len(e2eDataSlice(t, body)) != 2 {
			t.Fatalf("numeric filter expected 2 deals, got %d %s", code, body)
		}

		// Saved view lifecycle.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/deals/saved-views", &env.editor, map[string]any{
			"name":   "High Value",
			"shared": true,
			"config": map[string]any{
				"filters": []map[string]any{{"field": "amount", "op": "gte", "value": "10000"}},
				"columns": []string{"title", "amount", "stage"},
			},
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create saved view: %d %s", code, body)
		}
		viewID, _ := e2eDataMap(t, body)["id"].(string)

		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/deals/saved-views", &env.viewer, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "High Value") {
			t.Fatalf("shared saved view not visible to viewer: %d %s", code, body)
		}
		code, _, _ = env.req(http.MethodDelete, "/api/v1/admin/content/deals/saved-views/"+viewID, &env.editor, nil, nil)
		if code != http.StatusOK && code != http.StatusNoContent {
			t.Fatalf("delete saved view: %d", code)
		}

		// Exact-decimal aggregates.
		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/deals/aggregate?metrics=count,sum:amount", &env.editor, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "35000.75") {
			t.Fatalf("aggregate sum expected 35000.75, got %d %s", code, body)
		}
	})

	// 3. Record notes, @mention, pinned-first order, My Week task completion, activity & comms.
	t.Run("notes_mentions_my_week_and_timeline", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/content/deals/"+d1+"/notes", &env.editor, map[string]any{
			"body": "Initial call notes",
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create note 1: %d %s", code, body)
		}
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/deals/"+d1+"/notes", &env.editor, map[string]any{
			"body":        "Pinned follow-up with @e2e-admin@example.test",
			"pinned":      true,
			"assignee_id": env.admin.userID,
			"due_at":      "2026-12-28",
		}, nil)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("create pinned task note: %d %s", code, body)
		}
		note2ID, _ := e2eDataMap(t, body)["id"].(string)

		// Pinned note must appear first.
		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/deals/"+d1+"/notes", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("list notes: %d %s", code, body)
		}
		notes := e2eDataSlice(t, body)
		if len(notes) < 2 || notes[0]["id"] != note2ID {
			t.Fatalf("expected pinned note %s first, got %+v", note2ID, notes)
		}

		// Task must appear in /api/v1/admin/my-tasks for admin.
		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/my-tasks", &env.admin, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), note2ID) {
			t.Fatalf("my-tasks missing assigned follow-up note %s: %d %s", note2ID, code, body)
		}

		// Mark completed.
		code, body, _ = env.req(http.MethodPatch, "/api/v1/admin/content/deals/"+d1+"/notes/"+note2ID, &env.admin, map[string]any{
			"completed": true,
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("complete note task: %d %s", code, body)
		}

		// Activity timeline & communications endpoints respond cleanly.
		code, _, _ = env.req(http.MethodGet, "/api/v1/admin/content/deals/"+d1+"/activity", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("activity timeline failed: %d", code)
		}
		code, _, _ = env.req(http.MethodGet, "/api/v1/admin/content/deals/"+d1+"/communications", &env.admin, nil, nil)
		if code != http.StatusOK {
			t.Fatalf("communications timeline failed: %d", code)
		}
	})

	// 4. Transactional bulk field update (rollback + commit) and atomic account merge.
	t.Run("bulk_update_and_atomic_merge", func(t *testing.T) {
		// Invalid field rolls back entire batch.
		code, _, _ := env.req(http.MethodPost, "/api/v1/admin/content/deals/_bulk-update", &env.admin, map[string]any{
			"ids":    []string{d2, d3},
			"fields": map[string]any{"nonexistent_field": "x"},
		}, nil)
		if code != http.StatusUnprocessableEntity && code != http.StatusBadRequest {
			t.Fatalf("invalid bulk update expected 400/422, got %d", code)
		}

		// Valid bulk update updates owner on both records atomically.
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/content/deals/_bulk-update", &env.admin, map[string]any{
			"ids":    []string{d2, d3},
			"fields": map[string]any{"owner": "alice@example.test"},
		}, nil)
		if code != http.StatusOK || len(e2eDataSlice(t, body)) != 2 {
			t.Fatalf("valid bulk update failed: %d %s", code, body)
		}

		// Atomic merge repoints d2 and d3 from accDup to accPrimary and deletes accDup.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/accounts/_merge", &env.admin, map[string]any{
			"primary_id":    accPrimary,
			"secondary_ids": []string{accDup},
		}, nil)
		if code != http.StatusOK {
			t.Fatalf("merge accounts: %d %s", code, body)
		}

		code, _, _ = env.req(http.MethodGet, "/api/v1/admin/content/accounts/"+accDup, &env.admin, nil, nil)
		if code != http.StatusNotFound {
			t.Fatalf("merged duplicate account should be 404, got %d", code)
		}

		for _, did := range []string{d2, d3} {
			c, b, _ := env.req(http.MethodGet, "/api/v1/admin/content/deals/"+did, &env.admin, nil, nil)
			if c != http.StatusOK || e2eDataMap(t, b)["account"] != accPrimary {
				t.Fatalf("deal %s was not repointed to primary account %s: %d %s", did, accPrimary, c, b)
			}
		}
		_ = nextVer
	})

	// 5. Resource Calendar & double-booking guard.
	t.Run("calendar_double_booking_guard", func(t *testing.T) {
		code, body, _ := env.req(http.MethodPost, "/api/v1/admin/content/appointments", &env.editor, map[string]any{
			"title":     "QBR",
			"room":      "room_a",
			"starts_at": "2026-12-28T10:00:00Z",
			"ends_at":   "2026-12-28T11:00:00Z",
		}, map[string]string{"Idempotency-Key": "appt-1"})
		if code != http.StatusCreated {
			t.Fatalf("create appointment room_a: %d %s", code, body)
		}

		// Calendar query returns appointment.
		code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/appointments/calendar?from=2026-12-28T00:00:00Z&to=2026-12-29T00:00:00Z&resource=room_a", &env.editor, nil, nil)
		if code != http.StatusOK || !strings.Contains(string(body), "QBR") {
			t.Fatalf("calendar list missing QBR: %d %s", code, body)
		}

		// Overlapping slot in SAME room -> 409 Conflict.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/appointments", &env.editor, map[string]any{
			"title":     "Conflict Meeting",
			"room":      "room_a",
			"starts_at": "2026-12-28T10:30:00Z",
			"ends_at":   "2026-12-28T11:30:00Z",
		}, map[string]string{"Idempotency-Key": "appt-conflict"})
		if code != http.StatusConflict {
			t.Fatalf("overlapping slot in room_a expected 409, got %d %s", code, body)
		}

		// Same slot in DIFFERENT room -> 201 Created.
		code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/appointments", &env.editor, map[string]any{
			"title":     "Parallel Meeting",
			"room":      "room_b",
			"starts_at": "2026-12-28T10:30:00Z",
			"ends_at":   "2026-12-28T11:30:00Z",
		}, map[string]string{"Idempotency-Key": "appt-room-b"})
		if code != http.StatusCreated {
			t.Fatalf("same slot in room_b expected 201, got %d %s", code, body)
		}
		_ = fmt.Sprintf
	})
}

func TestEndToEndSpreadsheetTrashFavoritesInboundComms(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping heavy live matrix/journey test in -short mode; runs in nightly-qa")
	}
	prospectsYAML := `id: prospects
label: Prospects
group: CRM
title_field: full_name
fields:
  - {id: full_name, label: Full Name, kind: text, required: true, list: true, searchable: true}
  - {id: email, label: Email, kind: text, format: email, unique: true, list: true}
  - {id: amount, label: Amount, kind: number, format: currency, currency: USD, decimals: 2, list: true}
  - {id: rating, label: Rating, kind: number, format: rating, list: true}
`
	env := newE2EEnv(t,
		[]string{"collections"},
		func(ctDir, _ string) {
			e2eWriteFile(t, ctDir, "prospects.yaml", prospectsYAML)
		},
	)

	// Invalid semantic email rejected.
	code, body, _ := env.req(http.MethodPost, "/api/v1/admin/content/prospects", &env.editor, map[string]any{
		"full_name": "Bad Email", "email": "not-an-email", "amount": 500, "rating": 4,
	}, nil)
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 invalid email, got %d %s", code, body)
	}

	// Create valid prospect.
	code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content/prospects", &env.editor, map[string]any{
		"full_name": "Ada Lovelace", "email": "ada@acme.example", "amount": 1200.5, "rating": 3,
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create prospect: %d %s", code, body)
	}
	created := e2eDataMap(t, body)
	id := created["id"].(string)
	ver := int(created["version"].(float64))

	// PATCH inline cell update.
	code, body, _ = env.req(http.MethodPatch, "/api/v1/admin/content/prospects/"+id, &env.editor, map[string]any{
		"fields":  map[string]any{"amount": 2500.75, "rating": 5},
		"version": ver,
	}, nil)
	if code != http.StatusOK {
		t.Fatalf("PATCH prospect: %d %s", code, body)
	}
	patched := e2eDataMap(t, body)
	if patched["amount"] != float64(2500.75) || patched["rating"] != float64(5) {
		t.Fatalf("unexpected PATCH response: %+v", patched)
	}

	// Inbound comms with RFC 5322 display name auto-matches prospect and appears in /communications.
	code, body, _ = env.req(http.MethodPost, "/api/v1/admin/comms/inbound", &env.editor, map[string]any{
		"channel":    "email",
		"from":       "Ada Lovelace <ada@acme.example>",
		"subject":    "Follow up",
		"body":       "Let us move forward this week.",
		"message_id": "e2e-msg-1",
	}, nil)
	if code != http.StatusOK || !strings.Contains(string(body), id) {
		t.Fatalf("inbound comms ingest: %d %s", code, body)
	}
	code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/prospects/"+id+"/communications", &env.editor, nil, nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"direction":"inbound"`) || !strings.Contains(string(body), "Follow up") {
		t.Fatalf("expected inbound entry in communications: %d %s", code, body)
	}

	// Favorites CRUD.
	code, body, _ = env.req(http.MethodPost, "/api/v1/admin/favorites", &env.editor, map[string]any{
		"kind": "record", "collection_id": "prospects", "target_id": id, "label": "Ada Lovelace", "path": "/content/prospects/" + id,
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("pin favorite: %d %s", code, body)
	}
	favID := e2eDataMap(t, body)["id"].(string)
	code, body, _ = env.req(http.MethodGet, "/api/v1/admin/favorites", &env.editor, nil, nil)
	if code != http.StatusOK || !strings.Contains(string(body), favID) {
		t.Fatalf("list favorites: %d %s", code, body)
	}
	code, body, _ = env.req(http.MethodDelete, "/api/v1/admin/favorites/"+favID, &env.editor, nil, nil)
	if code != http.StatusNoContent {
		t.Fatalf("unpin favorite: %d %s", code, body)
	}

	// Delete -> soft-delete in trash -> restore preserves record & fields.
	code, body, _ = env.req(http.MethodDelete, "/api/v1/admin/content/prospects/"+id, &env.editor, nil, nil)
	if code != http.StatusNoContent {
		t.Fatalf("delete prospect: %d %s", code, body)
	}
	code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content-trash/prospects", &env.editor, nil, nil)
	if code != http.StatusOK || !strings.Contains(string(body), "Ada Lovelace") {
		t.Fatalf("list trash: %d %s", code, body)
	}
	code, body, _ = env.req(http.MethodPost, "/api/v1/admin/content-trash/prospects/"+id+"/restore", &env.editor, map[string]any{}, nil)
	if code != http.StatusOK {
		t.Fatalf("restore trash: %d %s", code, body)
	}
	code, body, _ = env.req(http.MethodGet, "/api/v1/admin/content/prospects/"+id, &env.editor, nil, nil)
	if code != http.StatusOK || !strings.Contains(string(body), "2500.75") {
		t.Fatalf("read restored prospect: %d %s", code, body)
	}
}
