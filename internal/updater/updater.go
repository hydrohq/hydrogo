// Package updater implements signed, runtime-aware self-update checks,
// atomic binary replacement, and rollback for HydroGo.
package updater

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/pathguard"
)

const (
	DefaultManifestURL    = "https://github.com/hydrohq/hydrogo/releases/latest/download/hydro-update.json"
	DefaultReleasesAPIURL = "https://api.github.com/repos/hydrohq/hydrogo/releases?per_page=15"
	maxManifestBytes      = 1 << 20   // 1 MiB
	maxBinaryBytes        = 256 << 20 // 256 MiB
)

var (
	ErrInvalidManifest       = errors.New("invalid update manifest")
	ErrInvalidSignature      = errors.New("update manifest signature verification failed")
	ErrChecksumMismatch      = errors.New("downloaded binary sha256 mismatch")
	ErrSelfUpdateUnsupported = errors.New("in-place self-update is not supported in this runtime")
	ErrEditionMismatch       = errors.New("update manifest edition does not match running binary")
	ErrSDKIncompatible       = errors.New("update manifest sdk version range is incompatible")
	ErrUpgradePathBlocked    = errors.New("installed version is too old for direct upgrade")
	ErrNoRollbackAvailable   = errors.New("no previous binary (.prev) found for rollback")
	ErrCustomBuildLocked     = errors.New("self-update is locked for custom-built binaries; rebuild with hydro build")
	ErrGoVersionTooOld       = errors.New("installed Go toolchain is older than min_go_version")
	ErrPrereleaseBlocked     = errors.New("prerelease build is excluded by active release track")
)

type RuntimeMode string

const (
	RuntimeStandalone RuntimeMode = "standalone"
	RuntimeCGI        RuntimeMode = "cgi"
	RuntimeDocker     RuntimeMode = "docker"
)

// DetectCurrentRuntime inspects the live process environment to classify the host runtime.
func DetectCurrentRuntime(isCGI bool) RuntimeMode {
	return DetectRuntime(isCGI, os.Getenv, func(p string) bool {
		_, err := os.Stat(p)
		return err == nil
	})
}

// DetectRuntime classifies standalone/VPS, CGI/FastCGI, or Docker container runtimes.
func DetectRuntime(isCGI bool, envLookup func(string) string, fileExists func(string) bool) RuntimeMode {
	if isCGI {
		return RuntimeCGI
	}
	if envLookup != nil {
		if envLookup("GATEWAY_INTERFACE") != "" || envLookup("FCGI_ROLE") != "" {
			return RuntimeCGI
		}
		if envLookup("HYDRO_CONTAINER") == "1" {
			return RuntimeDocker
		}
	}
	if fileExists != nil && fileExists("/.dockerenv") {
		return RuntimeDocker
	}
	return RuntimeStandalone
}

type Asset struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

type UpdateManifest struct {
	FormatVersion     int              `json:"format_version"`
	Version           string           `json:"version"`
	Track             ReleaseTrack     `json:"track,omitempty"`
	Edition           string           `json:"edition"`
	MinSDKVersion     string           `json:"min_sdk_version,omitempty"`
	MaxSDKVersion     string           `json:"max_sdk_version,omitempty"`
	MinUpgradeFrom    string           `json:"min_upgrade_from,omitempty"`
	MinGoVersion      string           `json:"min_go_version,omitempty"`
	UpgradeSteps      []string         `json:"upgrade_steps,omitempty"`
	BreakingChanges   []string         `json:"breaking_changes,omitempty"`
	RequiresBackup    bool             `json:"requires_backup,omitempty"`
	AutoUpdate        *bool            `json:"auto_update,omitempty"`
	RequiresMigration bool             `json:"requires_migration,omitempty"`
	PublishedAt       string           `json:"published_at,omitempty"`
	Notes             string           `json:"notes,omitempty"`
	Assets            map[string]Asset `json:"assets"`
}

type SignedUpdateManifest struct {
	Manifest  json.RawMessage `json:"manifest"`
	PublicKey string          `json:"public_key"`
	Signature string          `json:"signature"`
}

type CheckOptions struct {
	CurrentVersion   string
	Edition          string
	SDKVersion       string
	GoVersion        string
	Track            ReleaseTrack
	CustomBuild      bool
	BuiltPlugins     []string
	BuiltGoVersion   string
	Runtime          RuntimeMode
	ManifestURL      string
	ReleasesAPIURL   string
	TrustedPublicKey ed25519.PublicKey
	AuthToken        string
	SiteHost         string
}

type UpdateStatus struct {
	CurrentVersion    string       `json:"current_version"`
	LatestVersion     string       `json:"latest_version"`
	UpdateAvailable   bool         `json:"update_available"`
	ReleaseTrack      ReleaseTrack `json:"release_track"`
	ManifestTrack     ReleaseTrack `json:"manifest_track,omitempty"`
	Edition           string       `json:"edition"`
	CustomBuild       bool         `json:"custom_build,omitempty"`
	BuiltPlugins      []string     `json:"built_plugins,omitempty"`
	BuiltGoVersion    string       `json:"built_go_version,omitempty"`
	RebuildCommand    string       `json:"rebuild_command,omitempty"`
	RuntimeMode       RuntimeMode  `json:"runtime_mode"`
	CanSelfUpdate     bool         `json:"can_self_update"`
	AutoUpdateAllowed bool         `json:"auto_update_allowed"`
	ChangeType        string       `json:"change_type,omitempty"`
	MinUpgradeFrom    string       `json:"min_upgrade_from,omitempty"`
	MinGoVersion      string       `json:"min_go_version,omitempty"`
	UpgradeSteps      []string     `json:"upgrade_steps,omitempty"`
	BreakingChanges   []string     `json:"breaking_changes,omitempty"`
	RequiresBackup    bool         `json:"requires_backup,omitempty"`
	RequiresMigration bool         `json:"requires_migration,omitempty"`
	Reason            string       `json:"reason,omitempty"`
	Notes             string       `json:"notes,omitempty"`
	DownloadURL       string       `json:"download_url,omitempty"`
	SHA256            string       `json:"sha256,omitempty"`
	SizeBytes         int64        `json:"size_bytes,omitempty"`
	CheckedAt         string       `json:"checked_at"`
}

type ApplyOptions struct {
	CheckOptions
	ExecutablePath string
}

type ApplyResult struct {
	Version    string      `json:"version"`
	BackupPath string      `json:"backup_path"`
	Runtime    RuntimeMode `json:"runtime"`
}

// VerifySignedUpdateManifest verifies the Ed25519 signature against trustedKey
// and strictly decodes the UpdateManifest payload.
func VerifySignedUpdateManifest(signed SignedUpdateManifest, trustedKey ed25519.PublicKey) (UpdateManifest, error) {
	if len(trustedKey) != ed25519.PublicKeySize {
		return UpdateManifest{}, ErrInvalidSignature
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signed.PublicKey))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize || !bytes.Equal(pubBytes, trustedKey) {
		return UpdateManifest{}, ErrInvalidSignature
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signed.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return UpdateManifest{}, ErrInvalidSignature
	}
	if !ed25519.Verify(trustedKey, signed.Manifest, sigBytes) {
		return UpdateManifest{}, ErrInvalidSignature
	}

	var manifest UpdateManifest
	dec := json.NewDecoder(bytes.NewReader(signed.Manifest))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&manifest); err != nil {
		return UpdateManifest{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if manifest.FormatVersion != 1 || strings.TrimSpace(manifest.Version) == "" || strings.TrimSpace(manifest.Edition) == "" {
		return UpdateManifest{}, ErrInvalidManifest
	}
	return manifest, nil
}

// Check fetches and verifies the signed update manifest and evaluates runtime eligibility.
func Check(ctx context.Context, client *http.Client, opts CheckOptions) (UpdateStatus, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	manifestURL := strings.TrimSpace(opts.ManifestURL)
	if manifestURL == "" {
		manifestURL = DefaultManifestURL
	}
	track, ok := NormalizeReleaseTrack(string(opts.Track))
	if !ok {
		track = ReleaseTrackStable
	}
	if track != ReleaseTrackStable && manifestURL == DefaultManifestURL {
		if resolvedURL := resolveTrackManifestURL(ctx, client, opts, track); resolvedURL != "" {
			manifestURL = resolvedURL
		}
	}
	edition := strings.TrimSpace(opts.Edition)
	if edition == "" {
		edition = "core"
	}
	isCustom := opts.CustomBuild || strings.EqualFold(edition, "custom") || len(opts.BuiltPlugins) > 0
	goVer := strings.TrimSpace(opts.GoVersion)
	if goVer == "" {
		goVer = runtime.Version()
	}
	rt := opts.Runtime
	if rt == "" {
		rt = DetectCurrentRuntime(false)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, manifestURL, nil)
	if err != nil {
		return UpdateStatus{}, err
	}
	req.Header.Set("Accept", "application/json")
	if tok := strings.TrimSpace(opts.AuthToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if host := normalizeSiteHost(opts.SiteHost); host != "" {
		req.Header.Set("X-Hydro-Site", host)
	}
	resp, err := client.Do(req) // #nosec G107 -- operator-configured manifest URL
	if err != nil {
		return UpdateStatus{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return UpdateStatus{}, fmt.Errorf("update manifest HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil {
		return UpdateStatus{}, err
	}
	if len(body) > maxManifestBytes {
		return UpdateStatus{}, ErrInvalidManifest
	}

	var signed SignedUpdateManifest
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&signed); err != nil {
		return UpdateStatus{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	manifest, err := VerifySignedUpdateManifest(signed, opts.TrustedPublicKey)
	if err != nil {
		return UpdateStatus{}, err
	}

	platformKey := runtime.GOOS + "/" + runtime.GOARCH
	asset, hasAsset := manifest.Assets[platformKey]
	manifestTrack, ok := NormalizeReleaseTrack(string(manifest.Track))
	if !ok {
		manifestTrack = SemverReleaseTrack(manifest.Version)
	}
	trackAllowed := TrackAllows(track, manifestTrack)
	updateAvail := trackAllowed && CompareSemver(opts.CurrentVersion, manifest.Version) < 0
	changeType := SemverChangeType(opts.CurrentVersion, manifest.Version)

	status := UpdateStatus{
		CurrentVersion:    opts.CurrentVersion,
		LatestVersion:     manifest.Version,
		UpdateAvailable:   updateAvail,
		ReleaseTrack:      track,
		ManifestTrack:     manifestTrack,
		Edition:           edition,
		CustomBuild:       isCustom,
		BuiltPlugins:      append([]string(nil), opts.BuiltPlugins...),
		BuiltGoVersion:    strings.TrimSpace(opts.BuiltGoVersion),
		RuntimeMode:       rt,
		CanSelfUpdate:     true,
		ChangeType:        changeType,
		MinUpgradeFrom:    strings.TrimSpace(manifest.MinUpgradeFrom),
		MinGoVersion:      strings.TrimSpace(manifest.MinGoVersion),
		UpgradeSteps:      append([]string(nil), manifest.UpgradeSteps...),
		BreakingChanges:   append([]string(nil), manifest.BreakingChanges...),
		RequiresBackup:    manifest.RequiresBackup,
		RequiresMigration: manifest.RequiresMigration,
		Notes:             manifest.Notes,
		DownloadURL:       asset.URL,
		SHA256:            asset.SHA256,
		SizeBytes:         asset.Size,
		CheckedAt:         time.Now().UTC().Format(time.RFC3339),
	}
	if isCustom {
		status.RebuildCommand = BuildCustomRebuildCommand(manifest.Version, opts.BuiltPlugins)
	}

	switch {
	case !trackAllowed:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Release %s (%s track) is excluded by active release track (%s).", manifest.Version, manifestTrack, track)
	case rt == RuntimeDocker:
		status.CanSelfUpdate = false
		status.Reason = "In-place updates are disabled inside containers; pull the new container image instead."
	case isCustom:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Custom binary (custom_build=true) with compiled Go plugins; stock binary overwrite is locked. Update hydro.build.yaml and rebuild with: %s", status.RebuildCommand)
	case manifest.Edition != edition:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Edition mismatch (%s vs %s); custom editions require their own manifest.", edition, manifest.Edition)
	case strings.TrimSpace(manifest.MinGoVersion) != "" && compareGoVersion(goVer, manifest.MinGoVersion) < 0:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Installed Go toolchain (%s) is older than required min_go_version (%s).", goVer, manifest.MinGoVersion)
	case strings.TrimSpace(manifest.MinUpgradeFrom) != "" && CompareSemver(opts.CurrentVersion, manifest.MinUpgradeFrom) < 0:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Installed version (%s) is older than min_upgrade_from (%s); upgrade to an intermediate release first.", opts.CurrentVersion, manifest.MinUpgradeFrom)
	case strings.TrimSpace(opts.SDKVersion) != "" && strings.TrimSpace(manifest.MinSDKVersion) != "" && CompareSemver(opts.SDKVersion, manifest.MinSDKVersion) < 0:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Installed SDK (%s) is older than required min_sdk_version (%s).", opts.SDKVersion, manifest.MinSDKVersion)
	case strings.TrimSpace(opts.SDKVersion) != "" && strings.TrimSpace(manifest.MaxSDKVersion) != "" && CompareSemver(opts.SDKVersion, manifest.MaxSDKVersion) > 0:
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("Installed SDK (%s) exceeds max_sdk_version (%s).", opts.SDKVersion, manifest.MaxSDKVersion)
	case !hasAsset || strings.TrimSpace(asset.URL) == "":
		status.CanSelfUpdate = false
		status.Reason = fmt.Sprintf("No binary asset published for %s.", platformKey)
	}
	status.AutoUpdateAllowed = status.CanSelfUpdate && status.UpdateAvailable && (manifest.AutoUpdate == nil || *manifest.AutoUpdate) && status.ChangeType != "major"
	return status, nil
}

// Apply downloads, checksum-verifies, and atomically swaps the running binary,
// keeping a .prev backup for Rollback.
func Apply(ctx context.Context, client *http.Client, opts ApplyOptions) (ApplyResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}
	if opts.CustomBuild || strings.EqualFold(strings.TrimSpace(opts.Edition), "custom") || len(opts.BuiltPlugins) > 0 {
		return ApplyResult{}, fmt.Errorf("%w: rebuild with %s", ErrCustomBuildLocked, BuildCustomRebuildCommand("", opts.BuiltPlugins))
	}
	status, err := Check(ctx, client, opts.CheckOptions)
	if err != nil {
		return ApplyResult{}, err
	}
	if status.RuntimeMode == RuntimeDocker {
		return ApplyResult{}, fmt.Errorf("%w: %s", ErrSelfUpdateUnsupported, status.Reason)
	}
	if !status.CanSelfUpdate {
		if status.CustomBuild {
			return ApplyResult{}, fmt.Errorf("%w: %s", ErrCustomBuildLocked, status.Reason)
		}
		if strings.Contains(status.Reason, "excluded by active release track") {
			return ApplyResult{}, fmt.Errorf("%w: %s", ErrPrereleaseBlocked, status.Reason)
		}
		if strings.Contains(status.Reason, "min_go_version") {
			return ApplyResult{}, fmt.Errorf("%w: %s", ErrGoVersionTooOld, status.Reason)
		}
		if strings.Contains(status.Reason, "Edition mismatch") {
			return ApplyResult{}, fmt.Errorf("%w: %s", ErrEditionMismatch, status.Reason)
		}
		if strings.Contains(status.Reason, "min_upgrade_from") {
			return ApplyResult{}, fmt.Errorf("%w: %s", ErrUpgradePathBlocked, status.Reason)
		}
		if strings.Contains(status.Reason, "min_sdk_version") || strings.Contains(status.Reason, "max_sdk_version") {
			return ApplyResult{}, fmt.Errorf("%w: %s", ErrSDKIncompatible, status.Reason)
		}
		return ApplyResult{}, fmt.Errorf("%w: %s", ErrSelfUpdateUnsupported, status.Reason)
	}
	exePath := strings.TrimSpace(opts.ExecutablePath)
	if exePath == "" {
		resolved, err := os.Executable()
		if err != nil {
			return ApplyResult{}, err
		}
		exePath = resolved
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	if err := pathguard.RejectSymlinkComponents(filepath.Dir(exePath)); err != nil {
		return ApplyResult{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, status.DownloadURL, nil)
	if err != nil {
		return ApplyResult{}, err
	}
	if tok := strings.TrimSpace(opts.AuthToken); tok != "" {
		manifestURL := strings.TrimSpace(opts.ManifestURL)
		if manifestURL == "" {
			manifestURL = DefaultManifestURL
		}
		if sameOriginURL(manifestURL, status.DownloadURL) {
			req.Header.Set("Authorization", "Bearer "+tok)
			if host := normalizeSiteHost(opts.SiteHost); host != "" {
				req.Header.Set("X-Hydro-Site", host)
			}
		}
	}
	resp, err := client.Do(req) // #nosec G107 -- verified URL from signed update manifest
	if err != nil {
		return ApplyResult{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ApplyResult{}, fmt.Errorf("download binary HTTP %d", resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp(filepath.Dir(exePath), ".hydro-update-*.tmp")
	if err != nil {
		return ApplyResult{}, err
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	hasher := sha256.New()
	limited := io.LimitReader(resp.Body, maxBinaryBytes+1)
	written, err := io.Copy(io.MultiWriter(tmpFile, hasher), limited)
	if err != nil {
		_ = tmpFile.Close()
		return ApplyResult{}, err
	}
	if written > maxBinaryBytes {
		_ = tmpFile.Close()
		return ApplyResult{}, fmt.Errorf("%w: binary exceeds max size", ErrChecksumMismatch)
	}
	if err := tmpFile.Chmod(0o755); err != nil { // #nosec G302 -- executable binary requires 0755
		_ = tmpFile.Close()
		return ApplyResult{}, err
	}
	if err := tmpFile.Close(); err != nil {
		return ApplyResult{}, err
	}

	actualHex := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(actualHex, strings.TrimSpace(status.SHA256)) {
		return ApplyResult{}, fmt.Errorf("%w: got %s want %s", ErrChecksumMismatch, actualHex, status.SHA256)
	}

	backupPath := exePath + ".prev"
	if err := copyFileAtomic(exePath, backupPath, 0o755); err != nil {
		return ApplyResult{}, fmt.Errorf("backup current binary: %w", err)
	}
	if err := os.Rename(tmpPath, exePath); err != nil {
		return ApplyResult{}, fmt.Errorf("replace binary: %w", err)
	}
	return ApplyResult{
		Version:    status.LatestVersion,
		BackupPath: backupPath,
		Runtime:    status.RuntimeMode,
	}, nil
}

func sameOriginURL(a, b string) bool {
	ua, err := url.Parse(strings.TrimSpace(a))
	if err != nil || ua.Scheme == "" || ua.Host == "" {
		return false
	}
	ub, err := url.Parse(strings.TrimSpace(b))
	if err != nil || ub.Scheme == "" || ub.Host == "" {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}

func normalizeSiteHost(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		if u, err := url.Parse(v); err == nil && u.Hostname() != "" {
			return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		}
	}
	if i := strings.IndexByte(v, ':'); i >= 0 {
		v = v[:i]
	}
	return strings.ToLower(strings.TrimSuffix(v, "."))
}

// Rollback restores the .prev binary created by Apply.
func Rollback(executablePath string) error {
	exePath := strings.TrimSpace(executablePath)
	if exePath == "" {
		resolved, err := os.Executable()
		if err != nil {
			return err
		}
		exePath = resolved
	}
	backupPath := exePath + ".prev"
	if _, err := os.Stat(backupPath); errors.Is(err, os.ErrNotExist) {
		return ErrNoRollbackAvailable
	} else if err != nil {
		return err
	}
	return copyFileAtomic(backupPath, exePath, 0o755)
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src) // #nosec G304 -- internal executable path
	if err != nil {
		return err
	}
	defer in.Close()

	tmp, err := os.CreateTemp(filepath.Dir(dst), ".hydro-copy-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, dst)
}

// BuildCustomRebuildCommand formats the exact CLI command to rebuild a custom binary with its plugins intact.
func BuildCustomRebuildCommand(targetVersion string, plugins []string) string {
	ver := strings.TrimSpace(strings.TrimPrefix(targetVersion, "v"))
	var parts []string
	parts = append(parts, "hydro build")
	if ver != "" {
		parts = append(parts, "--core", "v"+ver)
	} else {
		parts = append(parts, "--core", "latest")
	}
	for _, p := range plugins {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			parts = append(parts, "--with", trimmed)
		}
	}
	return strings.Join(parts, " ")
}

func resolveTrackManifestURL(ctx context.Context, client *http.Client, opts CheckOptions, track ReleaseTrack) string {
	apiURL := strings.TrimSpace(opts.ReleasesAPIURL)
	if apiURL == "" {
		apiURL = DefaultReleasesAPIURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if tok := strings.TrimSpace(opts.AuthToken); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	resp, err := client.Do(req) // #nosec G107 -- configured releases API endpoint
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifestBytes+1))
	if err != nil || len(body) > maxManifestBytes {
		return ""
	}
	var releases []struct {
		TagName    string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
		Assets     []struct {
			Name               string `json:"name"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if json.Unmarshal(body, &releases) != nil {
		return ""
	}
	bestVer := ""
	bestURL := ""
	for _, rel := range releases {
		if rel.Draft {
			continue
		}
		relTrack := SemverReleaseTrack(rel.TagName)
		if !TrackAllows(track, relTrack) {
			continue
		}
		manifestAssetURL := ""
		for _, a := range rel.Assets {
			if a.Name == "hydro-update.json" && strings.TrimSpace(a.BrowserDownloadURL) != "" {
				manifestAssetURL = a.BrowserDownloadURL
				break
			}
		}
		if manifestAssetURL == "" {
			continue
		}
		if bestVer == "" || CompareSemver(bestVer, rel.TagName) < 0 {
			bestVer = rel.TagName
			bestURL = manifestAssetURL
		}
	}
	return bestURL
}

func compareGoVersion(current, required string) int {
	norm := func(s string) string {
		s = strings.TrimSpace(strings.ToLower(s))
		s = strings.TrimPrefix(s, "go")
		if idx := strings.IndexAny(s, " \t"); idx >= 0 {
			s = s[:idx]
		}
		return s
	}
	return CompareSemver(norm(current), norm(required))
}

// CompareSemver compares two SemVer strings (including prerelease tags), returning -1, 0, or 1.
func CompareSemver(a, b string) int {
	pa, preA := parseSemverWithPre(a)
	pb, preB := parseSemverWithPre(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	if preA == "" && preB == "" {
		return 0
	}
	if preA == "" {
		return 1
	}
	if preB == "" {
		return -1
	}
	partsA := strings.Split(preA, ".")
	partsB := strings.Split(preB, ".")
	n := len(partsA)
	if len(partsB) < n {
		n = len(partsB)
	}
	for i := 0; i < n; i++ {
		numA, errA := strconv.Atoi(partsA[i])
		numB, errB := strconv.Atoi(partsB[i])
		switch {
		case errA == nil && errB == nil:
			if numA < numB {
				return -1
			}
			if numA > numB {
				return 1
			}
		case errA == nil && errB != nil:
			return -1
		case errA != nil && errB == nil:
			return 1
		default:
			if partsA[i] < partsB[i] {
				return -1
			}
			if partsA[i] > partsB[i] {
				return 1
			}
		}
	}
	if len(partsA) < len(partsB) {
		return -1
	}
	if len(partsA) > len(partsB) {
		return 1
	}
	return 0
}

func parseSemver(v string) [3]int {
	nums, _ := parseSemverWithPre(v)
	return nums
}

func parseSemverWithPre(v string) ([3]int, string) {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		v = v[:idx]
	}
	pre := ""
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		pre = strings.ToLower(v[idx+1:])
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, err := strconv.Atoi(parts[i])
		if err == nil && n >= 0 {
			out[i] = n
		}
	}
	return out, pre
}
