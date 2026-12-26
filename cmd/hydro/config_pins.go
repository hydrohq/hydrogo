package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/config"
	"github.com/hydrohq/hydrogo/internal/database"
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
	if db == nil || store.Dialect != database.Postgres {
		return store.GetSetting(ctx, db, key)
	}
	var (
		setting site.Setting
		found   bool
	)
	err := database.NewTenantTransactor(db, store.Dialect, store.RequireTenantScope).WithinQuery(ctx, func(qExec database.QueryExecutor) error {
		var getErr error
		setting, found, getErr = store.GetSetting(ctx, qExec, key)
		return getErr
	})
	return setting, found, err
}

// resolveMaintenanceSetting parses site.maintenance from a config pin. An
// invalid pin is an operator typo, not a deliberate "off": log it and use the
// database row so a broken value cannot silently take the site out of (or
// keep it in) maintenance mode.
func resolveMaintenanceSetting(ctx context.Context, pins map[string]config.SettingPin, store sitestore.Store, db *sql.DB, logger *slog.Logger) (site.MaintenanceSettings, bool, error) {
	if setting, pinned := pinnedSiteSetting(pins, site.MaintenanceSettingKey); pinned {
		var maintenance site.MaintenanceSettings
		if err := json.Unmarshal([]byte(setting.Value), &maintenance); err == nil && maintenance.Validate() {
			return maintenance, true, nil
		}
		if logger != nil {
			logger.WarnContext(ctx, "invalid pinned site.maintenance; using the database value", "source", string(pins[site.MaintenanceSettingKey].Source))
		}
	}
	var (
		setting site.Setting
		found   bool
		err     error
	)
	if db != nil && store.Dialect == database.Postgres {
		err = database.NewTenantTransactor(db, store.Dialect, store.RequireTenantScope).WithinQuery(ctx, func(qExec database.QueryExecutor) error {
			var getErr error
			setting, found, getErr = store.GetSetting(ctx, qExec, site.MaintenanceSettingKey)
			return getErr
		})
	} else {
		setting, found, err = store.GetSetting(ctx, db, site.MaintenanceSettingKey)
	}
	if err != nil || !found {
		return site.MaintenanceSettings{}, found, err
	}
	return site.MaintenanceFromSetting(setting), true, nil
}

// resolveSiteSettings is the list variant of resolveSiteSetting. Internal
// readers (SEO, feeds, studio, translation overrides) use it so a pinned value
// is never served from a stale database row. The result is not an API payload.
func resolveSiteSettings(ctx context.Context, pins map[string]config.SettingPin, store sitestore.Store, db *sql.DB) ([]site.Setting, error) {
	var (
		settings []site.Setting
		err      error
	)
	if db != nil && store.Dialect == database.Postgres {
		err = database.NewTenantTransactor(db, store.Dialect, store.RequireTenantScope).WithinQuery(ctx, func(qExec database.QueryExecutor) error {
			var listErr error
			settings, listErr = store.ListPublicSettings(ctx, qExec)
			return listErr
		})
	} else {
		settings, err = store.ListPublicSettings(ctx, db)
	}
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
		// Pin-only entries stay private, matching transport.settingsWithPins:
		// this list is for internal readers, never an API payload.
		settings = append(settings, site.Setting{Key: key, Value: pin.Value, UpdatedAt: time.Now().UTC()})
	}
	return settings, nil
}
