package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const statusUsageText = `Usage: brewbox status

Show active prefix, mode, shims, declared packages, and drifted isolated packages

Flags:
  -h, --help  Show help
`

func runStatus(args []string, out outputStreams) int {
	if len(args) > 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			if _, err := io.WriteString(out.stdout, statusUsageText); err != nil {
				return 1
			}
			return 0
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox status: unexpected argument %q\nRun 'brewbox status --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox status: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	m, err := loadEffectiveManifest(dir)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox status: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	report, err := newPrefixInspector(dir).Status(context.Background(), m)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox status: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	if err := writeStatusReport(out.stdout, report); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox status: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func writeStatusReport(w io.Writer, report *prefix.StatusReport) error {
	if _, err := fmt.Fprintf(w, "Project: %s\nPrefix:  %s (%s)\nMode:    %s\n", report.ProjectDir, report.PrefixDir, report.PrefixState(), report.Mode); err != nil {
		return err
	}

	hasHostPackages := slices.ContainsFunc(report.Packages, func(pkg prefix.PackageStatus) bool {
		return pkg.Source == manifest.SourceHost
	})
	if report.Mode == manifest.ModeStrict || report.HostShimsExist || hasHostPackages {
		shimsState := "missing"
		if report.HostShimsExist {
			shimsState = "present"
		}
		if _, err := fmt.Fprintf(w, "Shims:   %s\n", shimsState); err != nil {
			return err
		}
	}

	if _, err := io.WriteString(w, "Packages:\n"); err != nil {
		return err
	}
	if len(report.Packages) == 0 {
		if _, err := io.WriteString(w, "  (none)\n"); err != nil {
			return err
		}
	} else {
		for _, pkg := range report.Packages {
			state := "missing"
			if pkg.Installed {
				state = "installed"
			}
			if _, err := fmt.Fprintf(w, "  %s (%s): %s\n", pkg.Formula, pkg.Source, state); err != nil {
				return err
			}
		}
	}

	if len(report.DriftedIsolated) > 0 {
		if _, err := io.WriteString(w, "Drifted isolated packages:\n"); err != nil {
			return err
		}
		for _, formula := range report.DriftedIsolated {
			if _, err := fmt.Fprintf(w, "  %s\n", formula); err != nil {
				return err
			}
		}
		if _, err := io.WriteString(w, "Run \"brewbox clean\" to prune unused isolated packages.\n"); err != nil {
			return err
		}
	}
	return nil
}
