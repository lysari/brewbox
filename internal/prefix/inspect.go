package prefix

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"brewbox/internal/manifest"
)

type PackageStatus struct {
	Name      string
	Formula   string
	Source    string
	Installed bool
}

type StatusReport struct {
	ProjectDir      string
	PrefixDir       string
	Bootstrapped    bool
	Mode            string
	HostShimsExist  bool
	Packages        []PackageStatus
	DriftedIsolated []string
}

func (r *StatusReport) PrefixState() string {
	if r.Bootstrapped {
		return "bootstrapped"
	}
	for _, pkg := range r.Packages {
		if pkg.Source == manifest.SourceIsolated {
			return "not bootstrapped"
		}
	}
	return "host-only"
}

type DoctorReport struct {
	Host     *HostHomebrew
	Status   *StatusReport
	Issues   []string
	Warnings []string
}

func (p *Prefix) Status(ctx context.Context, m *manifest.Manifest) (*StatusReport, error) {
	if m == nil {
		return nil, errors.New("manifest is nil")
	}

	var host *HostHomebrew
	for _, pkg := range m.Packages {
		if pkg.Source == manifest.SourceHost {
			detected, err := p.DetectHost(ctx)
			if err != nil {
				return nil, err
			}
			host = &detected
			break
		}
	}
	return p.buildStatusReport(ctx, m, host)
}

func (p *Prefix) buildStatusReport(ctx context.Context, m *manifest.Manifest, host *HostHomebrew) (*StatusReport, error) {
	brewInfo, err := p.stat(p.BrewPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("checking %s: %w", p.BrewPath(), err)
	}
	bootstrapped := err == nil && !brewInfo.IsDir()

	shimsInfo, err := p.stat(p.HostShimsDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("checking %s: %w", p.HostShimsDir(), err)
	}
	shimsExist := err == nil && shimsInfo.IsDir()

	var isolatedEnv []string
	if bootstrapped {
		isolatedEnv = buildHostQueryEnv(os.Environ())
	}

	probe := statusProbe{
		bootstrapped: bootstrapped,
		isolatedEnv:  isolatedEnv,
		host:         host,
	}
	packages, err := p.collectPackageStatuses(ctx, m, probe)
	if err != nil {
		return nil, err
	}

	var drifted []string
	if bootstrapped {
		drifted, err = p.listDriftedIsolated(ctx, m, isolatedEnv)
		if err != nil {
			return nil, err
		}
	}

	return &StatusReport{
		ProjectDir:      p.projectDir,
		PrefixDir:       p.Dir(),
		Bootstrapped:    bootstrapped,
		Mode:            m.EffectiveMode(),
		HostShimsExist:  shimsExist,
		Packages:        packages,
		DriftedIsolated: drifted,
	}, nil
}

type statusProbe struct {
	bootstrapped bool
	isolatedEnv  []string
	host         *HostHomebrew
}

func (p *Prefix) collectPackageStatuses(ctx context.Context, m *manifest.Manifest, probe statusProbe) ([]PackageStatus, error) {
	packages := make([]PackageStatus, 0, len(m.Packages))
	for _, name := range slices.Sorted(maps.Keys(m.Packages)) {
		pkg := m.Packages[name]
		formula := FormulaName(name, pkg.Version)
		entry := PackageStatus{
			Name:    name,
			Formula: formula,
			Source:  pkg.Source,
		}

		var checkBrew string
		var checkEnv []string
		switch pkg.Source {
		case manifest.SourceIsolated:
			if probe.bootstrapped {
				checkBrew = p.BrewPath()
				checkEnv = probe.isolatedEnv
			}
		case manifest.SourceHost:
			if probe.host != nil {
				checkBrew = probe.host.BrewPath
			}
		default:
			return nil, fmt.Errorf("package %q has unsupported source %q", name, pkg.Source)
		}

		if checkBrew != "" {
			if _, err := p.runner.Run(ctx, Command{
				Name: checkBrew,
				Args: []string{"list", "--formula", formula},
				Env:  checkEnv,
			}); err == nil {
				entry.Installed = true
			} else if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}

		packages = append(packages, entry)
	}
	return packages, nil
}

func (p *Prefix) Doctor(ctx context.Context, m *manifest.Manifest) (*DoctorReport, error) {
	if m == nil {
		return nil, errors.New("manifest is nil")
	}

	report := &DoctorReport{}

	host, hostErr := p.DetectHost(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if hostErr != nil {
		report.Issues = append(report.Issues, fmt.Sprintf("host Homebrew not available: %v", hostErr))
	} else {
		report.Host = &host
	}

	status, err := p.buildStatusReport(ctx, m, report.Host)
	if err != nil {
		return nil, err
	}
	report.Status = status

	if err := p.collectDoctorFindings(ctx, report); err != nil {
		return nil, err
	}
	return report, nil
}

func (p *Prefix) collectDoctorFindings(ctx context.Context, report *DoctorReport) error {
	status := report.Status
	hasHostPackages := false
	for _, pkg := range status.Packages {
		switch pkg.Source {
		case manifest.SourceIsolated:
			if !pkg.Installed {
				report.Issues = append(report.Issues, fmt.Sprintf("isolated package %s is not installed (run \"brewbox install\")", pkg.Formula))
			}
		case manifest.SourceHost:
			hasHostPackages = true
			if report.Host != nil && !pkg.Installed {
				report.Issues = append(report.Issues, fmt.Sprintf("host package %s is not installed (run \"brewbox install\")", pkg.Formula))
			}
		}
	}

	if hasHostPackages && !status.HostShimsExist {
		report.Issues = append(report.Issues, fmt.Sprintf("host packages declared but %s/%s is missing (run \"brewbox install\")", DirName, HostShimsDirName))
	}

	if len(status.DriftedIsolated) > 0 {
		report.Warnings = append(report.Warnings, fmt.Sprintf("drifted isolated packages not in %s: %s (run \"brewbox clean\")", manifest.FileName, strings.Join(status.DriftedIsolated, ", ")))
	}

	if report.Host == nil {
		return nil
	}
	for _, pkg := range status.Packages {
		if pkg.Source != manifest.SourceIsolated {
			continue
		}
		nonRelocatable, err := p.CheckRelocatability(ctx, pkg.Formula)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || len(nonRelocatable) == 0 {
			continue
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf("isolated package %s has non-relocatable bottle(s): %s (consider switching to host source / omitting --isolated)", pkg.Formula, strings.Join(nonRelocatable, ", ")))
	}
	return nil
}

func (p *Prefix) Clean(ctx context.Context, m *manifest.Manifest, reset bool, out io.Writer) error {
	if m == nil {
		return errors.New("manifest is nil")
	}

	if reset {
		if err := os.RemoveAll(p.Dir()); err != nil {
			return fmt.Errorf("removing %s: %w", p.Dir(), err)
		}
		return writeStatus(out, "Removed %s/. Run \"brewbox install\" to recreate it.\n", DirName)
	}

	brewInfo, err := p.stat(p.BrewPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return writeStatus(out, "Nothing to clean (no isolated prefix in %s/). Use --reset to remove %s/.\n", DirName, DirName)
		}
		return fmt.Errorf("checking %s: %w", p.BrewPath(), err)
	}
	if brewInfo.IsDir() {
		return writeStatus(out, "Nothing to clean (no isolated prefix in %s/). Use --reset to remove %s/.\n", DirName, DirName)
	}

	host, err := p.DetectHost(ctx)
	if err != nil {
		return err
	}
	env := buildBrewEnv(os.Environ(), host.Cache)

	drifted, err := p.listDriftedIsolated(ctx, m, env)
	if err != nil {
		return err
	}

	for _, formula := range drifted {
		if err := writeStatus(out, "Uninstalling unused %s from %s/...\n", formula, DirName); err != nil {
			return err
		}
		if err := p.runner.RunStream(ctx, Command{
			Name: p.BrewPath(),
			Args: []string{"uninstall", "--formula", formula},
			Env:  env,
		}, out); err != nil {
			return fmt.Errorf("uninstalling drifted formula %s failed: %w", formula, err)
		}
	}

	if err := writeStatus(out, "Pruning orphaned dependencies in %s/...\n", DirName); err != nil {
		return err
	}
	if err := p.runner.RunStream(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"autoremove"},
		Env:  env,
	}, out); err != nil {
		return fmt.Errorf("running brew autoremove failed: %w", err)
	}

	if len(drifted) == 0 {
		return writeStatus(out, "Cleaned %s/ (no drifted packages found).\n", DirName)
	}
	return writeStatus(out, "Cleaned %s/ (removed %d drifted package(s)).\n", DirName, len(drifted))
}

func (p *Prefix) listDriftedIsolated(ctx context.Context, m *manifest.Manifest, env []string) ([]string, error) {
	out, err := p.runner.Run(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"leaves"},
		Env:  env,
	})
	if err != nil {
		return nil, fmt.Errorf("listing isolated leaves: %w", err)
	}

	declared := make(map[string]bool)
	for name, pkg := range m.Packages {
		if pkg.Source == manifest.SourceIsolated {
			declared[FormulaName(name, pkg.Version)] = true
		}
	}

	var drifted []string
	seen := make(map[string]bool)
	for _, line := range strings.Split(string(out), "\n") {
		formula := strings.TrimSpace(line)
		if formula == "" || declared[formula] || seen[formula] {
			continue
		}
		seen[formula] = true
		drifted = append(drifted, formula)
	}
	slices.Sort(drifted)
	return drifted, nil
}
