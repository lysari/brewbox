package prefix

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	TapDirName    = "tap"
	PinnedTapName = "brewbox/pinned"

	pinnedTapOrg      = "brewbox"
	pinnedTapRepoName = "homebrew-pinned"
)

func (p *Prefix) TapDir() string {
	return filepath.Join(p.Dir(), TapDirName)
}

func (p *Prefix) Pin(ctx context.Context, name, version string, out io.Writer) error {
	name = strings.TrimSpace(name)
	version = strings.TrimSpace(version)
	if name == "" {
		return errors.New("package name cannot be empty")
	}
	if version == "" {
		return errors.New("package version cannot be empty")
	}

	if err := p.EnsureBootstrapped(ctx, out); err != nil {
		return err
	}
	host, err := p.DetectHost(ctx)
	if err != nil {
		return err
	}
	if err := p.ensurePinnedTap(ctx); err != nil {
		return err
	}

	formula := FormulaName(name, version)
	pinnedFormula := PinnedTapName + "/" + formula
	env := buildBrewEnv(os.Environ(), host.Cache)

	if err := writeStatus(out, "Extracting %s into %s/%s/...\n", formula, DirName, TapDirName); err != nil {
		return err
	}
	if err := p.runner.RunStream(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"extract", "--version=" + version, name, PinnedTapName},
		Env:  env,
	}, out); err != nil {
		return fmt.Errorf("extracting %s failed: %w (exact version pinning requires a local homebrew/core tap (run \"brew tap homebrew/core --force\") or a versioned core formula)", formula, err)
	}

	if err := writeStatus(out, "Installing %s into %s/...\n", pinnedFormula, DirName); err != nil {
		return err
	}
	if err := p.runner.RunStream(ctx, Command{
		Name: p.BrewPath(),
		Args: []string{"install", "--formula", "--yes", pinnedFormula},
		Env:  env,
	}, out); err != nil {
		return fmt.Errorf("installing pinned formula %s failed: %w", pinnedFormula, err)
	}

	return writeStatus(out, "  isolated %s: installed\n", formula)
}

func (p *Prefix) ensurePinnedTap(ctx context.Context) error {
	tapDir := p.TapDir()
	formulaDir := filepath.Join(tapDir, "Formula")
	if err := os.MkdirAll(formulaDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", formulaDir, err)
	}

	gitDir := filepath.Join(tapDir, ".git")
	if _, err := p.stat(gitDir); errors.Is(err, os.ErrNotExist) {
		if _, err := p.runner.Run(ctx, Command{
			Name: "git",
			Args: []string{"-C", tapDir, "init"},
		}); err != nil {
			return fmt.Errorf("initializing local tap git repo %s: %w", tapDir, err)
		}
	} else if err != nil {
		return fmt.Errorf("checking %s: %w", gitDir, err)
	}

	tapLinkDir := filepath.Join(p.Dir(), "Library", "Taps", pinnedTapOrg)
	if err := os.MkdirAll(tapLinkDir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", tapLinkDir, err)
	}

	tapLink := filepath.Join(tapLinkDir, pinnedTapRepoName)
	info, err := os.Lstat(tapLink)
	if err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			target, readErr := os.Readlink(tapLink)
			if readErr != nil {
				return fmt.Errorf("reading tap symlink %s: %w", tapLink, readErr)
			}
			if target == tapDir {
				return nil
			}
			if removeErr := os.Remove(tapLink); removeErr != nil {
				return fmt.Errorf("replacing tap symlink %s: %w", tapLink, removeErr)
			}
		} else {
			return fmt.Errorf("tap path %s already exists and is not a symlink", tapLink)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking tap symlink %s: %w", tapLink, err)
	}

	if err := os.Symlink(tapDir, tapLink); err != nil {
		return fmt.Errorf("symlinking local tap %s -> %s: %w", tapLink, tapDir, err)
	}
	return nil
}
