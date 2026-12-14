package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"brewbox/internal/lockfile"
	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

var Version = "0.1.0-dev"

const usageText = `brewbox (alias: bbox) - per-project Homebrew package isolation

Usage:
  brewbox <command> [args]
  brewbox <cmd> [args...]

Commands:
  init        Create brewbox.json, initialize .brewbox/, and update .gitignore
  add         Add a package to brewbox.json and install it
  pin         Extract and pin an exact formula version into .brewbox/tap/
  remove      Remove a package from brewbox.json and its shim (or uninstall if isolated)
  install     Reconcile .brewbox/ and host Homebrew packages with brewbox.json
  update      Upgrade isolated packages in .brewbox/ and refresh brewbox.lock
  shell       Start an interactive subshell with the project environment
  shellenv    Print POSIX shell export commands for the project environment
  run         Run a single command inside the project environment
  with        Run a command with temporary Homebrew formula shims (no brewbox.json)
  generate    Generate integration files for tools like direnv
  import      Import Homebrew formulas from a Brewfile into brewbox.json
  export      Export brewbox.json packages to a Brewfile
  status      Show active prefix, mode, shims, declared packages, and drift
  doctor      Diagnose host Homebrew, shims, prefix health, and relocatability
  clean       Prune unused isolated packages or reset .brewbox/
  global      Manage user-wide default packages and config
  completion  Generate shell completion scripts for zsh, bash, or fish

Flags:
  -h, --help     Show help
  -v, --version  Show version
`

type outputStreams struct {
	stdout io.Writer
	stderr io.Writer
}

type packageManager interface {
	Add(ctx context.Context, name string, pkg manifest.Package, allowSourceBuild bool, out io.Writer) error
	Remove(ctx context.Context, name string, pkg manifest.Package, out io.Writer) error
	SyncHostShims(ctx context.Context, m *manifest.Manifest) error
	ResolveLock(ctx context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error)
}

var newPackageManager = func(dir string) packageManager {
	return prefix.New(dir)
}

type prefixInspector interface {
	Status(ctx context.Context, m *manifest.Manifest) (*prefix.StatusReport, error)
	Doctor(ctx context.Context, m *manifest.Manifest) (*prefix.DoctorReport, error)
	Clean(ctx context.Context, m *manifest.Manifest, reset bool, out io.Writer) error
}

var newPrefixInspector = func(dir string) prefixInspector {
	return prefix.New(dir)
}

type prefixInstaller interface {
	Install(ctx context.Context, m *manifest.Manifest, allowSourceBuild bool, out io.Writer) error
	ResolveLock(ctx context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error)
	VerifyLockedBottles(ctx context.Context, lf *lockfile.Lockfile) error
}

var newPrefixInstaller = func(dir string) prefixInstaller {
	return prefix.New(dir)
}

type prefixUpdater interface {
	Update(ctx context.Context, m *manifest.Manifest, targets []string, out io.Writer) (*lockfile.Lockfile, error)
}

var newPrefixUpdater = func(dir string) prefixUpdater {
	return prefix.New(dir)
}

type prefixPinner interface {
	Pin(ctx context.Context, name, version string, out io.Writer) error
	ResolveLock(ctx context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error)
}

var newPrefixPinner = func(dir string) prefixPinner {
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
	case "pin":
		return runPin(args[1:], out)
	case "remove":
		return runRemove(args[1:], out)
	case "install":
		return runInstall(args[1:], out)
	case "update":
		return runUpdate(args[1:], out)
	case "shell":
		return runShell(args[1:], out)
	case "shellenv":
		return runShellenv(args[1:], out)
	case "run":
		return runRun(args[1:], out)
	case "with":
		return runWith(args[1:], out)
	case "generate":
		return runGenerate(args[1:], out)
	case "import":
		return runImport(args[1:], out)
	case "export":
		return runExport(args[1:], out)
	case "status":
		return runStatus(args[1:], out)
	case "doctor":
		return runDoctor(args[1:], out)
	case "clean":
		return runClean(args[1:], out)
	case "global":
		return runGlobal(args[1:], out)
	case "completion":
		return runCompletion(args[1:], out)
	default:
		return runPassthrough(args, out)
	}
}

func loadEffectiveManifest(dir string) (*manifest.Manifest, error) {
	projectManifest, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		return nil, err
	}

	globalPath, err := manifest.GlobalPath()
	if err != nil {
		return nil, err
	}
	globalManifest, err := manifest.LoadOptional(globalPath)
	if err != nil {
		return nil, fmt.Errorf("loading global config: %w", err)
	}
	return manifest.Merge(globalManifest, projectManifest), nil
}
