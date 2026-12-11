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
	"brewbox/internal/prefix"
)

const removeUsageText = `Usage: brewbox remove <pkg>

Remove a package from brewbox.json, remove its host shim, or uninstall if isolated
(Host Homebrew packages are left installed on the host.)

Flags:
  -h, --help  Show help
`

func runRemove(args []string, out outputStreams) int {
	name, showHelp, err := parseRemoveArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox remove: %v\nRun 'brewbox remove --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, removeUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox remove: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := removePackage(dir, name, newPackageManager(dir), out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox remove: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseRemoveArgs(args []string) (string, bool, error) {
	var name string
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return "", true, nil
		case strings.HasPrefix(arg, "-"):
			return "", false, fmt.Errorf("unknown flag %q", arg)
		default:
			if name != "" {
				return "", false, fmt.Errorf("unexpected argument %q", arg)
			}
			name = arg
		}
	}

	if strings.TrimSpace(name) == "" {
		return "", false, errors.New("missing package name")
	}
	return name, false, nil
}

func removePackage(dir, name string, mgr packageManager, stdout io.Writer) error {
	manifestPath := filepath.Join(dir, manifest.FileName)
	m, err := manifest.Load(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return err
	}

	pkg, ok := m.Packages[name]
	if !ok {
		return fmt.Errorf("package %q is not in %s", name, manifest.FileName)
	}

	if err := mgr.Remove(context.Background(), name, pkg, stdout); err != nil {
		return err
	}

	delete(m.Packages, name)
	if err := manifest.Save(manifestPath, m); err != nil {
		return err
	}
	effective, err := loadEffectiveManifest(dir)
	if err != nil {
		return err
	}
	if err := mgr.SyncHostShims(context.Background(), effective); err != nil {
		return err
	}
	lf, err := mgr.ResolveLock(context.Background(), effective)
	if err != nil {
		return err
	}
	if err := lockfile.Save(filepath.Join(dir, lockfile.FileName), lf); err != nil {
		return err
	}

	formula := prefix.FormulaName(name, pkg.Version)
	if _, err := fmt.Fprintf(stdout, "Removed %s from %s.\n", formula, manifest.FileName); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Updated %s.\n", lockfile.FileName); err != nil {
		return err
	}
	return nil
}
