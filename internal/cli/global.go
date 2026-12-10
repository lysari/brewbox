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
	"brewbox/internal/prefix"
)

const globalUsageText = `Usage: brewbox global <subcommand> [args]

Manage user-wide default packages and config (~/.config/brewbox/brewbox.json)

Subcommands:
  init    Create the global brewbox.json config file
  add     Add a package to the global brewbox.json
  remove  Remove a package from the global brewbox.json
  list    Show the global config path and declared defaults
  path    Print the resolved global config path

Flags:
  -h, --help  Show help
`

const globalInitUsageText = `Usage: brewbox global init

Create the global brewbox.json config file

Flags:
  -h, --help  Show help
`

const globalAddUsageText = `Usage: brewbox global add <pkg> [--host|--isolated] [--version <v>]

Add a package to the global brewbox.json

Flags:
  --host             Use host Homebrew and expose via .brewbox/host-shims/ (default)
  --isolated         Install into project .brewbox/ prefix instead of host Homebrew
  --version <v>      Pin a Homebrew versioned formula (e.g. 22 for node@22)
  -h, --help         Show help
`

const globalRemoveUsageText = `Usage: brewbox global remove <pkg>

Remove a package from the global brewbox.json

Flags:
  -h, --help  Show help
`

const globalListUsageText = `Usage: brewbox global list

Show the global config path and declared defaults

Flags:
  -h, --help  Show help
`

const globalPathUsageText = `Usage: brewbox global path

Print the resolved global config path

Flags:
  -h, --help  Show help
`

func runGlobal(args []string, out outputStreams) int {
	if len(args) == 0 {
		if _, err := io.WriteString(out.stderr, "brewbox global: missing subcommand\nRun 'brewbox global --help' for usage.\n"); err != nil {
			return 1
		}
		return 2
	}

	switch args[0] {
	case "-h", "--help", "help":
		if _, err := io.WriteString(out.stdout, globalUsageText); err != nil {
			return 1
		}
		return 0
	case "init":
		return runGlobalInit(args[1:], out)
	case "add":
		return runGlobalAdd(args[1:], out)
	case "remove":
		return runGlobalRemove(args[1:], out)
	case "list":
		return runGlobalList(args[1:], out)
	case "path":
		return runGlobalPath(args[1:], out)
	default:
		kind := "subcommand"
		if strings.HasPrefix(args[0], "-") {
			kind = "flag"
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox global: unknown %s %q\nRun 'brewbox global --help' for usage.\n", kind, args[0]); err != nil {
			return 1
		}
		return 2
	}
}

func parseGlobalNoArgs(args []string) (bool, error) {
	if len(args) == 0 {
		return false, nil
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return true, nil
	}
	if strings.HasPrefix(args[0], "-") {
		return false, fmt.Errorf("unknown flag %q", args[0])
	}
	return false, fmt.Errorf("unexpected argument %q", args[0])
}

func runGlobalInit(args []string, out outputStreams) int {
	showHelp, err := parseGlobalNoArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global init: %v\nRun 'brewbox global init --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, globalInitUsageText); err != nil {
			return 1
		}
		return 0
	}

	if err := initGlobalConfig(out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global init: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func initGlobalConfig(stdout io.Writer) error {
	path, err := manifest.GlobalPath()
	if err != nil {
		return err
	}

	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("global config already exists at %s", path)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("checking global config %s: %w", path, err)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("creating global config directory: %w", err)
	}
	if err := manifest.Save(path, manifest.Default("")); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Created global config at %s.\n", path); err != nil {
		return err
	}
	return nil
}

func parseGlobalAddArgs(args []string) (addOptions, bool, error) {
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			return addOptions{}, true, nil
		}
		if arg == "--allow-source-build" {
			return addOptions{}, false, errors.New("--allow-source-build is not supported for global add")
		}
	}
	return parseAddArgs(args)
}

func runGlobalAdd(args []string, out outputStreams) int {
	opts, showHelp, err := parseGlobalAddArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global add: %v\nRun 'brewbox global add --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, globalAddUsageText); err != nil {
			return 1
		}
		return 0
	}

	if err := addGlobalPackage(opts, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global add: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func addGlobalPackage(opts addOptions, stdout io.Writer) error {
	path, err := manifest.GlobalPath()
	if err != nil {
		return err
	}

	m, err := manifest.LoadOptional(path)
	if err != nil {
		return err
	}
	if m == nil {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("creating global config directory: %w", err)
		}
		m = manifest.Default("")
	}

	m.Packages[opts.name] = manifest.Package{
		Source:  opts.source,
		Version: opts.version,
	}
	if err := m.Validate(); err != nil {
		return err
	}
	if err := manifest.Save(path, m); err != nil {
		return err
	}

	formula := prefix.FormulaName(opts.name, opts.version)
	if _, err := fmt.Fprintf(stdout, "Added %s (%s) to %s.\n", formula, opts.source, path); err != nil {
		return err
	}
	return nil
}

func runGlobalRemove(args []string, out outputStreams) int {
	name, showHelp, err := parseRemoveArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global remove: %v\nRun 'brewbox global remove --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, globalRemoveUsageText); err != nil {
			return 1
		}
		return 0
	}

	if err := removeGlobalPackage(name, out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global remove: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func removeGlobalPackage(name string, stdout io.Writer) error {
	path, err := manifest.GlobalPath()
	if err != nil {
		return err
	}

	m, err := manifest.Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("global config not found at %s; run \"brewbox global init\" first", path)
		}
		return err
	}

	pkg, ok := m.Packages[name]
	if !ok {
		return fmt.Errorf("package %q is not in global config (%s)", name, path)
	}

	delete(m.Packages, name)
	if err := manifest.Save(path, m); err != nil {
		return err
	}

	formula := prefix.FormulaName(name, pkg.Version)
	if _, err := fmt.Fprintf(stdout, "Removed %s from %s.\n", formula, path); err != nil {
		return err
	}
	return nil
}

func runGlobalList(args []string, out outputStreams) int {
	showHelp, err := parseGlobalNoArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global list: %v\nRun 'brewbox global list --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, globalListUsageText); err != nil {
			return 1
		}
		return 0
	}

	if err := writeGlobalList(out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global list: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func writeGlobalList(w io.Writer) error {
	path, err := manifest.GlobalPath()
	if err != nil {
		return err
	}

	m, err := manifest.LoadOptional(path)
	if err != nil {
		return err
	}
	if m == nil {
		_, err := fmt.Fprintf(w, "Global config: %s (not created)\nRun \"brewbox global init\" to create it.\n", path)
		return err
	}

	if _, err := fmt.Fprintf(w, "Global config: %s\nMode: %s\n", path, m.EffectiveMode()); err != nil {
		return err
	}
	if err := writeGlobalPackages(w, m.Packages); err != nil {
		return err
	}
	if err := writeGlobalKeyValues(w, "Env", m.Env, "="); err != nil {
		return err
	}
	return writeGlobalScripts(w, m.Scripts)
}

func writeGlobalPackages(w io.Writer, pkgs map[string]manifest.Package) error {
	if _, err := io.WriteString(w, "Packages:\n"); err != nil {
		return err
	}
	if len(pkgs) == 0 {
		_, err := io.WriteString(w, "  (none)\n")
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(pkgs)) {
		pkg := pkgs[name]
		formula := prefix.FormulaName(name, pkg.Version)
		if _, err := fmt.Fprintf(w, "  %s (%s)\n", formula, pkg.Source); err != nil {
			return err
		}
	}
	return nil
}

func writeGlobalKeyValues(w io.Writer, header string, entries map[string]string, sep string) error {
	if _, err := fmt.Fprintf(w, "%s:\n", header); err != nil {
		return err
	}
	if len(entries) == 0 {
		_, err := io.WriteString(w, "  (none)\n")
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		if _, err := fmt.Fprintf(w, "  %s%s%s\n", key, sep, entries[key]); err != nil {
			return err
		}
	}
	return nil
}

func writeGlobalScripts(w io.Writer, scripts map[string]manifest.Script) error {
	if _, err := io.WriteString(w, "Scripts:\n"); err != nil {
		return err
	}
	if len(scripts) == 0 {
		_, err := io.WriteString(w, "  (none)\n")
		return err
	}
	for _, key := range slices.Sorted(maps.Keys(scripts)) {
		if _, err := fmt.Fprintf(w, "  %s: %s\n", key, scripts[key].String()); err != nil {
			return err
		}
	}
	return nil
}

func runGlobalPath(args []string, out outputStreams) int {
	showHelp, err := parseGlobalNoArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global path: %v\nRun 'brewbox global path --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, globalPathUsageText); err != nil {
			return 1
		}
		return 0
	}

	path, err := manifest.GlobalPath()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox global path: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	if _, err := fmt.Fprintf(out.stdout, "%s\n", path); err != nil {
		return 1
	}
	return 0
}
