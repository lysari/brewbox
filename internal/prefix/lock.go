package prefix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"brewbox/internal/lockfile"
	"brewbox/internal/manifest"
)

func (p *Prefix) ResolveLock(ctx context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error) {
	if m == nil {
		return nil, errors.New("manifest is nil")
	}

	lf := &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: make(map[string]lockfile.LockedPackage, len(m.Packages)),
	}
	if len(m.Packages) == 0 {
		return lf, nil
	}

	formulaSet := make(map[string]struct{}, len(m.Packages))
	for name, pkg := range m.Packages {
		formulaSet[FormulaName(name, pkg.Version)] = struct{}{}
	}
	formulas := slices.Sorted(maps.Keys(formulaSet))

	formulae, err := p.fetchFormulaInfo(ctx, formulas)
	if err != nil {
		return nil, err
	}
	return buildLockfile(m, formulae)
}

func (p *Prefix) VerifyLockedBottles(ctx context.Context, lf *lockfile.Lockfile) error {
	if lf == nil {
		return errors.New("lockfile is nil")
	}
	if len(lf.Packages) == 0 {
		return nil
	}

	formulaSet := make(map[string]struct{}, len(lf.Packages))
	for _, pkg := range lf.Packages {
		formulaSet[pkg.Formula] = struct{}{}
	}
	formulas := slices.Sorted(maps.Keys(formulaSet))

	formulae, err := p.fetchFormulaInfo(ctx, formulas)
	if err != nil {
		return err
	}
	return verifyBottleChecksums(lf, formulae, runtime.GOARCH)
}

func (p *Prefix) Update(ctx context.Context, m *manifest.Manifest, targets []string, out io.Writer) (*lockfile.Lockfile, error) {
	if m == nil {
		return nil, errors.New("manifest is nil")
	}

	selected, err := resolveUpdateTargets(m, targets)
	if err != nil {
		return nil, err
	}

	for _, name := range selected {
		pkg := m.Packages[name]
		formula := FormulaName(name, pkg.Version)

		switch pkg.Source {
		case manifest.SourceIsolated:
			if err := p.upgradeIsolated(ctx, formula, out); err != nil {
				return nil, err
			}
		case manifest.SourceHost:
			if err := writeStatus(out, "%s is a host package; upgrade it on the host with \"brew upgrade %s\"\n", name, formula); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("package %q has unsupported source %q", name, pkg.Source)
		}
	}

	return p.ResolveLock(ctx, m)
}

func (p *Prefix) fetchFormulaInfo(ctx context.Context, formulas []string) ([]brewFormula, error) {
	host, err := p.DetectHost(ctx)
	if err != nil {
		return nil, err
	}

	var hostFormulas []string
	var pinnedFormulas []string
	for _, formula := range formulas {
		pinned, err := p.hasPinnedFormula(formula)
		if err != nil {
			return nil, err
		}
		if pinned {
			pinnedFormulas = append(pinnedFormulas, PinnedTapName+"/"+formula)
		} else {
			hostFormulas = append(hostFormulas, formula)
		}
	}

	result := make([]brewFormula, 0, len(formulas))
	if len(hostFormulas) > 0 {
		formulae, err := p.runBrewInfo(ctx, host.BrewPath, hostFormulas, buildHostQueryEnv(os.Environ()))
		if err != nil {
			return nil, err
		}
		result = append(result, formulae...)
	}
	if len(pinnedFormulas) > 0 {
		formulae, err := p.runBrewInfo(ctx, p.BrewPath(), pinnedFormulas, buildBrewEnv(os.Environ(), host.Cache))
		if err != nil {
			return nil, err
		}
		result = append(result, formulae...)
	}
	return result, nil
}

func (p *Prefix) hasPinnedFormula(formula string) (bool, error) {
	isUnsafeFormulaName := filepath.Base(formula) != formula || formula == "." || formula == ".."
	if isUnsafeFormulaName {
		return false, nil
	}
	pinnedFormulaPath := filepath.Join(p.TapDir(), "Formula", formula+".rb")
	if _, err := p.stat(pinnedFormulaPath); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("checking pinned formula %s: %w", pinnedFormulaPath, err)
	}
	return false, nil
}

func (p *Prefix) runBrewInfo(ctx context.Context, brewPath string, formulas []string, env []string) ([]brewFormula, error) {
	infoArgs := append([]string{"info", "--json=v2"}, formulas...)
	infoOut, err := p.runner.Run(ctx, Command{
		Name: brewPath,
		Args: infoArgs,
		Env:  env,
	})
	if err != nil {
		return nil, fmt.Errorf("querying formula info for lockfile: %w", err)
	}

	var parsed brewInfoResponse
	if err := json.Unmarshal(infoOut, &parsed); err != nil {
		return nil, fmt.Errorf("parsing formula info for lockfile: %w", err)
	}
	return parsed.Formulae, nil
}

func indexFormulae(formulae []brewFormula) map[string]brewFormula {
	byFormula := make(map[string]brewFormula, len(formulae)*2)
	for _, f := range formulae {
		if f.Name != "" {
			byFormula[f.Name] = f
		}
		if f.FullName != "" {
			byFormula[f.FullName] = f
		}
	}
	return byFormula
}

func buildLockfile(m *manifest.Manifest, formulae []brewFormula) (*lockfile.Lockfile, error) {
	byFormula := indexFormulae(formulae)

	lf := &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: make(map[string]lockfile.LockedPackage, len(m.Packages)),
	}
	for _, name := range slices.Sorted(maps.Keys(m.Packages)) {
		pkg := m.Packages[name]
		formula := FormulaName(name, pkg.Version)
		info, ok := byFormula[formula]
		if !ok {
			return nil, fmt.Errorf("formula %q not found in brew info output", formula)
		}

		var bottles map[string]lockfile.Bottle
		if info.Bottle.Stable != nil && len(info.Bottle.Stable.Files) > 0 {
			bottles = make(map[string]lockfile.Bottle, len(info.Bottle.Stable.Files))
			for platform, file := range info.Bottle.Stable.Files {
				bottles[platform] = lockfile.Bottle{
					URL:    file.URL,
					SHA256: file.SHA256,
				}
			}
		}

		lf.Packages[name] = lockfile.LockedPackage{
			Formula:         formula,
			Source:          pkg.Source,
			ResolvedVersion: info.Versions.Stable,
			Tap:             info.Tap,
			Bottles:         bottles,
		}
	}
	return lf, nil
}

func verifyBottleChecksums(lf *lockfile.Lockfile, formulae []brewFormula, arch string) error {
	byFormula := indexFormulae(formulae)

	for _, name := range slices.Sorted(maps.Keys(lf.Packages)) {
		locked := lf.Packages[name]
		if len(locked.Bottles) == 0 {
			continue
		}
		platform, ok := selectMacOSBottleKey(locked.Bottles, arch)
		if !ok {
			continue
		}

		info, ok := byFormula[locked.Formula]
		if !ok {
			return fmt.Errorf("formula %q not found in brew info output", locked.Formula)
		}
		expected := locked.Bottles[platform].SHA256
		if info.Bottle.Stable == nil {
			return fmt.Errorf("bottle checksum mismatch for %s (%s): expected %s, got none; run \"brewbox update %s\" to refresh %s", name, platform, expected, name, lockfile.FileName)
		}
		live, ok := info.Bottle.Stable.Files[platform]
		if !ok {
			return fmt.Errorf("bottle checksum mismatch for %s (%s): expected %s, got missing platform bottle; run \"brewbox update %s\" to refresh %s", name, platform, expected, name, lockfile.FileName)
		}
		if live.SHA256 != expected {
			return fmt.Errorf("bottle checksum mismatch for %s (%s): expected %s, got %s; run \"brewbox update %s\" to refresh %s", name, platform, expected, live.SHA256, name, lockfile.FileName)
		}
	}
	return nil
}

func resolveUpdateTargets(m *manifest.Manifest, targets []string) ([]string, error) {
	if len(targets) == 0 {
		return slices.Sorted(maps.Keys(m.Packages)), nil
	}

	selected := make(map[string]struct{}, len(targets))
	for _, target := range targets {
		if _, ok := m.Packages[target]; !ok {
			return nil, fmt.Errorf("package %q is not in %s", target, manifest.FileName)
		}
		selected[target] = struct{}{}
	}
	return slices.Sorted(maps.Keys(selected)), nil
}

func (p *Prefix) upgradeIsolated(ctx context.Context, formula string, out io.Writer) error {
	if err := p.EnsureBootstrapped(ctx, out); err != nil {
		return err
	}
	host, err := p.DetectHost(ctx)
	if err != nil {
		return err
	}

	env := buildBrewEnv(os.Environ(), host.Cache)
	if _, err := p.runner.Run(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"list", "--formula", formula},
		Env:  env,
	}); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return p.installIsolated(ctx, formula, false, out)
	}

	if err := writeStatus(out, "Upgrading %s in %s/...\n", formula, DirName); err != nil {
		return err
	}
	if err := p.runner.RunStream(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"upgrade", "--formula", formula},
		Env:  env,
	}, out); err != nil {
		return fmt.Errorf("upgrading isolated formula %s failed: %w", formula, err)
	}
	return writeStatus(out, "  isolated %s: upgraded\n", formula)
}
