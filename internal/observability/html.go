package observability

import (
	"bufio"
	"bytes"
	"net"
	"net/http"
	"strings"
)

// HTMLCommentMiddleware is a final production-output guard. It buffers the
// bounded HTML responses emitted by HydroGo and removes ordinary and
// conditional HTML comments before bytes reach the client. JSON, CSS, JS and
// binary responses pass through unchanged.
func HTMLCommentMiddleware(next http.Handler) http.Handler {
	if next == nil {
		return http.NotFoundHandler()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Accept"), "text/event-stream") ||
			strings.EqualFold(r.Header.Get("Upgrade"), "websocket") ||
			strings.HasSuffix(r.URL.Path, "/subscribe") ||
			strings.HasSuffix(r.URL.Path, "/events") ||
			strings.HasSuffix(r.URL.Path, "/subscriptions") ||
			strings.HasPrefix(r.URL.Path, "/api/v1/realtime/") {
			next.ServeHTTP(w, r)
			return
		}
		buffer := &htmlBuffer{header: w.Header(), underlying: w}
		next.ServeHTTP(buffer, r)
		if buffer.hijacked || buffer.passthrough {
			return
		}
		body := buffer.body.Bytes()
		contentType := buffer.header.Get("Content-Type")
		isHTML := strings.HasPrefix(strings.ToLower(contentType), "text/html")
		if contentType == "" && len(body) > 0 {
			isHTML = strings.HasPrefix(http.DetectContentType(body), "text/html")
		}
		if isHTML && buffer.header.Get("Content-Encoding") == "" {
			body = stripHTMLComments(body)
			buffer.header.Del("Content-Length")
		}
		if buffer.status == 0 {
			buffer.status = http.StatusOK
		}
		w.WriteHeader(buffer.status)
		_, _ = w.Write(body)
	})
}

func stripHTMLComments(input []byte) []byte {
	if !bytes.Contains(input, []byte("<!--")) {
		return input
	}
	output := make([]byte, 0, len(input))
	for len(input) > 0 {
		start := bytes.Index(input, []byte("<!--"))
		if start < 0 {
			output = append(output, input...)
			break
		}
		output = append(output, input[:start]...)
		input = input[start+len("<!--"):]
		end := bytes.Index(input, []byte("-->"))
		if end < 0 {
			// An unterminated comment is still never allowed to reach a client.
			break
		}
		input = input[end+len("-->"):]
	}
	return output
}

type htmlBuffer struct {
	header      http.Header
	underlying  http.ResponseWriter
	body        bytes.Buffer
	status      int
	passthrough bool
	hijacked    bool
}

func (b *htmlBuffer) Header() http.Header { return b.header }

func (b *htmlBuffer) WriteHeader(status int) {
	if b.hijacked || b.status != 0 {
		return
	}
	b.status = status
	if b.passthrough {
		b.underlying.WriteHeader(status)
	}
}

func (b *htmlBuffer) Write(body []byte) (int, error) {
	if b.hijacked {
		return 0, http.ErrHijacked
	}
	if b.status == 0 {
		b.status = http.StatusOK
	}
	if b.passthrough {
		return b.underlying.Write(body)
	}
	return b.body.Write(body)
}

func (b *htmlBuffer) Flush() {
	if b.hijacked {
		return
	}
	if b.status == 0 {
		b.status = http.StatusOK
	}
	if !b.passthrough {
		b.passthrough = true
		b.underlying.WriteHeader(b.status)
		if b.body.Len() > 0 {
			_, _ = b.underlying.Write(b.body.Bytes())
			b.body.Reset()
		}
	}
	_ = http.NewResponseController(b.underlying).Flush()
}

func (b *htmlBuffer) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(b.underlying).Hijack()
	if err == nil {
		b.hijacked = true
		b.passthrough = true
		b.status = http.StatusSwitchingProtocols
		b.body.Reset()
	}
	return conn, rw, err
}

func (b *htmlBuffer) Unwrap() http.ResponseWriter { return b.underlying }
