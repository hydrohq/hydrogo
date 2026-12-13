package security

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
)

// EgressMode controls which outbound network destinations the HydroGo process may contact.
type EgressMode string

const (
	EgressOpen      EgressMode = "open"
	EgressAllowlist EgressMode = "allowlist"
	EgressAirgapped EgressMode = "airgapped"
)

// ErrEgressBlocked is returned when an outbound connection or HTTP request violates security.egress.
var ErrEgressBlocked = errors.New("egress: outbound request blocked by security policy")

// EgressPolicy evaluates outbound host/URL targets against open, allowlist, or airgapped rules.
type EgressPolicy struct {
	Mode         EgressMode
	AllowedHosts []string
}

var defaultEgressPolicy atomic.Pointer[EgressPolicy]

func init() {
	open := EgressPolicy{Mode: EgressOpen}
	defaultEgressPolicy.Store(&open)
}

// SetDefaultEgressPolicy updates the process-wide outbound egress policy enforced by SSRF-safe transports.
func SetDefaultEgressPolicy(policy EgressPolicy) {
	normalized := EgressPolicy{
		Mode:         normalizeEgressMode(string(policy.Mode)),
		AllowedHosts: append([]string(nil), policy.AllowedHosts...),
	}
	defaultEgressPolicy.Store(&normalized)
}

// DefaultEgressPolicy returns the active process-wide outbound egress policy.
func DefaultEgressPolicy() EgressPolicy {
	ptr := defaultEgressPolicy.Load()
	if ptr == nil {
		return EgressPolicy{Mode: EgressOpen}
	}
	return EgressPolicy{
		Mode:         ptr.Mode,
		AllowedHosts: append([]string(nil), ptr.AllowedHosts...),
	}
}

// NewEgressPolicy parses and validates an egress mode + host allowlist.
func NewEgressPolicy(mode string, allowedHosts []string) (EgressPolicy, error) {
	trimmed := strings.ToLower(strings.TrimSpace(mode))
	switch trimmed {
	case "", string(EgressOpen):
		return EgressPolicy{Mode: EgressOpen, AllowedHosts: normalizeAllowlist(allowedHosts)}, nil
	case string(EgressAirgapped):
		return EgressPolicy{Mode: EgressAirgapped}, nil
	case string(EgressAllowlist):
		hosts := normalizeAllowlist(allowedHosts)
		if len(hosts) == 0 {
			return EgressPolicy{}, errors.New("egress allowlist mode requires at least one allowed host")
		}
		return EgressPolicy{Mode: EgressAllowlist, AllowedHosts: hosts}, nil
	default:
		return EgressPolicy{}, fmt.Errorf("unsupported egress mode %q", mode)
	}
}

func normalizeEgressMode(mode string) EgressMode {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case string(EgressAllowlist):
		return EgressAllowlist
	case string(EgressAirgapped):
		return EgressAirgapped
	default:
		return EgressOpen
	}
}

func normalizeAllowlist(hosts []string) []string {
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		trimmed := strings.ToLower(strings.TrimSpace(h))
		if trimmed == "" {
			continue
		}
		out = append(out, strings.TrimSuffix(trimmed, "."))
	}
	return out
}

// CheckHost validates a host or host:port destination against the egress policy.
func (p EgressPolicy) CheckHost(hostPort string) error {
	mode := p.Mode
	if mode == "" || mode == EgressOpen {
		return nil
	}
	host, port := splitTargetHostPort(hostPort)
	if mode == EgressAirgapped {
		return fmt.Errorf("%w: airgapped mode denies %q", ErrEgressBlocked, hostPort)
	}
	if mode != EgressAllowlist {
		return fmt.Errorf("%w: unsupported mode %q", ErrEgressBlocked, mode)
	}
	if host == "" {
		return fmt.Errorf("%w: missing destination host", ErrEgressBlocked)
	}
	for _, rule := range p.AllowedHosts {
		if matchEgressRule(rule, host, port) {
			return nil
		}
	}
	return fmt.Errorf("%w: host %q is not in allowlist", ErrEgressBlocked, hostPort)
}

// CheckURL extracts host[:port] from rawURL and validates it against the egress policy.
func (p EgressPolicy) CheckURL(rawURL string) error {
	mode := p.Mode
	if mode == "" || mode == EgressOpen {
		return nil
	}
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("%w: invalid outbound URL", ErrEgressBlocked)
	}
	return p.CheckHost(parsed.Host)
}

func splitTargetHostPort(raw string) (string, string) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" {
		return "", ""
	}
	if host, port, err := net.SplitHostPort(trimmed); err == nil {
		return strings.TrimSuffix(strings.Trim(host, "[]"), "."), port
	}
	return strings.TrimSuffix(strings.Trim(trimmed, "[]"), "."), ""
}

func matchEgressRule(rule, host, port string) bool {
	ruleHost, rulePort := splitTargetHostPort(rule)
	if ruleHost == "" {
		return false
	}
	if rulePort != "" && rulePort != port {
		return false
	}
	if strings.HasPrefix(ruleHost, "*.") {
		suffix := strings.TrimPrefix(ruleHost, "*.")
		if suffix == "" || host == suffix {
			return false
		}
		return strings.HasSuffix(host, "."+suffix)
	}
	return host == ruleHost
}

type egressRoundTripper struct {
	base   http.RoundTripper
	policy *EgressPolicy
}

// NewEgressRoundTripper wraps base to enforce policy (or DefaultEgressPolicy when policy is nil).
func NewEgressRoundTripper(base http.RoundTripper, policy *EgressPolicy) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	return egressRoundTripper{base: base, policy: policy}
}

func (rt egressRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil || req.URL == nil {
		return nil, fmt.Errorf("%w: nil outbound request", ErrEgressBlocked)
	}
	policy := DefaultEgressPolicy()
	if rt.policy != nil {
		policy = *rt.policy
	}
	if err := policy.CheckURL(req.URL.String()); err != nil {
		return nil, err
	}
	return rt.base.RoundTrip(req)
}
