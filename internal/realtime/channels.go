package realtime

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

// ChannelPrincipal identifies the caller requesting realtime channel subscriptions.
type ChannelPrincipal struct {
	Authenticated bool
	IsAdmin       bool
	IsStaff       bool
	IsMember      bool
	UserID        string
	MemberID      string
	Role          string
}

// ValidTopic reports whether topic matches HydroGo's strict channel syntax.
func ValidTopic(topic string) bool {
	return validTopic(topic)
}

// AuthorizeTopic decides whether p may subscribe to topic.
// Supported namespaces:
//   - public:<name>       -> open to everyone
//   - member:<memberID>   -> owning authenticated member or admin
//   - staff:<name>        -> authenticated staff/admin user
//   - content:<collection>-> admin or caller authorized by allowContent callback
//
// All unknown topic prefixes fail closed (admin only).
func AuthorizeTopic(p ChannelPrincipal, topic string, allowContent func(collectionID string) bool) bool {
	if !validTopic(topic) {
		return false
	}
	if p.IsAdmin {
		return true
	}
	prefix, suffix, ok := strings.Cut(topic, ":")
	if !ok || suffix == "" {
		return false
	}
	switch prefix {
	case "public":
		return true
	case "member":
		return p.Authenticated && p.IsMember && p.MemberID != "" && strings.EqualFold(suffix, p.MemberID)
	case "staff":
		return p.Authenticated && p.IsStaff
	case "content":
		return allowContent != nil && allowContent(suffix)
	default:
		return false
	}
}

// ParseChannelsParam validates and deduplicates a comma-separated channel list.
func ParseChannelsParam(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("channels parameter is required")
	}
	parts := strings.Split(raw, ",")
	channels := make([]string, 0, len(parts))
	for _, part := range parts {
		ch := strings.TrimSpace(part)
		if ch == "" {
			continue
		}
		if !validTopic(ch) {
			return nil, fmt.Errorf("invalid channel %q", ch)
		}
		if !slices.Contains(channels, ch) {
			channels = append(channels, ch)
		}
		if len(channels) > maxTopics {
			return nil, fmt.Errorf("at most %d channels are allowed per connection", maxTopics)
		}
	}
	if len(channels) == 0 {
		return nil, errors.New("at least one channel is required")
	}
	return channels, nil
}

// ServeAuthorizedSSE streams Server-Sent Events for pre-authorized topics and tenantID.
func ServeAuthorizedSSE(w http.ResponseWriter, r *http.Request, hub *Hub, tenantID string, topics []string) {
	ServeAuthorizedSSEFiltered(w, r, hub, tenantID, topics, nil)
}

// ServeAuthorizedSSEFiltered streams Server-Sent Events for pre-authorized topics
// and tenantID, invoking allowEvent (when non-nil) before delivering each event
// for both replay and live streams.
func ServeAuthorizedSSEFiltered(w http.ResponseWriter, r *http.Request, hub *Hub, tenantID string, topics []string, allowEvent func(Event) bool) {
	if hub == nil {
		http.Error(w, "realtime unavailable", http.StatusServiceUnavailable)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unavailable", http.StatusInternalServerError)
		return
	}
	sub, err := hub.SubscribeStream(tenantID, topics)
	if err != nil {
		http.Error(w, "subscription unavailable", http.StatusServiceUnavailable)
		return
	}
	defer sub.Close()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store")
	w.Header().Set("X-Accel-Buffering", "no")

	controller := http.NewResponseController(w)
	writeChunk := func(data []byte) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(30 * time.Second))
		if _, err := w.Write(data); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !writeChunk([]byte(": connected\n\n")) {
		return
	}

	lastEventID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if lastEventID == "" {
		lastEventID = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}
	if lastEventID != "" {
		for _, event := range hub.EventsSince(tenantID, topics, lastEventID) {
			if allowEvent != nil && !allowEvent(event) {
				continue
			}
			payload, err := json.Marshal(event)
			if err != nil {
				continue
			}
			frame := fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", event.ID, event.Topic, payload)
			if !writeChunk([]byte(frame)) {
				return
			}
		}
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case event, ok := <-sub.C:
			if !ok {
				return
			}
			if allowEvent != nil && !allowEvent(event) {
				continue
			}
			payload, err := json.Marshal(event)
			if err != nil {
				continue
			}
			frame := fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", event.ID, event.Topic, payload)
			if !writeChunk([]byte(frame)) {
				return
			}
		case <-ticker.C:
			if !writeChunk([]byte(": heartbeat\n\n")) {
				return
			}
		}
	}
}
