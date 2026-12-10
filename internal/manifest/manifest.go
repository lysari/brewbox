package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const (
	FileName       = "brewbox.json"
	CurrentVersion = 1

	SourceIsolated = "isolated"
	SourceHost     = "host"

	ModeRelaxed = "relaxed"
	ModeStrict  = "strict"
)

type Manifest struct {
	Version  int                `json:"version"`
	Name     string             `json:"name,omitempty"`
	Mode     string             `json:"mode,omitempty"`
	Packages map[string]Package `json:"packages"`
	Env      map[string]string  `json:"env,omitempty"`
	Scripts  map[string]string  `json:"scripts,omitempty"`
}

type Package struct {
	Source  string `json:"source"`
	Version string `json:"version,omitempty"`
}

func Default(name string) *Manifest {
	return &Manifest{
		Version:  CurrentVersion,
		Name:     name,
		Packages: map[string]Package{},
	}
}

func GlobalPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "brewbox", FileName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolving home directory: %w", err)
	}
	return filepath.Join(home, ".config", "brewbox", FileName), nil
}

func Load(path string) (*Manifest, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading manifest %s: %w", path, err)
	}

	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parsing manifest %s: %w", path, err)
	}
	if m.Packages == nil {
		m.Packages = map[string]Package{}
	}

	if err := m.Validate(); err != nil {
		return nil, fmt.Errorf("validating manifest %s: %w", path, err)
	}
	return &m, nil
}

func LoadOptional(path string) (*Manifest, error) {
	m, err := Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return m, nil
}

func Merge(base, override *Manifest) *Manifest {
	if base == nil && override == nil {
		return nil
	}

	merged := &Manifest{
		Packages: map[string]Package{},
	}
	if base != nil {
		merged.Version = base.Version
		merged.Name = base.Name
		merged.Mode = base.Mode
		maps.Copy(merged.Packages, base.Packages)
		if len(base.Env) > 0 {
			merged.Env = maps.Clone(base.Env)
		}
		if len(base.Scripts) > 0 {
			merged.Scripts = maps.Clone(base.Scripts)
		}
	}
	if override != nil {
		if override.Version != 0 {
			merged.Version = override.Version
		}
		if override.Name != "" {
			merged.Name = override.Name
		}
		if override.Mode != "" {
			merged.Mode = override.Mode
		}
		maps.Copy(merged.Packages, override.Packages)
		if len(override.Env) > 0 {
			if merged.Env == nil {
				merged.Env = map[string]string{}
			}
			maps.Copy(merged.Env, override.Env)
		}
		if len(override.Scripts) > 0 {
			if merged.Scripts == nil {
				merged.Scripts = map[string]string{}
			}
			maps.Copy(merged.Scripts, override.Scripts)
		}
	}
	return merged
}

func Save(path string, m *Manifest) error {
	if err := m.Validate(); err != nil {
		return fmt.Errorf("validating manifest before saving %s: %w", path, err)
	}

	toWrite := *m
	if toWrite.Packages == nil {
		toWrite.Packages = map[string]Package{}
	}

	encoded, err := json.MarshalIndent(toWrite, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding manifest %s: %w", path, err)
	}
	encoded = append(encoded, '\n')

	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("writing manifest %s: %w", path, err)
	}
	return nil
}

func (m *Manifest) EffectiveMode() string {
	if m == nil || m.Mode == "" {
		return ModeRelaxed
	}
	return m.Mode
}

func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if m.Version != CurrentVersion {
		return fmt.Errorf("unsupported manifest version %d (expected %d)", m.Version, CurrentVersion)
	}
	if m.Mode != "" && m.Mode != ModeRelaxed && m.Mode != ModeStrict {
		return fmt.Errorf("invalid manifest mode %q (expected %q or %q)", m.Mode, ModeRelaxed, ModeStrict)
	}

	for _, name := range slices.Sorted(maps.Keys(m.Packages)) {
		if strings.TrimSpace(name) == "" {
			return errors.New("package name cannot be empty")
		}
		pkg := m.Packages[name]
		if pkg.Source != SourceIsolated && pkg.Source != SourceHost {
			return fmt.Errorf("package %q has invalid source %q (expected %q or %q)", name, pkg.Source, SourceIsolated, SourceHost)
		}
	}

	for _, key := range slices.Sorted(maps.Keys(m.Env)) {
		if strings.TrimSpace(key) == "" {
			return errors.New("env variable name cannot be empty")
		}
		if strings.Contains(key, "=") || strings.ContainsFunc(key, unicode.IsSpace) {
			return fmt.Errorf("env variable name %q cannot contain '=' or whitespace", key)
		}
	}

	for _, name := range slices.Sorted(maps.Keys(m.Scripts)) {
		if strings.TrimSpace(name) == "" {
			return errors.New("script name cannot be empty")
		}
		if strings.TrimSpace(m.Scripts[name]) == "" {
			return fmt.Errorf("script %q command cannot be empty", name)
		}
	}
	return nil
}
