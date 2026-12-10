package lockfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"brewbox/internal/manifest"
)

const (
	FileName       = "brewbox.lock"
	CurrentVersion = 1
)

type Lockfile struct {
	Version  int                      `json:"version"`
	Packages map[string]LockedPackage `json:"packages"`
}

type LockedPackage struct {
	Formula         string            `json:"formula"`
	Source          string            `json:"source"`
	ResolvedVersion string            `json:"resolved_version,omitempty"`
	Tap             string            `json:"tap,omitempty"`
	Bottles         map[string]Bottle `json:"bottles,omitempty"`
}

type Bottle struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
}

func Load(path string) (*Lockfile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading lockfile %s: %w", path, err)
	}

	var lf Lockfile
	if err := json.Unmarshal(raw, &lf); err != nil {
		return nil, fmt.Errorf("parsing lockfile %s: %w", path, err)
	}
	if lf.Packages == nil {
		lf.Packages = map[string]LockedPackage{}
	}

	if err := lf.Validate(); err != nil {
		return nil, fmt.Errorf("validating lockfile %s: %w", path, err)
	}
	return &lf, nil
}

func Save(path string, lf *Lockfile) error {
	if err := lf.Validate(); err != nil {
		return fmt.Errorf("validating lockfile before saving %s: %w", path, err)
	}

	toWrite := *lf
	if toWrite.Packages == nil {
		toWrite.Packages = map[string]LockedPackage{}
	}

	encoded, err := json.MarshalIndent(toWrite, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding lockfile %s: %w", path, err)
	}
	encoded = append(encoded, '\n')

	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		return fmt.Errorf("writing lockfile %s: %w", path, err)
	}
	return nil
}

func (lf *Lockfile) Validate() error {
	if lf == nil {
		return errors.New("lockfile is nil")
	}
	if lf.Version != CurrentVersion {
		return fmt.Errorf("unsupported lockfile version %d (expected %d)", lf.Version, CurrentVersion)
	}

	for _, name := range slices.Sorted(maps.Keys(lf.Packages)) {
		if strings.TrimSpace(name) == "" {
			return errors.New("lockfile package name cannot be empty")
		}
		pkg := lf.Packages[name]
		if strings.TrimSpace(pkg.Formula) == "" {
			return fmt.Errorf("lockfile package %q formula cannot be empty", name)
		}
		if pkg.Source != manifest.SourceIsolated && pkg.Source != manifest.SourceHost {
			return fmt.Errorf("lockfile package %q has invalid source %q (expected %q or %q)", name, pkg.Source, manifest.SourceIsolated, manifest.SourceHost)
		}
		for _, platform := range slices.Sorted(maps.Keys(pkg.Bottles)) {
			if strings.TrimSpace(platform) == "" {
				return fmt.Errorf("lockfile package %q bottle platform cannot be empty", name)
			}
			bottle := pkg.Bottles[platform]
			if strings.TrimSpace(bottle.URL) == "" {
				return fmt.Errorf("lockfile package %q bottle %q url cannot be empty", name, platform)
			}
			if strings.TrimSpace(bottle.SHA256) == "" {
				return fmt.Errorf("lockfile package %q bottle %q sha256 cannot be empty", name, platform)
			}
		}
	}
	return nil
}

func (lf *Lockfile) VerifySync(m *manifest.Manifest) error {
	if lf == nil {
		return errors.New("lockfile is nil")
	}
	if m == nil {
		return errors.New("manifest is nil")
	}

	var mismatches []string
	for _, name := range slices.Sorted(maps.Keys(m.Packages)) {
		pkg := m.Packages[name]
		wantFormula := name
		if pkg.Version != "" && !strings.Contains(name, "@") {
			wantFormula = name + "@" + pkg.Version
		}

		locked, ok := lf.Packages[name]
		if !ok {
			mismatches = append(mismatches, fmt.Sprintf("package %q is in %s but missing from %s", name, manifest.FileName, FileName))
			continue
		}
		if locked.Source != pkg.Source {
			mismatches = append(mismatches, fmt.Sprintf("package %q source mismatch (%s has %q, %s has %q)", name, manifest.FileName, pkg.Source, FileName, locked.Source))
		}
		if locked.Formula != wantFormula {
			mismatches = append(mismatches, fmt.Sprintf("package %q formula mismatch (%s expects %q, %s has %q)", name, manifest.FileName, wantFormula, FileName, locked.Formula))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(lf.Packages)) {
		if _, ok := m.Packages[name]; !ok {
			mismatches = append(mismatches, fmt.Sprintf("package %q is in %s but not in %s", name, FileName, manifest.FileName))
		}
	}

	if len(mismatches) == 0 {
		return nil
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s is out of sync with %s:", FileName, manifest.FileName)
	for _, item := range mismatches {
		fmt.Fprintf(&b, "\n  - %s", item)
	}
	fmt.Fprintf(&b, "\nrun \"brewbox install\" to update %s", FileName)
	return errors.New(b.String())
}
