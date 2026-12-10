package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const runUsageText = `Usage:
  brewbox run <script> [args...]
  brewbox run [--] <cmd> [args...]

Run a named script from brewbox.json or a single command inside the project environment.
Use -- to run a direct command even when a script shares the same name.

Flags:
  -h, --help  Show help
`

type parsedRunArgs struct {
	cmdName     string
	cmdArgs     []string
	forceDirect bool
	showHelp    bool
}

func runRun(args []string, out outputStreams) int {
	parsed, err := parseRunArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\nRun 'brewbox run --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if parsed.showHelp {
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

	m, err := loadEffectiveManifest(dir)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	cmd, err := buildProjectCommand(dir, m, parsed)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox run: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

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

func buildProjectCommand(dir string, m *manifest.Manifest, parsed parsedRunArgs) (*exec.Cmd, error) {
	env := prefix.New(dir).EnvForManifest(os.Environ(), m)

	var cmd *exec.Cmd
	if !parsed.forceDirect {
		if script, ok := m.Scripts[parsed.cmdName]; ok && len(script) > 0 {
			var shArgs []string
			if len(script) > 1 {
				shArgs = append([]string{"-e", "-c", strings.Join(script, "\n"), parsed.cmdName}, parsed.cmdArgs...)
			} else {
				shArgs = append([]string{"-c", script[0], parsed.cmdName}, parsed.cmdArgs...)
			}
			cmd = exec.Command("/bin/sh", shArgs...)
		}
	}
	if cmd == nil {
		resolved, err := prefix.LookPath(parsed.cmdName, env)
		if err != nil {
			return nil, err
		}
		cmd = exec.Command(resolved, parsed.cmdArgs...)
	}

	cmd.Env = env
	return cmd, nil
}

func parseRunArgs(args []string) (parsedRunArgs, error) {
	if len(args) == 0 {
		return parsedRunArgs{}, errors.New("missing command")
	}

	switch {
	case args[0] == "-h" || args[0] == "--help":
		return parsedRunArgs{showHelp: true}, nil
	case args[0] == "--":
		if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
			return parsedRunArgs{}, errors.New("missing command")
		}
		return parsedRunArgs{cmdName: args[1], cmdArgs: args[2:], forceDirect: true}, nil
	case strings.HasPrefix(args[0], "-"):
		return parsedRunArgs{}, fmt.Errorf("unknown flag %q", args[0])
	default:
		if strings.TrimSpace(args[0]) == "" {
			return parsedRunArgs{}, errors.New("missing command")
		}
		return parsedRunArgs{cmdName: args[0], cmdArgs: args[1:]}, nil
	}
}
