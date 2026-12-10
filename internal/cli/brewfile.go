package cli

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"brewbox/internal/manifest"
)

const importUsageText = `Usage: brewbox import <Brewfile> [--host|--isolated]

Import Homebrew formulas from a Brewfile into brewbox.json

Flags:
  --host      Mark imported packages as host packages (default)
  --isolated  Mark imported packages as isolated packages
  -h, --help  Show help
`

const exportUsageText = `Usage: brewbox export --brewfile [--output <path>]

Export brewbox.json packages to another format

Flags:
  --brewfile           Export in Homebrew Brewfile format
  -o, --output <path>  Write output to a file instead of stdout
  -h, --help           Show help
`

type importOptions struct {
	path   string
	source string
}

type exportOptions struct {
	brewfile bool
	output   string
}

func runImport(args []string, out outputStreams) int {
	opts, showHelp, err := parseImportArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox import: %v\nRun 'brewbox import --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, importUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox import: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := importBrewfile(dir, opts, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox import: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseImportArgs(args []string) (importOptions, bool, error) {
	var opts importOptions
	var hasIsolated, hasHost bool

	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return importOptions{}, true, nil
		case arg == "--isolated":
			hasIsolated = true
		case arg == "--host":
			hasHost = true
		case strings.HasPrefix(arg, "-"):
			return importOptions{}, false, fmt.Errorf("unknown flag %q", arg)
		default:
			if opts.path != "" {
				return importOptions{}, false, fmt.Errorf("unexpected argument %q", arg)
			}
			opts.path = arg
		}
	}

	if hasIsolated && hasHost {
		return importOptions{}, false, errors.New("cannot combine --isolated and --host")
	}
	if strings.TrimSpace(opts.path) == "" {
		return importOptions{}, false, errors.New("missing Brewfile path")
	}

	opts.source = manifest.SourceHost
	if hasIsolated {
		opts.source = manifest.SourceIsolated
	}
	return opts, false, nil
}

func importBrewfile(dir string, opts importOptions, stdout io.Writer) error {
	raw, err := os.ReadFile(opts.path)
	if err != nil {
		return fmt.Errorf("reading %s: %w", opts.path, err)
	}

	imported, skipped, err := manifest.ParseBrewfile(string(raw), opts.source)
	if err != nil {
		return err
	}

	manifestPath := filepath.Join(dir, manifest.FileName)
	m, err := manifest.LoadOptional(manifestPath)
	if err != nil {
		return err
	}
	if m == nil {
		m = manifest.Default(filepath.Base(dir))
	}

	added := 0
	for _, name := range slices.Sorted(maps.Keys(imported)) {
		if _, exists := m.Packages[name]; exists {
			continue
		}
		m.Packages[name] = imported[name]
		added++
	}

	if err := manifest.Save(manifestPath, m); err != nil {
		return err
	}

	for _, warning := range skipped {
		if _, err := fmt.Fprintf(stdout, "Warning: %s\n", warning); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(stdout, "Imported %d package(s) into %s. Run \"brewbox install\" to install them.\n", added, manifest.FileName); err != nil {
		return err
	}
	return nil
}

func runExport(args []string, out outputStreams) int {
	opts, showHelp, err := parseExportArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox export: %v\nRun 'brewbox export --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, exportUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox export: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := exportBrewfile(dir, opts, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox export: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseExportArgs(args []string) (exportOptions, bool, error) {
	var opts exportOptions

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return exportOptions{}, true, nil
		case arg == "--brewfile":
			opts.brewfile = true
		case arg == "--output" || arg == "-o":
			if i+1 >= len(args) {
				return exportOptions{}, false, errors.New("missing value for --output")
			}
			val := args[i+1]
			if strings.TrimSpace(val) == "" || strings.HasPrefix(val, "-") {
				return exportOptions{}, false, errors.New("missing value for --output")
			}
			i++
			opts.output = val
		case strings.HasPrefix(arg, "--output="):
			val := strings.TrimPrefix(arg, "--output=")
			if strings.TrimSpace(val) == "" {
				return exportOptions{}, false, errors.New("missing value for --output")
			}
			opts.output = val
		case strings.HasPrefix(arg, "-o="):
			val := strings.TrimPrefix(arg, "-o=")
			if strings.TrimSpace(val) == "" {
				return exportOptions{}, false, errors.New("missing value for --output")
			}
			opts.output = val
		case strings.HasPrefix(arg, "-"):
			return exportOptions{}, false, fmt.Errorf("unknown flag %q", arg)
		default:
			return exportOptions{}, false, fmt.Errorf("unexpected argument %q", arg)
		}
	}

	if !opts.brewfile {
		return exportOptions{}, false, errors.New("missing required flag --brewfile")
	}
	return opts, false, nil
}

func exportBrewfile(dir string, opts exportOptions, stdout io.Writer) error {
	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return err
	}

	content := manifest.FormatBrewfile(m)
	if opts.output == "" {
		if _, err := io.WriteString(stdout, content); err != nil {
			return err
		}
		return nil
	}

	if err := os.WriteFile(opts.output, []byte(content), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", opts.output, err)
	}
	if _, err := fmt.Fprintf(stdout, "Exported Brewfile to %s.\n", opts.output); err != nil {
		return err
	}
	return nil
}
