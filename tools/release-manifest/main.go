// Command release-manifest builds and Ed25519-signs a HydroGo hydro-update.json manifest.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hydrohq/hydrogo/internal/updater"
)

type platformSpec struct {
	goos   string
	goarch string
	ext    string
}

var releasePlatforms = []platformSpec{
	{goos: "linux", goarch: "amd64"},
	{goos: "linux", goarch: "arm64"},
	{goos: "darwin", goarch: "amd64"},
	{goos: "darwin", goarch: "arm64"},
	{goos: "windows", goarch: "amd64", ext: ".exe"},
	{goos: "windows", goarch: "arm64", ext: ".exe"},
}

type config struct {
	version           string
	tag               string
	track             string
	edition           string
	sdkVersion        string
	minUpgradeFrom    string
	minGoVersion      string
	upgradeSteps      string
	breakingChanges   string
	requiresBackup    bool
	noAutoUpdate      bool
	requiresMigration bool
	notesFile         string
	baseURL           string
	assetsDir         string
	privateKeyEnv     string
	outPath           string
}

func main() {
	if err := run(os.Args[1:], os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "release-manifest:", err)
		os.Exit(1)
	}
}

func run(args []string, stderr io.Writer) error {
	var cfg config
	fs := flag.NewFlagSet("release-manifest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&cfg.version, "version", "", "Release version without leading v (e.g. 0.5.0)")
	fs.StringVar(&cfg.tag, "tag", "", "Release tag (e.g. v0.5.0)")
	fs.StringVar(&cfg.track, "track", "", "Release track (stable, beta, or alpha; inferred from version if empty)")
	fs.StringVar(&cfg.edition, "edition", "core", "HydroGo edition name")
	fs.StringVar(&cfg.sdkVersion, "sdk-version", "1.0.0", "Minimum compatible SDK version")
	fs.StringVar(&cfg.minUpgradeFrom, "min-upgrade-from", "", "Minimum installed version eligible to upgrade directly to this release")
	fs.StringVar(&cfg.minGoVersion, "min-go-version", "", "Minimum Go toolchain version required to build from source (e.g. 1.27.5)")
	fs.StringVar(&cfg.upgradeSteps, "upgrade-steps", "", "Comma- or newline-separated operator upgrade steps")
	fs.StringVar(&cfg.breakingChanges, "breaking-changes", "", "Comma- or newline-separated breaking changes")
	fs.BoolVar(&cfg.requiresBackup, "requires-backup", false, "Require an automated pre-migration backup before applying this release")
	fs.BoolVar(&cfg.noAutoUpdate, "no-auto-update", false, "Disallow unattended auto-update for this release (manual upgrade only)")
	fs.BoolVar(&cfg.requiresMigration, "requires-migration", false, "Mark release as requiring database schema migration")
	fs.StringVar(&cfg.notesFile, "notes-file", "", "Optional path to changelog markdown notes")
	fs.StringVar(&cfg.baseURL, "base-url", "", "Base download URL for release assets")
	fs.StringVar(&cfg.assetsDir, "assets-dir", "", "Directory containing raw platform binaries")
	fs.StringVar(&cfg.privateKeyEnv, "private-key-env", "HYDRO_UPDATE_SIGNING_KEY", "Environment variable holding base64 Ed25519 private key")
	fs.StringVar(&cfg.outPath, "out", "", "Output path for signed hydro-update.json")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return buildSignedManifest(cfg)
}

func decodeEd25519PrivateKey(raw string) (ed25519.PrivateKey, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("signing private key env var is empty")
	}
	decoded, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, fmt.Errorf("decode signing private key: %w", err)
	}
	switch len(decoded) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(decoded), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(decoded), nil
	default:
		return nil, fmt.Errorf("unexpected signing private key length %d", len(decoded))
	}
}

func buildSignedManifest(cfg config) error {
	cfg.version = strings.TrimSpace(cfg.version)
	cfg.tag = strings.TrimSpace(cfg.tag)
	cfg.edition = strings.TrimSpace(cfg.edition)
	cfg.sdkVersion = strings.TrimSpace(cfg.sdkVersion)
	cfg.baseURL = strings.TrimRight(strings.TrimSpace(cfg.baseURL), "/")
	cfg.assetsDir = strings.TrimSpace(cfg.assetsDir)
	cfg.outPath = strings.TrimSpace(cfg.outPath)

	if cfg.version == "" {
		return errors.New("--version is required")
	}
	if cfg.tag == "" {
		return errors.New("--tag is required")
	}
	if cfg.edition == "" {
		cfg.edition = "core"
	}
	if cfg.baseURL == "" {
		return errors.New("--base-url is required")
	}
	if cfg.assetsDir == "" {
		return errors.New("--assets-dir is required")
	}
	if cfg.outPath == "" {
		return errors.New("--out is required")
	}

	priv, err := decodeEd25519PrivateKey(os.Getenv(cfg.privateKeyEnv))
	if err != nil {
		return err
	}
	pub, ok := priv.Public().(ed25519.PublicKey)
	if !ok {
		return errors.New("failed to derive ed25519 public key")
	}

	var notes string
	if strings.TrimSpace(cfg.notesFile) != "" {
		rawNotes, err := os.ReadFile(cfg.notesFile) // #nosec G304 -- CLI operator input path
		if err != nil {
			return fmt.Errorf("read notes file: %w", err)
		}
		notes = strings.TrimSpace(string(rawNotes))
	}

	assets := make(map[string]updater.Asset)
	for _, p := range releasePlatforms {
		filename := fmt.Sprintf("hydrogo_%s_%s_%s%s", cfg.tag, p.goos, p.goarch, p.ext)
		fullPath := filepath.Join(cfg.assetsDir, filename)
		info, err := os.Stat(fullPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("stat %s: %w", fullPath, err)
		}
		if info.IsDir() {
			continue
		}
		sumHex, size, err := fileSHA256AndSize(fullPath)
		if err != nil {
			return fmt.Errorf("hash %s: %w", fullPath, err)
		}
		platformKey := p.goos + "/" + p.goarch
		assets[platformKey] = updater.Asset{
			URL:    cfg.baseURL + "/" + filename,
			SHA256: sumHex,
			Size:   size,
		}
	}
	if len(assets) == 0 {
		return fmt.Errorf("no platform binaries matching hydrogo_%s_<goos>_<goarch> found in %s", cfg.tag, cfg.assetsDir)
	}

	var autoUpdateFlag *bool
	if cfg.noAutoUpdate {
		f := false
		autoUpdateFlag = &f
	}
	track := updater.SemverReleaseTrack(cfg.version)
	if strings.TrimSpace(cfg.track) != "" {
		parsed, ok := updater.NormalizeReleaseTrack(cfg.track)
		if !ok {
			return fmt.Errorf("invalid --track %q (must be stable, beta, or alpha)", cfg.track)
		}
		track = parsed
	}
	manifest := updater.UpdateManifest{
		FormatVersion:     1,
		Version:           cfg.version,
		Track:             track,
		Edition:           cfg.edition,
		MinSDKVersion:     cfg.sdkVersion,
		MinUpgradeFrom:    strings.TrimSpace(cfg.minUpgradeFrom),
		MinGoVersion:      strings.TrimSpace(cfg.minGoVersion),
		UpgradeSteps:      splitManifestList(cfg.upgradeSteps),
		BreakingChanges:   splitManifestList(cfg.breakingChanges),
		RequiresBackup:    cfg.requiresBackup,
		AutoUpdate:        autoUpdateFlag,
		RequiresMigration: cfg.requiresMigration,
		PublishedAt:       time.Now().UTC().Format(time.RFC3339),
		Notes:             notes,
		Assets:            assets,
	}
	rawManifest, err := json.Marshal(manifest)
	if err != nil {
		return fmt.Errorf("marshal manifest: %w", err)
	}
	sig := ed25519.Sign(priv, rawManifest)

	signed := updater.SignedUpdateManifest{
		Manifest:  rawManifest,
		PublicKey: base64.StdEncoding.EncodeToString(pub),
		Signature: base64.StdEncoding.EncodeToString(sig),
	}
	if _, err := updater.VerifySignedUpdateManifest(signed, pub); err != nil {
		return fmt.Errorf("self-verify signed manifest: %w", err)
	}

	outBytes, err := json.Marshal(signed)
	if err != nil {
		return fmt.Errorf("marshal signed manifest: %w", err)
	}
	outBytes = append(outBytes, '\n')

	if err := os.MkdirAll(filepath.Dir(cfg.outPath), 0o750); err != nil {
		return fmt.Errorf("mkdir output parent: %w", err)
	}
	if err := os.WriteFile(cfg.outPath, outBytes, 0o600); err != nil {
		return fmt.Errorf("write %s: %w", cfg.outPath, err)
	}
	return nil
}

func splitManifestList(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' }) {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func fileSHA256AndSize(path string) (string, int64, error) {
	f, err := os.Open(path) // #nosec G304 -- scanned inside explicit assetsDir
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}
