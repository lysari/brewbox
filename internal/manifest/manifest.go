package manifest

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

const (
	FileName       = "brewbox.json"
	CurrentVersion = 1

	SourceIsolated = "isolated"
	SourceHost     = "host"
)

type Manifest struct {
	Version  int                `json:"version"`
	Name     string             `json:"name,omitempty"`
	Packages map[string]Package `json:"packages"`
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

func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if m.Version != CurrentVersion {
		return fmt.Errorf("unsupported manifest version %d (expected %d)", m.Version, CurrentVersion)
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
	return nil
}
