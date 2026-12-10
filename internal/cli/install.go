package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const installUsageText = `Usage: brewbox install

Reconcile .brewbox/ with brewbox.json and verify host packages
`

func runInstall(args []string, out outputStreams) int {
	if len(args) > 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			if _, err := io.WriteString(out.stdout, installUsageText); err != nil {
				return 1
			}
			return 0
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox install: unexpected argument %q\nRun 'brewbox install --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox install: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := installProject(dir, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox install: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func installProject(dir string, stdout io.Writer) error {
	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return err
	}

	if len(m.Packages) == 0 {
		if _, err := fmt.Fprintf(stdout, "No packages declared in %s.\n", manifest.FileName); err != nil {
			return err
		}
		return nil
	}

	if err := prefix.New(dir).Install(context.Background(), m, stdout); err != nil {
		return err
	}
	if _, err := io.WriteString(stdout, "All packages reconciled.\n"); err != nil {
		return err
	}
	return nil
}
