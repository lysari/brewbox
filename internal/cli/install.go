package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"brewbox/internal/lockfile"
	"brewbox/internal/manifest"
)

const installUsageText = `Usage: brewbox install [--frozen]

Reconcile .brewbox/ with brewbox.json and verify host packages

Flags:
  --frozen    Fail if brewbox.lock is missing or out of sync with brewbox.json
  -h, --help  Show help
`

func runInstall(args []string, out outputStreams) int {
	frozen, showHelp, err := parseInstallArgs(args)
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

	if frozen {
		err = installProjectFrozen(dir, out.stdout)
	} else {
		err = installProject(dir, out.stdout)
	}
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox install: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseInstallArgs(args []string) (bool, bool, error) {
	var frozen bool
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return false, true, nil
		case arg == "--frozen":
			frozen = true
		case strings.HasPrefix(arg, "-"):
			return false, false, fmt.Errorf("unknown flag %q", arg)
		default:
			return false, false, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	return frozen, false, nil
}

func installProject(dir string, stdout io.Writer) error {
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
	} else if err := installer.Install(ctx, m, stdout); err != nil {
		return err
	}

	lf, err := installer.ResolveLock(ctx, m)
	if err != nil {
		return err
	}
	if err := lockfile.Save(filepath.Join(dir, lockfile.FileName), lf); err != nil {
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

func installProjectFrozen(dir string, stdout io.Writer) error {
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
	if err := installer.Install(ctx, m, stdout); err != nil {
		return err
	}
	if _, err := io.WriteString(stdout, "All packages reconciled.\n"); err != nil {
		return err
	}
	return nil
}
