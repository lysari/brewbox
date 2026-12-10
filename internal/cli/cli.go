package cli

import (
	"context"
	"fmt"
	"io"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

var Version = "0.1.0-dev"

const usageText = `brewbox - per-project Homebrew package isolation

Usage:
  brewbox <command> [args]

Commands:
  init       Create brewbox.json, initialize .brewbox/, and update .gitignore
  add        Add a package to brewbox.json and install or verify it
  remove     Remove a package from brewbox.json and uninstall if isolated
  install    Reconcile .brewbox/ with brewbox.json and verify host packages
  shell      Start an interactive subshell with the project environment
  run        Run a single command inside the project environment

Flags:
  -h, --help     Show help
  -v, --version  Show version
`

type outputStreams struct {
	stdout io.Writer
	stderr io.Writer
}

type packageManager interface {
	Add(ctx context.Context, name string, pkg manifest.Package, out io.Writer) error
	Remove(ctx context.Context, name string, pkg manifest.Package, out io.Writer) error
}

var newPackageManager = func(dir string) packageManager {
	return prefix.New(dir)
}

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if _, err := io.WriteString(stdout, usageText); err != nil {
			return 1
		}
		return 0
	}

	out := outputStreams{stdout: stdout, stderr: stderr}
	switch args[0] {
	case "-h", "--help", "help":
		if _, err := io.WriteString(stdout, usageText); err != nil {
			return 1
		}
		return 0
	case "-v", "--version", "version":
		if _, err := fmt.Fprintf(stdout, "brewbox %s\n", Version); err != nil {
			return 1
		}
		return 0
	case "init":
		return runInit(args[1:], out)
	case "add":
		return runAdd(args[1:], out)
	case "remove":
		return runRemove(args[1:], out)
	case "install":
		return runInstall(args[1:], out)
	case "shell":
		return runShell(args[1:], out)
	case "run":
		return runRun(args[1:], out)
	default:
		if _, err := fmt.Fprintf(stderr, "brewbox: unknown command %q\nRun 'brewbox --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}
}
