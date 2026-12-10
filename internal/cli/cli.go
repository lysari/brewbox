package cli

import (
	"fmt"
	"io"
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

type stubCommand struct {
	name    string
	usage   string
	summary string
}

type outputStreams struct {
	stdout io.Writer
	stderr io.Writer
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
		return runStub(stubCommand{name: "init", usage: "brewbox init", summary: "Create brewbox.json, initialize .brewbox/, and update .gitignore"}, args[1:], out)
	case "add":
		return runStub(stubCommand{name: "add", usage: "brewbox add <pkg> [--isolated|--host] [--version <v>]", summary: "Add a package to brewbox.json and install or verify it"}, args[1:], out)
	case "remove":
		return runStub(stubCommand{name: "remove", usage: "brewbox remove <pkg>", summary: "Remove a package from brewbox.json and uninstall if isolated"}, args[1:], out)
	case "install":
		return runStub(stubCommand{name: "install", usage: "brewbox install", summary: "Reconcile .brewbox/ with brewbox.json and verify host packages"}, args[1:], out)
	case "shell":
		return runStub(stubCommand{name: "shell", usage: "brewbox shell", summary: "Start an interactive subshell with the project environment"}, args[1:], out)
	case "run":
		return runStub(stubCommand{name: "run", usage: "brewbox run -- <cmd>", summary: "Run a single command inside the project environment"}, args[1:], out)
	default:
		if _, err := fmt.Fprintf(stderr, "brewbox: unknown command %q\nRun 'brewbox --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}
}

func runStub(cmd stubCommand, args []string, out outputStreams) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		if _, err := fmt.Fprintf(out.stdout, "Usage: %s\n\n%s\n", cmd.usage, cmd.summary); err != nil {
			return 1
		}
		return 0
	}

	if _, err := fmt.Fprintf(out.stderr, "brewbox %s: not implemented yet\nUsage: %s\n", cmd.name, cmd.usage); err != nil {
		return 1
	}
	return 1
}
