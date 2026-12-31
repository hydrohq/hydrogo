package tenant

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"database/sql"

	_ "modernc.org/sqlite"
)

func TestQuotaErrorsHostResolverAndProvisionGuardsMax(t *testing.T) {
	qe := &QuotaError{Code: "tenant_storage_quota_exceeded", Message: "storage full"}
	if qe.Error() != "storage full" || !errors.Is(qe, ErrStorageQuotaExceeded) {
		t.Fatal("QuotaError storage mismatch")
	}
	if !errors.Is(&QuotaError{Code: "tenant_ai_quota_exceeded"}, ErrAIQuotaExceeded) {
		t.Fatal("QuotaError ai mismatch")
	}
	if !errors.Is(&QuotaError{Code: "tenant_record_quota_exceeded"}, ErrRecordQuotaExceeded) {
		t.Fatal("QuotaError record mismatch")
	}
	if errors.Is(qe, errors.New("other")) {
		t.Fatal("unexpected Is match")
	}

	// HostResolver Hosts & Enabled on zero value and populated value.
	var empty HostResolver
	if empty.Hosts() != nil || empty.Enabled() {
		t.Fatal("expected empty resolver Hosts=nil Enabled=false")
	}
	scope, err := NewScope("acme", "acme")
	if err != nil {
		t.Fatal(err)
	}
	r := NewHostResolver(map[string]Scope{"acme.example": scope}, false)
	if !r.Enabled() {
		t.Fatal("expected populated resolver Enabled=true")
	}
	hosts := r.Hosts()
	if len(hosts) != 1 || hosts["acme.example"].TenantID != "acme" {
		t.Fatalf("unexpected Hosts snapshot: %+v", hosts)
	}

	// GetTenantQuotas nil DB returns defaults.
	defaults, err := GetTenantQuotas(context.Background(), nil, "sqlite", "acme")
	if err != nil || defaults.MaxStorageBytes != DefaultMaxStorageBytes {
		t.Fatalf("unexpected default quotas: %+v err=%v", defaults, err)
	}

	// VerifyProvisioningRLS on empty/non-postgres DB returns nil or error cleanly.
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "tenant_max.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := VerifyProvisioningRLS(context.Background(), db, "sqlite"); err != nil {
		t.Fatalf("sqlite VerifyProvisioningRLS: %v", err)
	}
	if err := VerifyProvisioningRLSForTables(context.Background(), db, "sqlite", []string{"pages"}); err != nil {
		t.Fatalf("sqlite VerifyProvisioningRLSForTables: %v", err)
	}
}
