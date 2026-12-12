package hydrogo

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"time"
)

// MemberRegisterEvent carries details for before/after member registration hooks.
type MemberRegisterEvent struct {
	Email     string
	MemberID  string
	CreatedAt time.Time
}

// RecordEvent carries details for collection record lifecycle hooks.
// In BeforeCreate and BeforeUpdate hooks, mutating Data modifies the payload
// saved by HydroGo.
type RecordEvent struct {
	Collection string
	ID         string
	Data       map[string]any
	Stored     map[string]any
	Version    int
	Tx         TxExecutor
}

// OrderEvent carries summary details when an order transitions to paid.
type OrderEvent struct {
	OrderID       string
	OrderNumber   string
	Currency      string
	CustomerEmail string
	MemberID      string
	TotalCents    int64
}

// OnBeforeMemberRegister registers a synchronous hook invoked before a member
// account is created. Returning a non-nil error rejects registration.
func (a *App) OnBeforeMemberRegister(fn func(context.Context, *MemberRegisterEvent) error) {
	if a == nil || fn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beforeMemberRegister = append(a.beforeMemberRegister, fn)
}

// OnAfterMemberRegister registers a hook invoked after a member account is persisted.
func (a *App) OnAfterMemberRegister(fn func(context.Context, *MemberRegisterEvent)) {
	if a == nil || fn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.afterMemberRegister = append(a.afterMemberRegister, fn)
}

// OnBeforeRecordCreate registers a synchronous hook invoked before creating a
// record in collection ("*" matches every collection).
func (a *App) OnBeforeRecordCreate(collection string, fn func(context.Context, *RecordEvent) error) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beforeRecordCreate = append(a.beforeRecordCreate, recordBeforeHook{collection: target, fn: fn})
}

// OnAfterRecordCreate registers a hook invoked after creating a record in
// collection ("*" matches every collection).
func (a *App) OnAfterRecordCreate(collection string, fn func(context.Context, *RecordEvent)) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.afterRecordCreate = append(a.afterRecordCreate, recordAfterHook{collection: target, fn: fn})
}

// OnBeforeRecordUpdate registers a synchronous hook invoked before updating a
// record in collection ("*" matches every collection).
func (a *App) OnBeforeRecordUpdate(collection string, fn func(context.Context, *RecordEvent) error) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beforeRecordUpdate = append(a.beforeRecordUpdate, recordBeforeHook{collection: target, fn: fn})
}

// OnAfterRecordUpdate registers a hook invoked after updating a record in
// collection ("*" matches every collection).
func (a *App) OnAfterRecordUpdate(collection string, fn func(context.Context, *RecordEvent)) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.afterRecordUpdate = append(a.afterRecordUpdate, recordAfterHook{collection: target, fn: fn})
}

// OnAfterRecordSaveTx registers a synchronous hook that runs inside the same
// SQL transaction as the collection record save. Returning a non-nil error rolls
// back both the collection write and any SQL writes performed on event.Tx.
func (a *App) OnAfterRecordSaveTx(collection string, fn func(context.Context, *RecordEvent) error) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.afterRecordSaveTx = append(a.afterRecordSaveTx, recordBeforeHook{collection: target, fn: fn})
}

// RunAfterRecordSaveTx runs matching transactional save hooks in order.
func (a *App) RunAfterRecordSaveTx(ctx context.Context, event *RecordEvent) error {
	if event != nil && event.Tx == nil {
		if tx, ok := TxFromContext(ctx); ok {
			event.Tx = tx
		}
	}
	return a.runBeforeRecordHooks(ctx, &a.afterRecordSaveTx, event)
}

// OnBeforeRecordDelete registers a synchronous hook invoked before deleting a
// record in collection ("*" matches every collection).
func (a *App) OnBeforeRecordDelete(collection string, fn func(context.Context, *RecordEvent) error) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beforeRecordDelete = append(a.beforeRecordDelete, recordBeforeHook{collection: target, fn: fn})
}

// OnAfterRecordDelete registers a hook invoked after deleting a record in
// collection ("*" matches every collection).
func (a *App) OnAfterRecordDelete(collection string, fn func(context.Context, *RecordEvent)) {
	if a == nil || fn == nil {
		return
	}
	target := normalizeCollectionTarget(collection)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.afterRecordDelete = append(a.afterRecordDelete, recordAfterHook{collection: target, fn: fn})
}

// OnAfterOrderPaid registers a hook invoked after an order transitions to paid.
func (a *App) OnAfterOrderPaid(fn func(context.Context, *OrderEvent)) {
	if a == nil || fn == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.afterOrderPaid = append(a.afterOrderPaid, fn)
}

// RunBeforeMemberRegister runs registered before-register hooks in order.
func (a *App) RunBeforeMemberRegister(ctx context.Context, event *MemberRegisterEvent) error {
	if a == nil || event == nil {
		return nil
	}
	a.mu.RLock()
	hooks := slices.Clone(a.beforeMemberRegister)
	a.mu.RUnlock()
	for _, fn := range hooks {
		if err := fn(ctx, event); err != nil {
			return err
		}
	}
	return nil
}

// RunAfterMemberRegister runs registered after-register hooks with panic recovery.
func (a *App) RunAfterMemberRegister(ctx context.Context, event *MemberRegisterEvent) {
	if a == nil || event == nil {
		return
	}
	a.mu.RLock()
	hooks := slices.Clone(a.afterMemberRegister)
	a.mu.RUnlock()
	for _, fn := range hooks {
		runRecovered(ctx, "after_member_register", func() { fn(ctx, event) })
	}
}

// RunBeforeRecordCreate runs matching before-create hooks in order.
func (a *App) RunBeforeRecordCreate(ctx context.Context, event *RecordEvent) error {
	return a.runBeforeRecordHooks(ctx, &a.beforeRecordCreate, event)
}

// RunAfterRecordCreate runs matching after-create hooks with panic recovery.
func (a *App) RunAfterRecordCreate(ctx context.Context, event *RecordEvent) {
	a.runAfterRecordHooks(ctx, &a.afterRecordCreate, "after_record_create", event)
}

// RunBeforeRecordUpdate runs matching before-update hooks in order.
func (a *App) RunBeforeRecordUpdate(ctx context.Context, event *RecordEvent) error {
	return a.runBeforeRecordHooks(ctx, &a.beforeRecordUpdate, event)
}

// RunAfterRecordUpdate runs matching after-update hooks with panic recovery.
func (a *App) RunAfterRecordUpdate(ctx context.Context, event *RecordEvent) {
	a.runAfterRecordHooks(ctx, &a.afterRecordUpdate, "after_record_update", event)
}

// RunBeforeRecordDelete runs matching before-delete hooks in order.
func (a *App) RunBeforeRecordDelete(ctx context.Context, event *RecordEvent) error {
	return a.runBeforeRecordHooks(ctx, &a.beforeRecordDelete, event)
}

// RunAfterRecordDelete runs matching after-delete hooks with panic recovery.
func (a *App) RunAfterRecordDelete(ctx context.Context, event *RecordEvent) {
	a.runAfterRecordHooks(ctx, &a.afterRecordDelete, "after_record_delete", event)
}

// RunAfterOrderPaid runs registered after-order-paid hooks with panic recovery.
func (a *App) RunAfterOrderPaid(ctx context.Context, event *OrderEvent) {
	if a == nil || event == nil {
		return
	}
	a.mu.RLock()
	hooks := slices.Clone(a.afterOrderPaid)
	a.mu.RUnlock()
	for _, fn := range hooks {
		runRecovered(ctx, "after_order_paid", func() { fn(ctx, event) })
	}
}

func (a *App) runBeforeRecordHooks(ctx context.Context, list *[]recordBeforeHook, event *RecordEvent) error {
	if a == nil || event == nil {
		return nil
	}
	a.mu.RLock()
	hooks := append([]recordBeforeHook(nil), (*list)...)
	a.mu.RUnlock()
	for _, h := range hooks {
		if h.collection == "*" || h.collection == event.Collection {
			if err := h.fn(ctx, event); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *App) runAfterRecordHooks(ctx context.Context, list *[]recordAfterHook, hookName string, event *RecordEvent) {
	if a == nil || event == nil {
		return
	}
	a.mu.RLock()
	hooks := append([]recordAfterHook(nil), (*list)...)
	a.mu.RUnlock()
	for _, h := range hooks {
		if h.collection == "*" || h.collection == event.Collection {
			runRecovered(ctx, hookName, func() { h.fn(ctx, event) })
		}
	}
}

func normalizeCollectionTarget(collection string) string {
	trimmed := strings.TrimSpace(collection)
	if trimmed == "" {
		return "*"
	}
	return trimmed
}

func runRecovered(ctx context.Context, hookName string, fn func()) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Default().ErrorContext(ctx, "hydrogo extension hook panicked", "hook", hookName, "panic", rec)
		}
	}()
	fn()
}
