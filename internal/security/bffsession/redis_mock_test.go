//go:build !hydro_no_redis

package bffsession

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// startMiniRedis starts a tiny loopback RESP server supporting PING, HELLO, SET,
// GET, DEL, and CLIENT so RedisStore can be exercised end-to-end without an
// external Redis process.
func startMiniRedis(t *testing.T) (*redis.Client, func(fail bool)) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen mini redis: %v", err)
	}
	var mu sync.Mutex
	kv := map[string]string{}
	failAll := false

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				r := bufio.NewReader(c)
				for {
					args, err := readRESP(r)
					if err != nil {
						return
					}
					if len(args) == 0 {
						continue
					}
					cmd := strings.ToUpper(args[0])
					mu.Lock()
					fail := failAll
					mu.Unlock()
					if fail && cmd != "HELLO" && cmd != "CLIENT" {
						_, _ = fmt.Fprint(c, "-ERR unavailable\r\n")
						continue
					}
					switch cmd {
					case "HELLO":
						_, _ = fmt.Fprint(c, "-ERR unknown command 'HELLO'\r\n")
					case "CLIENT":
						_, _ = fmt.Fprint(c, "+OK\r\n")
					case "PING":
						_, _ = fmt.Fprint(c, "+PONG\r\n")
					case "SET":
						if len(args) >= 3 {
							mu.Lock()
							kv[args[1]] = args[2]
							mu.Unlock()
						}
						_, _ = fmt.Fprint(c, "+OK\r\n")
					case "GET":
						mu.Lock()
						val, ok := kv[args[1]]
						mu.Unlock()
						if !ok {
							_, _ = fmt.Fprint(c, "$-1\r\n")
						} else {
							_, _ = fmt.Fprintf(c, "$%d\r\n%s\r\n", len(val), val)
						}
					case "DEL":
						deleted := 0
						mu.Lock()
						for _, k := range args[1:] {
							if _, ok := kv[k]; ok {
								delete(kv, k)
								deleted++
							}
						}
						mu.Unlock()
						_, _ = fmt.Fprintf(c, ":%d\r\n", deleted)
					default:
						_, _ = fmt.Fprint(c, "+OK\r\n")
					}
				}
			}(conn)
		}
	}()

	client := redis.NewClient(&redis.Options{Addr: ln.Addr().String(), Protocol: 2, DisableIdentity: true})
	t.Cleanup(func() {
		_ = client.Close()
		_ = ln.Close()
	})
	return client, func(fail bool) {
		mu.Lock()
		failAll = fail
		mu.Unlock()
	}
}

func readRESP(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(line, "*") {
		return strings.Fields(line), nil
	}
	n, err := strconv.Atoi(line[1:])
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		hdr = strings.TrimRight(hdr, "\r\n")
		length, err := strconv.Atoi(strings.TrimPrefix(hdr, "$"))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, length+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:length]))
	}
	return args, nil
}

func TestRedisStoreLifecycleWithMockServer(t *testing.T) {
	client, setFail := startMiniRedis(t)
	key := []byte("01234567890123456789012345678901")
	store, err := NewRedisStore(client, key, RedisConfig{
		CookieName: "bff_sid",
		Prefix:     "test:bff:",
		TTL:        time.Minute,
		Secure:     true,
		SameSite:   http.SameSiteDefaultMode,
	})
	if err != nil {
		t.Fatalf("NewRedisStore: %v", err)
	}

	// Empty coreCookie and nil receiver reject.
	if _, err := store.Create(context.Background(), nil, "  "); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("empty coreCookie err = %v", err)
	}
	// Create with nil ctx exercises ctxOrBackground / context.Background path.
	rec := httptest.NewRecorder()
	csrf, err := store.Create(context.TODO(), rec, "hydro_session=abc")
	if err != nil || csrf == "" {
		t.Fatalf("Create: csrf=%q err=%v", csrf, err)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "bff_sid" || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("unexpected cookies: %+v", cookies)
	}

	req := httptest.NewRequest(http.MethodPost, "/api", nil)
	req.AddCookie(cookies[0])
	// CoreCookie succeeds.
	gotCookie, err := store.CoreCookie(context.Background(), req)
	if err != nil || gotCookie != "hydro_session=abc" {
		t.Fatalf("CoreCookie = %q err=%v", gotCookie, err)
	}
	// Validate missing/wrong/correct CSRF.
	if err := store.Validate(context.Background(), req); !errors.Is(err, ErrInvalidCSRF) {
		t.Fatalf("missing CSRF err = %v", err)
	}
	req.Header.Set("X-CSRF-Token", "wrong")
	if err := store.Validate(context.Background(), req); !errors.Is(err, ErrInvalidCSRF) {
		t.Fatalf("wrong CSRF err = %v", err)
	}
	req.Header.Set("X-CSRF-Token", csrf)
	if err := store.Validate(context.Background(), req); err != nil {
		t.Fatalf("valid CSRF err = %v", err)
	}

	// Corrupt stored payload fails closed.
	_ = client.Set(context.Background(), "test:bff:corrupt", "not-valid-ciphertext", time.Minute).Err()
	corruptReq := httptest.NewRequest(http.MethodGet, "/api", nil)
	corruptReq.AddCookie(&http.Cookie{Name: "bff_sid", Value: "corrupt"})
	if _, err := store.CoreCookie(context.Background(), corruptReq); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("corrupt payload err = %v", err)
	}

	// Expired record is deleted and rejected.
	expiredBytes, err := store.seal("exp1", redisRecord{CoreCookie: "c=1", ExpiresAt: time.Now().Add(-time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	_ = client.Set(context.Background(), "test:bff:exp1", expiredBytes, time.Minute).Err()
	expReq := httptest.NewRequest(http.MethodGet, "/api", nil)
	expReq.AddCookie(&http.Cookie{Name: "bff_sid", Value: "exp1"})
	if _, err := store.CoreCookie(context.Background(), expReq); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired payload err = %v", err)
	}

	// Revoke removes cookie and session.
	revRec := httptest.NewRecorder()
	store.Revoke(context.Background(), revRec, req)
	if _, err := store.CoreCookie(context.Background(), req); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked session should fail, got %v", err)
	}
	if got := revRec.Result().Cookies(); len(got) != 1 || got[0].MaxAge != -1 {
		t.Fatalf("expected clearing cookie, got %+v", got)
	}
	store.Revoke(context.Background(), nil, nil) // safe no-op

	// Redis backend failure fails closed.
	setFail(true)
	if _, err := store.Create(context.Background(), nil, "hydro_session=x"); err == nil {
		t.Fatal("expected Create error when Redis fails")
	}
	if err := store.Validate(context.Background(), req); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expected fail-closed Validate, got %v", err)
	}
	if ctxOrBackground(context.TODO()) == nil {
		t.Fatal("expected non-nil context")
	}
}
