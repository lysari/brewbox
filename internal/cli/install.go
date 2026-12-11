package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"brewbox/internal/lockfile"
	"brewbox/internal/manifest"
)

const installUsageText = `Usage: brewbox install [--frozen] [--allow-source-build]

Reconcile .brewbox/ and host Homebrew packages with brewbox.json

Flags:
  --frozen              Fail if brewbox.lock is missing or out of sync with brewbox.json
  --allow-source-build  Allow compiling non-relocatable isolated formulas from source
  -h, --help            Show help
`

type installOptions struct {
	frozen           bool
	allowSourceBuild bool
}

func runInstall(args []string, out outputStreams) int {
	opts, showHelp, err := parseInstallArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox install: %v\nRun 'brewbox install --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, installUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox install: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if opts.frozen {
		err = installProjectFrozen(dir, opts.allowSourceBuild, out.stdout)
	} else {
		err = installProject(dir, opts.allowSourceBuild, out.stdout)
	}
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox install: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseInstallArgs(args []string) (installOptions, bool, error) {
	var opts installOptions
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return installOptions{}, true, nil
		case arg == "--frozen":
			opts.frozen = true
		case arg == "--allow-source-build":
			opts.allowSourceBuild = true
		case strings.HasPrefix(arg, "-"):
			return installOptions{}, false, fmt.Errorf("unknown flag %q", arg)
		default:
			return installOptions{}, false, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	return opts, false, nil
}

func installProject(dir string, allowSourceBuild bool, stdout io.Writer) error {
	m, err := loadEffectiveManifest(dir)
	if err != nil {
		return err
	}

	installer := newPrefixInstaller(dir)
	ctx := context.Background()

	if len(m.Packages) == 0 {
		if _, err := fmt.Fprintf(stdout, "No packages declared in %s.\n", manifest.FileName); err != nil {
			return err
		}
	} else if err := installer.Install(ctx, m, allowSourceBuild, stdout); err != nil {
		return err
	}

	lockPath := filepath.Join(dir, lockfile.FileName)
	prevLock, err := lockfile.Load(lockPath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	lf, err := installer.ResolveLock(ctx, m)
	if err != nil {
		return err
	}
	if err := lockfile.Save(lockPath, lf); err != nil {
		return err
	}
	if err := warnLockfileVersionChanges(prevLock, lf, stdout); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Updated %s.\n", lockfile.FileName); err != nil {
		return err
	}
	if len(m.Packages) > 0 {
		if _, err := io.WriteString(stdout, "All packages reconciled.\n"); err != nil {
			return err
		}
	}
	return nil
}

func warnLockfileVersionChanges(prev, next *lockfile.Lockfile, out io.Writer) error {
	if prev == nil || next == nil {
		return nil
	}
	for _, name := range slices.Sorted(maps.Keys(next.Packages)) {
		prevPkg, ok := prev.Packages[name]
		if !ok {
			continue
		}
		oldVer := prevPkg.ResolvedVersion
		newVer := next.Packages[name].ResolvedVersion
		versionChanged := oldVer != "" && newVer != "" && oldVer != newVer
		if versionChanged {
			if _, err := fmt.Fprintf(out, "Warning: %s version changed from %s to %s (updating %s)\n", name, oldVer, newVer, lockfile.FileName); err != nil {
				return err
			}
		}
	}
	return nil
}

func installProjectFrozen(dir string, allowSourceBuild bool, stdout io.Writer) error {
	m, err := loadEffectiveManifest(dir)
	if err != nil {
		return err
	}

	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox install\" to generate it", lockfile.FileName)
		}
		return err
	}
	if err := lf.VerifySync(m); err != nil {
		return err
	}

	if len(m.Packages) == 0 {
		if _, err := fmt.Fprintf(stdout, "No packages declared in %s.\n", manifest.FileName); err != nil {
			return err
		}
		return nil
	}

	ctx := context.Background()
	installer := newPrefixInstaller(dir)
	if err := installer.VerifyLockedBottles(ctx, lf); err != nil {
		return err
	}
	if err := installer.Install(ctx, m, allowSourceBuild, stdout); err != nil {
		return err
	}
	if _, err := io.WriteString(stdout, "All packages reconciled.\n"); err != nil {
		return err
	}
	return nil
}
