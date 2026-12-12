//go:build !hydro_no_redis

package realtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/tenant"
	"github.com/redis/go-redis/v9"
)

func TestHubRedisMessageBusCrossInstanceAndTenantIsolation(t *testing.T) {
	rawURL := strings.TrimSpace(os.Getenv("HYDRO_TEST_REDIS_URL"))
	if rawURL == "" {
		t.Skip("HYDRO_TEST_REDIS_URL is not configured")
	}
	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		t.Fatalf("parse HYDRO_TEST_REDIS_URL: %v", err)
	}
	clientA := redis.NewClient(opts)
	defer clientA.Close()
	clientB := redis.NewClient(opts)
	defer clientB.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := clientA.Ping(ctx).Err(); err != nil {
		t.Fatalf("ping redis: %v", err)
	}

	prefix := fmt.Sprintf("hydro:test:rt:%d", time.Now().UnixNano())
	hubA := &Hub{RequireTenantScope: true}
	hubB := &Hub{RequireTenantScope: true}
	if err := hubA.SetBus(NewRedisMessageBus(clientA, prefix)); err != nil {
		t.Fatalf("hubA.SetBus: %v", err)
	}
	defer hubA.Close()
	if err := hubB.SetBus(NewRedisMessageBus(clientB, prefix)); err != nil {
		t.Fatalf("hubB.SetBus: %v", err)
	}
	defer hubB.Close()

	subA, err := hubB.SubscribeStream("tenant-one", []string{"staff:commerce"})
	if err != nil {
		t.Fatal(err)
	}
	defer subA.Close()

	subOther, err := hubB.SubscribeStream("tenant-two", []string{"staff:commerce"})
	if err != nil {
		t.Fatal(err)
	}
	defer subOther.Close()

	// Publish on Hub A with tenant-one scope -> Hub B subscriber for tenant-one receives it, tenant-two must NOT.
	scopeOne, err := tenant.NewScope("tenant-one", "tenant-one")
	if err != nil {
		t.Fatal(err)
	}
	if err := hubA.Publish(tenant.WithScope(context.Background(), scopeOne), Event{
		ID:    "redis_ev_1",
		Topic: "staff:commerce",
		Time:  time.Now().UTC(),
		Data:  json.RawMessage(`{"order":"R-1"}`),
	}); err != nil {
		t.Fatalf("hubA.Publish: %v", err)
	}

	select {
	case ev := <-subA.C:
		if ev.ID != "redis_ev_1" || ev.Topic != "staff:commerce" {
			t.Fatalf("unexpected cross-node event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Redis cross-instance event")
	}

	select {
	case leaked := <-subOther.C:
		t.Fatalf("tenant-two received tenant-one Redis event: %+v", leaked)
	case <-time.After(150 * time.Millisecond):
	}
}
