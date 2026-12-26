package server

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"sort"
	"strings"

	"github.com/hydrohq/hydrogo/internal/customcode"
	"github.com/hydrohq/hydrogo/internal/security"
)

const customCodeResponseLimit = 2 << 20

func CustomCodeMiddleware(provider func(*http.Request) (string, string)) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || !strings.Contains(r.Header.Get("Accept"), "text/html") || excludedCustomCodePath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			head, body := provider(r)
			if head == "" && body == "" {
				next.ServeHTTP(w, r)
				return
			}
			sources, err := customcode.Validate(head, body)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}
			// Start from the outer headers so handlers that merge into the security
			// policy (MergeCSP) see the full CSP instead of an empty one.
			capture := &customCodeWriter{dst: w, header: w.Header().Clone(), limit: customCodeResponseLimit}
			next.ServeHTTP(capture, r)
			if capture.hijacked || capture.passthrough {
				return
			}
			if capture.status == 0 {
				capture.status = http.StatusOK
			}
			if capture.status != http.StatusOK || !strings.Contains(strings.ToLower(capture.header.Get("Content-Type")), "text/html") {
				copyHeaders(w.Header(), capture.header)
				w.WriteHeader(capture.status)
				_, _ = w.Write(capture.buf.Bytes())
				return
			}
			content := capture.buf.Bytes()
			if head != "" {
				content = insertBeforeClosingTag(content, "</head>", head)
			}
			if body != "" {
				content = insertBeforeClosingTag(content, "</body>", body)
			}
			if len(content) > customCodeResponseLimit {
				copyHeaders(w.Header(), capture.header)
				w.WriteHeader(capture.status)
				_, _ = w.Write(capture.buf.Bytes())
				return
			}
			copyHeaders(w.Header(), capture.header)
			// Allow the snippet's external origins and, by hash, its inline
			// <script>/<style> blocks; without the hashes the strict policy
			// would silently block inline analytics snippets.
			if value := strings.Trim(customCSPValue(sources)+"; "+security.InlineCSPDirectives([]byte(head+body)), "; "); value != "" {
				w.Header().Set("X-Hydro-Custom-CSP", value)
			}
			w.Header().Del("Content-Length")
			w.Header().Del("ETag")
			w.Header().Add("Cache-Control", "private, no-store")
			w.WriteHeader(capture.status)
			_, _ = w.Write(content)
		})
	}
}

func customCSPValue(sources []customcode.Source) string {
	byDirective := make(map[string]map[string]struct{})
	for _, source := range sources {
		if byDirective[source.Directive] == nil {
			byDirective[source.Directive] = make(map[string]struct{})
		}
		byDirective[source.Directive][source.Origin] = struct{}{}
	}
	directives := make([]string, 0, len(byDirective))
	for directive := range byDirective {
		directives = append(directives, directive)
	}
	sort.Strings(directives)
	var result strings.Builder
	for _, directive := range directives {
		origins := make([]string, 0, len(byDirective[directive]))
		for origin := range byDirective[directive] {
			origins = append(origins, origin)
		}
		sort.Strings(origins)
		result.WriteString(directive)
		result.WriteByte(' ')
		result.WriteString(strings.Join(origins, " "))
		result.WriteString("; ")
	}
	return strings.TrimSpace(result.String())
}

func excludedCustomCodePath(path string) bool {
	for _, prefix := range []string{"/admin", "/api", "/auth", "/login", "/media", "/assets", "/static", "/health", "/ready"} {
		if path == prefix || strings.HasPrefix(path, prefix+"/") {
			return true
		}
	}
	return false
}

func insertBeforeClosingTag(content []byte, tag, snippet string) []byte {
	lower := bytes.ToLower(content)
	if index := bytes.LastIndex(lower, []byte(tag)); index >= 0 {
		result := make([]byte, 0, len(content)+len(snippet))
		result = append(result, content[:index]...)
		result = append(result, snippet...)
		return append(result, content[index:]...)
	}
	return append(content, []byte(snippet)...)
}

type customCodeWriter struct {
	dst         http.ResponseWriter
	header      http.Header
	buf         bytes.Buffer
	status      int
	limit       int
	passthrough bool
	hijacked    bool
}

func (w *customCodeWriter) Header() http.Header         { return w.header }
func (w *customCodeWriter) Unwrap() http.ResponseWriter { return w.dst }

func (w *customCodeWriter) WriteHeader(status int) {
	if w.hijacked || w.status != 0 {
		return
	}
	w.status = status
}

func (w *customCodeWriter) commitPassthrough() {
	if w.hijacked || w.passthrough {
		return
	}
	w.passthrough = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	copyHeaders(w.dst.Header(), w.header)
	w.dst.WriteHeader(w.status)
	if w.buf.Len() > 0 {
		_, _ = w.dst.Write(w.buf.Bytes())
		w.buf.Reset()
	}
}

func (w *customCodeWriter) Write(data []byte) (int, error) {
	if w.hijacked {
		return 0, http.ErrHijacked
	}
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if w.passthrough {
		return w.dst.Write(data)
	}
	if w.buf.Len()+len(data) > w.limit {
		w.commitPassthrough()
		return w.dst.Write(data)
	}
	return w.buf.Write(data)
}

func (w *customCodeWriter) Flush() {
	if w.hijacked {
		return
	}
	w.commitPassthrough()
	_ = http.NewResponseController(w.dst).Flush()
}

func (w *customCodeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.dst).Hijack()
	if err == nil {
		w.hijacked = true
		w.passthrough = true
		w.status = http.StatusSwitchingProtocols
		w.buf.Reset()
	}
	return conn, rw, err
}

// copyHeaders makes dst equal to src, so headers the handler deleted from its
// copy are removed from the real response too.
func copyHeaders(dst, src http.Header) {
	for key := range dst {
		if _, ok := src[key]; !ok {
			delete(dst, key)
		}
	}
	for key, values := range src {
		dst[key] = append([]string(nil), values...)
	}
}
