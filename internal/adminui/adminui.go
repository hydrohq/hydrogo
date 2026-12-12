package adminui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	stdhtml "html"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/hydrohq/hydrogo/internal/router"
)

//go:embed all:dist
var distFS embed.FS

// HeadMeta carries per-request branding and locale metadata injected into the
// embedded Admin SPA's HTML document so hard reloads (F5) render the tenant's
// own title, favicon, language and branding on the very first byte without
// flashing default HydroGo chrome while JavaScript boots.
type HeadMeta struct {
	Title         string
	BrandName     string
	LogoURL       string
	Color         string
	FaviconURL    string
	DefaultLocale string
	ThemePreset   string
	ForceLight    bool
	CustomCSSURL  string
}

// Routes returns router routes for serving the embedded Svelte Admin SPA with default metadata.
func Routes() []router.Route {
	return RoutesWithMeta(nil)
}

// RoutesWithMeta returns router routes for serving the embedded Svelte Admin SPA,
// optionally personalising index.html per request via resolve.
func RoutesWithMeta(resolve func(*http.Request) HeadMeta) []router.Route {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		panic(err)
	}

	indexHTML, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		indexHTML = []byte("Admin SPA unavailable")
	}

	defaultETag := computeETag(indexHTML)
	fileServer := http.FileServer(http.FS(sub))

	serveIndex := func(w http.ResponseWriter, r *http.Request) {
		payload := indexHTML
		etag := defaultETag
		if resolve != nil {
			meta := resolve(r)
			if meta != (HeadMeta{}) {
				payload = RenderIndexHTML(indexHTML, meta)
				etag = computeETag(payload)
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", etag)
		if match := r.Header.Get("If-None-Match"); match == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload) // #nosec G705 -- embedded index.html with html.EscapeString-escaped metadata values
	}

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never allow search engines to index or archive the admin panel.
		w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")

		reqPath := strings.TrimPrefix(r.URL.Path, "/admin")
		reqPath = strings.TrimPrefix(reqPath, "/")

		if reqPath == "" {
			serveIndex(w, r)
			return
		}

		cleanPath := path.Clean(reqPath)
		f, err := sub.Open(cleanPath)
		if err == nil {
			stat, statErr := f.Stat()
			_ = f.Close()
			if statErr == nil && !stat.IsDir() {
				if strings.HasPrefix(cleanPath, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.StripPrefix("/admin/", fileServer).ServeHTTP(w, r)
				return
			}
		}

		// SPA fallback: return index.html for client-side navigation.
		serveIndex(w, r)
	})

	return []router.Route{
		{Pattern: "GET /admin", Access: router.Public, Handler: handler},
		{Pattern: "GET /admin/{path...}", Access: router.Public, Handler: handler},
	}
}

// RenderIndexHTML rewrites the embedded Admin SPA's <title>, favicon <link>,
// document lang attribute and initial branding <meta> tags so the browser never
// flashes HydroGo defaults before the SPA bundle finishes loading.
func RenderIndexHTML(base []byte, meta HeadMeta) []byte {
	if len(base) == 0 || meta == (HeadMeta{}) {
		return base
	}
	doc := string(base)

	if loc := sanitizeSimpleToken(meta.DefaultLocale); loc != "" {
		doc = strings.Replace(doc, `lang="en"`, `lang="`+stdhtml.EscapeString(loc)+`"`, 1)
	}

	var rootAttrs strings.Builder
	if preset := sanitizeSimpleToken(meta.ThemePreset); preset != "" && preset != "default" {
		rootAttrs.WriteString(`data-admin-theme="`)
		rootAttrs.WriteString(stdhtml.EscapeString(preset))
		rootAttrs.WriteString(`" `)
	}
	if meta.ForceLight {
		rootAttrs.WriteString(`data-admin-force-light="true" `)
	}
	if rootAttrs.Len() > 0 {
		doc = strings.Replace(doc, `lang="`, rootAttrs.String()+`lang="`, 1)
	}

	if title := strings.TrimSpace(meta.Title); title != "" {
		doc = strings.Replace(doc, "<title>HydroGo Admin</title>", "<title>"+stdhtml.EscapeString(title)+"</title>", 1)
	}

	if fav := strings.TrimSpace(meta.FaviconURL); fav != "" {
		favTag := buildFaviconLinkTag(fav)
		doc = strings.Replace(doc, `<link rel="icon" type="image/svg+xml" href="/admin/favicon.svg" />`, favTag, 1)
		doc = strings.Replace(doc, `<link rel="icon" type="image/svg+xml" href="%BASE_URL%favicon.svg" />`, favTag, 1)
	}

	var extra bytes.Buffer
	writeMeta := func(name, val string) {
		val = strings.TrimSpace(val)
		if val == "" {
			return
		}
		extra.WriteString(`    <meta name="`)
		extra.WriteString(name)
		extra.WriteString(`" content="`)
		extra.WriteString(stdhtml.EscapeString(val))
		extra.WriteString("\" />\n")
	}
	writeMeta("hydro-brand-name", meta.BrandName)
	writeMeta("hydro-brand-logo", meta.LogoURL)
	writeMeta("hydro-brand-color", meta.Color)
	writeMeta("hydro-brand-favicon", meta.FaviconURL)
	writeMeta("hydro-default-locale", meta.DefaultLocale)
	if preset := sanitizeSimpleToken(meta.ThemePreset); preset != "" && preset != "default" {
		writeMeta("hydro-theme-preset", preset)
	}
	if meta.ForceLight {
		writeMeta("hydro-theme-force-light", "true")
	}
	if cssURL := strings.TrimSpace(meta.CustomCSSURL); strings.HasPrefix(cssURL, "/admin/") && !strings.ContainsAny(cssURL, "\r\n\"<>") {
		extra.WriteString(`    <link rel="stylesheet" data-hydro-custom-css="true" href="`)
		extra.WriteString(stdhtml.EscapeString(cssURL))
		extra.WriteString("\" />\n")
	}

	if extra.Len() > 0 {
		if idx := strings.Index(doc, "</"+"head>"); idx >= 0 {
			doc = doc[:idx] + extra.String() + doc[idx:]
		}
	}
	return []byte(doc)
}

func buildFaviconLinkTag(href string) string {
	clean := strings.ToLower(strings.Split(strings.Split(href, "?")[0], "#")[0])
	mime := ""
	switch {
	case strings.HasSuffix(clean, ".svg"):
		mime = "image/svg+xml"
	case strings.HasSuffix(clean, ".png"):
		mime = "image/png"
	case strings.HasSuffix(clean, ".ico"):
		mime = "image/x-icon"
	case strings.HasSuffix(clean, ".webp"):
		mime = "image/webp"
	}
	if mime != "" {
		return `<link rel="icon" type="` + mime + `" href="` + stdhtml.EscapeString(href) + `" />`
	}
	return `<link rel="icon" href="` + stdhtml.EscapeString(href) + `" />`
}

func sanitizeSimpleToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 16 {
		return ""
	}
	for _, r := range raw {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-') {
			return ""
		}
	}
	return raw
}

func computeETag(payload []byte) string {
	sum := sha256.Sum256(payload)
	return `"` + hex.EncodeToString(sum[:8]) + `"`
}

// StorefrontHTML returns the raw template HTML of dist/storefront.html generated by Vite.
func StorefrontHTML() ([]byte, error) {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return nil, err
	}
	return fs.ReadFile(sub, "storefront.html")
}

// StorefrontAssetTags extracts the <script> and <link> tags from dist/storefront.html.
func StorefrontAssetTags() string {
	raw, err := StorefrontHTML()
	if err != nil {
		return ""
	}
	var out strings.Builder
	lines := strings.Split(string(raw), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<script") || strings.HasPrefix(trimmed, "<link") {
			out.WriteString("  ")
			out.WriteString(trimmed)
			out.WriteString("\n")
		}
	}
	return out.String()
}
