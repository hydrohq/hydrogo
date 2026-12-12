package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const buildManifestFileName = "hydro.build.yaml"

type buildManifest struct {
	Core    string   `yaml:"core,omitempty"`
	Output  string   `yaml:"output,omitempty"`
	Plugins []string `yaml:"plugins,omitempty"`
}

func loadBuildManifest(path string) (buildManifest, error) {
	raw, err := os.ReadFile(path) // #nosec G304 -- developer's own build manifest path
	if err != nil {
		return buildManifest{}, fmt.Errorf("read build manifest %s: %w", path, err)
	}
	var m buildManifest
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil && !errors.Is(err, os.ErrNotExist) {
		return buildManifest{}, fmt.Errorf("parse build manifest %s: %w", path, err)
	}
	return m, nil
}

func saveBuildManifest(path string, m buildManifest) error {
	data, err := yaml.Marshal(m)
	if err != nil {
		return fmt.Errorf("marshal build manifest: %w", err)
	}
	return os.WriteFile(path, data, 0o600) // #nosec G304 -- developer's own hydro.build.yaml in workspace
}

// resolveBuildManifest inspects --manifest or auto-discovers hydro.build.yaml in cwd.
// When no manifest is present and --manifest was omitted, loaded=false is returned.
func resolveBuildManifest(manifestFlag, cwd string) (path string, manifest buildManifest, loaded bool, err error) {
	trimmed := strings.TrimSpace(manifestFlag)
	if trimmed == "" {
		candidate := filepath.Join(cwd, buildManifestFileName)
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			m, err := loadBuildManifest(candidate)
			return candidate, m, err == nil, err
		}
		return "", buildManifest{}, false, nil
	}
	target := trimmed
	if !filepath.IsAbs(target) {
		target = filepath.Join(cwd, target)
	}
	abs, err := filepath.Abs(target)
	if err != nil {
		return "", buildManifest{}, false, err
	}
	m, err := loadBuildManifest(abs)
	if err != nil {
		return "", buildManifest{}, false, err
	}
	return abs, m, true, nil
}

func upsertManifestPlugin(manifestPath, coreVer, defaultOutput, pluginEntry string) error {
	var m buildManifest
	if _, err := os.Stat(manifestPath); err == nil {
		loaded, loadErr := loadBuildManifest(manifestPath)
		if loadErr != nil {
			return loadErr
		}
		m = loaded
	} else if !os.IsNotExist(err) {
		return err
	}
	if strings.TrimSpace(m.Core) == "" {
		m.Core = coreVer
	}
	if strings.TrimSpace(m.Output) == "" {
		m.Output = defaultOutput
	}
	normalized := filepath.ToSlash(pluginEntry)
	if !strings.HasPrefix(normalized, "./") && !strings.HasPrefix(normalized, "../") && !filepath.IsAbs(normalized) {
		normalized = "./" + normalized
	}
	for _, existing := range m.Plugins {
		if filepath.ToSlash(strings.TrimSpace(existing)) == normalized {
			return saveBuildManifest(manifestPath, m)
		}
	}
	m.Plugins = append(m.Plugins, normalized)
	return saveBuildManifest(manifestPath, m)
}
