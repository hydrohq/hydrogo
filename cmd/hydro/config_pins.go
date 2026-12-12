package main

import (
	"github.com/hydrohq/hydrogo/internal/config"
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
