// Package pack validates, fetches, and applies external HydroGo App Packs
// (hydro-pack.yaml + content-types/templates/workflows/theme overlays) into a
// project directory without touching the HydroGo Core source tree.
package pack

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/hydrohq/hydrogo/internal/contenttypes"
)

const (
	ManifestFileName = "hydro-pack.yaml"
	maxArchiveBytes  = 10 << 20 // 10 MiB compressed download limit
	maxExtractedFile = 2 << 20  // 2 MiB per extracted file
	maxArchiveFiles  = 500
)

var packIDPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)

// Manifest describes an external App Pack bundle.
type Manifest struct {
	ID              string   `yaml:"id" json:"id"`
	Name            string   `yaml:"name" json:"name"`
	Version         string   `yaml:"version" json:"version"`
	MinHydroVersion string   `yaml:"min_hydro_version,omitempty" json:"min_hydro_version,omitempty"`
	Description     string   `yaml:"description,omitempty" json:"description,omitempty"`
	Files           []string `yaml:"files,omitempty" json:"files,omitempty"`
}

// ApplyOptions controls `hydro pack apply`.
type ApplyOptions struct {
	DryRun bool
	Force  bool
}

// ApplyReport summarizes what `Apply` wrote or would write.
type ApplyReport struct {
	Manifest Manifest `json:"manifest"`
	Applied  []string `json:"applied"`
	DryRun   bool     `json:"dry_run"`
}

// ConflictError lists existing target files that would be overwritten without --force.
type ConflictError struct {
	Files []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("pack apply would overwrite existing files (re-run with --force): %s", strings.Join(e.Files, ", "))
}

var defaultPackDirs = []string{"content-types", "templates", "workflows"}
var defaultPackFiles = []string{"admin-theme.css", "config.overlay.yaml"}

func checkDirNotSymlink(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("path is required")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if linfo, err := os.Lstat(abs); err == nil && linfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("path is a symlink: %s", abs)
	}
	return abs, nil
}

func checkSubpathNoSymlink(root, absTarget string) error {
	rel, err := filepath.Rel(root, absTarget)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("path escapes root %q: %s", root, absTarget)
	}
	cur := root
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		if part == "" || part == "." {
			continue
		}
		cur = filepath.Join(cur, part)
		info, lerr := os.Lstat(cur)
		if errors.Is(lerr, os.ErrNotExist) {
			return nil
		}
		if lerr != nil {
			return lerr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path contains a symlink: %s", cur)
		}
	}
	return nil
}

// ValidateDir verifies the pack manifest, file paths, symlink boundaries, and
// any bundled content-type YAML definitions. Returns the manifest and relative
// pack asset paths.
func ValidateDir(dir string) (Manifest, []string, error) {
	absRoot, err := checkDirNotSymlink(dir)
	if err != nil {
		return Manifest{}, nil, err
	}
	manifestPath := filepath.Join(absRoot, ManifestFileName)
	raw, err := os.ReadFile(manifestPath) // #nosec G304 -- validated pack directory
	if err != nil {
		return Manifest{}, nil, fmt.Errorf("read %s: %w", ManifestFileName, err)
	}
	var manifest Manifest
	if err := yaml.Unmarshal(raw, &manifest); err != nil {
		return Manifest{}, nil, fmt.Errorf("parse %s: %w", ManifestFileName, err)
	}
	manifest.ID = strings.TrimSpace(manifest.ID)
	manifest.Name = strings.TrimSpace(manifest.Name)
	manifest.Version = strings.TrimSpace(manifest.Version)
	if !packIDPattern.MatchString(manifest.ID) {
		return Manifest{}, nil, fmt.Errorf("pack id %q must be 2-63 lowercase letters, digits, or hyphens", manifest.ID)
	}
	if manifest.Name == "" {
		return Manifest{}, nil, errors.New("pack name is required")
	}
	if manifest.Version == "" {
		return Manifest{}, nil, errors.New("pack version is required")
	}

	files, err := discoverPackFiles(absRoot, manifest.Files)
	if err != nil {
		return Manifest{}, nil, err
	}
	if len(files) == 0 {
		return Manifest{}, nil, errors.New("pack contains no installable files")
	}
	ctDir := filepath.Join(absRoot, "content-types")
	if info, statErr := os.Stat(ctDir); statErr == nil && info.IsDir() {
		if _, loadErr := contenttypes.LoadDir(ctDir); loadErr != nil {
			return Manifest{}, nil, fmt.Errorf("validate content-types: %w", loadErr)
		}
	}
	return manifest, files, nil
}

func discoverPackFiles(absRoot string, explicit []string) ([]string, error) {
	var collected []string
	seen := map[string]bool{}
	addRel := func(rel string) error {
		clean := filepath.Clean(rel)
		if clean == "." || clean == ManifestFileName || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return fmt.Errorf("invalid pack file path %q", rel)
		}
		absPath := filepath.Join(absRoot, clean)
		resolved, err := filepath.Rel(absRoot, absPath)
		if err != nil || strings.HasPrefix(resolved, "..") {
			return fmt.Errorf("pack path escapes root: %q", rel)
		}
		linfo, err := os.Lstat(absPath)
		if err != nil {
			return err
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("pack contains symlink: %s", clean)
		}
		if !seen[clean] {
			seen[clean] = true
			collected = append(collected, filepath.ToSlash(clean))
		}
		return nil
	}

	if len(explicit) > 0 {
		for _, item := range explicit {
			if err := addRel(item); err != nil {
				return nil, err
			}
		}
		sort.Strings(collected)
		return collected, nil
	}

	for _, dir := range defaultPackDirs {
		base := filepath.Join(absRoot, dir)
		linfo, err := os.Lstat(base)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("pack contains symlink: %s", dir)
		}
		if !linfo.IsDir() {
			continue
		}
		err = filepath.WalkDir(base, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("pack contains symlink: %s", p)
			}
			if d.IsDir() {
				return nil
			}
			rel, relErr := filepath.Rel(absRoot, p)
			if relErr != nil {
				return relErr
			}
			return addRel(rel)
		})
		if err != nil {
			return nil, err
		}
	}
	for _, f := range defaultPackFiles {
		p := filepath.Join(absRoot, f)
		if _, err := os.Lstat(p); err == nil {
			if err := addRel(f); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(collected)
	return collected, nil
}

// Apply installs a validated local pack directory into targetDir.
func Apply(srcDir, targetDir string, opts ApplyOptions) (ApplyReport, error) {
	absDst, err := checkDirNotSymlink(targetDir)
	if err != nil {
		return ApplyReport{}, err
	}
	manifest, files, err := ValidateDir(srcDir)
	if err != nil {
		return ApplyReport{}, err
	}
	absSrc, err := filepath.Abs(srcDir)
	if err != nil {
		return ApplyReport{}, err
	}

	var conflicts []string
	for _, rel := range files {
		dst := filepath.Join(absDst, filepath.FromSlash(rel))
		if _, statErr := os.Lstat(dst); statErr == nil {
			if !opts.Force {
				conflicts = append(conflicts, rel)
			}
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return ApplyReport{}, statErr
		}
	}
	if len(conflicts) > 0 {
		return ApplyReport{}, &ConflictError{Files: conflicts}
	}
	if opts.DryRun {
		return ApplyReport{Manifest: manifest, Applied: files, DryRun: true}, nil
	}

	for _, rel := range files {
		src := filepath.Join(absSrc, filepath.FromSlash(rel))
		dst := filepath.Join(absDst, filepath.FromSlash(rel))
		if err := checkSubpathNoSymlink(absDst, dst); err != nil {
			return ApplyReport{}, err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil { // #nosec G304,G703 -- validated destination under absDst via checkSubpathNoSymlink
			return ApplyReport{}, err
		}
		data, err := os.ReadFile(src) // #nosec G304 -- validated pack file under absSrc
		if err != nil {
			return ApplyReport{}, err
		}
		if err := os.WriteFile(dst, data, 0o600); err != nil { // #nosec G304,G703 -- validated destination under absDst via checkSubpathNoSymlink
			return ApplyReport{}, err
		}
	}
	return ApplyReport{Manifest: manifest, Applied: files, DryRun: false}, nil
}

// FetchRemote downloads an HTTPS (or localhost loopback for testing) .tar.gz
// pack archive and safely extracts it into destDir, stripping a single common
// top-level archive folder if present.
func FetchRemote(ctx context.Context, rawURL, destDir string) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid pack url: %w", err)
	}
	host := parsed.Hostname()
	isLoopback := host == "127.0.0.1" || host == "localhost"
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && isLoopback) {
		return errors.New("remote pack URL must use https")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req) // #nosec G107 -- URL scheme validated above (https or loopback only)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download pack: HTTP %d", resp.StatusCode)
	}

	gz, err := gzip.NewReader(io.LimitReader(resp.Body, maxArchiveBytes))
	if err != nil {
		return fmt.Errorf("open gzip pack: %w", err)
	}
	defer func() { _ = gz.Close() }()

	if err := extractTarSafe(tar.NewReader(gz), destDir); err != nil {
		return err
	}
	normalizeSingleTopDir(destDir)
	return nil
}

func extractTarSafe(tr *tar.Reader, destDir string) error {
	absDst, err := filepath.Abs(destDir)
	if err != nil {
		return err
	}
	count := 0
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read tar entry: %w", err)
		}
		count++
		if count > maxArchiveFiles {
			return fmt.Errorf("pack archive exceeds %d entries", maxArchiveFiles)
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return fmt.Errorf("pack archive contains unsupported link %q", hdr.Name)
		}
		clean := filepath.Clean(hdr.Name)
		if clean == "." || clean == ".." || filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			return fmt.Errorf("invalid archive path %q", hdr.Name)
		}
		target := filepath.Join(absDst, clean)
		rel, relErr := filepath.Rel(absDst, target)
		if relErr != nil || strings.HasPrefix(rel, "..") {
			return fmt.Errorf("archive path escapes destination: %q", hdr.Name)
		}
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o750); err != nil {
				return err
			}
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if hdr.Size > maxExtractedFile {
			return fmt.Errorf("archive file %q exceeds %d bytes", hdr.Name, maxExtractedFile)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) // #nosec G304 -- path validated under absDst
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(f, io.LimitReader(tr, maxExtractedFile+1))
		closeErr := f.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
}

func normalizeSingleTopDir(destDir string) {
	if _, err := os.Stat(filepath.Join(destDir, ManifestFileName)); err == nil {
		return
	}
	entries, err := os.ReadDir(destDir)
	if err != nil || len(entries) != 1 || !entries[0].IsDir() {
		return
	}
	sub := filepath.Join(destDir, entries[0].Name())
	if _, err := os.Stat(filepath.Join(sub, ManifestFileName)); err != nil {
		return
	}
	children, err := os.ReadDir(sub)
	if err != nil {
		return
	}
	for _, child := range children {
		_ = os.Rename(filepath.Join(sub, child.Name()), filepath.Join(destDir, child.Name()))
	}
	_ = os.Remove(sub)
}
