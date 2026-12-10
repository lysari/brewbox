package prefix

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"brewbox/internal/manifest"
)

const (
	DirName      = ".brewbox"
	EnvActiveVar = "BREWBOX_ACTIVE"
	EnvRootVar   = "BREWBOX_ROOT"

	appleSiliconBrewPath = "/opt/homebrew/bin/brew"
	intelBrewPath        = "/usr/local/bin/brew"
)

type Command struct {
	Name string
	Args []string
	Env  []string
}

type Runner interface {
	Run(ctx context.Context, cmd Command) ([]byte, error)
	RunStream(ctx context.Context, cmd Command, out io.Writer) error
	Pipe(ctx context.Context, src, dst Command) error
}

type HostHomebrew struct {
	BrewPath   string
	Repository string
	Cache      string
}

type MissingHostPackagesError struct {
	Packages []string
}

func (e *MissingHostPackagesError) Error() string {
	var b strings.Builder
	b.WriteString("missing host packages:")
	for _, pkg := range e.Packages {
		fmt.Fprintf(&b, "\n  - %s (run: brew install %s)", pkg, pkg)
	}
	return b.String()
}

type Prefix struct {
	projectDir string
	runner     Runner
	lookPath   func(string) (string, error)
	stat       func(string) (os.FileInfo, error)
	host       *HostHomebrew
}

func New(projectDir string) *Prefix {
	return &Prefix{
		projectDir: projectDir,
		runner:     execRunner{},
		lookPath:   exec.LookPath,
		stat:       os.Stat,
	}
}

func FormulaName(name, version string) string {
	if version != "" && !strings.Contains(name, "@") {
		return name + "@" + version
	}
	return name
}

func (p *Prefix) Dir() string {
	return filepath.Join(p.projectDir, DirName)
}

func (p *Prefix) BinDir() string {
	return filepath.Join(p.Dir(), "bin")
}

func (p *Prefix) SbinDir() string {
	return filepath.Join(p.Dir(), "sbin")
}

func (p *Prefix) BrewPath() string {
	return filepath.Join(p.BinDir(), "brew")
}

// Env returns a copy of baseEnv with the prefix bin/sbin directories prepended
// to PATH (deduplicated) and BREWBOX_ACTIVE/BREWBOX_ROOT set for this project.
func (p *Prefix) Env(baseEnv []string) []string {
	binDir := p.BinDir()
	sbinDir := p.SbinDir()
	cleanBin := filepath.Clean(binDir)
	cleanSbin := filepath.Clean(sbinDir)

	var currentPath string
	env := make([]string, 0, len(baseEnv)+3)
	for _, entry := range baseEnv {
		key, val, hasSep := strings.Cut(entry, "=")
		if hasSep {
			switch key {
			case "PATH":
				currentPath = val
				continue
			case EnvActiveVar, EnvRootVar:
				continue
			}
		}
		env = append(env, entry)
	}

	pathEntries := []string{binDir, sbinDir}
	if currentPath != "" {
		for _, dir := range filepath.SplitList(currentPath) {
			if dir == "" {
				continue
			}
			cleaned := filepath.Clean(dir)
			if cleaned == cleanBin || cleaned == cleanSbin {
				continue
			}
			pathEntries = append(pathEntries, dir)
		}
	}

	return append(env,
		"PATH="+strings.Join(pathEntries, string(os.PathListSeparator)),
		EnvActiveVar+"=1",
		EnvRootVar+"="+p.projectDir,
	)
}

// LookPath resolves name against the PATH in env rather than the parent
// process environment, so exec.Command can run binaries from .brewbox/bin.
func LookPath(name string, env []string) (string, error) {
	if name == "" {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	if strings.ContainsRune(name, os.PathSeparator) {
		if err := isExecutableFile(name); err != nil {
			return "", &exec.Error{Name: name, Err: err}
		}
		return name, nil
	}

	var pathVal string
	for _, entry := range env {
		key, val, hasSep := strings.Cut(entry, "=")
		if hasSep && key == "PATH" {
			pathVal = val
		}
	}

	for _, dir := range filepath.SplitList(pathVal) {
		if dir == "" {
			dir = "."
		}
		candidate := filepath.Join(dir, name)
		if isExecutableFile(candidate) == nil {
			return candidate, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func isExecutableFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return os.ErrPermission
	}
	if info.Mode()&0o111 == 0 {
		return os.ErrPermission
	}
	return nil
}

func (p *Prefix) DetectHost(ctx context.Context) (HostHomebrew, error) {
	if p.host != nil {
		return *p.host, nil
	}

	brewPath, err := p.findHostBrew()
	if err != nil {
		return HostHomebrew{}, err
	}

	repoOut, err := p.runner.Run(ctx, Command{Name: brewPath, Args: []string{"--repository"}})
	if err != nil {
		return HostHomebrew{}, fmt.Errorf("querying host brew --repository: %w", err)
	}
	repo := strings.TrimSpace(string(repoOut))
	if repo == "" {
		return HostHomebrew{}, errors.New("host brew --repository returned empty path")
	}

	cacheOut, err := p.runner.Run(ctx, Command{Name: brewPath, Args: []string{"--cache"}})
	if err != nil {
		return HostHomebrew{}, fmt.Errorf("querying host brew --cache: %w", err)
	}
	cache := strings.TrimSpace(string(cacheOut))
	if cache == "" {
		return HostHomebrew{}, errors.New("host brew --cache returned empty path")
	}

	host := HostHomebrew{
		BrewPath:   brewPath,
		Repository: repo,
		Cache:      cache,
	}
	p.host = &host
	return host, nil
}

func (p *Prefix) EnsureBootstrapped(ctx context.Context, out io.Writer) error {
	if _, err := p.stat(p.BrewPath()); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking %s: %w", p.BrewPath(), err)
	}

	host, err := p.DetectHost(ctx)
	if err != nil {
		return err
	}

	if err := writeStatus(out, "Bootstrapping %s/...\n", DirName); err != nil {
		return err
	}

	if err := os.MkdirAll(p.Dir(), 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", p.Dir(), err)
	}

	gitCmd := Command{
		Name: "git",
		Args: []string{"-C", host.Repository, "archive", "HEAD", "bin", "Library"},
	}
	tarCmd := Command{
		Name: "tar",
		Args: []string{"-x", "-C", p.Dir()},
	}
	if err := p.runner.Pipe(ctx, gitCmd, tarCmd); err != nil {
		return fmt.Errorf("bootstrapping %s from %s: %w", p.Dir(), host.Repository, err)
	}
	return nil
}

func (p *Prefix) Install(ctx context.Context, m *manifest.Manifest, out io.Writer) error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if len(m.Packages) == 0 {
		return nil
	}

	var missingHost []string
	for _, name := range slices.Sorted(maps.Keys(m.Packages)) {
		pkg := m.Packages[name]
		formula := FormulaName(name, pkg.Version)

		switch pkg.Source {
		case manifest.SourceIsolated:
			if err := p.installIsolated(ctx, formula, out); err != nil {
				return err
			}
		case manifest.SourceHost:
			present, err := p.checkHostFormula(ctx, formula, out)
			if err != nil {
				return err
			}
			if !present {
				missingHost = append(missingHost, formula)
			}
		default:
			return fmt.Errorf("package %q has unsupported source %q", name, pkg.Source)
		}
	}

	if len(missingHost) > 0 {
		return &MissingHostPackagesError{Packages: missingHost}
	}
	return nil
}

func (p *Prefix) Add(ctx context.Context, name string, pkg manifest.Package, out io.Writer) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("package name cannot be empty")
	}

	formula := FormulaName(name, pkg.Version)
	switch pkg.Source {
	case manifest.SourceIsolated:
		return p.installIsolated(ctx, formula, out)
	case manifest.SourceHost:
		present, err := p.checkHostFormula(ctx, formula, out)
		if err != nil {
			return err
		}
		if !present {
			return &MissingHostPackagesError{Packages: []string{formula}}
		}
		return nil
	default:
		return fmt.Errorf("package %q has unsupported source %q", name, pkg.Source)
	}
}

func (p *Prefix) Remove(ctx context.Context, name string, pkg manifest.Package, out io.Writer) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("package name cannot be empty")
	}

	formula := FormulaName(name, pkg.Version)
	switch pkg.Source {
	case manifest.SourceHost:
		return writeStatus(out, "  host %s: left untouched on host\n", formula)
	case manifest.SourceIsolated:
		return p.uninstallIsolated(ctx, formula, out)
	default:
		return fmt.Errorf("package %q has unsupported source %q", name, pkg.Source)
	}
}

func (p *Prefix) uninstallIsolated(ctx context.Context, formula string, out io.Writer) error {
	if _, err := p.stat(p.BrewPath()); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return writeStatus(out, "  isolated %s: not installed\n", formula)
		}
		return fmt.Errorf("checking %s: %w", p.BrewPath(), err)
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
		return writeStatus(out, "  isolated %s: not installed\n", formula)
	}

	if err := writeStatus(out, "Uninstalling %s from %s/...\n", formula, DirName); err != nil {
		return err
	}

	if err := p.runner.RunStream(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"uninstall", "--formula", formula},
		Env:  env,
	}, out); err != nil {
		return fmt.Errorf("uninstalling isolated formula %s failed: %w", formula, err)
	}

	return writeStatus(out, "  isolated %s: uninstalled\n", formula)
}

func (p *Prefix) installIsolated(ctx context.Context, formula string, out io.Writer) error {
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
	}); err == nil {
		return writeStatus(out, "  isolated %s: already installed\n", formula)
	} else if ctx.Err() != nil {
		return ctx.Err()
	}

	if err := writeStatus(out, "Installing %s into %s/...\n", formula, DirName); err != nil {
		return err
	}

	if err := p.runner.RunStream(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"install", "--formula", "--yes", formula},
		Env:  env,
	}, out); err != nil {
		return fmt.Errorf("installing isolated formula %s failed: %w", formula, err)
	}

	return writeStatus(out, "  isolated %s: installed\n", formula)
}

func (p *Prefix) checkHostFormula(ctx context.Context, formula string, out io.Writer) (bool, error) {
	host, err := p.DetectHost(ctx)
	if err != nil {
		return false, err
	}

	if _, err := p.runner.Run(ctx, Command{
		Name: host.BrewPath,
		Args: []string{"list", "--formula", formula},
	}); err == nil {
		if err := writeStatus(out, "  host %s: ok\n", formula); err != nil {
			return false, err
		}
		return true, nil
	} else if ctx.Err() != nil {
		return false, ctx.Err()
	}

	if err := writeStatus(out, "  host %s: missing\n", formula); err != nil {
		return false, err
	}
	return false, nil
}

func (p *Prefix) findHostBrew() (string, error) {
	if path, err := p.lookPath("brew"); err == nil && path != "" {
		return path, nil
	}
	if stat, err := p.stat(appleSiliconBrewPath); err == nil && !stat.IsDir() {
		return appleSiliconBrewPath, nil
	}
	if stat, err := p.stat(intelBrewPath); err == nil && !stat.IsDir() {
		return intelBrewPath, nil
	}
	return "", fmt.Errorf("host Homebrew not found in PATH, %s, or %s", appleSiliconBrewPath, intelBrewPath)
}

// buildBrewEnv overrides Homebrew 7 control variables on top of baseEnv so
// isolated brew invocations share the host cache and stay non-interactive.
func buildBrewEnv(baseEnv []string, hostCache string) []string {
	env := make([]string, 0, len(baseEnv)+6)
	for _, entry := range baseEnv {
		key, _, hasSep := strings.Cut(entry, "=")
		if hasSep {
			switch key {
			case "HOMEBREW_CACHE",
				"HOMEBREW_NO_ASK",
				"HOMEBREW_NO_AUTO_UPDATE",
				"HOMEBREW_NO_ENV_HINTS",
				"HOMEBREW_NO_PATH_SHADOW_CHECK",
				"HOMEBREW_NO_INSTALL_CLEANUP":
				continue
			}
		}
		env = append(env, entry)
	}

	return append(env,
		"HOMEBREW_CACHE="+hostCache,
		"HOMEBREW_NO_ASK=1",
		"HOMEBREW_NO_AUTO_UPDATE=1",
		"HOMEBREW_NO_ENV_HINTS=1",
		"HOMEBREW_NO_PATH_SHADOW_CHECK=1",
		"HOMEBREW_NO_INSTALL_CLEANUP=1",
	)
}

func writeStatus(out io.Writer, format string, args ...any) error {
	if out == nil {
		return nil
	}
	if _, err := fmt.Fprintf(out, format, args...); err != nil {
		return fmt.Errorf("writing output: %w", err)
	}
	return nil
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, cmd Command) ([]byte, error) {
	c := exec.CommandContext(ctx, cmd.Name, cmd.Args...)
	if len(cmd.Env) > 0 {
		c.Env = cmd.Env
	}
	return c.CombinedOutput()
}

func (execRunner) RunStream(ctx context.Context, cmd Command, out io.Writer) error {
	c := exec.CommandContext(ctx, cmd.Name, cmd.Args...)
	if len(cmd.Env) > 0 {
		c.Env = cmd.Env
	}
	if out == nil {
		out = io.Discard
	}
	c.Stdout = out
	c.Stderr = out
	return c.Run()
}

func (execRunner) Pipe(ctx context.Context, src, dst Command) error {
	pr, pw, err := os.Pipe()
	if err != nil {
		return fmt.Errorf("creating pipe: %w", err)
	}

	srcCmd := exec.CommandContext(ctx, src.Name, src.Args...)
	if len(src.Env) > 0 {
		srcCmd.Env = src.Env
	}
	var srcStderr bytes.Buffer
	srcCmd.Stdout = pw
	srcCmd.Stderr = &srcStderr

	dstCmd := exec.CommandContext(ctx, dst.Name, dst.Args...)
	if len(dst.Env) > 0 {
		dstCmd.Env = dst.Env
	}
	var dstStderr bytes.Buffer
	dstCmd.Stdin = pr
	dstCmd.Stderr = &dstStderr

	if err := srcCmd.Start(); err != nil {
		return fmt.Errorf("starting %s: %w", src.Name, errors.Join(err, pw.Close(), pr.Close()))
	}
	if err := pw.Close(); err != nil {
		return fmt.Errorf("closing pipe writer: %w", errors.Join(err, pr.Close(), srcCmd.Process.Kill(), srcCmd.Wait()))
	}

	if err := dstCmd.Start(); err != nil {
		return fmt.Errorf("starting %s: %w", dst.Name, errors.Join(err, pr.Close(), srcCmd.Process.Kill(), srcCmd.Wait()))
	}
	if err := pr.Close(); err != nil {
		return fmt.Errorf("closing pipe reader: %w", errors.Join(err, srcCmd.Wait(), dstCmd.Wait()))
	}

	srcErr := srcCmd.Wait()
	dstErr := dstCmd.Wait()
	if srcErr != nil {
		return formatSubprocessError(src.Name, srcErr, srcStderr.String())
	}
	if dstErr != nil {
		return formatSubprocessError(dst.Name, dstErr, dstStderr.String())
	}
	return nil
}

func formatSubprocessError(name string, err error, stderr string) error {
	detail := strings.TrimSpace(stderr)
	if detail != "" {
		return fmt.Errorf("%s failed: %w: %s", name, err, detail)
	}
	return fmt.Errorf("%s failed: %w", name, err)
}
