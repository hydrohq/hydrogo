package transport

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/api"
	"github.com/hydrohq/hydrogo/internal/notify"
	"github.com/hydrohq/hydrogo/modules/commerce"
)

// maxListOffset bounds OFFSET paging so a crafted request cannot force a
// scan past the whole table on every call.
const maxListOffset = 10000

type setStockRequest struct {
	VariantID         string `json:"variant_id"`
	Available         int    `json:"available"`
	ExpectedAvailable *int   `json:"expected_available,omitempty"`
	Note              string `json:"note,omitempty"`
	IdempotencyKey    string `json:"idempotency_key,omitempty"`
}

func (h Handler) adminActorID(r *http.Request) string {
	if h.AdminActorID != nil {
		return strings.TrimSpace(h.AdminActorID(r))
	}
	return ""
}

func stockIdempotencyKey(r *http.Request, bodyKey string) string {
	if key := strings.TrimSpace(bodyKey); key != "" {
		return key
	}
	return strings.TrimSpace(r.Header.Get("Idempotency-Key"))
}

func (h Handler) setStock(w http.ResponseWriter, r *http.Request) {
	var input setStockRequest
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	if strings.TrimSpace(input.VariantID) == "" || input.Available < 0 {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "variant_id and a non-negative available are required", nil)
		return
	}
	if input.ExpectedAvailable != nil && *input.ExpectedAvailable < 0 {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "expected_available cannot be negative", nil)
		return
	}
	stock, _, _, err := h.Service.SetStockChecked(r.Context(), commerce.SetStockInput{
		VariantID:         input.VariantID,
		Available:         input.Available,
		ExpectedAvailable: input.ExpectedAvailable,
		Note:              input.Note,
		ActorID:           h.adminActorID(r),
		IdempotencyKey:    stockIdempotencyKey(r, input.IdempotencyKey),
	})
	if err != nil {
		var conflict commerce.StockConflictError
		if errors.As(err, &conflict) {
			api.WriteError(w, r, http.StatusConflict, "stock changed while you were editing; review the current count and retry", map[string]string{
				"code":              "stock_conflict",
				"variant_id":        conflict.Current.VariantID,
				"current_available": strconv.Itoa(conflict.Current.Available),
				"current_reserved":  strconv.Itoa(conflict.Current.Reserved),
			})
			return
		}
		writeServiceError(w, r, err)
		return
	}
	api.WriteData(w, http.StatusOK, stock, nil)
}

type adjustStockRequest struct {
	VariantID      string `json:"variant_id"`
	Delta          int    `json:"delta"`
	Kind           string `json:"kind"`
	Note           string `json:"note,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

func (h Handler) adjustStock(w http.ResponseWriter, r *http.Request) {
	var input adjustStockRequest
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	kind := commerce.StockMovementKind(strings.TrimSpace(input.Kind))
	if strings.TrimSpace(input.VariantID) == "" || input.Delta == 0 || !commerce.ValidAdjustmentKind(kind) {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "variant_id, non-zero delta, and valid kind (restock, return, damage, correction) are required", nil)
		return
	}
	result, err := h.Service.AdjustStock(r.Context(), commerce.AdjustStockInput{
		VariantID:      input.VariantID,
		Delta:          input.Delta,
		Kind:           kind,
		Note:           input.Note,
		ActorID:        h.adminActorID(r),
		IdempotencyKey: stockIdempotencyKey(r, input.IdempotencyKey),
	})
	if err != nil {
		if errors.Is(err, commerce.ErrOutOfStock) {
			api.WriteError(w, r, http.StatusConflict, "stock adjustment would reduce available inventory below zero", nil)
			return
		}
		writeServiceError(w, r, err)
		return
	}
	api.WriteData(w, http.StatusOK, result, nil)
}

func (h Handler) listStockMovements(w http.ResponseWriter, r *http.Request) {
	variantID := strings.TrimSpace(r.PathValue("variantID"))
	if variantID == "" {
		api.WriteError(w, r, http.StatusBadRequest, "variantID is required", nil)
		return
	}
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 || parsed > 100 {
			api.WriteError(w, r, http.StatusBadRequest, "limit must be between 1 and 100", nil)
			return
		}
		limit = parsed
	}
	offset := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("offset")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 || parsed > maxListOffset {
			api.WriteError(w, r, http.StatusBadRequest, "offset must be between 0 and 10000", nil)
			return
		}
		offset = parsed
	}
	movements, err := h.Service.ListStockMovements(r.Context(), variantID, limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	api.WriteData(w, http.StatusOK, movements, nil)
}

type variantStockView struct {
	VariantID string `json:"variant_id"`
	Available int    `json:"available"`
	Reserved  int    `json:"reserved"`
}

func (h Handler) listStockAdmin(w http.ResponseWriter, r *http.Request) {
	raw := r.URL.Query().Get("variant_ids")
	if strings.TrimSpace(raw) == "" {
		api.WriteError(w, r, http.StatusBadRequest, "variant_ids query parameter is required", nil)
		return
	}
	parts := strings.Split(raw, ",")
	if len(parts) > 500 {
		api.WriteError(w, r, http.StatusBadRequest, "variant_ids cannot exceed 500 items", nil)
		return
	}
	variantIDs := make([]string, 0, len(parts))
	for _, p := range parts {
		id := strings.TrimSpace(p)
		if id == "" {
			api.WriteError(w, r, http.StatusBadRequest, "variant_ids contains empty or invalid id", nil)
			return
		}
		variantIDs = append(variantIDs, id)
	}

	stocks, err := h.Service.StocksByVariantIDs(r.Context(), variantIDs)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}

	views := make([]variantStockView, 0, len(stocks))
	for _, s := range stocks {
		views = append(views, variantStockView{
			VariantID: s.VariantID,
			Available: s.Available,
			Reserved:  s.Reserved,
		})
	}
	api.WriteData(w, http.StatusOK, views, nil)
}

type createDiscountCodeRequest struct {
	Code             string `json:"code"`
	Kind             string `json:"kind"` // "percent" or "fixed"
	Value            int64  `json:"value"`
	MinSubtotalCents int64  `json:"min_subtotal_cents"`
	MaxRedemptions   int    `json:"max_redemptions"`
	Active           *bool  `json:"active"`
	StartsAt         string `json:"starts_at"` // RFC3339; empty = no restriction
	EndsAt           string `json:"ends_at"`
}

func (h Handler) createDiscountCode(w http.ResponseWriter, r *http.Request) {
	var input createDiscountCodeRequest
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	kind := commerce.DiscountKind(input.Kind)
	if code == "" || (kind != commerce.DiscountPercent && kind != commerce.DiscountFixed) || input.Value <= 0 || input.MaxRedemptions < 0 || input.MinSubtotalCents < 0 {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "code, a kind of percent or fixed, and a positive value are required", nil)
		return
	}
	if kind == commerce.DiscountPercent && input.Value > 100 {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "a percent discount cannot exceed 100", nil)
		return
	}
	active := true
	if input.Active != nil {
		active = *input.Active
	}
	var startsAt, endsAt time.Time
	var err error
	if input.StartsAt != "" {
		if startsAt, err = time.Parse(time.RFC3339, input.StartsAt); err != nil {
			api.WriteError(w, r, http.StatusUnprocessableEntity, "starts_at must be RFC3339", nil)
			return
		}
	}
	if input.EndsAt != "" {
		if endsAt, err = time.Parse(time.RFC3339, input.EndsAt); err != nil {
			api.WriteError(w, r, http.StatusUnprocessableEntity, "ends_at must be RFC3339", nil)
			return
		}
	}
	token, err := randomToken()
	if err != nil {
		api.WriteInternalError(w, r, "could not create discount code", err)
		return
	}
	record := commerce.DiscountCode{
		ID: "disc_" + token, Code: code, Kind: kind, Value: input.Value, MinSubtotalCents: input.MinSubtotalCents,
		MaxRedemptions: input.MaxRedemptions, Active: active, StartsAt: startsAt, EndsAt: endsAt,
	}
	if err := h.Service.CreateDiscountCode(r.Context(), record); err != nil {
		writeServiceError(w, r, err)
		return
	}
	api.WriteData(w, http.StatusCreated, record, nil)
}

func intQueryParam(raw string, fallback, min, max int) int {
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if parsed < min {
		return min
	}
	if parsed > max {
		return max
	}
	return parsed
}

// listOrdersAdmin is the order screen's data source. Seeing every order is
// operator-only; there is no public equivalent.
func (h Handler) listOrdersAdmin(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit := intQueryParam(query.Get("limit"), 25, 1, 100)
	offset := intQueryParam(query.Get("offset"), 0, 0, maxListOffset)
	paymentStatus := commerce.PaymentStatus(strings.TrimSpace(query.Get("payment_status")))
	fulfillmentStatus := commerce.FulfillmentStatus(strings.TrimSpace(query.Get("fulfillment_status")))

	orders, err := h.Service.ListOrders(r.Context(), paymentStatus, fulfillmentStatus, limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	hasMore := len(orders) > limit
	if hasMore {
		orders = orders[:limit]
	}
	if orders == nil {
		orders = []commerce.Order{}
	}
	api.WriteList(w, orders, api.PaginationMeta{Limit: limit, Offset: offset, HasMore: hasMore})
}

func errorsIsAny(err error, targets ...error) bool {
	for _, target := range targets {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// refundOrder returns a paid order's money through the provider that took it.
func (h Handler) refundOrder(w http.ResponseWriter, r *http.Request) {
	if h.Refunder == nil {
		api.WriteError(w, r, http.StatusServiceUnavailable, "no payment provider that can refund is configured", nil)
		return
	}
	var req struct {
		AllowShipped bool `json:"allow_shipped"`
	}
	if r.Body != nil && r.ContentLength > 0 {
		if !api.DecodeJSON(w, r, &req, api.DefaultMaxBodyBytes) {
			return
		}
	}
	var opts []commerce.RefundOption
	if req.AllowShipped {
		opts = append(opts, commerce.WithAllowShipped(true))
	}
	order, err := h.Service.RefundOrder(r.Context(), h.Refunder, r.PathValue("id"), opts...)
	if err != nil {
		if errors.Is(err, commerce.ErrOrderShippedRequiresApproval) {
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
			return
		}
		if errors.Is(err, commerce.ErrRefundAlreadyInProgress) {
			api.WriteError(w, r, http.StatusConflict, err.Error(), nil)
			return
		}
		if errorsIsAny(err, commerce.ErrOrderNotFound, commerce.ErrOrderNotRefundable, commerce.ErrNoPaymentCharge) {
			writeServiceError(w, r, err)
			return
		}
		api.WriteError(w, r, http.StatusBadGateway, "the payment provider did not accept the refund", nil)
		return
	}
	if order.InvoiceStatus == commerce.InvoiceIssued && h.Notifier != nil {
		DispatchNotificationAsync(h.Notifier, notify.Message{
			Title: "Invoiced order refunded - e-invoice cancellation required",
			Body:  "Order: " + order.ID + "\nInvoice No: " + order.InvoiceNo + "\nGUID: " + order.InvoiceGUID,
		}, nil)
	}
	api.WriteData(w, http.StatusOK, order, nil)
}

func (h Handler) listRefundsRequired(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	unresolvedOnly := query.Get("unresolved_only") != "false"
	limit := intQueryParam(query.Get("limit"), 25, 1, 100)
	offset := intQueryParam(query.Get("offset"), 0, 0, maxListOffset)
	items, err := h.Service.ListRefundsRequired(r.Context(), unresolvedOnly, limit+1, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	var hasMore bool
	if len(items) > limit {
		hasMore = true
		items = items[:limit]
	}
	if items == nil {
		items = []commerce.RefundRequired{}
	}
	api.WriteList(w, items, api.PaginationMeta{Limit: limit, Offset: offset, HasMore: hasMore})
}

func (h Handler) countRefundsRequired(w http.ResponseWriter, r *http.Request) {
	count, err := h.Service.CountUnresolvedRefundRequired(r.Context())
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]int{"count": count}, nil)
}

type resolveRefundRequest struct {
	Note string `json:"note"`
}

func (h Handler) resolveRefundRequired(w http.ResponseWriter, r *http.Request) {
	var input resolveRefundRequest
	if r.Body != nil && r.ContentLength > 0 {
		if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
			return
		}
	}
	id := r.PathValue("id")
	if strings.TrimSpace(id) == "" {
		api.WriteError(w, r, http.StatusBadRequest, "id is required", nil)
		return
	}
	ok, err := h.Service.ResolveRefundRequired(r.Context(), id, input.Note)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if !ok {
		api.WriteError(w, r, http.StatusNotFound, "refund requirement not found or already resolved", nil)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{"resolved": true, "id": id}, nil)
}

func (h Handler) listDiscountCodes(w http.ResponseWriter, r *http.Request) {
	limit, offset := 100, 0
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 500 {
		limit = v
	}
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v > 0 && v <= maxListOffset {
		offset = v
	}
	codes, err := h.Service.ListDiscountCodes(r.Context(), limit, offset)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	api.WriteData(w, http.StatusOK, codes, nil)
}

func (h Handler) setDiscountCodeActive(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Active *bool `json:"active"`
	}
	if !api.DecodeJSON(w, r, &input, api.DefaultMaxBodyBytes) {
		return
	}
	if input.Active == nil {
		api.WriteError(w, r, http.StatusUnprocessableEntity, "active is required", nil)
		return
	}
	found, err := h.Service.SetDiscountCodeActive(r.Context(), r.PathValue("id"), *input.Active)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	if !found {
		api.WriteError(w, r, http.StatusNotFound, "discount code not found", nil)
		return
	}
	api.WriteData(w, http.StatusOK, map[string]any{"id": r.PathValue("id"), "active": *input.Active}, nil)
}

func (h Handler) listLowStock(w http.ResponseWriter, r *http.Request) {
	threshold := intQueryParam(r.URL.Query().Get("threshold"), 3, 0, 1000)
	limit := intQueryParam(r.URL.Query().Get("limit"), 50, 1, 200)
	stocks, err := h.Service.LowStock(r.Context(), threshold, limit)
	if err != nil {
		writeServiceError(w, r, err)
		return
	}
	views := make([]variantStockView, 0, len(stocks))
	for _, st := range stocks {
		views = append(views, variantStockView{VariantID: st.VariantID, Available: st.Available, Reserved: st.Reserved})
	}
	api.WriteData(w, http.StatusOK, views, nil)
}
