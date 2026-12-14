package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"brewbox/internal/prefix"
)

const withUsageText = `Usage:
  brewbox with [-y|--yes] <pkg>[,<pkg>...] -- <cmd> [args...]

Run a command with temporary Homebrew formula shims prepended to PATH without
creating brewbox.json or .brewbox/. Missing formulas prompt to install prebuilt
bottles via host Homebrew (or auto-install with -y/--yes).

Flags:
  -y, --yes   Install missing formulas without prompting
  -h, --help  Show help
`

type hostFormulaEnsurer interface {
	IsHostFormulaInstalled(ctx context.Context, formula string) (bool, error)
	InstallHostFormula(ctx context.Context, formula string, out io.Writer) error
	LinkHostFormulas(ctx context.Context, formulas []string, shimsDir string) error
}

type formulaEnsureOptions struct {
	formula    string
	autoYes    bool
	reason     string
	nonTTYHint string
	stderr     io.Writer
}

var (
	newHostFormulaEnsurer = func(dir string) hostFormulaEnsurer {
		return prefix.New(dir)
	}
	promptStdin        io.Reader = os.Stdin
	isInteractiveInput           = func() bool {
		info, err := os.Stdin.Stat()
		if err != nil {
			return false
		}
		return info.Mode()&os.ModeCharDevice != 0
	}
	errInstallCancelled = errors.New("installation cancelled")
)

type parsedWithArgs struct {
	formulas []string
	cmdName  string
	cmdArgs  []string
	autoYes  bool
	showHelp bool
}

func runWith(args []string, out outputStreams) int {
	parsed, err := parseWithArgs(args)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox with: %v\nRun 'brewbox with --help' for usage.\n", err); writeErr != nil {
			return 1
		}
		return 2
	}
	if parsed.showHelp {
		if _, err := io.WriteString(out.stdout, withUsageText); err != nil {
			return 1
		}
		return 0
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox with: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	ctx := context.Background()
	mgr := newHostFormulaEnsurer(dir)
	shimsDir, err := prepareWithShims(ctx, mgr, parsed, out.stderr)
	if err != nil {
		return reportFormulaError("brewbox with", err, out.stderr)
	}
	defer cleanupTempDir(shimsDir, out.stderr)

	exitCode, err := runCommandWithEnv(execSpec{
		name:   parsed.cmdName,
		args:   parsed.cmdArgs,
		env:    prefix.PrependShimsEnv(os.Environ(), shimsDir),
		stdout: out.stdout,
		stderr: out.stderr,
	})
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox with: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return exitCode
}

func prepareWithShims(ctx context.Context, mgr hostFormulaEnsurer, parsed parsedWithArgs, stderr io.Writer) (string, error) {
	for _, formula := range parsed.formulas {
		err := ensureHostFormulaReady(ctx, mgr, formulaEnsureOptions{
			formula:    formula,
			autoYes:    parsed.autoYes,
			nonTTYHint: fmt.Sprintf(`run "brew install %s" or pass --yes`, formula),
			stderr:     stderr,
		})
		if err != nil {
			return "", err
		}
	}

	shimsDir, err := os.MkdirTemp("", "brewbox-with-*")
	if err != nil {
		return "", fmt.Errorf("creating temp shims directory: %w", err)
	}
	if err := mgr.LinkHostFormulas(ctx, parsed.formulas, shimsDir); err != nil {
		if rmErr := os.RemoveAll(shimsDir); rmErr != nil {
			return "", errors.Join(err, rmErr)
		}
		return "", err
	}
	return shimsDir, nil
}

func parseWithArgs(args []string) (parsedWithArgs, error) {
	if len(args) == 0 {
		return parsedWithArgs{}, errors.New("missing packages and command")
	}

	var parsed parsedWithArgs
	seen := make(map[string]bool)
	foundSep := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			foundSep = true
			if i+1 >= len(args) || strings.TrimSpace(args[i+1]) == "" {
				return parsedWithArgs{}, errors.New(`missing command after "--"`)
			}
			parsed.cmdName = args[i+1]
			parsed.cmdArgs = args[i+2:]
			break
		}

		switch {
		case arg == "-h" || arg == "--help":
			return parsedWithArgs{showHelp: true}, nil
		case arg == "-y" || arg == "--yes":
			parsed.autoYes = true
		case strings.HasPrefix(arg, "-"):
			return parsedWithArgs{}, fmt.Errorf("unknown flag %q", arg)
		default:
			for part := range strings.SplitSeq(arg, ",") {
				formula := strings.TrimSpace(part)
				if formula == "" {
					return parsedWithArgs{}, fmt.Errorf("invalid empty package name in %q", arg)
				}
				if !seen[formula] {
					seen[formula] = true
					parsed.formulas = append(parsed.formulas, formula)
				}
			}
		}
	}

	if !foundSep {
		return parsedWithArgs{}, errors.New(`missing "--" before command`)
	}
	if len(parsed.formulas) == 0 {
		return parsedWithArgs{}, errors.New("missing package name")
	}
	return parsed, nil
}

func ensureHostFormulaReady(ctx context.Context, mgr hostFormulaEnsurer, opts formulaEnsureOptions) error {
	installed, err := mgr.IsHostFormulaInstalled(ctx, opts.formula)
	if err != nil {
		return err
	}
	if installed {
		return nil
	}

	if !opts.autoYes {
		if !isInteractiveInput() {
			if opts.reason != "" {
				return fmt.Errorf("%s: formula %q is not installed; %s", opts.reason, opts.formula, opts.nonTTYHint)
			}
			return fmt.Errorf("formula %q is not installed; %s", opts.formula, opts.nonTTYHint)
		}

		prompt := fmt.Sprintf("Formula %s is not installed. Install prebuilt bottle via Homebrew? [Y/n] ", opts.formula)
		if opts.reason != "" {
			prompt = opts.reason + "\n" + prompt
		}
		confirmed, err := promptConfirmInstall(prompt, promptStdin, opts.stderr)
		if err != nil {
			return err
		}
		if !confirmed {
			return fmt.Errorf("cancelled installing %s: %w", opts.formula, errInstallCancelled)
		}
	}

	return mgr.InstallHostFormula(ctx, opts.formula, opts.stderr)
}

func promptConfirmInstall(prompt string, in io.Reader, stderr io.Writer) (bool, error) {
	if _, err := io.WriteString(stderr, prompt); err != nil {
		return false, err
	}

	reader := bufio.NewReader(in)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return false, fmt.Errorf("reading confirmation: %w", err)
	}
	if errors.Is(err, io.EOF) && strings.TrimSpace(line) == "" {
		return false, nil
	}

	switch strings.ToLower(strings.TrimSpace(line)) {
	case "", "y", "yes":
		return true, nil
	default:
		return false, nil
	}
}

func reportFormulaError(prefixLabel string, err error, stderr io.Writer) int {
	if _, writeErr := fmt.Fprintf(stderr, "%s: %v\n", prefixLabel, err); writeErr != nil {
		return 1
	}
	return 1
}

func cleanupTempDir(dir string, stderr io.Writer) {
	if err := os.RemoveAll(dir); err != nil {
		if _, writeErr := fmt.Fprintf(stderr, "brewbox: cleaning up temporary directory %s: %v\n", dir, err); writeErr != nil {
			return
		}
	}
}
