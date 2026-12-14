package contenttypes

import (
	"net/http"
	"testing"
)

const invoicesRangeYAML = `id: inv_range
label: Invoices
fields:
  - {id: issued_at, label: Issued At, kind: date, filterable: true}
  - {id: audit_date, label: Audit Date, kind: date, permission: finance.audit}
  - {id: amount, label: Amount, kind: number, decimals: 2}
`

func TestAggregateDateRangeAndFieldPermissions(t *testing.T) {
	service, types := newServiceFor(t, invoicesRangeYAML)
	base := AdminAPIPath + "/inv_range"

	adminHandler := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Can: func(_ *http.Request, perm string) bool { return perm == "finance.audit" },
	})
	limitedHandler := adminMux(AdminAPI{
		Service: service, Types: types, Authorize: allowAll,
		Can: func(*http.Request, string) bool { return false },
	})

	for _, body := range []string{
		`{"issued_at":"2026-10-01","audit_date":"2026-10-01","amount":100.25}`,
		`{"issued_at":"2026-11-15","audit_date":"2026-11-15","amount":250.50}`,
		`{"issued_at":"2026-12-10","audit_date":"2026-12-10","amount":500.00}`,
	} {
		if r, _ := call(t, adminHandler, http.MethodPost, base, body); r.Code != http.StatusCreated {
			t.Fatalf("seed: %d %s", r.Code, r.Body)
		}
	}

	// Range [2026-11-01 .. 2026-12-10] on issued_at matches 2 records (750.50).
	r, res := call(t, limitedHandler, http.MethodGet, base+"/aggregate?sum=amount&date_field=issued_at&from=2026-11-01&to=2026-12-10", "")
	if r.Code != http.StatusOK {
		t.Fatalf("aggregate status=%d res=%v", r.Code, res)
	}
	tot := data(t, res)["total"].(map[string]any)
	if tot["count"].(float64) != 2 || tot["sums"].(map[string]any)["amount"] != "750.50" {
		t.Fatalf("unexpected ranged aggregate total=%v", tot)
	}

	// Default created_at bounds return all seeded records for today.
	rCreated, resCreated := call(t, limitedHandler, http.MethodGet, base+"/aggregate?metrics=count,sum:amount&from=2020-01-01", "")
	if rCreated.Code != http.StatusOK {
		t.Fatalf("created_at aggregate status=%d res=%v", rCreated.Code, resCreated)
	}
	if data(t, resCreated)["total"].(map[string]any)["count"].(float64) != 3 {
		t.Fatalf("expected 3 records since 2020, got %v", resCreated)
	}

	// Unauthorized date_field (permission: finance.audit) is rejected fail-closed.
	if rFail, _ := call(t, limitedHandler, http.MethodGet, base+"/aggregate?sum=amount&date_field=audit_date&from=2026-01-01", ""); rFail.Code != http.StatusBadRequest {
		t.Fatalf("hidden date_field status=%d, want 400", rFail.Code)
	}

	// Inverted range (from > to) is rejected.
	if rBadRange, _ := call(t, adminHandler, http.MethodGet, base+"/aggregate?sum=amount&from=2026-12-31&to=2026-01-01", ""); rBadRange.Code != http.StatusBadRequest {
		t.Fatalf("inverted range status=%d, want 400", rBadRange.Code)
	}
}
