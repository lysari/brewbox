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
	"brewbox/internal/prefix"
)

const addUsageText = `Usage: brewbox add <pkg> [--isolated|--host] [--version <v>]

Add a package to brewbox.json and install or verify it

Flags:
  --isolated         Install into .brewbox/ (default)
  --host             Verify package on host Homebrew instead of isolating
  --version <v>      Pin a Homebrew versioned formula (e.g. 22 for node@22)
  -h, --help         Show help
`

type addOptions struct {
	name    string
	source  string
	version string
}

func runAdd(args []string, out outputStreams) int {
	opts, showHelp, err := parseAddArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox add: %v\nRun 'brewbox add --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, addUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox add: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := addPackage(dir, opts, newPackageManager(dir), out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox add: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseAddArgs(args []string) (addOptions, bool, error) {
	var opts addOptions
	var hasIsolated, hasHost bool

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return addOptions{}, true, nil
		case arg == "--isolated":
			hasIsolated = true
		case arg == "--host":
			hasHost = true
		case arg == "--version":
			if i+1 >= len(args) {
				return addOptions{}, false, errors.New("missing value for --version")
			}
			val := args[i+1]
			if strings.TrimSpace(val) == "" || strings.HasPrefix(val, "-") {
				return addOptions{}, false, errors.New("missing value for --version")
			}
			i++
			opts.version = val
		case strings.HasPrefix(arg, "--version="):
			val := strings.TrimPrefix(arg, "--version=")
			if strings.TrimSpace(val) == "" {
				return addOptions{}, false, errors.New("missing value for --version")
			}
			opts.version = val
		case strings.HasPrefix(arg, "-"):
			return addOptions{}, false, fmt.Errorf("unknown flag %q", arg)
		default:
			if opts.name != "" {
				return addOptions{}, false, fmt.Errorf("unexpected argument %q", arg)
			}
			opts.name = arg
		}
	}

	if hasIsolated && hasHost {
		return addOptions{}, false, errors.New("cannot combine --isolated and --host")
	}
	if strings.TrimSpace(opts.name) == "" {
		return addOptions{}, false, errors.New("missing package name")
	}

	opts.source = manifest.SourceIsolated
	if hasHost {
		opts.source = manifest.SourceHost
	}
	return opts, false, nil
}

func addPackage(dir string, opts addOptions, mgr packageManager, stdout io.Writer) error {
	manifestPath := filepath.Join(dir, manifest.FileName)
	m, err := manifest.Load(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return err
	}

	pkg := manifest.Package{
		Source:  opts.source,
		Version: opts.version,
	}
	candidate := &manifest.Manifest{
		Version:  m.Version,
		Name:     m.Name,
		Mode:     m.Mode,
		Packages: map[string]manifest.Package{opts.name: pkg},
	}
	if err := candidate.Validate(); err != nil {
		return err
	}

	if err := mgr.Add(context.Background(), opts.name, pkg, stdout); err != nil {
		return err
	}

	m.Packages[opts.name] = pkg
	if err := manifest.Save(manifestPath, m); err != nil {
		return err
	}
	if m.EffectiveMode() == manifest.ModeStrict {
		if err := mgr.SyncHostShims(context.Background(), m); err != nil {
			return err
		}
	}

	formula := prefix.FormulaName(opts.name, opts.version)
	if _, err := fmt.Fprintf(stdout, "Added %s (%s) to %s.\n", formula, opts.source, manifest.FileName); err != nil {
		return err
	}
	return nil
}
