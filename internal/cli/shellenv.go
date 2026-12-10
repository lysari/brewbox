package cli

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const shellenvUsageText = `Usage: brewbox shellenv

Print POSIX shell export commands for the project environment

Example:
  eval "$(brewbox shellenv)"

Flags:
  -h, --help  Show help
`

func runShellenv(args []string, out outputStreams) int {
	if len(args) > 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			if _, err := io.WriteString(out.stdout, shellenvUsageText); err != nil {
				return 1
			}
			return 0
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox shellenv: unexpected argument %q\nRun 'brewbox shellenv --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shellenv: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	m, err := loadEffectiveManifest(dir)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shellenv: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	projPrefix := prefix.New(dir)
	projectEnv := projPrefix.EnvForManifest(os.Environ(), m)
	if _, err := io.WriteString(out.stdout, formatShellenv(projectEnv, m)); err != nil {
		return 1
	}
	return 0
}

func formatShellenv(projectEnv []string, m *manifest.Manifest) string {
	envMap := make(map[string]string, len(projectEnv))
	for _, entry := range projectEnv {
		if k, v, ok := strings.Cut(entry, "="); ok {
			envMap[k] = v
		}
	}

	var b strings.Builder
	writeShellExport(&b, prefix.EnvActiveVar, envMap[prefix.EnvActiveVar])
	writeShellExport(&b, prefix.EnvRootVar, envMap[prefix.EnvRootVar])
	writeShellExport(&b, prefix.EnvModeVar, envMap[prefix.EnvModeVar])
	writeShellExport(&b, "PATH", envMap["PATH"])

	for _, key := range slices.Sorted(maps.Keys(m.Env)) {
		switch key {
		case "PATH", prefix.EnvActiveVar, prefix.EnvRootVar, prefix.EnvModeVar:
			continue
		}
		writeShellExport(&b, key, envMap[key])
	}
	return b.String()
}

func writeShellExport(b *strings.Builder, key, value string) {
	fmt.Fprintf(b, "export %s=%s\n", key, quoteShellArg(value))
}
