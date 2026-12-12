package main

import (
	"bufio"
	"context"
	"crypto/sha1" // #nosec G401 G505 -- SHA-1 required by RFC 6455 test client verification
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/contenttypes"
	"github.com/hydrohq/hydrogo/internal/database"
	"github.com/hydrohq/hydrogo/internal/realtime"
	"github.com/hydrohq/hydrogo/internal/server"
	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/hydrohq/hydrogo/internal/workflows"
	workflowstore "github.com/hydrohq/hydrogo/internal/workflows/sqlstore"
	"github.com/hydrohq/hydrogo/migrations"
	"github.com/hydrohq/hydrogo/modules/commerce"
	"github.com/hydrohq/hydrogo/modules/members"
	memberstore "github.com/hydrohq/hydrogo/modules/members/sqlstore"
)

func TestRealtimeRoutesAuthorizationAndLiveDelivery(t *testing.T) {
	hub := &realtime.Hub{}
	app := &serveApp{
		cfg: config.Config{
			HTTP:     config.HTTP{PublicOrigin: "https://shop.example.test"},
			Security: config.Security{PublicAPIOrigins: []string{"https://app.example.test"}},
		},
		realtimeHub: hub,
		contentTypes: []contenttypes.Definition{
			{ID: "announcements", Public: true, Realtime: true},
			{ID: "secret_logs", Public: false, Realtime: true},
		},
	}

	// Build full server router wrapper to verify Hijack + SSE streaming through server.NewHandler middlewares.
	httpHandler := server.NewHandler(server.Config{
		Routes:           app.realtimeRoutes(),
		PublicAPIOrigins: app.cfg.Security.PublicAPIOrigins,
	})
	srv := httptest.NewServer(httpHandler)
	defer srv.Close()

	// 1. Anonymous user rejected for staff:commerce with 401.
	unauthResp, err := srv.Client().Get(srv.URL + "/api/v1/realtime/events?channels=staff:commerce")
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthResp.Body.Close()
	if unauthResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon staff channel status = %d, want 401", unauthResp.StatusCode)
	}

	// 2. Anonymous user rejected for private content:secret_logs.
	privResp, err := srv.Client().Get(srv.URL + "/api/v1/realtime/events?channels=content:secret_logs")
	if err != nil {
		t.Fatal(err)
	}
	_ = privResp.Body.Close()
	if privResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anon private content status = %d, want 401", privResp.StatusCode)
	}

	// 3. Anonymous user allowed on public:announcements and content:announcements over SSE, receiving rt.Publish.
	sseCtx, cancelSSE := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelSSE()
	sseReq, _ := http.NewRequestWithContext(sseCtx, http.MethodGet, srv.URL+"/api/v1/realtime/events?channels=public:announcements,content:announcements", nil)
	sseResp, err := srv.Client().Do(sseReq)
	if err != nil {
		t.Fatal(err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("sse status = %d, want 200", sseResp.StatusCode)
	}

	reader := bufio.NewReader(sseResp.Body)
	connLine, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(connLine, ": connected") {
		t.Fatalf("expected SSE connected comment, got %q err=%v", connLine, err)
	}

	rt := app.extensionRuntime()
	if err := rt.Publish(context.Background(), "public:announcements", map[string]any{"title": "Launch!"}); err != nil {
		t.Fatalf("rt.Publish failed: %v", err)
	}

	foundEvent := false
	for !foundEvent {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("reading SSE event: %v", err)
		}
		if strings.Contains(line, `"title":"Launch!"`) {
			foundEvent = true
		}
	}

	// 4. Direct unit check of commerce AfterOrderPaid broadcasting to staff:commerce + member:<id>.
	commerceSvc := &commerce.Service{}
	app.wireCommerceHooks(commerceSvc)
	sub, err := hub.SubscribeStream("", []string{"staff:commerce", "member:mem_88"})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	commerceSvc.AfterOrderPaid(context.Background(), commerce.Order{
		ID:          "ord_99",
		OrderNumber: "ORD-99",
		Currency:    "TRY",
		TotalCents:  12900,
		MemberID:    "MEM_88",
	})

	received := map[string]bool{}
	deadline := time.After(2 * time.Second)
	for len(received) < 2 {
		select {
		case ev := <-sub.C:
			received[ev.Topic] = true
		case <-deadline:
			t.Fatalf("timed out waiting for commerce broadcasts; received=%v", received)
		}
	}

	// 5. Full RFC 6455 WebSocket upgrade through server.New middleware stack!
	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	wsKey := "dGhlIHNhbXBsZSBub25jZQ=="
	h := sha1.New() // #nosec G401 G505
	_, _ = h.Write([]byte(wsKey + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	wantAccept := base64.StdEncoding.EncodeToString(h.Sum(nil))

	reqRaw := "GET /api/v1/realtime/ws?channels=public:orders HTTP/1.1\r\n" +
		"Host: " + addr + "\r\n" +
		"Origin: https://app.example.test\r\n" +
		"Connection: Upgrade\r\n" +
		"Upgrade: websocket\r\n" +
		"Sec-WebSocket-Version: 13\r\n" +
		"Sec-WebSocket-Key: " + wsKey + "\r\n\r\n"
	if _, err := io.WriteString(conn, reqRaw); err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReader(conn)
	wsResp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if wsResp.StatusCode != http.StatusSwitchingProtocols || wsResp.Header.Get("Sec-WebSocket-Accept") != wantAccept {
		t.Fatalf("ws upgrade failed: status=%d accept=%q want=%q", wsResp.StatusCode, wsResp.Header.Get("Sec-WebSocket-Accept"), wantAccept)
	}
	if err := rt.Publish(context.Background(), "public:orders", map[string]any{"order": "ws_ok"}); err != nil {
		t.Fatal(err)
	}
	var frameHead [2]byte
	if _, err := io.ReadFull(br, frameHead[:]); err != nil {
		t.Fatal(err)
	}
	n := int(frameHead[1] & 0x7F)
	if n == 126 {
		var ext [2]byte
		_, _ = io.ReadFull(br, ext[:])
		n = int(binary.BigEndian.Uint16(ext[:]))
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(br, payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"order":"ws_ok"`) {
		t.Fatalf("unexpected ws frame payload: %s", string(payload))
	}

	// Verify resolveRealtimePrincipal gives admin full access.
	adminReq := httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=staff:ops", nil).WithContext(
		auth.WithUser(context.Background(), &auth.User{ID: "u_admin", Role: auth.RoleAdmin, Active: true}),
	)
	rec := httptest.NewRecorder()
	_, topics, ok := app.authorizeRealtimeRequest(rec, adminReq)
	if !ok || len(topics) != 1 || topics[0] != "staff:ops" {
		t.Fatalf("admin should authorize staff:ops: ok=%v topics=%v code=%d", ok, topics, rec.Code)
	}
}

func TestRealtimeMemberStaffTenantAndWorkflowFailureBroadcast(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "rt_auth.sqlite")
	db, err := database.Open(ctx, database.SQLite, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.ApplyMigrations(ctx, db, database.SQLite, migrations.FS); err != nil {
		t.Fatal(err)
	}

	mStore := memberstore.Store{DB: db, Dialect: database.SQLite}
	mSvc := members.Service{
		Members:     mStore,
		Sessions:    memberstore.SessionStore{DB: db, Dialect: database.SQLite},
		Audit:       memberstore.AuditStore{DB: db, Dialect: database.SQLite},
		ArgonParams: auth.DefaultArgon2Params,
	}
	m1, err := mSvc.Register(ctx, "m1@example.test", "StrongPass!2026")
	if err != nil {
		t.Fatal(err)
	}
	tok1, _, err := mSvc.CreateSession(ctx, m1.ID, "ua", "127.0.0.1", time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	hub := &realtime.Hub{}
	app := &serveApp{
		db:            db,
		cfg:           config.Config{Database: config.Database{Dialect: database.SQLite, DSN: dbPath}},
		modules:       map[string]bool{"members": true, "realtime": true, "workflows": true},
		realtimeHub:   hub,
		memberService: mSvc,
	}

	// Member allowed on own member:<id> and forbidden on other member or staff channel.
	ownReq := httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=member:"+m1.ID, nil)
	ownReq.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok1})
	if _, topics, ok := app.authorizeRealtimeRequest(httptest.NewRecorder(), ownReq); !ok || len(topics) != 1 {
		t.Fatalf("member should authorize own channel: ok=%v topics=%v", ok, topics)
	}

	otherRec := httptest.NewRecorder()
	otherReq := httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=member:someone_else", nil)
	otherReq.AddCookie(&http.Cookie{Name: members.SessionCookieName, Value: tok1})
	if _, _, ok := app.authorizeRealtimeRequest(otherRec, otherReq); ok || otherRec.Code != http.StatusForbidden {
		t.Fatalf("member on foreign channel: ok=%v code=%d want 403", ok, otherRec.Code)
	}

	// Staff editor allowed on staff:workflows, forbidden on member channel.
	editorCtx := auth.WithUser(ctx, &auth.User{ID: "ed_1", Role: auth.RoleEditor, Active: true})
	if _, _, ok := app.authorizeRealtimeRequest(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=staff:workflows", nil).WithContext(editorCtx)); !ok {
		t.Fatal("staff editor should authorize staff:workflows")
	}
	edMemRec := httptest.NewRecorder()
	if _, _, ok := app.authorizeRealtimeRequest(edMemRec, httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=member:"+m1.ID, nil).WithContext(editorCtx)); ok || edMemRec.Code != http.StatusForbidden {
		t.Fatalf("staff editor on member channel: ok=%v code=%d want 403", ok, edMemRec.Code)
	}

	// Multi-tenant fail-closed check, then scoped allow.
	app.requireTenantScope = true
	noScopeRec := httptest.NewRecorder()
	if _, _, ok := app.authorizeRealtimeRequest(noScopeRec, httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=public:ping", nil)); ok || noScopeRec.Code != http.StatusForbidden {
		t.Fatalf("missing tenant scope status=%d want 403", noScopeRec.Code)
	}
	sc, _ := tenant.NewScope("rt_tenant", "rt_tenant")
	tid, scTopics, ok := app.authorizeRealtimeRequest(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/realtime/events?channels=public:ping", nil).WithContext(tenant.WithScope(ctx, sc)))
	if !ok || tid != "rt_tenant" || len(scTopics) != 1 {
		t.Fatalf("scoped authorize failed: ok=%v tid=%q topics=%v", ok, tid, scTopics)
	}
	app.requireTenantScope = false

	// Workflow Engine.OnRunFailed integration publishes to staff:workflows!
	sub, err := hub.SubscribeStream("", []string{"staff:workflows"})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	wfEngine := workflows.Engine{
		Definitions: []workflows.Definition{{
			ID:      "erp_push",
			Trigger: workflows.Trigger{Manual: true},
			Steps:   []workflows.Step{{ID: "push", Action: "go.handler", Handler: "fail_step"}},
		}},
		Store: workflowstore.Store{DB: db, Dialect: database.SQLite},
		Actions: workflows.ActionExecutor{
			GoActions: stubGoActionResolver(func(context.Context, map[string]any) (map[string]any, error) {
				return nil, errors.New("erp timeout")
			}),
		},
		OnRunFailed: func(c context.Context, run workflows.Run, stepID, errMsg string) {
			_ = (extensionRealtimePublisher{app: app}).Publish(c, "staff:workflows", map[string]any{
				"event": "workflow.failed", "run_id": run.ID, "workflow_id": run.WorkflowID, "step_id": stepID, "error": errMsg,
			})
		},
	}
	if _, _, err := wfEngine.StartRun(ctx, "erp_push", "manual", "", nil); err != nil {
		t.Fatal(err)
	}
	if worked, err := wfEngine.RunOnce(ctx); err != nil || !worked {
		t.Fatalf("RunOnce worked=%v err=%v", worked, err)
	}

	select {
	case ev := <-sub.C:
		if ev.Topic != "staff:workflows" || !strings.Contains(string(ev.Data), `"workflow_id":"erp_push"`) {
			t.Fatalf("unexpected workflow failure broadcast: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for workflow.failed broadcast on staff:workflows")
	}
}

type stubGoActionResolver func(context.Context, map[string]any) (map[string]any, error)

func (fn stubGoActionResolver) Resolve(_ string) (func(context.Context, map[string]any) (map[string]any, error), bool) {
	return fn, true
}
