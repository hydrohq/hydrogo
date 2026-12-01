package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type AutoUpdateChannel string

const (
	AutoUpdateOff   AutoUpdateChannel = "off"
	AutoUpdatePatch AutoUpdateChannel = "patch"
	AutoUpdateMinor AutoUpdateChannel = "minor"

	defaultWindowStartHour = 3
	defaultWindowEndHour   = 5
	autoUpdateBackoff      = 6 * time.Hour

	policyFileName        = "auto_update_policy.json"
	pendingMarkerFileName = "pending_update.json"
)

// AutoUpdatePolicy controls optional unattended binary updates for standalone instances.
type AutoUpdatePolicy struct {
	Channel            AutoUpdateChannel `json:"channel"`
	WindowStartHour    int               `json:"window_start_hour"`
	WindowEndHour      int               `json:"window_end_hour"`
	EnvLocked          bool              `json:"env_locked"`
	LastAttemptAt      string            `json:"last_attempt_at,omitempty"`
	LastAttemptVersion string            `json:"last_attempt_version,omitempty"`
	LastOutcome        string            `json:"last_outcome,omitempty"`
	LastError          string            `json:"last_error,omitempty"`
	LastAppliedVersion string            `json:"last_applied_version,omitempty"`
}

// PendingUpdateMarker records an in-flight update awaiting post-restart readiness verification.
type PendingUpdateMarker struct {
	FromVersion    string `json:"from_version"`
	ToVersion      string `json:"to_version"`
	ExecutablePath string `json:"executable_path"`
	BackupPath     string `json:"backup_path"`
	AppliedAt      string `json:"applied_at"`
}

// SemverChangeType classifies an upgrade from current to target as "none", "patch", "minor", or "major".
func SemverChangeType(current, target string) string {
	trimmedCur := strings.TrimSpace(current)
	if trimmedCur == "" || strings.EqualFold(trimmedCur, "dev") {
		if CompareSemver(current, target) >= 0 {
			return "none"
		}
		return "major"
	}
	if CompareSemver(current, target) >= 0 {
		return "none"
	}
	pa := parseSemver(current)
	pb := parseSemver(target)
	if pa[0] != pb[0] {
		return "major"
	}
	if pa[1] != pb[1] {
		return "minor"
	}
	return "patch"
}

// NormalizeAutoUpdateChannel parses a channel string, returning empty if invalid.
func NormalizeAutoUpdateChannel(raw string) (AutoUpdateChannel, bool) {
	switch AutoUpdateChannel(strings.ToLower(strings.TrimSpace(raw))) {
	case AutoUpdateOff:
		return AutoUpdateOff, true
	case AutoUpdatePatch:
		return AutoUpdatePatch, true
	case AutoUpdateMinor:
		return AutoUpdateMinor, true
	default:
		return "", false
	}
}

func defaultAutoUpdatePolicy() AutoUpdatePolicy {
	return AutoUpdatePolicy{
		Channel:         AutoUpdateOff,
		WindowStartHour: defaultWindowStartHour,
		WindowEndHour:   defaultWindowEndHour,
	}
}

func sanitizePolicy(p AutoUpdatePolicy) AutoUpdatePolicy {
	ch, ok := NormalizeAutoUpdateChannel(string(p.Channel))
	if !ok {
		ch = AutoUpdateOff
	}
	p.Channel = ch
	if p.WindowStartHour < 0 || p.WindowStartHour > 23 {
		p.WindowStartHour = defaultWindowStartHour
	}
	if p.WindowEndHour < 0 || p.WindowEndHour > 23 {
		p.WindowEndHour = defaultWindowEndHour
	}
	return p
}

// LoadPolicy reads <dataDir>/auto_update_policy.json and applies HYDRO_AUTO_UPDATE env override if set.
func LoadPolicy(dataDir string) AutoUpdatePolicy {
	p := defaultAutoUpdatePolicy()
	if strings.TrimSpace(dataDir) != "" {
		path := filepath.Join(filepath.Clean(dataDir), policyFileName)
		if raw, err := os.ReadFile(path); err == nil { // #nosec G304 -- operator dataDir path
			var disk AutoUpdatePolicy
			if json.Unmarshal(raw, &disk) == nil {
				p = sanitizePolicy(disk)
				p.EnvLocked = false
			}
		}
	}
	if envRaw := strings.TrimSpace(os.Getenv("HYDRO_AUTO_UPDATE")); envRaw != "" {
		if ch, ok := NormalizeAutoUpdateChannel(envRaw); ok {
			p.Channel = ch
		} else {
			p.Channel = AutoUpdateOff
		}
		p.EnvLocked = true
	}
	return p
}

// SavePolicy atomically persists <dataDir>/auto_update_policy.json.
func SavePolicy(dataDir string, p AutoUpdatePolicy) error {
	if strings.TrimSpace(dataDir) == "" {
		return errors.New("data directory not configured")
	}
	p = sanitizePolicy(p)
	p.EnvLocked = false
	path := filepath.Join(filepath.Clean(dataDir), policyFileName)
	return atomicWriteJSON(path, p)
}

// InMaintenanceWindow reports whether now falls inside [startHour, endHour), supporting wrap-around.
func InMaintenanceWindow(now time.Time, startHour, endHour int) bool {
	if startHour < 0 || startHour > 23 || endHour < 0 || endHour > 23 {
		return false
	}
	h := now.Hour()
	if startHour == endHour {
		return true
	}
	if startHour < endHour {
		return h >= startHour && h < endHour
	}
	return h >= startHour || h < endHour
}

// EvaluateAutoUpdate decides whether an unattended update should run now.
func EvaluateAutoUpdate(policy AutoUpdatePolicy, status UpdateStatus, now time.Time) (bool, string) {
	policy = sanitizePolicy(policy)
	if policy.Channel == AutoUpdateOff {
		return false, "auto-update channel is off"
	}
	if !status.UpdateAvailable {
		return false, "already up to date"
	}
	if !status.CanSelfUpdate {
		if status.Reason != "" {
			return false, status.Reason
		}
		return false, "self-update is not eligible"
	}
	if !status.AutoUpdateAllowed {
		return false, "release disallows unattended auto-update"
	}
	switch policy.Channel {
	case AutoUpdatePatch:
		if status.ChangeType != "patch" {
			return false, fmt.Sprintf("patch channel skips %s release (%s)", status.ChangeType, status.LatestVersion)
		}
	case AutoUpdateMinor:
		if status.ChangeType != "patch" && status.ChangeType != "minor" {
			return false, fmt.Sprintf("minor channel skips %s release (%s)", status.ChangeType, status.LatestVersion)
		}
	default:
		return false, "auto-update channel is off"
	}
	if !InMaintenanceWindow(now, policy.WindowStartHour, policy.WindowEndHour) {
		return false, fmt.Sprintf("outside maintenance window (%02d:00-%02d:00)", policy.WindowStartHour, policy.WindowEndHour)
	}
	if (policy.LastOutcome == "failed" || policy.LastOutcome == "rolled_back") && policy.LastAttemptAt != "" {
		if policy.LastAttemptVersion == "" || policy.LastAttemptVersion == status.LatestVersion {
			if lastAt, err := time.Parse(time.RFC3339, policy.LastAttemptAt); err == nil {
				if now.Sub(lastAt) < autoUpdateBackoff {
					return false, "in 6-hour failure backoff for " + status.LatestVersion
				}
			}
		}
	}
	return true, ""
}

// WritePendingMarker stores <dataDir>/pending_update.json for startup health verification.
func WritePendingMarker(dataDir string, m PendingUpdateMarker) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	path := filepath.Join(filepath.Clean(dataDir), pendingMarkerFileName)
	return atomicWriteJSON(path, m)
}

// ReadPendingMarker loads <dataDir>/pending_update.json if present.
func ReadPendingMarker(dataDir string) (*PendingUpdateMarker, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, nil
	}
	path := filepath.Join(filepath.Clean(dataDir), pendingMarkerFileName)
	raw, err := os.ReadFile(path) // #nosec G304 -- operator dataDir path
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var m PendingUpdateMarker
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// ClearPendingMarker removes <dataDir>/pending_update.json if it exists.
func ClearPendingMarker(dataDir string) error {
	if strings.TrimSpace(dataDir) == "" {
		return nil
	}
	path := filepath.Join(filepath.Clean(dataDir), pendingMarkerFileName)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func atomicWriteJSON(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".hydro-json-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
