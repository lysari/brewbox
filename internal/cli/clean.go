package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"brewbox/internal/manifest"
)

const cleanUsageText = `Usage: brewbox clean [--reset]

Prune unused isolated packages and orphaned dependencies from .brewbox/
(For host-only projects, use --reset to remove .brewbox/ and its host shims.)

Flags:
  --reset     Remove .brewbox/ completely (recreate with "brewbox install")
  -h, --help  Show help
`

func runClean(args []string, out outputStreams) int {
	reset, showHelp, err := parseCleanArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox clean: %v\nRun 'brewbox clean --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, cleanUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox clean: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox clean: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := newPrefixInspector(dir).Clean(context.Background(), m, reset, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox clean: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseCleanArgs(args []string) (bool, bool, error) {
	var reset bool
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return false, true, nil
		case arg == "--reset":
			reset = true
		case strings.HasPrefix(arg, "-"):
			return false, false, fmt.Errorf("unknown flag %q", arg)
		default:
			return false, false, fmt.Errorf("unexpected argument %q", arg)
		}
	}
	return reset, false, nil
}
