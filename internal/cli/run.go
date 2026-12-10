package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const runUsageText = `Usage: brewbox run [--] <cmd> [args...]

Run a single command inside the project environment

Flags:
  -h, --help  Show help
`

func runRun(args []string, out outputStreams) int {
	cmdName, cmdArgs, showHelp, err := parseRunArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\nRun 'brewbox run --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if showHelp {
		if _, err := io.WriteString(out.stdout, runUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if _, err := manifest.Load(filepath.Join(dir, manifest.FileName)); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	return execProjectCommand(dir, cmdName, cmdArgs, out)
}

func execProjectCommand(dir, cmdName string, cmdArgs []string, out outputStreams) int {
	env := prefix.New(dir).Env(os.Environ())
	resolved, err := prefix.LookPath(cmdName, env)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	cmd := exec.Command(resolved, cmdArgs...)
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = out.stdout
	cmd.Stderr = out.stderr

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func parseRunArgs(args []string) (string, []string, bool, error) {
	if len(args) == 0 {
		return "", nil, false, errors.New("missing command")
	}

	switch {
	case args[0] == "-h" || args[0] == "--help":
		return "", nil, true, nil
	case args[0] == "--":
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			return "", nil, false, errors.New("missing command")
		}
		return args[1], args[2:], false, nil
	case strings.HasPrefix(args[0], "-"):
		return "", nil, false, fmt.Errorf("unknown flag %q", args[0])
	default:
		if strings.TrimSpace(args[0]) == "" {
			return "", nil, false, errors.New("missing command")
		}
		return args[0], args[1:], false, nil
	}
}
