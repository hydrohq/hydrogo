package auth

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/database"
	_ "modernc.org/sqlite"
)

type stubMFAStore struct{}

func (stubMFAStore) PutFactor(context.Context, database.Executor, string, []byte, bool) error {
	return nil
}
func (stubMFAStore) GetFactor(context.Context, database.Executor, string) ([]byte, bool, error) {
	return nil, false, ErrMFAUnavailable
}
func (stubMFAStore) PutRecoveryCode(context.Context, database.Executor, string, string, string) error {
	return nil
}
func (stubMFAStore) ConsumeRecoveryCode(context.Context, database.Executor, string, string, time.Time) error {
	return nil
}

func TestMFAEnrollAndEnableReturn503WhenUnconfigured(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := HTTPHandler{
		MFA:          &MFAService{Store: stubMFAStore{}}, // empty MasterKey
		MFADB:        db,
		Transactions: database.NewTransactor(db),
	}
	user := &User{ID: "u-mfa", Email: "mfa@example.test", Role: RoleAdmin, Active: true}

	for _, tc := range []struct {
		name string
		fn   http.HandlerFunc
		body string
	}{
		{"enroll", h.enrollMFA, ""},
		{"enable", h.enableMFA, `{"code":"123456"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/auth/me/mfa/"+tc.name, strings.NewReader(tc.body))
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			req = req.WithContext(WithUser(req.Context(), user))
			rec := httptest.NewRecorder()
			tc.fn(rec, req)
			if rec.Code != http.StatusServiceUnavailable {
				t.Fatalf("expected 503 for %s without MFAMasterKey, got %d (%s)", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}
