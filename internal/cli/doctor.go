package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const doctorUsageText = `Usage: brewbox doctor

Diagnose host Homebrew, prefix health, package drift, and bottle relocatability

Flags:
  -h, --help  Show help
`

func runDoctor(args []string, out outputStreams) int {
	if len(args) > 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			if _, err := io.WriteString(out.stdout, doctorUsageText); err != nil {
				return 1
			}
			return 0
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox doctor: unexpected argument %q\nRun 'brewbox doctor --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox doctor: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	m, err := loadEffectiveManifest(dir)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox doctor: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	report, err := newPrefixInspector(dir).Doctor(context.Background(), m)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox doctor: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	if err := writeDoctorReport(out.stdout, report); err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox doctor: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	if len(report.Issues) > 0 {
		return 1
	}
	return 0
}

func writeDoctorReport(w io.Writer, report *prefix.DoctorReport) error {
	if report.Host != nil {
		if _, err := fmt.Fprintf(w, "[ok] host Homebrew: %s\n", report.Host.BrewPath); err != nil {
			return err
		}
	}

	if report.Status != nil {
		prefixState := "not bootstrapped"
		if report.Status.Bootstrapped {
			prefixState = "bootstrapped"
		}
		if _, err := fmt.Fprintf(w, "[ok] prefix: %s (%s, mode: %s)\n", report.Status.PrefixDir, prefixState, report.Status.Mode); err != nil {
			return err
		}
		for _, pkg := range report.Status.Packages {
			if pkg.Installed {
				if _, err := fmt.Fprintf(w, "[ok] %s %s: installed\n", pkg.Source, pkg.Formula); err != nil {
					return err
				}
			}
		}
		if report.Status.Mode == manifest.ModeStrict && report.Status.HostShimsExist {
			if _, err := fmt.Fprintf(w, "[ok] host shims: %s\n", filepath.Join(report.Status.PrefixDir, prefix.HostShimsDirName)); err != nil {
				return err
			}
		}
	}

	for _, warning := range report.Warnings {
		if _, err := fmt.Fprintf(w, "[warn] %s\n", warning); err != nil {
			return err
		}
	}

	for _, issue := range report.Issues {
		if _, err := fmt.Fprintf(w, "[fail] %s\n", issue); err != nil {
			return err
		}
	}

	switch {
	case len(report.Issues) == 0 && len(report.Warnings) == 0:
		_, err := io.WriteString(w, "Doctor found no issues.\n")
		return err
	case len(report.Issues) == 0:
		_, err := fmt.Fprintf(w, "Doctor found 0 issues and %d warning(s).\n", len(report.Warnings))
		return err
	default:
		_, err := fmt.Fprintf(w, "Doctor found %d issue(s) and %d warning(s).\n", len(report.Issues), len(report.Warnings))
		return err
	}
}
