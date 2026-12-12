package printdoc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseProfile(t *testing.T) {
	cases := []struct {
		raw      string
		fallback Profile
		want     Profile
		wantErr  bool
	}{
		{"", ProfileA5, ProfileA5, false},
		{"", "", ProfileA4, false},
		{"a4", ProfileA4, ProfileA4, false},
		{"A4", ProfileA4, ProfileA4, false},
		{"A5", ProfileA4, ProfileA5, false},
		{"80mm", ProfileA4, Profile80mm, false},
		{"thermal", ProfileA4, Profile80mm, false},
		{"letter", ProfileA4, "", true},
		{"../A4", ProfileA4, "", true},
	}
	for _, tc := range cases {
		got, err := ParseProfile(tc.raw, tc.fallback)
		if (err != nil) != tc.wantErr {
			t.Errorf("ParseProfile(%q, %q) err=%v, wantErr=%v", tc.raw, tc.fallback, err, tc.wantErr)
			continue
		}
		if got != tc.want {
			t.Errorf("ParseProfile(%q, %q) = %q, want %q", tc.raw, tc.fallback, got, tc.want)
		}
	}
}

func TestValidateTemplateNameRejectsTraversal(t *testing.T) {
	valid := []string{"invoice", "quote", "receipt", "service_slip", "document", "custom-a4_v2"}
	for _, name := range valid {
		if err := ValidateTemplateName(name); err != nil {
			t.Errorf("ValidateTemplateName(%q) unexpected error: %v", name, err)
		}
	}

	invalid := []string{
		"",
		".",
		"..",
		"../secret",
		"../../etc/passwd",
		"a/b",
		`a\b`,
		"invoice.html",
		"invoice%2f..",
		"foo\x00bar",
		"Invoice",
		"-leading",
		"_leading",
		"has space",
	}
	for _, name := range invalid {
		if err := ValidateTemplateName(name); !errors.Is(err, ErrInvalidTemplateName) {
			t.Errorf("ValidateTemplateName(%q) = %v, want ErrInvalidTemplateName", name, err)
		}
	}
}

func TestBuiltinTemplatesAndProfiles(t *testing.T) {
	engine, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	list := engine.List()
	if len(list) != 5 {
		t.Fatalf("expected 5 built-in templates, got %d", len(list))
	}

	data := DocumentData{
		Title:      "Order #1001",
		Collection: "orders",
		RecordID:   "ord_1001",
		Locale:     "en",
		PrintedAt:  "2026-12-12 19:00 UTC",
		Tenant:     "Acme Corp",
		Fields: []FieldEntry{
			{ID: "customer", Label: "Customer", Value: "Jane Doe"},
			{ID: "total", Label: "Total", Value: "125.00 USD"},
		},
		Items: []any{
			map[string]any{"sku": "SKU-1", "qty": 2, "price": "50.00"},
			map[string]any{"sku": "SKU-2", "qty": 1, "price": "25.00"},
		},
	}

	for _, meta := range list {
		for _, profile := range ValidProfiles() {
			rendered, gotMeta, err := engine.Render(context.Background(), meta.Name, profile, data)
			if err != nil {
				t.Fatalf("Render(%s, %s): %v", meta.Name, profile, err)
			}
			if gotMeta.Name != meta.Name {
				t.Fatalf("got meta %q, want %q", gotMeta.Name, meta.Name)
			}
			html := string(rendered)
			if !strings.Contains(html, "@media print") || !strings.Contains(html, "@page") {
				t.Errorf("template %s (%s) missing @media print / @page rules", meta.Name, profile)
			}
			if !strings.Contains(html, `data-profile="`+string(profile)+`"`) {
				t.Errorf("template %s (%s) missing data-profile attribute", meta.Name, profile)
			}
			if strings.Contains(strings.ToLower(html), "<script") {
				t.Errorf("template %s (%s) must not contain <script> tags", meta.Name, profile)
			}
		}
	}
}

func TestRenderEscapesXSSPayloads(t *testing.T) {
	engine, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}

	xssPayloads := []string{
		`<script>alert(1)</script>`,
		`"><img src=x onerror=alert(1)>`,
		`</style><script>alert('xss')</script>`,
		`javascript:alert(document.cookie)`,
		`<svg onload="alert(1)">`,
	}

	for _, payload := range xssPayloads {
		data := DocumentData{
			Title:      payload,
			Collection: "invoices",
			RecordID:   payload,
			Locale:     payload,
			Tenant:     payload,
			Fields: []FieldEntry{
				{ID: "notes", Label: payload, Value: payload},
			},
			Items: []any{payload},
		}
		for _, meta := range engine.List() {
			rendered, _, err := engine.Render(context.Background(), meta.Name, "", data)
			if err != nil {
				t.Fatalf("Render(%s): %v", meta.Name, err)
			}
			out := string(rendered)
			if strings.Contains(out, "<script") || strings.Contains(out, "<svg") || strings.Contains(out, "<img") {
				t.Fatalf("template %s rendered unescaped HTML tag for payload %q:\n%s", meta.Name, payload, out)
			}
			if strings.ContainsAny(payload, `<>"`) && strings.Contains(out, payload) {
				t.Fatalf("template %s rendered raw unescaped payload %q", meta.Name, payload)
			}
		}
	}
}

func TestCustomTemplatesDirAndSymlinkRejection(t *testing.T) {
	tmpRoot := t.TempDir()
	// Ensure tmpRoot itself has no symlinks (consistent with pathguard).
	resolvedRoot, err := filepath.EvalSymlinks(tmpRoot)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}

	customDir := filepath.Join(resolvedRoot, "print-templates")
	if err := os.MkdirAll(customDir, 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	customHTML := `<!doctype html><html><body><h1>Custom {{.Title}}</h1></body></html>`
	if err := os.WriteFile(filepath.Join(customDir, "packing_slip.html"), []byte(customHTML), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	engine, err := NewEngine(WithTemplatesDir(customDir))
	if err != nil {
		t.Fatalf("NewEngine(WithTemplatesDir): %v", err)
	}
	rendered, meta, err := engine.Render(context.Background(), "packing_slip", ProfileA5, DocumentData{Title: "Box <1>"})
	if err != nil {
		t.Fatalf("Render custom: %v", err)
	}
	if !meta.Custom {
		t.Fatalf("expected custom=true")
	}
	if !strings.Contains(string(rendered), "Custom Box &lt;1&gt;") {
		t.Fatalf("unexpected custom output: %s", rendered)
	}

	// Symlink file inside customDir must be rejected.
	symTarget := filepath.Join(resolvedRoot, "outside.html")
	if err := os.WriteFile(symTarget, []byte("<html></html>"), 0o600); err != nil {
		t.Fatalf("WriteFile target: %v", err)
	}
	if err := os.Symlink(symTarget, filepath.Join(customDir, "evil_link.html")); err != nil {
		t.Fatalf("Symlink: %v", err)
	}
	if _, err := NewEngine(WithTemplatesDir(customDir)); err == nil {
		t.Fatalf("expected symlinked template file to be rejected")
	}

	// Missing directory should be silently ignored.
	if _, err := NewEngine(WithTemplatesDir(filepath.Join(resolvedRoot, "does-not-exist"))); err != nil {
		t.Fatalf("missing templates dir should be ignored, got: %v", err)
	}
}

func TestConcurrentRenderRace(t *testing.T) {
	engine, err := NewEngine()
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			data := DocumentData{
				Title:    "Concurrent",
				RecordID: "rec_1",
				Fields:   []FieldEntry{{ID: "n", Label: "N", Value: "val"}},
			}
			if _, _, err := engine.Render(context.Background(), "invoice", ProfileA4, data); err != nil {
				t.Errorf("concurrent render %d failed: %v", idx, err)
			}
		}(i)
	}
	wg.Wait()
}

func TestSidecarClientContract(t *testing.T) {
	// Default disabled.
	disabled, err := NewSidecarClient(SidecarConfig{})
	if err != nil {
		t.Fatalf("NewSidecarClient disabled: %v", err)
	}
	if disabled.Enabled() {
		t.Fatalf("expected disabled sidecar")
	}
	if _, err := disabled.Convert(context.Background(), PDFRequest{HTML: "<html></html>", Profile: ProfileA4}); !errors.Is(err, ErrSidecarDisabled) {
		t.Fatalf("expected ErrSidecarDisabled, got %v", err)
	}

	// Invalid endpoint when enabled.
	if _, err := NewSidecarClient(SidecarConfig{Enabled: true, Endpoint: "file:///etc/passwd"}); err == nil {
		t.Fatalf("expected invalid scheme error")
	}

	// Valid mock sidecar.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req PDFRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		if req.Profile != Profile80mm || req.Template != "receipt" {
			http.Error(w, "unexpected payload", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF"))
	}))
	defer srv.Close()

	client, err := NewSidecarClient(SidecarConfig{
		Enabled:   true,
		Endpoint:  srv.URL,
		Timeout:   2 * time.Second,
		AuthToken: "secret-token",
	})
	if err != nil {
		t.Fatalf("NewSidecarClient enabled: %v", err)
	}
	pdf, err := client.Convert(context.Background(), PDFRequest{
		HTML:     "<!doctype html><html><body>ok</body></html>",
		Profile:  Profile80mm,
		Template: "receipt",
	})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") {
		t.Fatalf("expected PDF bytes, got %q", string(pdf))
	}

	// Reject non-PDF response.
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("not a pdf"))
	}))
	defer badSrv.Close()
	badClient, err := NewSidecarClient(SidecarConfig{Enabled: true, Endpoint: badSrv.URL})
	if err != nil {
		t.Fatalf("NewSidecarClient badSrv: %v", err)
	}
	if _, err := badClient.Convert(context.Background(), PDFRequest{HTML: "<html></html>", Profile: ProfileA4}); !errors.Is(err, ErrSidecarInvalidResponse) {
		t.Fatalf("expected ErrSidecarInvalidResponse, got %v", err)
	}
}
