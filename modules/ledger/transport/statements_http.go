package transport

import (
	"encoding/csv"
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/modules/ledger"
)

func (h Handler) trialBalance(w http.ResponseWriter, r *http.Request) {
	asOf := strings.TrimSpace(r.URL.Query().Get("as_of"))
	currency := strings.TrimSpace(r.URL.Query().Get("currency"))
	report, err := h.Service.TrialBalance(r.Context(), asOf, currency)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="trial-balance-`+report.AsOf+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"code", "name", "type", "currency", "debit", "credit", "net_debit", "net_credit"})
		for _, row := range report.Rows {
			_ = cw.Write([]string{
				sanitizeCSVCell(row.Code),
				sanitizeCSVCell(row.Name),
				string(row.Type),
				row.Currency,
				row.DebitDecimal,
				row.CreditDecimal,
				row.NetDebitDecimal,
				row.NetCreditDecimal,
			})
		}
		_ = cw.Write([]string{"TOTAL", "", "", report.Currency, report.TotalDebitDecimal, report.TotalCreditDecimal, ledger.FormatMinorExact(report.TotalNetDebitMinor), ledger.FormatMinorExact(report.TotalNetCreditMinor)})
		cw.Flush()
		return
	}
	api.WriteData(w, http.StatusOK, report, nil)
}

func (h Handler) agingReport(w http.ResponseWriter, r *http.Request) {
	kindRaw := strings.TrimSpace(r.URL.Query().Get("kind"))
	if kindRaw == "" {
		kindRaw = string(ledger.AgingReceivable)
	}
	kind, err := ledger.ParseAgingKind(kindRaw)
	if err != nil {
		api.WriteError(w, r, http.StatusBadRequest, err.Error(), nil)
		return
	}
	asOf := strings.TrimSpace(r.URL.Query().Get("as_of"))
	currency := strings.TrimSpace(r.URL.Query().Get("currency"))
	report, err := h.Service.AgingReport(r.Context(), kind, asOf, currency)
	if err != nil {
		writeLedgerError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	if strings.EqualFold(r.URL.Query().Get("format"), "csv") {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="aging-`+string(kind)+`-`+report.AsOf+`.csv"`)
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"code", "name", "entity_type", "entity_id", "currency", "0_30_days", "31_60_days", "61_90_days", "over_90_days", "total"})
		for _, row := range report.Rows {
			_ = cw.Write([]string{
				sanitizeCSVCell(row.Code),
				sanitizeCSVCell(row.Name),
				sanitizeCSVCell(row.EntityType),
				sanitizeCSVCell(row.EntityID),
				row.Currency,
				row.Current0To30Decimal,
				row.Days31To60Decimal,
				row.Days61To90Decimal,
				row.DaysOver90Decimal,
				row.TotalDecimal,
			})
		}
		_ = cw.Write([]string{"TOTAL", "", "", "", report.Currency, report.Total0To30Decimal, report.Total31To60Decimal, report.Total61To90Decimal, report.TotalOver90Decimal, report.GrandTotalDecimal})
		cw.Flush()
		return
	}
	api.WriteData(w, http.StatusOK, report, nil)
}
