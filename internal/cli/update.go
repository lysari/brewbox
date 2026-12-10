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

const updateUsageText = `Usage: brewbox update [pkg...]

Upgrade isolated packages in .brewbox/ and refresh brewbox.lock
(Host packages are not upgraded automatically; run "brew upgrade <formula>" to upgrade them.)

Flags:
  -h, --help  Show help
`

func runUpdate(args []string, out outputStreams) int {
	targets, showHelp, err := parseUpdateArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox update: %v\nRun 'brewbox update --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, updateUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox update: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := updateProject(dir, targets, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox update: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseUpdateArgs(args []string) ([]string, bool, error) {
	var targets []string
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return nil, true, nil
		case strings.HasPrefix(arg, "-"):
			return nil, false, fmt.Errorf("unknown flag %q", arg)
		default:
			if strings.TrimSpace(arg) == "" {
				return nil, false, errors.New("package name cannot be empty")
			}
			targets = append(targets, arg)
		}
	}
	return targets, false, nil
}

func updateProject(dir string, targets []string, stdout io.Writer) error {
	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return err
	}

	lf, err := newPrefixUpdater(dir).Update(context.Background(), m, targets, stdout)
	if err != nil {
		return err
	}
	if err := lockfile.Save(filepath.Join(dir, lockfile.FileName), lf); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Updated %s.\n", lockfile.FileName); err != nil {
		return err
	}
	return nil
}
