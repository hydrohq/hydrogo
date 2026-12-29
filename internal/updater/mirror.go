package updater

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/security"
)

func openArtifactStream(
	ctx context.Context,
	client *http.Client,
	targetURL string,
	manifestURL string,
	authToken string,
	siteHost string,
	allowInternalMirror bool,
	timeout time.Duration,
	accept string,
) (io.ReadCloser, error) {
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || parsed.Scheme == "" {
		return nil, fmt.Errorf("invalid update artifact URL %q", targetURL)
	}
	if strings.EqualFold(parsed.Scheme, "file") {
		localPath, err := fileURLToPath(parsed)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(localPath) // #nosec G304,G703 -- operator-configured offline mirror path validated for regular files below
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil, fmt.Errorf("offline mirror artifact %q must be a regular file", localPath)
		}
		return os.Open(localPath) // #nosec G304,G703 -- verified non-symlink regular file on air-gapped mirror
	}

	baseManifest := strings.TrimSpace(manifestURL)
	if baseManifest == "" {
		baseManifest = DefaultManifestURL
	}
	sameMirrorOrigin := strings.TrimSpace(targetURL) == baseManifest || sameOriginURL(baseManifest, targetURL)
	if !(allowInternalMirror && sameMirrorOrigin) {
		if err := security.DefaultEgressPolicy().CheckURL(targetURL); err != nil {
			return nil, err
		}
	}

	if client == nil {
		if timeout <= 0 {
			timeout = 15 * time.Second
		}
		client = &http.Client{Timeout: timeout}
	}
	client = updateHTTPClient(client, baseManifest, allowInternalMirror)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if tok := strings.TrimSpace(authToken); tok != "" && sameMirrorOrigin {
		req.Header.Set("Authorization", "Bearer "+tok)
		if host := normalizeSiteHost(siteHost); host != "" {
			req.Header.Set("X-Hydro-Site", host)
		}
	}
	resp, err := client.Do(req) // #nosec G107 -- verified URL from operator config or signed update manifest
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("update HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

// updateHTTPClient clones client and revalidates every redirect target against
// the egress policy (or the explicit internal mirror allowance), so a mirror
// cannot bounce the updater toward link-local metadata or an unauthorized host.
func updateHTTPClient(client *http.Client, manifestURL string, allowInternalMirror bool) *http.Client {
	base := &http.Client{}
	if client != nil {
		*base = *client
	}
	if base.Timeout <= 0 {
		base.Timeout = 60 * time.Second
	}
	previous := base.CheckRedirect
	base.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("update redirect limit exceeded")
		}
		if req == nil || req.URL == nil {
			return fmt.Errorf("%w: missing redirect target", security.ErrEgressBlocked)
		}
		scheme := strings.ToLower(req.URL.Scheme)
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("%w: unsupported redirect scheme %q", security.ErrEgressBlocked, req.URL.Scheme)
		}
		target := req.URL.String()
		if !(allowInternalMirror && strings.TrimSpace(manifestURL) != "" && sameOriginURL(manifestURL, target)) {
			if err := security.DefaultEgressPolicy().CheckURL(target); err != nil {
				return err
			}
		}
		if previous != nil {
			return previous(req, via)
		}
		return nil
	}
	return base
}

func fileURLToPath(parsed *url.URL) (string, error) {
	if parsed == nil || !strings.EqualFold(parsed.Scheme, "file") {
		return "", errors.New("not a file URL")
	}
	if parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost") {
		return "", fmt.Errorf("unsupported remote file URL host %q", parsed.Host)
	}
	p := parsed.Path
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	clean := filepath.Clean(filepath.FromSlash(p))
	if !filepath.IsAbs(clean) {
		return "", fmt.Errorf("file mirror URL path %q must be absolute", parsed.Path)
	}
	return clean, nil
}
