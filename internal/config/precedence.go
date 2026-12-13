package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Setting precedence
//
// An admin-managed site setting (site_settings in the database) follows one
// deterministic order, lowest to highest:
//
//  1. App Pack defaults   - the value a blueprint or code default ships with
//  2. DB site_settings    - what an administrator saved in the Admin UI
//  3. config.yaml         - site_settings: in the operator's config file
//  4. Environment         - HYDRO_SITE_SETTINGS (a JSON object)
//
// A higher tier always wins, so a deploy never silently overwrites a value the
// operator pinned. Values fixed by tier 3 or 4 are reported to the Admin UI as
// locked_by_config and cannot be changed through the settings API: the API
// answers 409 Conflict instead of writing a value the process would ignore.
const (
	SettingSourceAppPack SettingSource = "app_pack_default"
	SettingSourceDB      SettingSource = "db"
	SettingSourceFile    SettingSource = "config.yaml"
	SettingSourceEnv     SettingSource = "env"
)

// SettingSource names the tier that supplied a setting value.
type SettingSource string

// SettingPin is one setting fixed above the database, with the tier that
// fixed it so the Admin UI can explain why the field is read-only.
type SettingPin struct {
	Value  string        `json:"value"`
	Source SettingSource `json:"source"`
}

// SiteSettingPins merges the config.yaml and environment tiers. Both are
// above the database; the environment wins over the file, deterministically.
func (c Config) SiteSettingPins() map[string]SettingPin {
	pins := make(map[string]SettingPin, len(c.SiteSettings)+len(c.SiteSettingsEnv))
	for key, value := range c.SiteSettings {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		pins[key] = SettingPin{Value: value, Source: SettingSourceFile}
	}
	for key, value := range c.SiteSettingsEnv {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		pins[key] = SettingPin{Value: value, Source: SettingSourceEnv}
	}
	return pins
}

// ResolveSiteSetting returns the effective value of a setting and the tier it
// came from. A pin (config.yaml or env) beats the database value.
func (c Config) ResolveSiteSetting(key, databaseValue string) (string, SettingSource) {
	if pin, ok := c.SiteSettingPins()[strings.TrimSpace(key)]; ok {
		return pin.Value, pin.Source
	}
	if strings.TrimSpace(databaseValue) == "" {
		return databaseValue, SettingSourceAppPack
	}
	return databaseValue, SettingSourceDB
}

// validateSiteSettings checks the shape of both pin tiers. Keys are the
// existing site setting names (dotted identifiers); values are bounded text.
func validateSiteSettings(file, env map[string]string) error {
	for source, values := range map[string]map[string]string{"site_settings": file, "HYDRO_SITE_SETTINGS": env} {
		for key, value := range values {
			trimmed := strings.TrimSpace(key)
			if !validSettingKey(trimmed) || len(trimmed) > 128 || len(value) > 4096 || strings.ContainsAny(value, "\x00") {
				return fmt.Errorf("invalid %s entry %q", source, key)
			}
		}
	}
	return nil
}

func validSettingKey(key string) bool {
	if key == "" || !(key[0] >= 'a' && key[0] <= 'z') {
		return false
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

var errSiteSettingsNotObject = errors.New("HYDRO_SITE_SETTINGS must be a JSON object of string values")

// decodeSiteSettingPins parses HYDRO_SITE_SETTINGS. Operators naturally write
// JSON numbers and booleans for numeric or flag-like settings, so scalars are
// accepted and rendered as their text form; nested values are rejected.
func decodeSiteSettingPins(raw string) (map[string]string, error) {
	var decoded map[string]any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return nil, errSiteSettingsNotObject
	}
	pins := make(map[string]string, len(decoded))
	for key, value := range decoded {
		switch v := value.(type) {
		case nil:
			pins[key] = ""
		case string:
			pins[key] = v
		case bool:
			pins[key] = strconv.FormatBool(v)
		case float64:
			pins[key] = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return nil, fmt.Errorf("%w: %q must be a string, number or boolean", errSiteSettingsNotObject, key)
		}
	}
	return pins, nil
}
