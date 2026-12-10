package transport

import (
	"log/slog"
	"net/http"

	"github.com/hydrohq/hydrogo/modules/commerce"
)

func (h Handler) getGoogleShoppingFeed(w http.ResponseWriter, r *http.Request) {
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
	data, err := commerce.RenderMerchantFeed(feed)
	if err != nil {
		slog.ErrorContext(r.Context(), "commerce merchant feed render failed", "path", r.URL.Path, "error", err)
		http.Error(w, "merchant feed unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300, stale-while-revalidate=300")
	_, _ = w.Write(data) // #nosec G705 -- XML generated and escaped via encoding/xml, sent as application/xml
}
