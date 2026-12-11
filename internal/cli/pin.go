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

const pinUsageText = `Usage: brewbox pin <pkg>@<version>

Extract an exact formula version into .brewbox/tap/, install it, and record it in brewbox.json

Examples:
  brewbox pin jq@1.7.1

Flags:
  -h, --help  Show help
`

func runPin(args []string, out outputStreams) int {
	name, version, showHelp, err := parsePinArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox pin: %v\nRun 'brewbox pin --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, pinUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox pin: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if err := pinPackage(dir, name, version, newPrefixPinner(dir), out.stdout); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox pin: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parsePinArgs(args []string) (string, string, bool, error) {
	var spec string
	for _, arg := range args {
		switch {
		case arg == "-h" || arg == "--help":
			return "", "", true, nil
		case strings.HasPrefix(arg, "-"):
			return "", "", false, fmt.Errorf("unknown flag %q", arg)
		default:
			if spec != "" {
				return "", "", false, fmt.Errorf("unexpected argument %q", arg)
			}
			spec = arg
		}
	}

	if strings.TrimSpace(spec) == "" {
		return "", "", false, errors.New("missing package specification (expected <pkg>@<version>)")
	}
	name, version, hasAt := strings.Cut(spec, "@")
	name = strings.TrimSpace(name)
	version = strings.TrimSpace(version)
	invalidSpec := !hasAt || name == "" || version == "" || strings.Contains(version, "@")
	if invalidSpec {
		return "", "", false, fmt.Errorf("invalid package specification %q (expected <pkg>@<version>)", spec)
	}
	return name, version, false, nil
}

func pinPackage(dir, name, version string, pinner prefixPinner, stdout io.Writer) error {
	manifestPath := filepath.Join(dir, manifest.FileName)
	m, err := manifest.Load(manifestPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return err
	}

	if err := pinner.Pin(context.Background(), name, version, stdout); err != nil {
		return err
	}

	m.Packages[name] = manifest.Package{
		Source:  manifest.SourceIsolated,
		Version: version,
	}
	if err := manifest.Save(manifestPath, m); err != nil {
		return err
	}
	effective, err := loadEffectiveManifest(dir)
	if err != nil {
		return err
	}
	lf, err := pinner.ResolveLock(context.Background(), effective)
	if err != nil {
		return err
	}
	if err := lockfile.Save(filepath.Join(dir, lockfile.FileName), lf); err != nil {
		return err
	}

	formula := prefix.FormulaName(name, version)
	if _, err := fmt.Fprintf(stdout, "Pinned %s in %s.\n", formula, manifest.FileName); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "Updated %s.\n", lockfile.FileName); err != nil {
		return err
	}
	return nil
}
