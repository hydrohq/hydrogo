package storefront

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/hydrohq/hydrogo/internal/config"
)

// ExternalStorefront bridges HydroGo with an external headless/SSR storefront
// (such as SvelteKit, Next.js, Nuxt, Astro).
// It directly serves static client assets with precompression and immutable caching,
// supervises the Node/SSR child process (if Command is configured),
// and reverse-proxies dynamic SSR requests to the upstream server or UNIX domain socket.
type ExternalStorefront struct {
	cfg          config.ExternalStorefrontConfig
	logger       *slog.Logger
	proxy        *httputil.ReverseProxy
	upstreamURL  *url.URL
	isUnixSocket bool
	socketPath   string
	staticDir    string
	routes       *routeChecker
}

// SetSlugLookup tells the storefront how to check dynamic routes declared in
// routes.json (see RoutesManifestFile). Safe to call at any time.
func (s *ExternalStorefront) SetSlugLookup(fn SlugLookup) {
	if s.routes != nil {
		s.routes.setLookup(fn)
	}
}

// staticCacheControl is the Cache-Control for plain static files (images, fonts...).
func (s *ExternalStorefront) staticCacheControl() string {
	secs := s.cfg.StaticCacheSeconds
	if secs <= 0 {
		secs = 3600
	}
	return "public, max-age=" + strconv.Itoa(secs)
}

// NewExternalStorefront creates an ExternalStorefront handler.
func NewExternalStorefront(cfg config.ExternalStorefrontConfig, logger *slog.Logger) (*ExternalStorefront, error) {
	if logger == nil {
		logger = slog.Default()
	}

	upstreamStr := strings.TrimSpace(cfg.Upstream)
	es := &ExternalStorefront{
		cfg:       cfg,
		logger:    logger,
		staticDir: cfg.StaticDir,
	}
	if cfg.StaticDir != "" {
		es.routes = newRouteChecker(cfg.StaticDir)
	}

	// Pure static / single-binary mode: when no upstream or command is specified and a static directory is provided
	if upstreamStr == "" && strings.TrimSpace(cfg.Command) == "" && cfg.StaticDir != "" {
		return es, nil
	}

	if upstreamStr == "" {
		if port, ok := cfg.Env["PORT"]; ok && port != "" {
			upstreamStr = "http://127.0.0.1:" + port
		} else {
			upstreamStr = "http://127.0.0.1:3000"
		}
	}

	var transport *http.Transport
	var targetURL *url.URL

	if strings.HasPrefix(upstreamStr, "unix:") {
		es.isUnixSocket = true
		es.socketPath = strings.TrimPrefix(upstreamStr, "unix:")
		targetURL = &url.URL{Scheme: "http", Host: "unix"}
		transport = &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", es.socketPath)
			},
			MaxIdleConns:    100,
			IdleConnTimeout: 90 * time.Second,
		}
	} else {
		u, err := url.Parse(upstreamStr)
		if err != nil {
			return nil, fmt.Errorf("invalid storefront upstream URL %q: %w", upstreamStr, err)
		}
		targetURL = u
		transport = &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			DialContext: (&net.Dialer{
				Timeout:   5 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
			ForceAttemptHTTP2:     true,
			MaxIdleConns:          100,
			IdleConnTimeout:       90 * time.Second,
			TLSHandshakeTimeout:   10 * time.Second,
			ExpectContinueTimeout: 1 * time.Second,
		}
	}

	es.upstreamURL = targetURL
	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	proxy.Transport = transport
	proxy.FlushInterval = 100 * time.Millisecond
	origDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		origHost := req.Host
		if origHost == "" {
			origHost = req.Header.Get("Host")
		}
		isLoopback := isLoopbackRemote(req.RemoteAddr)
		if (!isLoopback || req.Header.Get("X-Forwarded-Host") == "") && origHost != "" {
			req.Header.Set("X-Forwarded-Host", origHost)
		}
		if !isLoopback || req.Header.Get("X-Forwarded-Proto") == "" {
			if req.TLS != nil {
				req.Header.Set("X-Forwarded-Proto", "https")
			} else {
				req.Header.Set("X-Forwarded-Proto", "http")
			}
		}
		origDirector(req)
		if origHost != "" {
			req.Host = origHost
		}
	}

	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		logger.WarnContext(r.Context(), "storefront upstream unavailable", "error", err, "path", r.URL.Path)
		if strings.Contains(r.Header.Get("Accept"), "application/json") {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"storefront starting up","retry_after":3}`))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write(getStartingHTML())
	}

	es.proxy = proxy
	return es, nil
}

func isLoopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ServeHTTP handles storefront requests: static files are served directly with
// ultra-low latency and caching; dynamic page requests are proxied to Upstream.
func (s *ExternalStorefront) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.staticDir != "" && dirExists(s.staticDir) && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		if root, err := os.OpenRoot(s.staticDir); err == nil {
			defer root.Close()
			if s.tryServeStatic(w, r, root) {
				return
			}
			// If no upstream proxy is configured, serve index.html for SPA page routes
			if s.proxy == nil {
				if !strings.HasPrefix(r.URL.Path, "/_app/") && !strings.HasPrefix(r.URL.Path, "/assets/") {
					if stat, err := root.Stat("index.html"); err == nil && !stat.IsDir() {
						if s.routes != nil && !s.routes.known(r.Context(), r.URL.Path) {
							// Real 404 for URLs the SPA does not have, with the SPA's own
							// "not found" view as the body. Conditional headers are dropped
							// so a cached copy can never turn into a 304 for a missing page.
							nr := r.Clone(r.Context())
							nr.Header.Del("If-Modified-Since")
							nr.Header.Del("If-None-Match")
							w.Header().Set("X-Robots-Tag", "noindex")
							s.serveRootFile(&statusOverrideWriter{ResponseWriter: w, code: http.StatusNotFound}, nr, root, "index.html", stat)
							return
						}
						s.serveRootFile(w, r, root, "index.html", stat)
						return
					}
				}
			}
		}
	} else if (r.Method == http.MethodGet || r.Method == http.MethodHead) && s.proxy == nil {
		if s.tryServeEmbedded(w, r) {
			return
		}
	}

	// Missing files under /_app/ or /assets/ are missing static bundles. Return 404 immediately.
	if strings.HasPrefix(r.URL.Path, "/_app/") || strings.HasPrefix(r.URL.Path, "/assets/") {
		http.NotFound(w, r)
		return
	}
	if s.proxy != nil {
		s.proxy.ServeHTTP(w, r)
		return
	}
	http.NotFound(w, r)
}

func dirExists(path string) bool {
	stat, err := os.Stat(path)
	return err == nil && stat.IsDir()
}

func (s *ExternalStorefront) tryServeEmbedded(w http.ResponseWriter, r *http.Request) bool {
	sub, err := EmbeddedDist()
	if err != nil {
		return false
	}
	urlPath := r.URL.Path
	if !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}
	cleaned := path.Clean(urlPath)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" || rel == "." {
		rel = "index.html"
	}

	f, err := sub.Open(rel)
	if err != nil {
		if !strings.HasPrefix(cleaned, "/_app/") && !strings.HasPrefix(cleaned, "/assets/") {
			idx, err := sub.Open("index.html")
			if err == nil {
				defer idx.Close()
				if stat, err := idx.Stat(); err == nil {
					if rseeker, ok := idx.(io.ReadSeeker); ok {
						w.Header().Set("Content-Type", "text/html; charset=utf-8")
						w.Header().Set("Cache-Control", "no-cache")
						http.ServeContent(w, r, "index.html", stat.ModTime(), rseeker)
						return true
					}
				}
			}
		}
		return false
	}
	defer f.Close()

	stat, err := f.Stat()
	if err != nil || stat.IsDir() {
		return false
	}

	rseeker, ok := f.(io.ReadSeeker)
	if !ok {
		return false
	}

	s.setMimeType(w, rel)
	if strings.HasPrefix(cleaned, "/_app/immutable/") || strings.HasPrefix(cleaned, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if strings.HasSuffix(rel, ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", s.staticCacheControl())
	}

	http.ServeContent(w, r, stat.Name(), stat.ModTime(), rseeker)
	return true
}

func (s *ExternalStorefront) tryServeStatic(w http.ResponseWriter, r *http.Request, root *os.Root) bool {
	urlPath := r.URL.Path
	if !strings.HasPrefix(urlPath, "/") {
		urlPath = "/" + urlPath
	}
	cleaned := path.Clean(urlPath)
	rel := strings.TrimPrefix(cleaned, "/")
	if rel == "" || rel == "." {
		if stat, err := root.Stat("index.html"); err == nil && !stat.IsDir() {
			s.serveRootFile(w, r, root, "index.html", stat)
			return true
		}
		return false
	}

	stat, err := root.Stat(rel)
	if err != nil {
		return false
	}
	if stat.IsDir() {
		indexRel := path.Join(rel, "index.html")
		if subStat, err := root.Stat(indexRel); err == nil && !subStat.IsDir() {
			s.serveRootFile(w, r, root, indexRel, subStat)
			return true
		}
		return false
	}

	s.serveRootFile(w, r, root, rel, stat)
	return true
}

func (s *ExternalStorefront) serveRootFile(w http.ResponseWriter, r *http.Request, root *os.Root, relPath string, stat os.FileInfo) {
	cleaned := path.Clean(r.URL.Path)
	if strings.HasPrefix(cleaned, "/_app/immutable/") || strings.HasPrefix(cleaned, "/assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if strings.HasSuffix(relPath, ".html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", s.staticCacheControl())
	}

	acceptEncoding := r.Header.Get("Accept-Encoding")
	// 1. Try Brotli precompressed asset
	if strings.Contains(acceptEncoding, "br") {
		if brStat, err := root.Stat(relPath + ".br"); err == nil && !brStat.IsDir() {
			if brFile, err := root.Open(relPath + ".br"); err == nil {
				defer brFile.Close()
				s.setMimeType(w, relPath)
				w.Header().Set("Content-Encoding", "br")
				w.Header().Set("Vary", "Accept-Encoding")
				http.ServeContent(w, r, path.Base(relPath), brStat.ModTime(), brFile)
				return
			}
		}
	}

	// 2. Try Gzip precompressed asset
	if strings.Contains(acceptEncoding, "gzip") {
		if gzStat, err := root.Stat(relPath + ".gz"); err == nil && !gzStat.IsDir() {
			if gzFile, err := root.Open(relPath + ".gz"); err == nil {
				defer gzFile.Close()
				s.setMimeType(w, relPath)
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Vary", "Accept-Encoding")
				http.ServeContent(w, r, path.Base(relPath), gzStat.ModTime(), gzFile)
				return
			}
		}
	}

	f, err := root.Open(relPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	s.setMimeType(w, relPath)
	http.ServeContent(w, r, path.Base(relPath), stat.ModTime(), f)
}

func (s *ExternalStorefront) setMimeType(w http.ResponseWriter, filePath string) {
	ext := filepath.Ext(filePath)
	if mimeType := mime.TypeByExtension(ext); mimeType != "" {
		w.Header().Set("Content-Type", mimeType)
		return
	}
	switch ext {
	case ".js", ".mjs":
		w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	case ".css":
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".json":
		w.Header().Set("Content-Type", "application/json")
	}
}

// RunSupervisor runs the child process supervisor in a loop, auto-restarting
// on crash and terminating cleanly when ctx is cancelled.
func (s *ExternalStorefront) RunSupervisor(ctx context.Context) {
	if strings.TrimSpace(s.cfg.Command) == "" {
		return
	}

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		err := s.runChildProcess(ctx)
		if ctx.Err() != nil {
			return
		}

		s.logger.WarnContext(ctx, "storefront child process exited, restarting in 2 seconds", "error", err)
		if !waitContextDelay(ctx, 2*time.Second) {
			return
		}
	}
}

func waitContextDelay(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (s *ExternalStorefront) runChildProcess(ctx context.Context) error {
	parts := strings.Fields(s.cfg.Command)
	if len(parts) == 0 {
		return errors.New("empty command")
	}

	cmd := exec.Command(parts[0], parts[1:]...) // #nosec G204 -- operator-configured storefront command from config.yaml
	if s.cfg.Dir != "" {
		cmd.Dir = s.cfg.Dir
	}

	cmd.Env = os.Environ()

	if s.cfg.EnvFile != "" {
		if fileEnv, err := parseEnvFile(s.cfg.EnvFile); err == nil {
			for k, v := range fileEnv {
				cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
			}
		} else {
			s.logger.WarnContext(ctx, "failed to read storefront env file", "path", s.cfg.EnvFile, "error", err)
		}
	}

	for k, v := range s.cfg.Env {
		cmd.Env = append(cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	if s.isUnixSocket && s.socketPath != "" {
		cmd.Env = append(cmd.Env, fmt.Sprintf("SOCKET_PATH=%s", s.socketPath))
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start storefront process: %w", err)
	}

	s.logger.InfoContext(ctx, "storefront child process started", "pid", cmd.Process.Pid, "command", s.cfg.Command)

	go s.streamLogs(stdout, "stdout")
	go s.streamLogs(stderr, "stderr")

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	select {
	case <-ctx.Done():
		s.logger.Info("stopping storefront child process...")
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-waitCh:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-waitCh
		}
		return nil
	case err := <-waitCh:
		return err
	}
}

func (s *ExternalStorefront) streamLogs(r io.Reader, stream string) {
	const maxLogLineBytes = 16 << 10
	reader := bufio.NewReaderSize(r, 8<<10)
	var line []byte
	truncated := false
	for {
		chunk, isPrefix, err := reader.ReadLine()
		if len(chunk) > 0 {
			if len(line) < maxLogLineBytes {
				remain := maxLogLineBytes - len(line)
				if len(chunk) > remain {
					line = append(line, chunk[:remain]...)
					truncated = true
				} else {
					line = append(line, chunk...)
				}
			} else {
				truncated = true
			}
		}
		if !isPrefix && (len(line) > 0 || err == nil) {
			text := string(line)
			if truncated {
				text += "... [truncated]"
			}
			s.logger.Info(text, "source", "storefront", "stream", stream)
			line = line[:0]
			truncated = false
		}
		if err != nil {
			if len(line) > 0 {
				s.logger.Info(string(line), "source", "storefront", "stream", stream)
			}
			return
		}
	}
}

func parseEnvFile(filePath string) (map[string]string, error) {
	file, err := os.Open(filePath) // #nosec G304 -- operator-configured env_file path from config.yaml
	if err != nil {
		return nil, err
	}
	defer file.Close()

	result := make(map[string]string)
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			val = strings.Trim(val, `"'`)
			result[key] = val
		}
	}
	return result, scanner.Err()
}

//go:embed storefront_starting.html
var startingHTML []byte

func getStartingHTML() []byte {
	if len(startingHTML) > 0 {
		return startingHTML
	}
	return []byte("Storefront starting up...")
}
