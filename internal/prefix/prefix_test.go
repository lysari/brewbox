package prefix

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"brewbox/internal/manifest"
)

type pipeCall struct {
	src Command
	dst Command
}

type fakeRunner struct {
	runs     []Command
	streams  []Command
	pipes    []pipeCall
	onRun    func(cmd Command) ([]byte, error)
	onStream func(cmd Command, out io.Writer) error
	onPipe   func(src, dst Command) error
}

func (f *fakeRunner) Run(_ context.Context, cmd Command) ([]byte, error) {
	f.runs = append(f.runs, cmd)
	if f.onRun != nil {
		return f.onRun(cmd)
	}
	return nil, nil
}

func (f *fakeRunner) RunStream(_ context.Context, cmd Command, out io.Writer) error {
	f.streams = append(f.streams, cmd)
	if f.onStream != nil {
		return f.onStream(cmd, out)
	}
	return nil
}

func (f *fakeRunner) Pipe(_ context.Context, src, dst Command) error {
	f.pipes = append(f.pipes, pipeCall{src: src, dst: dst})
	if f.onPipe != nil {
		return f.onPipe(src, dst)
	}
	return nil
}

func newTestPrefix(projectDir string, runner Runner) *Prefix {
	return &Prefix{
		projectDir: projectDir,
		runner:     runner,
		lookPath: func(file string) (string, error) {
			if file == "brew" {
				return "/opt/homebrew/bin/brew", nil
			}
			return "", errors.New("not found")
		},
		stat: os.Stat,
	}
}

func TestFormulaName(t *testing.T) {
	if got := FormulaName("jq", ""); got != "jq" {
		t.Errorf("FormulaName(jq, '') = %q, want jq", got)
	}
	if got := FormulaName("node", "22"); got != "node@22" {
		t.Errorf("FormulaName(node, 22) = %q, want node@22", got)
	}
	if got := FormulaName("node@22", "22"); got != "node@22" {
		t.Errorf("FormulaName(node@22, 22) = %q, want node@22", got)
	}
	if got := FormulaName("python@3.12", ""); got != "python@3.12" {
		t.Errorf("FormulaName(python@3.12, '') = %q, want python@3.12", got)
	}
}

func TestEnsureBootstrappedFresh(t *testing.T) {
	projectDir := t.TempDir()
	var out bytes.Buffer
	var sawStatusBeforePipe bool
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onPipe: func(src, dst Command) error {
			sawStatusBeforePipe = strings.Contains(out.String(), "Bootstrapping .brewbox/...\n")
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	if err := p.EnsureBootstrapped(context.Background(), &out); err != nil {
		t.Fatalf("EnsureBootstrapped failed: %v", err)
	}

	if !sawStatusBeforePipe {
		t.Errorf("expected Bootstrapping status line before Pipe ran, stdout=%q", out.String())
	}
	if out.String() != "Bootstrapping .brewbox/...\n" {
		t.Errorf("stdout = %q, want %q", out.String(), "Bootstrapping .brewbox/...\n")
	}

	stat, err := os.Stat(p.Dir())
	if err != nil || !stat.IsDir() {
		t.Fatalf("prefix dir %s missing: err=%v", p.Dir(), err)
	}

	if len(runner.pipes) != 1 {
		t.Fatalf("got %d Pipe calls, want 1", len(runner.pipes))
	}
	got := runner.pipes[0]
	wantSrc := []string{"-C", "/opt/homebrew", "archive", "HEAD", "bin", "Library"}
	wantDst := []string{"-x", "-C", p.Dir()}
	if got.src.Name != "git" || !slices.Equal(got.src.Args, wantSrc) {
		t.Errorf("pipe src = %+v, want git %v", got.src, wantSrc)
	}
	if got.dst.Name != "tar" || !slices.Equal(got.dst.Args, wantDst) {
		t.Errorf("pipe dst = %+v, want tar %v", got.dst, wantDst)
	}
}

func TestEnsureBootstrappedAlreadyPresent(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	runner := &fakeRunner{}
	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.EnsureBootstrapped(context.Background(), &out); err != nil {
		t.Fatalf("EnsureBootstrapped failed: %v", err)
	}

	if out.String() != "" {
		t.Errorf("stdout = %q, want empty when already bootstrapped", out.String())
	}
	if len(runner.runs) != 0 || len(runner.streams) != 0 || len(runner.pipes) != 0 {
		t.Errorf("expected no commands when already bootstrapped, got runs=%d streams=%d pipes=%d", len(runner.runs), len(runner.streams), len(runner.pipes))
	}
}

func TestBuildBrewEnvOverridesHomebrew7Vars(t *testing.T) {
	base := []string{
		"PATH=/usr/bin:/bin",
		"HOMEBREW_CACHE=/old/cache",
		"HOMEBREW_NO_AUTO_UPDATE=0",
	}
	got := buildBrewEnv(base, "/shared/cache")

	if !slices.Contains(got, "PATH=/usr/bin:/bin") {
		t.Errorf("buildBrewEnv dropped PATH: %v", got)
	}
	if !slices.Contains(got, "HOMEBREW_CACHE=/shared/cache") {
		t.Errorf("buildBrewEnv missing HOMEBREW_CACHE=/shared/cache: %v", got)
	}
	if !slices.Contains(got, "HOMEBREW_NO_ASK=1") {
		t.Errorf("buildBrewEnv missing HOMEBREW_NO_ASK=1: %v", got)
	}
	if !slices.Contains(got, "HOMEBREW_NO_AUTO_UPDATE=1") {
		t.Errorf("buildBrewEnv missing HOMEBREW_NO_AUTO_UPDATE=1: %v", got)
	}
	if !slices.Contains(got, "HOMEBREW_NO_ENV_HINTS=1") {
		t.Errorf("buildBrewEnv missing HOMEBREW_NO_ENV_HINTS=1: %v", got)
	}
	if !slices.Contains(got, "HOMEBREW_NO_PATH_SHADOW_CHECK=1") {
		t.Errorf("buildBrewEnv missing HOMEBREW_NO_PATH_SHADOW_CHECK=1: %v", got)
	}
	if !slices.Contains(got, "HOMEBREW_NO_INSTALL_CLEANUP=1") {
		t.Errorf("buildBrewEnv missing HOMEBREW_NO_INSTALL_CLEANUP=1: %v", got)
	}
	if slices.Contains(got, "HOMEBREW_CACHE=/old/cache") || slices.Contains(got, "HOMEBREW_NO_AUTO_UPDATE=0") {
		t.Errorf("buildBrewEnv kept overridden values: %v", got)
	}
}

func TestInstallIsolatedIdempotentAndEnv(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	hostCache := "/Users/dev/Library/Caches/Homebrew"
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte(hostCache + "\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "node@22"}) {
				return []byte(""), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "node@22"}) {
				return []byte(`{"formulae":[{"name":"node@22","bottle":{"stable":{"files":{"arm64_sequoia":{"cellar":":any"},"sequoia":{"cellar":":any"}}}}}]}`), nil
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}) {
				return []byte("jq\n"), nil
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "node@22"}) {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"install", "--formula", "--yes", "node@22"}) {
				_, err := io.WriteString(out, "==> Pouring node@22\n")
				return err
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"node": {Source: manifest.SourceIsolated, Version: "22"},
			"jq":   {Source: manifest.SourceIsolated},
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.Install(context.Background(), m, false, &out); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	wantOut := "  isolated jq: already installed\n" +
		"Installing node@22 into .brewbox/...\n" +
		"==> Pouring node@22\n" +
		"  isolated node@22: installed\n"
	if out.String() != wantOut {
		t.Errorf("stdout = %q, want %q", out.String(), wantOut)
	}

	brewRuns := 0
	for _, cmd := range runner.runs {
		if cmd.Name != brewPath {
			continue
		}
		brewRuns++
		assertHasBrewEnv(t, cmd, hostCache)
	}
	if brewRuns != 2 {
		t.Errorf("got %d quiet isolated brew Run calls (list jq, list node@22), want 2", brewRuns)
	}
	if len(runner.streams) != 1 {
		t.Fatalf("got %d RunStream calls, want 1", len(runner.streams))
	}
	assertHasBrewEnv(t, runner.streams[0], hostCache)
}

func TestInstallAutoInstallsMissingHostPackages(t *testing.T) {
	projectDir := t.TempDir()
	kegBase := t.TempDir()
	for _, name := range []string{"docker", "gh", "ripgrep"} {
		binDir := filepath.Join(kegBase, name, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatalf("MkdirAll failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(binDir, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("WriteFile failed: %v", err)
		}
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "docker"}) {
				return []byte("docker\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && len(cmd.Args) == 3 && cmd.Args[0] == "list" {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && len(cmd.Args) == 2 && cmd.Args[0] == "--prefix" {
				return []byte(filepath.Join(kegBase, cmd.Args[1]) + "\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			assertHasHostInstallEnv(t, cmd)
			_, err := io.WriteString(out, "==> Pouring "+cmd.Args[len(cmd.Args)-1]+"\n")
			return err
		},
	}

	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"ripgrep": {Source: manifest.SourceHost},
			"docker":  {Source: manifest.SourceHost},
			"gh":      {Source: manifest.SourceHost},
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.Install(context.Background(), m, false, &out); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	if len(runner.streams) != 2 {
		t.Fatalf("got %d RunStream calls, want 2 (gh, ripgrep)", len(runner.streams))
	}
	wantGH := []string{"install", "--formula", "--force-bottle", "--yes", "gh"}
	if !slices.Equal(runner.streams[0].Args, wantGH) {
		t.Errorf("first install args = %v, want %v", runner.streams[0].Args, wantGH)
	}
	wantRG := []string{"install", "--formula", "--force-bottle", "--yes", "ripgrep"}
	if !slices.Equal(runner.streams[1].Args, wantRG) {
		t.Errorf("second install args = %v, want %v", runner.streams[1].Args, wantRG)
	}
	if len(runner.pipes) != 0 {
		t.Errorf("host-only manifest should not bootstrap .brewbox/, got %d pipes", len(runner.pipes))
	}
	assertSymlinkTarget(t, filepath.Join(p.HostShimsDir(), "docker"), filepath.Join(kegBase, "docker", "bin", "docker"))
	assertSymlinkTarget(t, filepath.Join(p.HostShimsDir(), "gh"), filepath.Join(kegBase, "gh", "bin", "gh"))
	assertSymlinkTarget(t, filepath.Join(p.HostShimsDir(), "ripgrep"), filepath.Join(kegBase, "ripgrep", "bin", "ripgrep"))
}

func TestFindHostBrewFallback(t *testing.T) {
	projectDir := t.TempDir()
	fakeBin := filepath.Join(projectDir, "brew")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	fakeInfo, err := os.Stat(fakeBin)
	if err != nil {
		t.Fatalf("Stat failed: %v", err)
	}

	p := &Prefix{
		projectDir: projectDir,
		runner:     &fakeRunner{},
		lookPath: func(string) (string, error) {
			return "", errors.New("not in PATH")
		},
		stat: func(path string) (os.FileInfo, error) {
			if path == intelBrewPath {
				return fakeInfo, nil
			}
			return nil, os.ErrNotExist
		},
	}

	got, err := p.findHostBrew()
	if err != nil {
		t.Fatalf("findHostBrew failed: %v", err)
	}
	if got != intelBrewPath {
		t.Errorf("findHostBrew = %q, want %q", got, intelBrewPath)
	}
}

func TestAddIsolatedFreshAndAlreadyInstalled(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	hostCache := "/Users/dev/Library/Caches/Homebrew"

	installed := false
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte(hostCache + "\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "node@22"}) {
				return []byte(""), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "node@22"}) {
				return []byte(`{"formulae":[{"name":"node@22","bottle":{"stable":{"files":{"arm64_sequoia":{"cellar":":any"},"sequoia":{"cellar":":any"}}}}}]}`), nil
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "node@22"}) {
				if installed {
					return []byte("node@22\n"), nil
				}
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"install", "--formula", "--yes", "node@22"}) {
				installed = true
				_, err := io.WriteString(out, "==> Pouring node@22\n")
				return err
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
		onPipe: func(src, dst Command) error {
			if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
				return err
			}
			return os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755)
		},
	}

	p := newTestPrefix(projectDir, runner)
	pkg := manifest.Package{Source: manifest.SourceIsolated, Version: "22"}

	var firstOut bytes.Buffer
	if err := p.Add(context.Background(), "node", pkg, false, &firstOut); err != nil {
		t.Fatalf("first Add failed: %v", err)
	}
	wantFirstOut := "Bootstrapping .brewbox/...\n" +
		"Installing node@22 into .brewbox/...\n" +
		"==> Pouring node@22\n" +
		"  isolated node@22: installed\n"
	if firstOut.String() != wantFirstOut {
		t.Errorf("first Add stdout = %q, want %q", firstOut.String(), wantFirstOut)
	}
	if len(runner.pipes) != 1 {
		t.Errorf("got %d bootstrap pipes, want 1", len(runner.pipes))
	}
	if len(runner.streams) != 1 {
		t.Errorf("got %d RunStream calls, want 1", len(runner.streams))
	}

	var secondOut bytes.Buffer
	if err := p.Add(context.Background(), "node", pkg, false, &secondOut); err != nil {
		t.Fatalf("second Add failed: %v", err)
	}
	if secondOut.String() != "  isolated node@22: already installed\n" {
		t.Errorf("second Add stdout = %q, want %q", secondOut.String(), "  isolated node@22: already installed\n")
	}
	if len(runner.pipes) != 1 {
		t.Errorf("second Add should not re-bootstrap, got %d pipes", len(runner.pipes))
	}
	if len(runner.streams) != 1 {
		t.Errorf("second Add should not re-install, got %d streams", len(runner.streams))
	}
}

func TestAddHostPresentAndAutoInstall(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "git"}) {
				return []byte("git\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "ripgrep"}) {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			assertHasHostInstallEnv(t, cmd)
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"install", "--formula", "--force-bottle", "--yes", "ripgrep"}) {
				_, err := io.WriteString(out, "==> Pouring ripgrep\n")
				return err
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)

	var okOut bytes.Buffer
	if err := p.Add(context.Background(), "git", manifest.Package{Source: manifest.SourceHost}, false, &okOut); err != nil {
		t.Fatalf("Add(host present) failed: %v", err)
	}
	if okOut.String() != "  host git: ok\n" {
		t.Errorf("stdout = %q, want %q", okOut.String(), "  host git: ok\n")
	}

	var installOut bytes.Buffer
	if err := p.Add(context.Background(), "ripgrep", manifest.Package{Source: manifest.SourceHost}, false, &installOut); err != nil {
		t.Fatalf("Add(host missing) failed: %v", err)
	}
	wantInstallOut := "Installing ripgrep on host Homebrew...\n==> Pouring ripgrep\n  host ripgrep: installed\n"
	if installOut.String() != wantInstallOut {
		t.Errorf("stdout = %q, want %q", installOut.String(), wantInstallOut)
	}
	if len(runner.streams) != 1 {
		t.Fatalf("got %d RunStream calls, want 1", len(runner.streams))
	}
	if len(runner.pipes) != 0 {
		t.Errorf("host Add should not bootstrap .brewbox/, got %d pipes", len(runner.pipes))
	}
}

func TestRemoveIsolatedInstalled(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	hostCache := "/Users/dev/Library/Caches/Homebrew"
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte(hostCache + "\n"), nil
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}) {
				return []byte("jq\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"uninstall", "--formula", "jq"}) {
				_, err := io.WriteString(out, "Uninstalling /tmp/.brewbox/Cellar/jq...\n")
				return err
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.Remove(context.Background(), "jq", manifest.Package{Source: manifest.SourceIsolated}, &out); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	wantOut := "Uninstalling jq from .brewbox/...\n" +
		"Uninstalling /tmp/.brewbox/Cellar/jq...\n" +
		"  isolated jq: uninstalled\n"
	if out.String() != wantOut {
		t.Errorf("stdout = %q, want %q", out.String(), wantOut)
	}

	for _, cmd := range runner.runs {
		if cmd.Name == brewPath {
			assertHasBrewEnv(t, cmd, hostCache)
		}
	}
	if len(runner.streams) != 1 || !slices.Equal(runner.streams[0].Args, []string{"uninstall", "--formula", "jq"}) {
		t.Fatalf("got streams=%+v, want single brew uninstall --formula jq", runner.streams)
	}
	assertHasBrewEnv(t, runner.streams[0], hostCache)
}

func TestRemoveIsolatedNotInstalled(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}) {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.Remove(context.Background(), "jq", manifest.Package{Source: manifest.SourceIsolated}, &out); err != nil {
		t.Fatalf("Remove(not installed) failed: %v", err)
	}
	if out.String() != "  isolated jq: not installed\n" {
		t.Errorf("stdout = %q, want %q", out.String(), "  isolated jq: not installed\n")
	}
}

func TestRemoveIsolatedWithoutPrefix(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{}
	p := newTestPrefix(projectDir, runner)

	var out bytes.Buffer
	if err := p.Remove(context.Background(), "jq", manifest.Package{Source: manifest.SourceIsolated}, &out); err != nil {
		t.Fatalf("Remove(no prefix) failed: %v", err)
	}
	if out.String() != "  isolated jq: not installed\n" {
		t.Errorf("stdout = %q, want %q", out.String(), "  isolated jq: not installed\n")
	}
	if len(runner.runs) != 0 || len(runner.pipes) != 0 {
		t.Errorf("expected no commands when .brewbox/ is absent, got runs=%d pipes=%d", len(runner.runs), len(runner.pipes))
	}
}

func TestRemoveHostUntouched(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{}
	p := newTestPrefix(projectDir, runner)

	var out bytes.Buffer
	if err := p.Remove(context.Background(), "git", manifest.Package{Source: manifest.SourceHost}, &out); err != nil {
		t.Fatalf("Remove(host) failed: %v", err)
	}
	if !strings.Contains(out.String(), "git") || !strings.Contains(out.String(), "untouched") {
		t.Errorf("stdout = %q, want concise note that host package was left untouched", out.String())
	}
	if len(runner.runs) != 0 || len(runner.pipes) != 0 {
		t.Errorf("host Remove must never invoke brew, got runs=%d pipes=%d", len(runner.runs), len(runner.pipes))
	}
}

func findEnvValue(env []string, key string) (string, bool) {
	var val string
	var found bool
	for _, entry := range env {
		k, v, ok := strings.Cut(entry, "=")
		if ok && k == key {
			val = v
			found = true
		}
	}
	return val, found
}

func TestPrefixEnvFreshAndDeduplicated(t *testing.T) {
	projectDir := t.TempDir()
	p := New(projectDir)

	if got := p.BinDir(); got != filepath.Join(projectDir, DirName, "bin") {
		t.Errorf("BinDir() = %q, want %q", got, filepath.Join(projectDir, DirName, "bin"))
	}
	if got := p.SbinDir(); got != filepath.Join(projectDir, DirName, "sbin") {
		t.Errorf("SbinDir() = %q, want %q", got, filepath.Join(projectDir, DirName, "sbin"))
	}

	base := []string{
		"HOME=/Users/dev",
		"PATH=/usr/local/bin:/usr/bin:/bin",
		EnvActiveVar + "=0",
		EnvRootVar + "=/other/project",
	}
	first := p.Env(base)

	wantPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if gotPath, ok := findEnvValue(first, "PATH"); !ok || gotPath != wantPath {
		t.Errorf("first PATH = (%q, %v), want (%q, true)", gotPath, ok, wantPath)
	}
	if gotMode, ok := findEnvValue(first, EnvModeVar); !ok || gotMode != manifest.ModeStrict {
		t.Errorf("%s = (%q, %v), want (%q, true)", EnvModeVar, gotMode, ok, manifest.ModeStrict)
	}
	if gotActive, ok := findEnvValue(first, EnvActiveVar); !ok || gotActive != "1" {
		t.Errorf("%s = (%q, %v), want (1, true)", EnvActiveVar, gotActive, ok)
	}
	if gotRoot, ok := findEnvValue(first, EnvRootVar); !ok || gotRoot != projectDir {
		t.Errorf("%s = (%q, %v), want (%q, true)", EnvRootVar, gotRoot, ok, projectDir)
	}
	if !slices.Contains(first, "HOME=/Users/dev") {
		t.Errorf("Env dropped HOME: %v", first)
	}

	// Re-applying Env on top of an already-assembled env must not stack PATH entries.
	second := p.Env(first)
	if gotPath, _ := findEnvValue(second, "PATH"); gotPath != wantPath {
		t.Errorf("nested PATH = %q, want deduplicated %q", gotPath, wantPath)
	}
}

func TestPrefixEnvEmptyPath(t *testing.T) {
	projectDir := t.TempDir()
	p := New(projectDir)

	got := p.Env([]string{"USER=dev"})
	wantPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin", "/usr/sbin", "/sbin"}, string(os.PathListSeparator))
	if gotPath, ok := findEnvValue(got, "PATH"); !ok || gotPath != wantPath {
		t.Errorf("PATH = (%q, %v), want (%q, true)", gotPath, ok, wantPath)
	}
	if gotActive, _ := findEnvValue(got, EnvActiveVar); gotActive != "1" {
		t.Errorf("%s = %q, want 1", EnvActiveVar, gotActive)
	}
	if gotRoot, _ := findEnvValue(got, EnvRootVar); gotRoot != projectDir {
		t.Errorf("%s = %q, want %q", EnvRootVar, gotRoot, projectDir)
	}
}

func TestLookPathResolvesIsolatedBinaryNotOnHostPath(t *testing.T) {
	projectDir := t.TempDir()
	p := New(projectDir)

	if err := os.MkdirAll(p.BinDir(), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	toolPath := filepath.Join(p.BinDir(), "brewbox-only-tool")
	if err := os.WriteFile(toolPath, []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	env := p.Env([]string{"PATH=/usr/bin:/bin"})
	got, err := LookPath("brewbox-only-tool", env)
	if err != nil {
		t.Fatalf("LookPath(brewbox-only-tool) failed: %v", err)
	}
	if got != toolPath {
		t.Errorf("LookPath = %q, want %q", got, toolPath)
	}

	if _, err := LookPath("definitely-missing-brewbox-tool", env); !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("LookPath(missing) err = %v, want exec.ErrNotFound", err)
	}

	direct, err := LookPath(toolPath, env)
	if err != nil || direct != toolPath {
		t.Errorf("LookPath(direct) = (%q, %v), want (%q, nil)", direct, err, toolPath)
	}
}

func assertHasBrewEnv(t *testing.T, cmd Command, hostCache string) {
	t.Helper()
	hasRequiredEnv := slices.Contains(cmd.Env, "HOMEBREW_CACHE="+hostCache) &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_ASK=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_AUTO_UPDATE=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_ENV_HINTS=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_PATH_SHADOW_CHECK=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_INSTALL_CLEANUP=1")
	if !hasRequiredEnv {
		t.Errorf("command %v missing required Homebrew 7 env vars: %v", cmd.Args, cmd.Env)
	}
}

func TestStreamedCommandErrorsDoNotDuplicateOutput(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	installErr := errors.New("exit status 1")
	uninstallErr := errors.New("exit status 2")
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "badpkg"}) {
				return []byte("Error: No available formula"), errors.New("exit status 1")
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "badpkg"}) {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "stuckpkg"}) {
				return []byte("stuckpkg\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			if slices.Equal(cmd.Args, []string{"install", "--formula", "--yes", "badpkg"}) {
				if _, err := io.WriteString(out, "Error: No available formula with the name \"badpkg\".\n"); err != nil {
					return err
				}
				return installErr
			}
			if slices.Equal(cmd.Args, []string{"uninstall", "--formula", "stuckpkg"}) {
				if _, err := io.WriteString(out, "Error: Refusing to uninstall stuckpkg.\n"); err != nil {
					return err
				}
				return uninstallErr
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)

	var addOut bytes.Buffer
	err := p.Add(context.Background(), "badpkg", manifest.Package{Source: manifest.SourceIsolated}, false, &addOut)
	if !errors.Is(err, installErr) {
		t.Fatalf("Add err = %v, want wrapped %v", err, installErr)
	}
	if strings.Contains(err.Error(), "No available formula") {
		t.Errorf("Add err duplicated streamed stderr: %q", err.Error())
	}
	wantAddOut := "Installing badpkg into .brewbox/...\nError: No available formula with the name \"badpkg\".\n"
	if addOut.String() != wantAddOut {
		t.Errorf("Add stdout = %q, want %q", addOut.String(), wantAddOut)
	}

	var removeOut bytes.Buffer
	err = p.Remove(context.Background(), "stuckpkg", manifest.Package{Source: manifest.SourceIsolated}, &removeOut)
	if !errors.Is(err, uninstallErr) {
		t.Fatalf("Remove err = %v, want wrapped %v", err, uninstallErr)
	}
	if strings.Contains(err.Error(), "Refusing to uninstall") {
		t.Errorf("Remove err duplicated streamed stderr: %q", err.Error())
	}
	wantRemoveOut := "Uninstalling stuckpkg from .brewbox/...\nError: Refusing to uninstall stuckpkg.\n"
	if removeOut.String() != wantRemoveOut {
		t.Errorf("Remove stdout = %q, want %q", removeOut.String(), wantRemoveOut)
	}
}

func TestExecRunnerRunStream(t *testing.T) {
	runner := execRunner{}
	var out bytes.Buffer
	err := runner.RunStream(context.Background(), Command{
		Name: "/bin/sh",
		Args: []string{"-c", "printf 'hello stdout\\n'; printf 'hello stderr\\n' >&2"},
	}, &out)
	if err != nil {
		t.Fatalf("RunStream failed: %v", err)
	}
	if !strings.Contains(out.String(), "hello stdout\n") || !strings.Contains(out.String(), "hello stderr\n") {
		t.Errorf("RunStream output = %q, want both stdout and stderr", out.String())
	}

	if err := runner.RunStream(context.Background(), Command{
		Name: "/bin/sh",
		Args: []string{"-c", "printf 'discarded\\n'"},
	}, nil); err != nil {
		t.Fatalf("RunStream(nil out) failed: %v", err)
	}
}

func TestSyncHostShimsStrictAndRelaxed(t *testing.T) {
	projectDir := t.TempDir()
	kegBase := t.TempDir()

	gitKeg := filepath.Join(kegBase, "git")
	if err := os.MkdirAll(filepath.Join(gitKeg, "bin", "subdir"), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(gitKeg, "sbin"), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	gitBin := filepath.Join(gitKeg, "bin", "git")
	if err := os.WriteFile(gitBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(git) failed: %v", err)
	}
	if err := os.Symlink(gitBin, filepath.Join(gitKeg, "bin", "git-alias")); err != nil {
		t.Fatalf("Symlink(git-alias) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(gitKeg, "bin", "README.txt"), []byte("doc\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(README) failed: %v", err)
	}
	gitDaemon := filepath.Join(gitKeg, "sbin", "git-daemon")
	if err := os.WriteFile(gitDaemon, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(git-daemon) failed: %v", err)
	}

	rgKeg := filepath.Join(kegBase, "ripgrep")
	if err := os.MkdirAll(filepath.Join(rgKeg, "bin"), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	rgBin := filepath.Join(rgKeg, "bin", "rg")
	if err := os.WriteFile(rgBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(rg) failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--prefix", "git"}) {
				return []byte(gitKeg + "\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--prefix", "ripgrep"}) {
				return []byte(rgKeg + "\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	strictManifest := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeStrict,
		Packages: map[string]manifest.Package{
			"git":     {Source: manifest.SourceHost},
			"ripgrep": {Source: manifest.SourceHost},
			"jq":      {Source: manifest.SourceIsolated},
		},
	}

	if err := p.SyncHostShims(context.Background(), strictManifest); err != nil {
		t.Fatalf("SyncHostShims(strict) failed: %v", err)
	}

	shimsDir := p.HostShimsDir()
	assertSymlinkTarget(t, filepath.Join(shimsDir, "git"), gitBin)
	assertSymlinkTarget(t, filepath.Join(shimsDir, "git-alias"), filepath.Join(gitKeg, "bin", "git-alias"))
	assertSymlinkTarget(t, filepath.Join(shimsDir, "git-daemon"), gitDaemon)
	assertSymlinkTarget(t, filepath.Join(shimsDir, "rg"), rgBin)

	if _, err := os.Lstat(filepath.Join(shimsDir, "README.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("non-executable README.txt should not be shimmed, lstat err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(shimsDir, "subdir")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("directory subdir should not be shimmed, lstat err=%v", err)
	}

	// Removing ripgrep from the manifest and re-syncing must remove stale rg shim.
	delete(strictManifest.Packages, "ripgrep")
	if err := p.SyncHostShims(context.Background(), strictManifest); err != nil {
		t.Fatalf("SyncHostShims(resync) failed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(shimsDir, "rg")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("stale shim rg should be removed on re-sync, lstat err=%v", err)
	}
	if _, err := os.Lstat(filepath.Join(shimsDir, "git")); err != nil {
		t.Errorf("remaining shim git missing after re-sync: %v", err)
	}

	// Switching to relaxed mode still syncs host-shims/ so keg-only versioned
	// formulas remain on PATH.
	strictManifest.Mode = manifest.ModeRelaxed
	if err := p.SyncHostShims(context.Background(), strictManifest); err != nil {
		t.Fatalf("SyncHostShims(relaxed) failed: %v", err)
	}
	assertSymlinkTarget(t, filepath.Join(shimsDir, "git"), gitBin)
}

func TestEnvForModeStrictAndRelaxed(t *testing.T) {
	projectDir := t.TempDir()
	p := New(projectDir)

	base := []string{
		"HOME=/Users/dev",
		"PATH=/opt/homebrew/bin:/opt/homebrew/sbin:/usr/local/bin:/usr/local/sbin:/usr/bin:/bin:/usr/bin",
		EnvModeVar + "=relaxed",
	}

	strictEnv := p.EnvForMode(base, manifest.ModeStrict)
	wantStrictPath := strings.Join([]string{
		p.BinDir(),
		p.SbinDir(),
		p.HostShimsDir(),
		"/usr/bin",
		"/bin",
	}, string(os.PathListSeparator))
	if gotPath, ok := findEnvValue(strictEnv, "PATH"); !ok || gotPath != wantStrictPath {
		t.Errorf("strict PATH = (%q, %v), want (%q, true)", gotPath, ok, wantStrictPath)
	}
	if gotMode, ok := findEnvValue(strictEnv, EnvModeVar); !ok || gotMode != manifest.ModeStrict {
		t.Errorf("%s = (%q, %v), want (%q, true)", EnvModeVar, gotMode, ok, manifest.ModeStrict)
	}

	// Re-applying strict EnvForMode must remain deduplicated.
	strictAgain := p.EnvForMode(strictEnv, manifest.ModeStrict)
	if gotPath, _ := findEnvValue(strictAgain, "PATH"); gotPath != wantStrictPath {
		t.Errorf("re-applied strict PATH = %q, want %q", gotPath, wantStrictPath)
	}

	// Strict mode falls back to macOS system dirs if no non-Homebrew dirs remain.
	brewOnlyEnv := p.EnvForMode([]string{"PATH=/opt/homebrew/bin:/usr/local/bin"}, manifest.ModeStrict)
	wantFallbackPath := strings.Join([]string{
		p.BinDir(),
		p.SbinDir(),
		p.HostShimsDir(),
		"/usr/bin",
		"/bin",
		"/usr/sbin",
		"/sbin",
	}, string(os.PathListSeparator))
	if gotPath, _ := findEnvValue(brewOnlyEnv, "PATH"); gotPath != wantFallbackPath {
		t.Errorf("strict fallback PATH = %q, want %q", gotPath, wantFallbackPath)
	}

	// Relaxed mode preserves global Homebrew dirs, includes host-shims after bin/sbin,
	// and sets BREWBOX_MODE=relaxed.
	relaxedEnv := p.EnvForMode(base, manifest.ModeRelaxed)
	wantRelaxedPath := strings.Join([]string{
		p.BinDir(),
		p.SbinDir(),
		p.HostShimsDir(),
		"/opt/homebrew/bin",
		"/opt/homebrew/sbin",
		"/usr/local/bin",
		"/usr/local/sbin",
		"/usr/bin",
		"/bin",
		"/usr/bin",
	}, string(os.PathListSeparator))
	if gotPath, _ := findEnvValue(relaxedEnv, "PATH"); gotPath != wantRelaxedPath {
		t.Errorf("relaxed PATH = %q, want %q", gotPath, wantRelaxedPath)
	}
	if gotMode, ok := findEnvValue(relaxedEnv, EnvModeVar); !ok || gotMode != manifest.ModeRelaxed {
		t.Errorf("%s = (%q, %v), want (%q, true)", EnvModeVar, gotMode, ok, manifest.ModeRelaxed)
	}

	// Empty mode defaults to strict.
	defaultEnv := p.EnvForMode(base, "")
	if gotMode, _ := findEnvValue(defaultEnv, EnvModeVar); gotMode != manifest.ModeStrict {
		t.Errorf("empty mode %s = %q, want %q", EnvModeVar, gotMode, manifest.ModeStrict)
	}
	if gotPath, _ := findEnvValue(defaultEnv, "PATH"); gotPath != wantStrictPath {
		t.Errorf("empty mode PATH = %q, want %q", gotPath, wantStrictPath)
	}
}

func assertSymlinkTarget(t *testing.T, linkPath, wantTarget string) {
	t.Helper()
	gotTarget, err := os.Readlink(linkPath)
	if err != nil {
		t.Fatalf("Readlink(%s) failed: %v", linkPath, err)
	}
	if gotTarget != wantTarget {
		t.Errorf("shim %s -> %q, want %q", linkPath, gotTarget, wantTarget)
	}
}

func assertHasHostQueryEnv(t *testing.T, cmd Command) {
	t.Helper()
	if !slices.Contains(cmd.Env, "HOMEBREW_NO_AUTO_UPDATE=1") || !slices.Contains(cmd.Env, "HOMEBREW_NO_ENV_HINTS=1") {
		t.Errorf("command %v missing quiet host query env vars: %v", cmd.Args, cmd.Env)
	}
}

func assertHasHostInstallEnv(t *testing.T, cmd Command) {
	t.Helper()
	hasRequired := slices.Contains(cmd.Env, "HOMEBREW_NO_ASK=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_AUTO_UPDATE=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_ENV_HINTS=1") &&
		slices.Contains(cmd.Env, "HOMEBREW_NO_INSTALL_CLEANUP=1")
	if !hasRequired {
		t.Errorf("command %v missing required host install env vars: %v", cmd.Args, cmd.Env)
	}
}

func TestCheckRelocatabilityAllRelocatable(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "jq"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte("oniguruma\noniguruma\n\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "jq", "oniguruma"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte(`{
					"formulae": [
						{
							"name": "jq",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": ":any"},
										"sequoia": {"cellar": ":any"},
										"x86_64_linux": {"cellar": "/home/linuxbrew/.linuxbrew/Cellar"}
									}
								}
							}
						},
						{
							"name": "oniguruma",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": ":any_skip_relocation"},
										"sequoia": {"cellar": ":any_skip_relocation"}
									}
								}
							}
						}
					]
				}`), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	got, err := p.CheckRelocatability(context.Background(), "jq")
	if err != nil {
		t.Fatalf("CheckRelocatability failed: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("CheckRelocatability(jq) = %v, want empty", got)
	}
}

func TestCheckRelocatabilityDirectNonRelocatable(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "git"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte("pcre2\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "git", "pcre2"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte(`{
					"formulae": [
						{
							"name": "git",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": "/opt/homebrew/Cellar"},
										"sequoia": {"cellar": "/usr/local/Cellar"}
									}
								}
							}
						},
						{
							"name": "pcre2",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": ":any"},
										"sequoia": {"cellar": ":any"}
									}
								}
							}
						}
					]
				}`), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	got, err := p.CheckRelocatability(context.Background(), "git")
	if err != nil {
		t.Fatalf("CheckRelocatability failed: %v", err)
	}
	if !slices.Equal(got, []string{"git"}) {
		t.Errorf("CheckRelocatability(git) = %v, want [git]", got)
	}
}

func TestCheckRelocatabilityTransitiveAndOrdering(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "node@22"}) {
				return []byte("openssl@3\nicu4c\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "node@22", "openssl@3", "icu4c"}) {
				return []byte(`{
					"formulae": [
						{
							"name": "node@22",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": ":any"},
										"sequoia": {"cellar": ":any"}
									}
								}
							}
						},
						{
							"name": "openssl@3",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": "/opt/homebrew/Cellar"},
										"sequoia": {"cellar": "/usr/local/Cellar"}
									}
								}
							}
						},
						{
							"name": "icu4c",
							"bottle": {
								"stable": {
									"files": {
										"arm64_sequoia": {"cellar": ":any_skip_relocation"},
										"sequoia": {"cellar": ":any_skip_relocation"}
									}
								}
							}
						}
					]
				}`), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "mytool"}) {
				return []byte("zlib-dep\na-dep\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "mytool", "zlib-dep", "a-dep"}) {
				return []byte(`{
					"formulae": [
						{"name": "zlib-dep", "bottle": {}},
						{"name": "mytool", "bottle": {"stable": {"files": {"arm64_sequoia": {"cellar": "/opt/homebrew/Cellar"}, "sequoia": {"cellar": "/usr/local/Cellar"}}}}},
						{"name": "a-dep", "bottle": {"stable": {"files": {"x86_64_linux": {"cellar": ":any"}}}}}
					]
				}`), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	got, err := p.CheckRelocatability(context.Background(), "node@22")
	if err != nil {
		t.Fatalf("CheckRelocatability(node@22) failed: %v", err)
	}
	if !slices.Equal(got, []string{"openssl@3"}) {
		t.Errorf("CheckRelocatability(node@22) = %v, want [openssl@3]", got)
	}

	gotOrdered, err := p.CheckRelocatability(context.Background(), "mytool")
	if err != nil {
		t.Fatalf("CheckRelocatability(mytool) failed: %v", err)
	}
	wantOrdered := []string{"mytool", "a-dep", "zlib-dep"}
	if !slices.Equal(gotOrdered, wantOrdered) {
		t.Errorf("CheckRelocatability(mytool) = %v, want %v", gotOrdered, wantOrdered)
	}
}

func TestSelectMacOSBottleByArch(t *testing.T) {
	files := map[string]brewBottleFile{
		"arm64_sequoia": {Cellar: ":any"},
		"sequoia":       {Cellar: "/usr/local/Cellar"},
		"x86_64_linux":  {Cellar: ":any_skip_relocation"},
	}
	if b, ok := selectMacOSBottle(files, "arm64"); !ok || b.Cellar != ":any" {
		t.Errorf("selectMacOSBottle(arm64) = (%+v, %v), want :any", b, ok)
	}
	if b, ok := selectMacOSBottle(files, "amd64"); !ok || b.Cellar != "/usr/local/Cellar" {
		t.Errorf("selectMacOSBottle(amd64) = (%+v, %v), want /usr/local/Cellar", b, ok)
	}

	allOnly := map[string]brewBottleFile{
		"all":          {Cellar: ":any_skip_relocation"},
		"x86_64_linux": {Cellar: "/home/linuxbrew/.linuxbrew/Cellar"},
	}
	if b, ok := selectMacOSBottle(allOnly, "arm64"); !ok || b.Cellar != ":any_skip_relocation" {
		t.Errorf("selectMacOSBottle(fallback arm64) = (%+v, %v), want :any_skip_relocation", b, ok)
	}

	linuxOnly := map[string]brewBottleFile{
		"x86_64_linux": {Cellar: ":any"},
	}
	if _, ok := selectMacOSBottle(linuxOnly, "arm64"); ok {
		t.Error("selectMacOSBottle(linuxOnly) = ok, want false")
	}
}

func TestIsolatedSourceBuildGuardInAddAndInstall(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "git"}) {
				return []byte(""), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "git"}) {
				return []byte(`{"formulae":[{"name":"git","bottle":{"stable":{"files":{"arm64_sequoia":{"cellar":"/opt/homebrew/Cellar"},"sequoia":{"cellar":"/usr/local/Cellar"}}}}}]}`), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "node@22"}) {
				return []byte("openssl@3\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"info", "--json=v2", "node@22", "openssl@3"}) {
				return []byte(`{"formulae":[{"name":"node@22","bottle":{"stable":{"files":{"arm64_sequoia":{"cellar":":any"},"sequoia":{"cellar":":any"}}}}},{"name":"openssl@3","bottle":{"stable":{"files":{"arm64_sequoia":{"cellar":"/opt/homebrew/Cellar"},"sequoia":{"cellar":"/usr/local/Cellar"}}}}}]}`), nil
			}
			if cmd.Name == brewPath && len(cmd.Args) == 3 && cmd.Args[0] == "list" {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, w io.Writer) error {
			_, err := io.WriteString(w, "==> Installing\n")
			return err
		},
		onPipe: func(src, dst Command) error {
			if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
				return err
			}
			return os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755)
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer

	// Add refuses direct non-relocatable formula without bootstrapping or installing.
	err := p.Add(context.Background(), "git", manifest.Package{Source: manifest.SourceIsolated}, false, &out)
	var nonRelocErr *NonRelocatableFormulaError
	if !errors.As(err, &nonRelocErr) {
		t.Fatalf("Add(git) err = %v, want *NonRelocatableFormulaError", err)
	}
	if !strings.Contains(err.Error(), "git has a non-relocatable bottle") || !strings.Contains(err.Error(), "--allow-source-build") || !strings.Contains(err.Error(), "host") {
		t.Errorf("Add(git) err = %q, want actionable host / --allow-source-build guidance", err.Error())
	}
	if len(runner.pipes) != 0 || len(runner.streams) != 0 {
		t.Fatalf("Add(git) should not bootstrap or install when refused, pipes=%d streams=%d", len(runner.pipes), len(runner.streams))
	}

	// Install refuses transitive non-relocatable dependency without allowSourceBuild.
	m := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Packages: map[string]manifest.Package{
			"node": {Source: manifest.SourceIsolated, Version: "22"},
		},
	}
	err = p.Install(context.Background(), m, false, &out)
	if !errors.As(err, &nonRelocErr) {
		t.Fatalf("Install(node@22) err = %v, want *NonRelocatableFormulaError", err)
	}
	if !strings.Contains(err.Error(), "node@22 has a non-relocatable dependency (openssl@3)") {
		t.Errorf("Install(node@22) err = %q, want dependency mention", err.Error())
	}
	if len(runner.streams) != 0 {
		t.Fatalf("Install(node@22) should not install when refused, streams=%d", len(runner.streams))
	}

	// Passing allowSourceBuild=true bypasses the guard and installs.
	if err := p.Add(context.Background(), "git", manifest.Package{Source: manifest.SourceIsolated}, true, &out); err != nil {
		t.Fatalf("Add(git, allowSourceBuild=true) failed: %v", err)
	}
	if len(runner.streams) != 1 {
		t.Fatalf("got %d streams after Add(allowSourceBuild=true), want 1", len(runner.streams))
	}
	if err := p.Install(context.Background(), m, true, &out); err != nil {
		t.Fatalf("Install(node@22, allowSourceBuild=true) failed: %v", err)
	}
	if len(runner.streams) != 2 {
		t.Fatalf("got %d streams after Install(allowSourceBuild=true), want 2", len(runner.streams))
	}
}

func TestAddIsolatedProceedsWhenRelocatabilityCheckFails(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "jq"}) {
				return []byte("Error: offline"), errors.New("exit status 1")
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "jq"}) {
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"install", "--formula", "--yes", "jq"}) {
				_, err := io.WriteString(out, "==> Pouring jq\n")
				return err
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.Add(context.Background(), "jq", manifest.Package{Source: manifest.SourceIsolated}, false, &out); err != nil {
		t.Fatalf("Add(jq) failed when CheckRelocatability errored: %v", err)
	}
	if strings.Contains(out.String(), "Warning:") {
		t.Errorf("unexpected warning when CheckRelocatability failed: %q", out.String())
	}
	if len(runner.streams) != 1 {
		t.Fatalf("got %d RunStream calls, want 1", len(runner.streams))
	}
}

func TestAddHostSkipsRelocatabilityCheck(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "git"}) {
				return []byte("git\n"), nil
			}
			t.Fatalf("unexpected Run command (host Add must not call deps/info): %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.Add(context.Background(), "git", manifest.Package{Source: manifest.SourceHost}, false, &out); err != nil {
		t.Fatalf("Add(host) failed: %v", err)
	}
	for _, cmd := range runner.runs {
		if len(cmd.Args) > 0 && (cmd.Args[0] == "deps" || cmd.Args[0] == "info") {
			t.Errorf("host Add unexpectedly called %v", cmd.Args)
		}
	}
}

func TestEnvForManifestInjectsOverridesAndKeepsAuthoritativeVars(t *testing.T) {
	projectDir := t.TempDir()
	p := New(projectDir)

	base := []string{
		"HOME=/Users/dev",
		"APP_ENV=host",
		"PATH=/opt/homebrew/bin:/usr/bin:/bin",
		EnvActiveVar + "=0",
		EnvRootVar + "=/other",
		EnvModeVar + "=strict",
	}

	relaxed := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeRelaxed,
		Env: map[string]string{
			"APP_ENV":    "dev",
			"EXTRA_FLAG": "on",
			"PATH":       "/evil/bin",
			EnvActiveVar: "0",
			EnvRootVar:   "/evil/root",
			EnvModeVar:   manifest.ModeStrict,
		},
	}

	gotRelaxed := p.EnvForManifest(base, relaxed)
	if val, ok := findEnvValue(gotRelaxed, "APP_ENV"); !ok || val != "dev" {
		t.Errorf("relaxed APP_ENV = (%q, %v), want (dev, true)", val, ok)
	}
	if slices.Contains(gotRelaxed, "APP_ENV=host") {
		t.Errorf("relaxed env kept overridden APP_ENV=host: %v", gotRelaxed)
	}
	if val, ok := findEnvValue(gotRelaxed, "EXTRA_FLAG"); !ok || val != "on" {
		t.Errorf("relaxed EXTRA_FLAG = (%q, %v), want (on, true)", val, ok)
	}
	if !slices.Contains(gotRelaxed, "HOME=/Users/dev") {
		t.Errorf("relaxed env dropped HOME: %v", gotRelaxed)
	}
	wantRelaxedPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/opt/homebrew/bin", "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if val, ok := findEnvValue(gotRelaxed, "PATH"); !ok || val != wantRelaxedPath {
		t.Errorf("relaxed PATH = (%q, %v), want (%q, true)", val, ok, wantRelaxedPath)
	}
	if val, _ := findEnvValue(gotRelaxed, EnvActiveVar); val != "1" {
		t.Errorf("relaxed %s = %q, want 1", EnvActiveVar, val)
	}
	if val, _ := findEnvValue(gotRelaxed, EnvRootVar); val != projectDir {
		t.Errorf("relaxed %s = %q, want %q", EnvRootVar, val, projectDir)
	}
	if val, _ := findEnvValue(gotRelaxed, EnvModeVar); val != manifest.ModeRelaxed {
		t.Errorf("relaxed %s = %q, want %q", EnvModeVar, val, manifest.ModeRelaxed)
	}

	strict := &manifest.Manifest{
		Version: manifest.CurrentVersion,
		Mode:    manifest.ModeStrict,
		Env: map[string]string{
			"APP_ENV":  "staging",
			"PATH":     "/evil/bin",
			EnvModeVar: manifest.ModeRelaxed,
		},
	}

	gotStrict := p.EnvForManifest(base, strict)
	if val, ok := findEnvValue(gotStrict, "APP_ENV"); !ok || val != "staging" {
		t.Errorf("strict APP_ENV = (%q, %v), want (staging, true)", val, ok)
	}
	wantStrictPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if val, ok := findEnvValue(gotStrict, "PATH"); !ok || val != wantStrictPath {
		t.Errorf("strict PATH = (%q, %v), want (%q, true)", val, ok, wantStrictPath)
	}
	if val, _ := findEnvValue(gotStrict, EnvActiveVar); val != "1" {
		t.Errorf("strict %s = %q, want 1", EnvActiveVar, val)
	}
	if val, _ := findEnvValue(gotStrict, EnvRootVar); val != projectDir {
		t.Errorf("strict %s = %q, want %q", EnvRootVar, val, projectDir)
	}
	if val, _ := findEnvValue(gotStrict, EnvModeVar); val != manifest.ModeStrict {
		t.Errorf("strict %s = %q, want %q", EnvModeVar, val, manifest.ModeStrict)
	}

	gotNil := p.EnvForManifest(base, nil)
	if val, _ := findEnvValue(gotNil, EnvModeVar); val != manifest.ModeStrict {
		t.Errorf("nil manifest %s = %q, want %q", EnvModeVar, val, manifest.ModeStrict)
	}
}

func assertNoBrewboxDir(t *testing.T, projectDir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(projectDir, DirName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected no %s/ directory in %s, stat err=%v", DirName, projectDir, err)
	}
}

func TestIsHostFormulaInstalled(t *testing.T) {
	projectDir := t.TempDir()
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "php@8.3"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte("php@8.3\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "node@18"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte("Error: No such keg"), errors.New("exit status 1")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)

	installed, err := p.IsHostFormulaInstalled(context.Background(), "php@8.3")
	if err != nil || !installed {
		t.Fatalf("IsHostFormulaInstalled(php@8.3) = (%v, %v), want (true, nil)", installed, err)
	}

	installed, err = p.IsHostFormulaInstalled(context.Background(), "node@18")
	if err != nil || installed {
		t.Fatalf("IsHostFormulaInstalled(node@18) = (%v, %v), want (false, nil)", installed, err)
	}

	if _, err := p.IsHostFormulaInstalled(context.Background(), "  "); err == nil {
		t.Error("IsHostFormulaInstalled(empty) = nil, want error")
	}

	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.IsHostFormulaInstalled(cancelledCtx, "node@18"); !errors.Is(err, context.Canceled) {
		t.Errorf("IsHostFormulaInstalled(cancelled) err = %v, want context.Canceled", err)
	}

	assertNoBrewboxDir(t, projectDir)
}

func TestInstallHostFormula(t *testing.T) {
	projectDir := t.TempDir()
	installErr := errors.New("exit status 1")
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, out io.Writer) error {
			assertHasHostInstallEnv(t, cmd)
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"install", "--formula", "--force-bottle", "--yes", "node@20"}) {
				_, err := io.WriteString(out, "==> Pouring node@20\n")
				return err
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"install", "--formula", "--force-bottle", "--yes", "missing"}) {
				return installErr
			}
			t.Fatalf("unexpected RunStream command: %+v", cmd)
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	if err := p.InstallHostFormula(context.Background(), "node@20", &out); err != nil {
		t.Fatalf("InstallHostFormula(node@20) failed: %v", err)
	}
	if out.String() != "==> Pouring node@20\n" {
		t.Errorf("stdout = %q, want %q", out.String(), "==> Pouring node@20\n")
	}

	if err := p.InstallHostFormula(context.Background(), "missing", &out); !errors.Is(err, installErr) {
		t.Errorf("InstallHostFormula(missing) err = %v, want wrapped %v", err, installErr)
	}

	if err := p.InstallHostFormula(context.Background(), "", &out); err == nil {
		t.Error("InstallHostFormula(empty) = nil, want error")
	}

	assertNoBrewboxDir(t, projectDir)
}

func TestInstalledHostFormulas(t *testing.T) {
	projectDir := t.TempDir()
	listErr := errors.New("exit status 1")
	failList := false
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"list", "--formula", "-1"}) {
				assertHasHostQueryEnv(t, cmd)
				if failList {
					return nil, listErr
				}
				return []byte("php@8.3\nnode@20\n\npython@3.12\nnode@20\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	got, err := p.InstalledHostFormulas(context.Background())
	if err != nil {
		t.Fatalf("InstalledHostFormulas failed: %v", err)
	}
	want := []string{"node@20", "php@8.3", "python@3.12"}
	if !slices.Equal(got, want) {
		t.Errorf("InstalledHostFormulas() = %v, want %v", got, want)
	}

	failList = true
	if _, err := p.InstalledHostFormulas(context.Background()); !errors.Is(err, listErr) {
		t.Errorf("InstalledHostFormulas(error) err = %v, want wrapped %v", err, listErr)
	}

	assertNoBrewboxDir(t, projectDir)
}

func TestLinkHostFormulasPrecedenceAndNoBrewboxDir(t *testing.T) {
	projectDir := t.TempDir()
	kegBase := t.TempDir()
	shimsDir := filepath.Join(t.TempDir(), "shims")

	pyKeg := filepath.Join(kegBase, "python@3.12")
	if err := os.MkdirAll(filepath.Join(pyKeg, "bin"), 0o755); err != nil {
		t.Fatalf("MkdirAll(bin) failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(pyKeg, "sbin"), 0o755); err != nil {
		t.Fatalf("MkdirAll(sbin) failed: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(pyKeg, "libexec", "bin"), 0o755); err != nil {
		t.Fatalf("MkdirAll(libexec/bin) failed: %v", err)
	}

	binShared := filepath.Join(pyKeg, "bin", "python3")
	sbinShared := filepath.Join(pyKeg, "sbin", "python3")
	libexecShared := filepath.Join(pyKeg, "libexec", "bin", "python3")
	sbinOnly := filepath.Join(pyKeg, "sbin", "py-daemon")
	libexecShadowedBySbin := filepath.Join(pyKeg, "libexec", "bin", "py-daemon")
	libexecPython := filepath.Join(pyKeg, "libexec", "bin", "python")
	libexecPip := filepath.Join(pyKeg, "libexec", "bin", "pip")
	if err := os.WriteFile(binShared, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", binShared, err)
	}
	if err := os.WriteFile(sbinShared, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", sbinShared, err)
	}
	if err := os.WriteFile(libexecShared, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", libexecShared, err)
	}
	if err := os.WriteFile(sbinOnly, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", sbinOnly, err)
	}
	if err := os.WriteFile(libexecShadowedBySbin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", libexecShadowedBySbin, err)
	}
	if err := os.WriteFile(libexecPython, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", libexecPython, err)
	}
	if err := os.WriteFile(libexecPip, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", libexecPip, err)
	}
	if err := os.WriteFile(filepath.Join(pyKeg, "libexec", "bin", "notes.txt"), []byte("doc\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(notes.txt) failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--prefix", "python@3.12"}) {
				assertHasHostQueryEnv(t, cmd)
				return []byte(pyKeg + "\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)

	if err := p.LinkHostFormulas(context.Background(), nil, shimsDir); err != nil {
		t.Fatalf("LinkHostFormulas(empty formulas) failed: %v", err)
	}
	if len(runner.runs) != 0 {
		t.Errorf("LinkHostFormulas(empty formulas) ran %d commands, want 0", len(runner.runs))
	}

	if err := p.LinkHostFormulas(context.Background(), []string{"python@3.12"}, shimsDir); err != nil {
		t.Fatalf("LinkHostFormulas failed: %v", err)
	}

	assertSymlinkTarget(t, filepath.Join(shimsDir, "python3"), binShared)
	assertSymlinkTarget(t, filepath.Join(shimsDir, "py-daemon"), sbinOnly)
	assertSymlinkTarget(t, filepath.Join(shimsDir, "python"), libexecPython)
	assertSymlinkTarget(t, filepath.Join(shimsDir, "pip"), libexecPip)
	if _, err := os.Lstat(filepath.Join(shimsDir, "notes.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("non-executable notes.txt should not be shimmed, lstat err=%v", err)
	}

	if err := p.LinkHostFormulas(context.Background(), []string{"python@3.12"}, ""); err == nil {
		t.Error("LinkHostFormulas(empty shimsDir) = nil, want error")
	}
	if err := p.LinkHostFormulas(context.Background(), []string{""}, shimsDir); err == nil {
		t.Error("LinkHostFormulas(empty formula) = nil, want error")
	}

	assertNoBrewboxDir(t, projectDir)
}

func TestPrependShimsEnv(t *testing.T) {
	shimsDir := "/tmp/brewbox-shims-123"
	base := []string{
		"HOME=/Users/dev",
		"PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin",
	}

	got := PrependShimsEnv(base, shimsDir)
	wantPath := strings.Join([]string{shimsDir, "/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if gotPath, ok := findEnvValue(got, "PATH"); !ok || gotPath != wantPath {
		t.Errorf("PATH = (%q, %v), want (%q, true)", gotPath, ok, wantPath)
	}
	if !slices.Contains(got, "HOME=/Users/dev") {
		t.Errorf("PrependShimsEnv dropped HOME: %v", got)
	}
	if _, ok := findEnvValue(got, EnvActiveVar); ok {
		t.Errorf("PrependShimsEnv unexpectedly set %s", EnvActiveVar)
	}
	if _, ok := findEnvValue(got, EnvRootVar); ok {
		t.Errorf("PrependShimsEnv unexpectedly set %s", EnvRootVar)
	}
	if _, ok := findEnvValue(got, EnvModeVar); ok {
		t.Errorf("PrependShimsEnv unexpectedly set %s", EnvModeVar)
	}

	// Re-applying with the same shimsDir must deduplicate.
	again := PrependShimsEnv(got, shimsDir)
	if gotPath, _ := findEnvValue(again, "PATH"); gotPath != wantPath {
		t.Errorf("re-applied PATH = %q, want deduplicated %q", gotPath, wantPath)
	}

	// Missing PATH produces PATH=shimsDir.
	noPath := PrependShimsEnv([]string{"USER=dev"}, shimsDir)
	if gotPath, ok := findEnvValue(noPath, "PATH"); !ok || gotPath != shimsDir {
		t.Errorf("empty PATH result = (%q, %v), want (%q, true)", gotPath, ok, shimsDir)
	}

	// Empty shimsDir returns an unchanged copy.
	unchanged := PrependShimsEnv(base, "")
	if !slices.Equal(unchanged, base) {
		t.Errorf("PrependShimsEnv(empty) = %v, want %v", unchanged, base)
	}
}
