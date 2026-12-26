package transport

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"net/http"
	"strings"

	"github.com/hydrohq/hydrogo/modules/commerce"
)

func (h Handler) getGoogleShoppingFeed(w http.ResponseWriter, r *http.Request) {
	h.serveFeed(w, r, commerce.RenderMerchantFeed)
}

func (h Handler) getMetaCatalogFeed(w http.ResponseWriter, r *http.Request) {
	h.serveFeed(w, r, commerce.RenderMetaCatalogFeed)
}

func (h Handler) serveFeed(w http.ResponseWriter, r *http.Request, render func(commerce.MerchantFeed) ([]byte, error)) {
	if h.MerchantFeed == nil {
		http.NotFound(w, r)
		return
	}
	if rateLimited(w, r, h.FeedLimiter, "feed:"+h.clientIP(r)) {
		return
	}
	feed, err := h.MerchantFeed(r.Context())
	if err != nil {
		slog.ErrorContext(r.Context(), "commerce merchant feed failed", "path", r.URL.Path, "error", err)
		http.Error(w, "merchant feed unavailable", http.StatusInternalServerError)
		return
	}
	data, err := render(feed)
	if err != nil {
		slog.ErrorContext(r.Context(), "commerce merchant feed render failed", "path", r.URL.Path, "error", err)
		http.Error(w, "merchant feed unavailable", http.StatusInternalServerError)
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=300, stale-while-revalidate=300")
	if ifNoneMatchMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = w.Write(data) // #nosec G705 -- XML generated and escaped via encoding/xml, sent as application/xml
}

func ifNoneMatchMatches(header, etag string) bool {
	header = strings.TrimSpace(header)
	if header == "" {
		return false
	}
	for _, candidate := range strings.Split(header, ",") {
		tag := strings.TrimSpace(candidate)
		if tag == "*" {
			return true
		}
		tag = strings.TrimPrefix(tag, "W/")
		if tag == etag {
			return true
		}
	}
	return false
}
