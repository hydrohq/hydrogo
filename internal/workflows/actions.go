package workflows

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/security"
)

const (
	httpStepTimeout     = 15 * time.Second
	maxHTTPResponseBody = 64 << 10 // 64 KiB
)

// Mailer sends plain notification emails for mail.send workflow steps.
type Mailer interface {
	Send(ctx context.Context, to, subject, text string) error
}

// RecordWriter creates or updates collection records for record.create / record.update steps.
type RecordWriter interface {
	Create(ctx context.Context, collection string, data map[string]any) (string, error)
	Update(ctx context.Context, collection, id string, data map[string]any) error
}

// GoActionResolver resolves named Go handlers registered on hydrogo.App.
type GoActionResolver interface {
	Resolve(name string) (func(ctx context.Context, input map[string]any) (map[string]any, error), bool)
}

type delaySignal struct {
	Duration time.Duration
}

// ActionExecutor runs the 5 built-in workflow actions safely.
type ActionExecutor struct {
	HTTPClient *http.Client
	Mailer     Mailer
	Records    RecordWriter
	GoActions  GoActionResolver
}

// Execute runs step with vars interpolation, returning step output JSON data
// or a delaySignal when the step suspends the run.
func (e ActionExecutor) Execute(ctx context.Context, step Step, vars map[string]any) (map[string]any, *delaySignal, error) {
	switch strings.TrimSpace(step.Action) {
	case "delay":
		dur, err := time.ParseDuration(strings.TrimSpace(step.Duration))
		if err != nil || dur <= 0 {
			return nil, nil, fmt.Errorf("invalid delay duration %q", step.Duration)
		}
		return map[string]any{"delayed": dur.String()}, &delaySignal{Duration: dur}, nil

	case "http.request", "http.post", "http.get":
		out, err := e.execHTTP(ctx, step, vars)
		return out, nil, err

	case "mail.send":
		if e.Mailer == nil {
			return nil, nil, errors.New("mailer is not configured")
		}
		to := strings.TrimSpace(RenderString(step.To, vars))
		subject := RenderString(step.Subject, vars)
		text := RenderString(step.Text, vars)
		if to == "" {
			return nil, nil, errors.New("mail.send recipient is empty")
		}
		if err := e.Mailer.Send(ctx, to, subject, text); err != nil {
			return nil, nil, err
		}
		return map[string]any{"to": to, "sent": true}, nil, nil

	case "record.create":
		if e.Records == nil {
			return nil, nil, errors.New("collections record writer is not configured")
		}
		data := RenderMap(step.Data, vars)
		id, err := e.Records.Create(ctx, strings.TrimSpace(step.Collection), data)
		if err != nil {
			return nil, nil, err
		}
		return map[string]any{"id": id, "collection": step.Collection}, nil, nil

	case "record.update":
		if e.Records == nil {
			return nil, nil, errors.New("collections record writer is not configured")
		}
		recID := strings.TrimSpace(RenderString(step.RecordID, vars))
		if recID == "" {
			return nil, nil, errors.New("record.update record_id resolved to empty")
		}
		data := RenderMap(step.Data, vars)
		if err := e.Records.Update(ctx, strings.TrimSpace(step.Collection), recID, data); err != nil {
			return nil, nil, err
		}
		return map[string]any{"id": recID, "collection": step.Collection, "updated": true}, nil, nil

	case "go.handler":
		if e.GoActions == nil {
			return nil, nil, fmt.Errorf("go.handler %q is not registered", step.Handler)
		}
		fn, ok := e.GoActions.Resolve(strings.TrimSpace(step.Handler))
		if !ok || fn == nil {
			return nil, nil, fmt.Errorf("go.handler %q is not registered", step.Handler)
		}
		input := RenderMap(step.Input, vars)
		out, err := fn(ctx, input)
		if err != nil {
			return nil, nil, err
		}
		if out == nil {
			out = map[string]any{}
		}
		return out, nil, nil

	default:
		return nil, nil, fmt.Errorf("%w: %q", ErrUnknownAction, step.Action)
	}
}

func (e ActionExecutor) execHTTP(ctx context.Context, step Step, vars map[string]any) (map[string]any, error) {
	rawURL := strings.TrimSpace(RenderString(step.URL, vars))
	if err := validateStepURL(rawURL, step.AllowInternal); err != nil {
		return nil, err
	}
	method := strings.ToUpper(strings.TrimSpace(step.Method))
	if method == "" {
		if step.Action == "http.get" {
			method = http.MethodGet
		} else {
			method = http.MethodPost
		}
	}

	var bodyReader io.Reader
	if method != http.MethodGet && len(step.Body) > 0 {
		renderedBody := RenderMap(step.Body, vars)
		raw, err := json.Marshal(renderedBody)
		if err != nil {
			return nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	reqCtx, cancel := context.WithTimeout(ctx, httpStepTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, rawURL, bodyReader)
	if err != nil {
		return nil, err
	}
	if bodyReader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range RenderStringMap(step.Headers, vars) {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}

	client := e.safeHTTPClient(step.AllowInternal)
	resp, err := client.Do(req) // #nosec G704 -- URL and socket validated via validateStepURL + SSRFProtectedTransport
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, maxHTTPResponseBody))
	if err != nil {
		return nil, err
	}
	out := map[string]any{
		"status": resp.StatusCode,
		"body":   string(respBytes),
	}
	if resp.StatusCode >= 400 {
		return out, fmt.Errorf("http %s %s returned status %d", method, rawURL, resp.StatusCode)
	}
	return out, nil
}

func (e ActionExecutor) safeHTTPClient(allowInternal bool) *http.Client {
	base := e.HTTPClient
	var cloned http.Client
	if base != nil {
		cloned = *base
	} else {
		cloned = http.Client{Timeout: httpStepTimeout}
	}
	cloned.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	if cloned.Transport == nil {
		cloned.Transport = security.NewSSRFProtectedTransport(allowInternal)
	} else if tr, ok := cloned.Transport.(*http.Transport); ok {
		trCopy := tr.Clone()
		trCopy.DialContext = security.NewSSRFDialer(allowInternal).DialContext
		cloned.Transport = trCopy
	}
	return &cloned
}

func validateStepURL(raw string, allowInternal bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return errors.New("invalid workflow http URL")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("workflow http URL must use http or https")
	}
	if allowInternal {
		return nil
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") {
		return errors.New("workflow http URL cannot target localhost")
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errors.New("workflow http URL cannot target internal IP addresses")
		}
	}
	return nil
}
