package security

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEgressPolicyModesAndMatching(t *testing.T) {
	t.Parallel()

	open, err := NewEgressPolicy("open", nil)
	if err != nil {
		t.Fatalf("open policy failed: %v", err)
	}
	if err := open.CheckHost("api.example.com:443"); err != nil {
		t.Fatalf("open policy should permit outbound hosts: %v", err)
	}

	airgapped, err := NewEgressPolicy("airgapped", []string{"api.example.com"})
	if err != nil {
		t.Fatalf("airgapped policy failed: %v", err)
	}
	if err := airgapped.CheckHost("127.0.0.1:8080"); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("airgapped mode must deny loopback, got %v", err)
	}
	if err := airgapped.CheckURL("https://api.example.com/hook"); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("airgapped mode must deny allowlisted URL too, got %v", err)
	}

	allowlist, err := NewEgressPolicy("allowlist", []string{"api.example.com", "*.trusted.example", "hook.example:8443"})
	if err != nil {
		t.Fatalf("allowlist policy failed: %v", err)
	}
	if err := allowlist.CheckHost("API.EXAMPLE.COM:443"); err != nil {
		t.Fatalf("exact host should match case-insensitively: %v", err)
	}
	if err := allowlist.CheckHost("sub.trusted.example:443"); err != nil {
		t.Fatalf("wildcard subdomain should match: %v", err)
	}
	if err := allowlist.CheckHost("trusted.example:443"); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("wildcard *.trusted.example must not match bare apex, got %v", err)
	}
	if err := allowlist.CheckHost("hook.example:8443"); err != nil {
		t.Fatalf("host:port exact rule should match: %v", err)
	}
	if err := allowlist.CheckHost("hook.example:9000"); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("mismatched port must fail, got %v", err)
	}
	if err := allowlist.CheckHost("evil.example:443"); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("unlisted host must fail, got %v", err)
	}
}

func TestSSRFClientEnforcesDefaultEgressPolicy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	t.Cleanup(func() {
		SetDefaultEgressPolicy(EgressPolicy{Mode: EgressOpen})
	})

	client := NewSSRFProtectedClient(5*time.Second, true)

	SetDefaultEgressPolicy(EgressPolicy{Mode: EgressAirgapped})
	if _, err := client.Get(srv.URL); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("expected ErrEgressBlocked under airgapped mode, got %v", err)
	}

	SetDefaultEgressPolicy(EgressPolicy{Mode: EgressAllowlist, AllowedHosts: []string{"allowed.example"}})
	if _, err := client.Get(srv.URL); !errors.Is(err, ErrEgressBlocked) {
		t.Fatalf("expected ErrEgressBlocked when server host not allowlisted, got %v", err)
	}

	hostPort := strings.TrimPrefix(srv.URL, "http://")
	SetDefaultEgressPolicy(EgressPolicy{Mode: EgressAllowlist, AllowedHosts: []string{hostPort}})
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("expected allowlisted loopback server to succeed: %v", err)
	}
	_ = resp.Body.Close()
}
