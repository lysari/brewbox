package prefix

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"brewbox/internal/manifest"
)

func createFakeBootstrappedBrew(t *testing.T, projectDir string) string {
	t.Helper()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	return brewPath
}

func TestStatusBootstrappedWithPackagesAndDrift(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := createFakeBootstrappedBrew(t, projectDir)
	if err := os.MkdirAll(filepath.Join(projectDir, DirName, HostShimsDirName), 0o755); err != nil {
		t.Fatalf("MkdirAll(host-shims) failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"list", "--formula", "ripgrep"}):
					return []byte("/opt/homebrew/Cellar/ripgrep/14.0.0/bin/rg\n"), nil
				case slices.Equal(cmd.Args, []string{"list", "--formula", "fd"}):
					return nil, errors.New("not installed")
				}
			}
			if cmd.Name == brewPath {
				switch {
				case slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}):
					return []byte("jq\n"), nil
				case slices.Equal(cmd.Args, []string{"list", "--formula", "node@22"}):
					return nil, errors.New("not installed")
				case slices.Equal(cmd.Args, []string{"leaves"}):
					return []byte("zeta\njq\nalpha\n"), nil
				}
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeStrict,
		Packages: map[string]manifest.Package{
			"ripgrep": {Source: manifest.SourceHost},
			"jq":      {Source: manifest.SourceIsolated},
			"node":    {Version: "22", Source: manifest.SourceIsolated},
			"fd":      {Source: manifest.SourceHost},
		},
	}

	report, err := newTestPrefix(projectDir, runner).Status(context.Background(), m)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}

	if report.ProjectDir != projectDir || report.PrefixDir != filepath.Join(projectDir, DirName) {
		t.Errorf("dirs = (%q, %q), want (%q, %q)", report.ProjectDir, report.PrefixDir, projectDir, filepath.Join(projectDir, DirName))
	}
	if !report.Bootstrapped || !report.HostShimsExist || report.Mode != manifest.ModeStrict {
		t.Errorf("report flags = (bootstrapped=%v shims=%v mode=%q), want (true, true, strict)", report.Bootstrapped, report.HostShimsExist, report.Mode)
	}

	wantPackages := []PackageStatus{
		{Name: "fd", Formula: "fd", Source: manifest.SourceHost, Installed: false},
		{Name: "jq", Formula: "jq", Source: manifest.SourceIsolated, Installed: true},
		{Name: "node", Formula: "node@22", Source: manifest.SourceIsolated, Installed: false},
		{Name: "ripgrep", Formula: "ripgrep", Source: manifest.SourceHost, Installed: true},
	}
	if !slices.Equal(report.Packages, wantPackages) {
		t.Errorf("Packages = %+v, want %+v", report.Packages, wantPackages)
	}

	wantDrifted := []string{"alpha", "zeta"}
	if !slices.Equal(report.DriftedIsolated, wantDrifted) {
		t.Errorf("DriftedIsolated = %v, want %v", report.DriftedIsolated, wantDrifted)
	}
}

func TestStatusNotBootstrapped(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{}
	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq": {Source: manifest.SourceIsolated},
		},
	}

	report, err := newTestPrefix(projectDir, runner).Status(context.Background(), m)
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if report.Bootstrapped || report.HostShimsExist || report.Mode != manifest.ModeStrict {
		t.Errorf("report = %+v, want bootstrapped=false shims=false mode=strict", report)
	}
	if len(report.Packages) != 1 || report.Packages[0].Installed {
		t.Errorf("Packages = %+v, want 1 uninstalled isolated package", report.Packages)
	}
	if len(report.DriftedIsolated) != 0 {
		t.Errorf("DriftedIsolated = %v, want empty", report.DriftedIsolated)
	}
	if len(runner.runs) != 0 {
		t.Errorf("expected no subprocess calls when not bootstrapped and no host packages, got %d", len(runner.runs))
	}
}

func TestDoctorHealthy(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := createFakeBootstrappedBrew(t, projectDir)
	if err := os.MkdirAll(filepath.Join(projectDir, DirName, HostShimsDirName), 0o755); err != nil {
		t.Fatalf("MkdirAll(host-shims) failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"list", "--formula", "ripgrep"}):
					return []byte("ripgrep\n"), nil
				case slices.Equal(cmd.Args, []string{"deps", "jq"}):
					return []byte("oniguruma\n"), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "jq", "oniguruma"}):
					return []byte(`{"formulae":[
						{"name":"jq","bottle":{"stable":{"files":{"arm64_sonoma":{"cellar":":any"},"sonoma":{"cellar":":any"}}}}},
						{"name":"oniguruma","bottle":{"stable":{"files":{"arm64_sonoma":{"cellar":":any_skip_relocation"},"sonoma":{"cellar":":any_skip_relocation"}}}}}
					]}`), nil
				}
			}
			if cmd.Name == brewPath {
				switch {
				case slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}):
					return []byte("jq\n"), nil
				case slices.Equal(cmd.Args, []string{"leaves"}):
					return []byte("jq\n"), nil
				}
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeStrict,
		Packages: map[string]manifest.Package{
			"jq":      {Source: manifest.SourceIsolated},
			"ripgrep": {Source: manifest.SourceHost},
		},
	}

	report, err := newTestPrefix(projectDir, runner).Doctor(context.Background(), m)
	if err != nil {
		t.Fatalf("Doctor failed: %v", err)
	}
	if report.Host == nil || report.Host.BrewPath != "/opt/homebrew/bin/brew" {
		t.Errorf("Host = %+v, want /opt/homebrew/bin/brew", report.Host)
	}
	if len(report.Issues) != 0 {
		t.Errorf("Issues = %v, want none", report.Issues)
	}
	if len(report.Warnings) != 0 {
		t.Errorf("Warnings = %v, want none", report.Warnings)
	}
}

func TestDoctorReportsIssuesAndWarnings(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := createFakeBootstrappedBrew(t, projectDir)

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"list", "--formula", "postgresql@16"}):
					return nil, errors.New("missing")
				case slices.Equal(cmd.Args, []string{"deps", "python@3.12"}):
					return []byte("openssl@3\n"), nil
				case slices.Equal(cmd.Args, []string{"info", "--json=v2", "python@3.12", "openssl@3"}):
					return []byte(`{"formulae":[
						{"name":"python@3.12","bottle":{"stable":{"files":{"arm64_sonoma":{"cellar":"/opt/homebrew/Cellar"},"sonoma":{"cellar":"/usr/local/Cellar"}}}}},
						{"name":"openssl@3","bottle":{"stable":{"files":{"arm64_sonoma":{"cellar":":any"},"sonoma":{"cellar":":any"}}}}}
					]}`), nil
				}
			}
			if cmd.Name == brewPath {
				switch {
				case slices.Equal(cmd.Args, []string{"list", "--formula", "python@3.12"}):
					return nil, errors.New("missing")
				case slices.Equal(cmd.Args, []string{"leaves"}):
					return []byte("tree\n"), nil
				}
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeStrict,
		Packages: map[string]manifest.Package{
			"python":     {Version: "3.12", Source: manifest.SourceIsolated},
			"postgresql": {Version: "16", Source: manifest.SourceHost},
		},
	}

	report, err := newTestPrefix(projectDir, runner).Doctor(context.Background(), m)
	if err != nil {
		t.Fatalf("Doctor failed: %v", err)
	}

	issuesJoined := strings.Join(report.Issues, "\n")
	if !strings.Contains(issuesJoined, "python@3.12") || !strings.Contains(issuesJoined, `brewbox install`) {
		t.Errorf("Issues = %v, want missing isolated package with brewbox install hint", report.Issues)
	}
	if !strings.Contains(issuesJoined, "postgresql@16") || !strings.Contains(issuesJoined, `run "brewbox install"`) || strings.Contains(issuesJoined, "brew install postgresql@16") {
		t.Errorf("Issues = %v, want missing host package with brewbox install hint", report.Issues)
	}
	if !strings.Contains(issuesJoined, "host-shims") {
		t.Errorf("Issues = %v, want missing host-shims issue", report.Issues)
	}

	warningsJoined := strings.Join(report.Warnings, "\n")
	if !strings.Contains(warningsJoined, "tree") || !strings.Contains(warningsJoined, `brewbox clean`) {
		t.Errorf("Warnings = %v, want drifted package warning with brewbox clean hint", report.Warnings)
	}
	if !strings.Contains(warningsJoined, "python@3.12") || !strings.Contains(warningsJoined, "omitting --isolated") {
		t.Errorf("Warnings = %v, want non-relocatable warning with omitting --isolated hint", report.Warnings)
	}
}

func TestStatusPrefixState(t *testing.T) {
	bootstrapped := StatusReport{Bootstrapped: true, Packages: []PackageStatus{{Name: "jq", Source: manifest.SourceIsolated}}}
	if got := bootstrapped.PrefixState(); got != "bootstrapped" {
		t.Errorf("bootstrapped PrefixState() = %q, want bootstrapped", got)
	}

	unbootstrapped := StatusReport{Bootstrapped: false, Packages: []PackageStatus{{Name: "jq", Source: manifest.SourceIsolated}}}
	if got := unbootstrapped.PrefixState(); got != "not bootstrapped" {
		t.Errorf("unbootstrapped isolated PrefixState() = %q, want not bootstrapped", got)
	}

	hostOnly := StatusReport{Bootstrapped: false, Packages: []PackageStatus{{Name: "ripgrep", Source: manifest.SourceHost}}}
	if got := hostOnly.PrefixState(); got != "host-only" {
		t.Errorf("host-only PrefixState() = %q, want host-only", got)
	}

	empty := StatusReport{Bootstrapped: false}
	if got := empty.PrefixState(); got != "host-only" {
		t.Errorf("empty PrefixState() = %q, want host-only", got)
	}
}

func TestDoctorChecksHostShimsInRelaxedMode(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"list", "--formula", "node@22"}):
					return []byte("node@22\n"), nil
				}
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeRelaxed,
		Packages: map[string]manifest.Package{
			"node": {Version: "22", Source: manifest.SourceHost},
		},
	}

	report, err := newTestPrefix(projectDir, runner).Doctor(context.Background(), m)
	if err != nil {
		t.Fatalf("Doctor failed: %v", err)
	}
	if report.Status.PrefixState() != "host-only" {
		t.Errorf("PrefixState() = %q, want host-only", report.Status.PrefixState())
	}
	if len(report.Issues) != 1 || !strings.Contains(report.Issues[0], "host-shims") {
		t.Errorf("Issues = %v, want missing host-shims issue in relaxed mode", report.Issues)
	}
}

func TestDoctorHostUnavailableReportsIssue(t *testing.T) {
	projectDir := t.TempDir()
	p := &Prefix{
		projectDir: projectDir,
		runner:     &fakeRunner{},
		lookPath:   func(string) (string, error) { return "", errors.New("not found") },
		stat:       func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
	}
	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"ripgrep": {Source: manifest.SourceHost},
		},
	}

	report, err := p.Doctor(context.Background(), m)
	if err != nil {
		t.Fatalf("Doctor failed: %v", err)
	}
	if report.Host != nil {
		t.Errorf("Host = %+v, want nil", report.Host)
	}
	if len(report.Issues) != 2 || !strings.Contains(report.Issues[0], "host Homebrew not available") || !strings.Contains(report.Issues[1], "host-shims") {
		t.Errorf("Issues = %v, want host Homebrew unavailable and missing host-shims issues", report.Issues)
	}
}

func TestCleanPrunesDriftedAndAutoremoves(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := createFakeBootstrappedBrew(t, projectDir)

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				}
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"leaves"}) {
				return []byte("tree\njq\nfd\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			return nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq": {Source: manifest.SourceIsolated},
		},
	}

	var out bytes.Buffer
	if err := newTestPrefix(projectDir, runner).Clean(context.Background(), m, false, &out); err != nil {
		t.Fatalf("Clean failed: %v", err)
	}

	if len(runner.streams) != 3 {
		t.Fatalf("got %d RunStream calls, want 3 (uninstall fd, uninstall tree, autoremove): %+v", len(runner.streams), runner.streams)
	}
	if !slices.Equal(runner.streams[0].Args, []string{"uninstall", "--formula", "fd"}) {
		t.Errorf("stream[0] = %v, want uninstall fd", runner.streams[0].Args)
	}
	if !slices.Equal(runner.streams[1].Args, []string{"uninstall", "--formula", "tree"}) {
		t.Errorf("stream[1] = %v, want uninstall tree", runner.streams[1].Args)
	}
	if !slices.Equal(runner.streams[2].Args, []string{"autoremove"}) {
		t.Errorf("stream[2] = %v, want autoremove", runner.streams[2].Args)
	}
	if !strings.Contains(out.String(), "removed 2 drifted package(s)") {
		t.Errorf("stdout = %q, want removed 2 drifted package(s)", out.String())
	}
}

func TestCleanAlreadyCleanRunsAutoremove(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := createFakeBootstrappedBrew(t, projectDir)

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" {
				switch {
				case slices.Equal(cmd.Args, []string{"--repository"}):
					return []byte("/opt/homebrew\n"), nil
				case slices.Equal(cmd.Args, []string{"--cache"}):
					return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
				}
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"leaves"}) {
				return []byte("jq\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"jq": {Source: manifest.SourceIsolated},
		},
	}

	var out bytes.Buffer
	if err := newTestPrefix(projectDir, runner).Clean(context.Background(), m, false, &out); err != nil {
		t.Fatalf("Clean failed: %v", err)
	}
	if len(runner.streams) != 1 || !slices.Equal(runner.streams[0].Args, []string{"autoremove"}) {
		t.Errorf("streams = %+v, want only autoremove", runner.streams)
	}
	if !strings.Contains(out.String(), "no drifted packages found") {
		t.Errorf("stdout = %q, want no drifted packages found", out.String())
	}
}

func TestCleanNotBootstrapped(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{}
	var out bytes.Buffer

	if err := newTestPrefix(projectDir, runner).Clean(context.Background(), manifest.Default("app"), false, &out); err != nil {
		t.Fatalf("Clean failed: %v", err)
	}
	want := "Nothing to clean (no isolated prefix in .brewbox/). Use --reset to remove .brewbox/.\n"
	if out.String() != want {
		t.Errorf("stdout = %q, want %q", out.String(), want)
	}
	if len(runner.runs) != 0 || len(runner.streams) != 0 {
		t.Errorf("expected no commands when not bootstrapped, got runs=%d streams=%d", len(runner.runs), len(runner.streams))
	}
}

func TestCleanResetRemovesPrefixDir(t *testing.T) {
	projectDir := t.TempDir()
	createFakeBootstrappedBrew(t, projectDir)

	runner := &fakeRunner{}
	var out bytes.Buffer
	p := newTestPrefix(projectDir, runner)
	if err := p.Clean(context.Background(), manifest.Default("app"), true, &out); err != nil {
		t.Fatalf("Clean(--reset) failed: %v", err)
	}

	if _, err := os.Stat(p.Dir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".brewbox/ still exists after --reset: err=%v", err)
	}
	if !strings.Contains(out.String(), `Removed .brewbox/. Run "brewbox install" to recreate it.`) {
		t.Errorf("stdout = %q, want confirmation message", out.String())
	}
	if len(runner.runs) != 0 || len(runner.streams) != 0 {
		t.Errorf("expected no brew commands on --reset, got runs=%d streams=%d", len(runner.runs), len(runner.streams))
	}
}
