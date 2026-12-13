package main

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/modules/site"
	sitestore "github.com/hydrohq/hydrogo/modules/site/repository/sqlstore"
	sitetransport "github.com/hydrohq/hydrogo/modules/site/transport"
)

// pinnedSiteSettings converts the config.yaml/environment pin tiers into the
// shape the site settings API exposes as locked_by_config.
func pinnedSiteSettings(cfg config.Config) map[string]sitetransport.PinnedSetting {
	pins := cfg.SiteSettingPins()
	if len(pins) == 0 {
		return nil
	}
	result := make(map[string]sitetransport.PinnedSetting, len(pins))
	for key, pin := range pins {
		result[key] = sitetransport.PinnedSetting{Value: pin.Value, Source: string(pin.Source)}
	}
	return result
}

// configLockSources lists the setting keys fixed above the database and the
// tier that fixed them, for the admin schema metadata.
func configLockSources(cfg config.Config) map[string]string {
	pins := cfg.SiteSettingPins()
	if len(pins) == 0 {
		return nil
	}
	result := make(map[string]string, len(pins))
	for key, pin := range pins {
		result[key] = string(pin.Source)
	}
	return result
}

// pinnedSiteSetting returns one pin as a site setting. Pinned values are opaque
// to the database layer; the caller parses them exactly like a stored row.
func pinnedSiteSetting(pins map[string]config.SettingPin, key string) (site.Setting, bool) {
	key = strings.TrimSpace(key)
	pin, ok := pins[key]
	if !ok {
		return site.Setting{}, false
	}
	return site.Setting{Key: key, Value: pin.Value, UpdatedAt: time.Now().UTC()}, true
}

// resolveSiteSetting reads one setting the way the process must see it: a
// config.yaml or HYDRO_SITE_SETTINGS pin wins over the database row.
func resolveSiteSetting(ctx context.Context, pins map[string]config.SettingPin, store sitestore.Store, db *sql.DB, key string) (site.Setting, bool, error) {
	if setting, pinned := pinnedSiteSetting(pins, key); pinned {
		return setting, true, nil
	}
	return store.GetSetting(ctx, db, key)
}

// resolveSiteSettings is the list variant of resolveSiteSetting. Internal
// readers (SEO, feeds, studio, translation overrides) use it so a pinned value
// is never served from a stale database row. The result is not an API payload.
func resolveSiteSettings(ctx context.Context, pins map[string]config.SettingPin, store sitestore.Store, db *sql.DB) ([]site.Setting, error) {
	settings, err := store.ListPublicSettings(ctx, db)
	if err != nil {
		return nil, err
	}
	if len(pins) == 0 {
		return settings, nil
	}
	seen := make(map[string]struct{}, len(settings))
	for i := range settings {
		seen[settings[i].Key] = struct{}{}
		if pin, ok := pins[settings[i].Key]; ok {
			settings[i].Value = pin.Value
		}
	}
	for key, pin := range pins {
		if _, ok := seen[key]; ok {
			continue
		}
		// Structured public settings (business profile, social links) are only
		// parsed when Public is set; this list is internal readers, not an API.
		settings = append(settings, site.Setting{Key: key, Value: pin.Value, Public: true, UpdatedAt: time.Now().UTC()})
	}
	return settings, nil
}
