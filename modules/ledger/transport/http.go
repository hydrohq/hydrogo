package transport

import (
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

const (
	PermissionRead  = "admin.commerce.read"
	PermissionWrite = "admin.operations.manage"
)

// Route mirrors commerce/news transport routes; inactive module contributes nil routes.
type Route struct {
	Pattern    string
	Handler    http.Handler
	Protected  bool
	Permission string
}

// Handler translates admin HTTP requests into ledger.Service operations.
type Handler struct {
	Service      ledger.Service
	AdminActorID func(*http.Request) string
	RecordAudit  func(r *http.Request, action, target string)
}

func (h Handler) Routes() []Route {
	return []Route{
		{Pattern: "GET /api/v1/admin/ledger/accounts", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.listAccounts)},
		{Pattern: "POST /api/v1/admin/ledger/accounts", Protected: true, Permission: PermissionWrite, Handler: http.HandlerFunc(h.createAccount)},
		{Pattern: "POST /api/v1/admin/ledger/journals", Protected: true, Permission: PermissionWrite, Handler: http.HandlerFunc(h.postJournal)},
		{Pattern: "GET /api/v1/admin/ledger/journals/{id}", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.getJournal)},
		{Pattern: "POST /api/v1/admin/ledger/journals/{id}/reverse", Protected: true, Permission: PermissionWrite, Handler: http.HandlerFunc(h.reverseJournal)},
		{Pattern: "GET /api/v1/admin/ledger/accounts/{id}/balance", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.getBalance)},
		{Pattern: "GET /api/v1/admin/ledger/accounts/{id}/statement", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.getStatement)},
		{Pattern: "GET /api/v1/admin/ledger/reconcile", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.reconcile)},
		{Pattern: "GET /api/v1/admin/ledger/reports/trial-balance", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.trialBalance)},
		{Pattern: "GET /api/v1/admin/ledger/reports/aging", Protected: true, Permission: PermissionRead, Handler: http.HandlerFunc(h.agingReport)},
	}
}

func (h Handler) listAccounts(w http.ResponseWriter, r *http.Request) {
	items, err := h.Service.ListAccounts(r.Context())
	if err != nil {
		api.WriteInternalError(w, r, "could not list ledger accounts", err)
		return
	}
	if items == nil {
		items = []ledger.AccountSummary{}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"accounts": items}, nil)
}

func (h Handler) createAccount(w http.ResponseWriter, r *http.Request) {
	var in ledger.CreateAccountInput
	if !api.DecodeJSON(w, r, &in, 32<<10) {
		return
	}
	acc, err := h.Service.CreateAccount(r.Context(), in)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	h.audit(r, "ledger.account.create", acc.ID)
	api.WriteData(w, http.StatusCreated, map[string]any{"account": acc}, nil)
}

func (h Handler) postJournal(w http.ResponseWriter, r *http.Request) {
	var in ledger.PostJournalInput
	if !api.DecodeJSON(w, r, &in, 256<<10) {
		return
	}
	if headerKey := strings.TrimSpace(r.Header.Get("Idempotency-Key")); headerKey != "" && in.IdempotencyKey == "" {
		in.IdempotencyKey = headerKey
	}
	if in.CreatedBy == "" && h.AdminActorID != nil {
		in.CreatedBy = h.AdminActorID(r)
	}
	j, created, err := h.Service.PostJournal(r.Context(), in)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	if created {
		h.audit(r, "ledger.journal.post", j.ID)
		api.WriteData(w, http.StatusCreated, map[string]any{"journal": j}, nil)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{"journal": j}, nil)
}

func (h Handler) getJournal(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "journal id is required", nil)
		return
	}
	j, err := h.Service.GetJournal(r.Context(), id)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, map[string]any{"journal": j}, nil)
}

func (h Handler) reverseJournal(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "journal id is required", nil)
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if !api.DecodeJSON(w, r, &body, 16<<10) {
		return
	}
	actor := ""
	if h.AdminActorID != nil {
		actor = h.AdminActorID(r)
	}
	rev, err := h.Service.ReverseJournal(r.Context(), id, actor, body.Reason)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	h.audit(r, "ledger.journal.reverse", rev.ID)
	api.WriteData(w, http.StatusCreated, map[string]any{"journal": rev}, nil)
}

func (h Handler) getBalance(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "account id is required", nil)
		return
	}
	bal, err := h.Service.GetBalance(r.Context(), id)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, bal, nil)
}

func (h Handler) getStatement(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		api.WriteError(w, r, http.StatusBadRequest, "account id is required", nil)
		return
	}
	q := ledger.StatementQuery{AccountID: id, Limit: 50}
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 200 {
			api.WriteError(w, r, http.StatusBadRequest, "limit must be between 1 and 200", nil)
			return
		}
		q.Limit = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 0 {
			api.WriteError(w, r, http.StatusBadRequest, "offset must be >= 0", nil)
			return
		}
		q.Offset = v
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("from")); raw != "" {
		t, err := parseQueryDate(raw, false)
		if err != nil {
			api.WriteError(w, r, http.StatusBadRequest, "invalid from date", nil)
			return
		}
		q.From = &t
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("to")); raw != "" {
		t, err := parseQueryDate(raw, true)
		if err != nil {
			api.WriteError(w, r, http.StatusBadRequest, "invalid to date", nil)
			return
		}
		q.To = &t
	}

	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("format")), "csv") {
		q.Limit = 200
		page, err := h.Service.GetStatement(r.Context(), q)
		if err != nil {
			writeLedgerError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="statement.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"posted_at", "journal_id", "reference_type", "reference_id", "memo", "debit_minor", "credit_minor", "balance_after_minor", "reversed_by", "reverses_id"})
		for _, e := range page.Entries {
			_ = cw.Write([]string{
				e.PostedAt.UTC().Format(time.RFC3339),
				sanitizeCSVCell(e.JournalID),
				sanitizeCSVCell(e.ReferenceType),
				sanitizeCSVCell(e.ReferenceID),
				sanitizeCSVCell(e.JournalMemo),
				strconv.FormatInt(e.DebitMinor, 10),
				strconv.FormatInt(e.CreditMinor, 10),
				strconv.FormatInt(e.BalanceAfterMinor, 10),
				sanitizeCSVCell(e.ReversedBy),
				sanitizeCSVCell(e.ReversesID),
			})
		}
		cw.Flush()
		return
	}

	page, err := h.Service.GetStatement(r.Context(), q)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, page, nil)
}

func (h Handler) reconcile(w http.ResponseWriter, r *http.Request) {
	accountID := strings.TrimSpace(r.URL.Query().Get("account_id"))
	if accountID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "account_id is required", nil)
		return
	}
	dateStr := strings.TrimSpace(r.URL.Query().Get("date"))
	rec, err := h.Service.ReconcileDay(r.Context(), accountID, dateStr)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	api.WriteData(w, http.StatusOK, rec, nil)
}

func (h Handler) audit(r *http.Request, action, target string) {
	if h.RecordAudit != nil {
		h.RecordAudit(r, action, target)
	}
}

func parseQueryDate(raw string, endOfDay bool) (time.Time, error) {
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Nanosecond), nil
		}
		return t.UTC(), nil
	}
	return time.Parse(time.RFC3339, raw)
}

func sanitizeCSVCell(v string) string {
	if v == "" {
		return ""
	}
	switch v[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + v
	}
	return v
}

func writeLedgerError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ledger.ErrAccountNotFound), errors.Is(err, ledger.ErrJournalNotFound):
		api.WriteError(w, r, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, ledger.ErrDuplicateAccountCode),
		errors.Is(err, ledger.ErrAlreadyReversed),
		errors.Is(err, ledger.ErrIdempotencyConflict):
		api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, ledger.ErrMemoRequired):
		api.WriteValidation(w, r, map[string]string{"reason": "required"})
	case errors.Is(err, ledger.ErrUnbalancedJournal),
		errors.Is(err, ledger.ErrTooFewLines),
		errors.Is(err, ledger.ErrInvalidAmount),
		errors.Is(err, ledger.ErrMixedCurrencies),
		errors.Is(err, ledger.ErrInvalidCurrency),
		errors.Is(err, ledger.ErrInvalidAccountType),
		errors.Is(err, ledger.ErrInvalidAccountCode),
		errors.Is(err, ledger.ErrAccountInactive),
		errors.Is(err, ledger.ErrOverflow):
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
	default:
		api.WriteInternalError(w, r, "ledger operation failed", err)
	}
}
