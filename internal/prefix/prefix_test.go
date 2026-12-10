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
	if err := p.Install(context.Background(), m, &out); err != nil {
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

func TestInstallAggregatesMissingHostPackages(t *testing.T) {
	projectDir := t.TempDir()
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
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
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
	err := p.Install(context.Background(), m, &out)
	if err == nil {
		t.Fatal("Install succeeded, want MissingHostPackagesError")
	}

	var missingErr *MissingHostPackagesError
	if !errors.As(err, &missingErr) {
		t.Fatalf("err type = %T (%v), want *MissingHostPackagesError", err, err)
	}
	wantMissing := []string{"gh", "ripgrep"}
	if !slices.Equal(missingErr.Packages, wantMissing) {
		t.Errorf("missing packages = %v, want %v", missingErr.Packages, wantMissing)
	}
	if !strings.Contains(err.Error(), "brew install gh") || !strings.Contains(err.Error(), "brew install ripgrep") {
		t.Errorf("error message = %q, want brew install hints for gh and ripgrep", err.Error())
	}
	if len(runner.pipes) != 0 {
		t.Errorf("host-only manifest should not bootstrap .brewbox/, got %d pipes", len(runner.pipes))
	}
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
	if err := p.Add(context.Background(), "node", pkg, &firstOut); err != nil {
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
	if err := p.Add(context.Background(), "node", pkg, &secondOut); err != nil {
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

func TestAddHostPresentAndMissing(t *testing.T) {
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
	}

	p := newTestPrefix(projectDir, runner)

	var okOut bytes.Buffer
	if err := p.Add(context.Background(), "git", manifest.Package{Source: manifest.SourceHost}, &okOut); err != nil {
		t.Fatalf("Add(host present) failed: %v", err)
	}
	if okOut.String() != "  host git: ok\n" {
		t.Errorf("stdout = %q, want %q", okOut.String(), "  host git: ok\n")
	}

	var missingOut bytes.Buffer
	err := p.Add(context.Background(), "ripgrep", manifest.Package{Source: manifest.SourceHost}, &missingOut)
	if err == nil {
		t.Fatal("Add(host missing) succeeded, want MissingHostPackagesError")
	}
	var missingErr *MissingHostPackagesError
	if !errors.As(err, &missingErr) {
		t.Fatalf("err type = %T (%v), want *MissingHostPackagesError", err, err)
	}
	if !slices.Equal(missingErr.Packages, []string{"ripgrep"}) {
		t.Errorf("missing packages = %v, want [ripgrep]", missingErr.Packages)
	}
	if !strings.Contains(err.Error(), "brew install ripgrep") {
		t.Errorf("error = %q, want brew install ripgrep hint", err.Error())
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

	wantPath := strings.Join([]string{p.BinDir(), p.SbinDir(), "/usr/local/bin", "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if gotPath, ok := findEnvValue(first, "PATH"); !ok || gotPath != wantPath {
		t.Errorf("first PATH = (%q, %v), want (%q, true)", gotPath, ok, wantPath)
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
	wantPath := strings.Join([]string{p.BinDir(), p.SbinDir()}, string(os.PathListSeparator))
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
	err := p.Add(context.Background(), "badpkg", manifest.Package{Source: manifest.SourceIsolated}, &addOut)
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
