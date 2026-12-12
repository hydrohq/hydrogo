// Package hydrotest provides an isolated, in-memory test harness and subsystem
// fakes (RecordStore, WorkflowTriggerer, HTTP route & hook test helpers) for
// testing external HydroGo Go plugins without booting a database or network port.
package hydrotest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo"
)

// Harness wires an isolated hydrogo.App and hydrogo.Runtime with in-memory fakes.
type Harness struct {
	App       *hydrogo.App
	Runtime   *hydrogo.Runtime
	Records   *MemoryRecordStore
	Workflows *WorkflowSpy
	Realtime  *RealtimeSpy
	Logs      *bytes.Buffer
}

// New constructs an isolated Harness suitable for parallel Go plugin unit tests.
func New(t testing.TB) *Harness {
	t.Helper()
	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	records := NewMemoryRecordStore()
	workflows := NewWorkflowSpy()
	rtSpy := NewRealtimeSpy()
	rt := hydrogo.NewRuntime(nil, logger, records).WithWorkflows(workflows).WithRealtime(rtSpy)
	return &Harness{
		App:       hydrogo.New(),
		Runtime:   rt,
		Records:   records,
		Workflows: workflows,
		Realtime:  rtSpy,
		Logs:      &logs,
	}
}

// MustRegister runs a plugin Register(app) function against h.App and fails t on error.
func (h *Harness) MustRegister(t testing.TB, registerFn func(*hydrogo.App) error) {
	t.Helper()
	if registerFn == nil {
		t.Fatal("registerFn cannot be nil")
	}
	if err := registerFn(h.App); err != nil {
		t.Fatalf("plugin registration failed: %v", err)
	}
}

type routeReqConfig struct {
	member   *hydrogo.MemberPrincipal
	staff    *hydrogo.StaffPrincipal
	tenantID string
	headers  http.Header
}

// RequestOption configures authentication, tenant scope, or headers for DoRoute.
type RequestOption func(*routeReqConfig)

// AsMember attaches an authenticated MemberPrincipal to the test request context.
func AsMember(id, email string) RequestOption {
	return func(c *routeReqConfig) {
		c.member = &hydrogo.MemberPrincipal{ID: id, Email: email}
	}
}

// AsStaff attaches an authenticated StaffPrincipal to the test request context.
func AsStaff(id, email, role string) RequestOption {
	return func(c *routeReqConfig) {
		c.staff = &hydrogo.StaffPrincipal{ID: id, Email: email, Role: role}
	}
}

// WithTenant attaches a tenant ID to the test request context.
func WithTenant(tenantID string) RequestOption {
	return func(c *routeReqConfig) {
		c.tenantID = tenantID
	}
}

// WithHeader adds an HTTP header to the test request.
func WithHeader(key, value string) RequestOption {
	return func(c *routeReqConfig) {
		if c.headers == nil {
			c.headers = make(http.Header)
		}
		c.headers.Add(key, value)
	}
}

// DoRoute dispatches method path through routes registered on h.App with full
// Runtime context and AccessMember/AccessStaff enforcement. Body may be nil,
// string, []byte, io.Reader, or any JSON-serializable struct/map.
func (h *Harness) DoRoute(t testing.TB, method, targetPath string, body any, opts ...RequestOption) *httptest.ResponseRecorder {
	t.Helper()
	cfg := routeReqConfig{}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	var reader io.Reader
	hasJSONBody := false
	switch v := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(v)
		hasJSONBody = true
	case []byte:
		reader = bytes.NewReader(v)
		hasJSONBody = true
	case io.Reader:
		reader = v
	default:
		encoded, err := json.Marshal(v)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(encoded)
		hasJSONBody = true
	}

	req := httptest.NewRequest(method, targetPath, reader)
	if hasJSONBody && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, vals := range cfg.headers {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}

	ctx := hydrogo.WithRuntimeContext(req.Context(), h.Runtime)
	if cfg.tenantID != "" {
		ctx = hydrogo.WithTenantIDContext(ctx, cfg.tenantID)
	}
	if cfg.member != nil {
		ctx = hydrogo.WithMemberContext(ctx, *cfg.member)
	}
	if cfg.staff != nil {
		ctx = hydrogo.WithStaffContext(ctx, *cfg.staff)
	}
	req = req.WithContext(ctx)

	mux := http.NewServeMux()
	for _, spec := range h.App.Routes() {
		routeSpec := spec
		mux.HandleFunc(routeSpec.Pattern, func(w http.ResponseWriter, r *http.Request) {
			switch routeSpec.Access {
			case hydrogo.AccessMember:
				if _, ok := hydrogo.MemberFromContext(r.Context()); !ok {
					hydrogo.WriteError(w, r, http.StatusUnauthorized, "member authentication required", nil)
					return
				}
			case hydrogo.AccessStaff:
				if _, ok := hydrogo.StaffFromContext(r.Context()); !ok {
					hydrogo.WriteError(w, r, http.StatusUnauthorized, "staff authentication required", nil)
					return
				}
			}
			routeSpec.Handler.ServeHTTP(w, r)
		})
	}

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

// TriggerBeforeMemberRegister invokes registered OnBeforeMemberRegister hooks.
func (h *Harness) TriggerBeforeMemberRegister(email string) error {
	return h.App.RunBeforeMemberRegister(context.Background(), &hydrogo.MemberRegisterEvent{
		Email:     email,
		CreatedAt: time.Now().UTC(),
	})
}

// TriggerBeforeRecordCreate invokes registered OnBeforeRecordCreate hooks and returns the mutated event.
func (h *Harness) TriggerBeforeRecordCreate(collection string, data map[string]any) (*hydrogo.RecordEvent, error) {
	ev := &hydrogo.RecordEvent{Collection: collection, Data: cloneMap(data)}
	err := h.App.RunBeforeRecordCreate(context.Background(), ev)
	return ev, err
}

// TriggerBeforeRecordUpdate invokes registered OnBeforeRecordUpdate hooks and returns the mutated event.
func (h *Harness) TriggerBeforeRecordUpdate(collection, id string, data, stored map[string]any) (*hydrogo.RecordEvent, error) {
	ev := &hydrogo.RecordEvent{Collection: collection, ID: id, Data: cloneMap(data), Stored: cloneMap(stored)}
	err := h.App.RunBeforeRecordUpdate(context.Background(), ev)
	return ev, err
}

// TriggerBeforeRecordDelete invokes registered OnBeforeRecordDelete hooks.
func (h *Harness) TriggerBeforeRecordDelete(collection, id string, stored map[string]any) error {
	return h.App.RunBeforeRecordDelete(context.Background(), &hydrogo.RecordEvent{
		Collection: collection,
		ID:         id,
		Stored:     cloneMap(stored),
	})
}

// TriggerAfterOrderPaid invokes registered OnAfterOrderPaid hooks.
func (h *Harness) TriggerAfterOrderPaid(ev *hydrogo.OrderEvent) {
	if ev == nil {
		return
	}
	h.App.RunAfterOrderPaid(context.Background(), ev)
}

// RunWorkflowAction resolves a registered WorkflowAction by name and executes it against h.Runtime.
func (h *Harness) RunWorkflowAction(t testing.TB, name string, input map[string]any) (map[string]any, error) {
	t.Helper()
	fn, ok := h.App.WorkflowActionByName(name)
	if !ok {
		return nil, fmt.Errorf("workflow action %q is not registered", name)
	}
	return fn(context.Background(), h.Runtime, cloneMap(input))
}

// RunCron executes a registered App.Cron job by name against h.Runtime.
func (h *Harness) RunCron(t testing.TB, name string) error {
	t.Helper()
	for _, job := range h.App.CronJobs() {
		if job.Name == name {
			return job.Run(context.Background(), h.Runtime)
		}
	}
	return errors.New("cron job not found: " + name)
}
