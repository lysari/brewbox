package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"brewbox/internal/prefix"
	"brewbox/internal/runtime"
)

type execSpec struct {
	name   string
	args   []string
	env    []string
	stdout io.Writer
	stderr io.Writer
}

type preflightContext struct {
	cwd          string
	cmdName      string
	resolvedPath string
	reg          *runtime.Registry
	mgr          hostFormulaEnsurer
	stderr       io.Writer
}

type retryContext struct {
	cwd            string
	args           []string
	baseEnv        []string
	shimmedFormula string
	stderrOutput   string
	reg            *runtime.Registry
	mgr            hostFormulaEnsurer
	out            outputStreams
}

var listInstalledHostFormulas = func(ctx context.Context, dir string) ([]string, error) {
	return prefix.New(dir).InstalledHostFormulas(ctx)
}

func runPassthrough(args []string, out outputStreams) int {
	baseEnv := os.Environ()
	var resolvedPath string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if path, err := prefix.LookPath(args[0], baseEnv); err == nil {
			resolvedPath = path
		}
	}
	if resolvedPath == "" {
		name := ""
		if len(args) > 0 {
			name = args[0]
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox: unknown command %q\nRun 'brewbox --help' for usage.\n", name); err != nil {
			return 1
		}
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		return reportFormulaError("brewbox", fmt.Errorf("getting working directory: %w", err), out.stderr)
	}

	ctx := context.Background()
	reg := runtime.DefaultRegistry()
	mgr := newHostFormulaEnsurer(cwd)

	shimsDir, shimmedFormula, err := resolvePreflightShims(ctx, preflightContext{
		cwd:          cwd,
		cmdName:      args[0],
		resolvedPath: resolvedPath,
		reg:          reg,
		mgr:          mgr,
		stderr:       out.stderr,
	})
	if err != nil {
		return reportFormulaError("brewbox", err, out.stderr)
	}
	env := baseEnv
	if shimsDir != "" {
		defer cleanupTempDir(shimsDir, out.stderr)
		env = prefix.PrependShimsEnv(baseEnv, shimsDir)
	}

	var stderrBuf bytes.Buffer
	exitCode, runErr := runCommandWithEnv(execSpec{
		name:   args[0],
		args:   args[1:],
		env:    env,
		stdout: out.stdout,
		stderr: io.MultiWriter(out.stderr, &stderrBuf),
	})
	if runErr != nil {
		return reportFormulaError("brewbox", runErr, out.stderr)
	}
	if exitCode == 0 {
		return 0
	}

	return retryWithDetectedFormula(ctx, retryContext{
		cwd:            cwd,
		args:           args,
		baseEnv:        baseEnv,
		shimmedFormula: shimmedFormula,
		stderrOutput:   stderrBuf.String(),
		reg:            reg,
		mgr:            mgr,
		out:            out,
	}, exitCode)
}

func resolvePreflightShims(ctx context.Context, p preflightContext) (string, string, error) {
	req, err := p.reg.DetectPreflight(p.cwd, p.cmdName, p.resolvedPath)
	if err != nil {
		return "", "", fmt.Errorf("detecting runtime for %s: %w", p.cmdName, err)
	}
	if req == nil {
		return "", "", nil
	}

	installed, err := listInstalledHostFormulas(ctx, p.cwd)
	if err != nil {
		return "", "", err
	}
	formula, err := p.reg.ResolveFormula(*req, installed)
	if err != nil {
		return "", "", err
	}

	shimsDir, err := prepareFormulaShims(ctx, p.mgr, formulaEnsureOptions{
		formula:    formula,
		reason:     fmt.Sprintf("Detected %s %s from %s.", req.Runtime, req.Constraint, req.Source),
		nonTTYHint: fmt.Sprintf(`run "brew install %s" or use "brewbox with --yes %s -- ..."`, formula, formula),
		stderr:     p.stderr,
	})
	if err != nil {
		return "", "", err
	}
	return shimsDir, formula, nil
}

func retryWithDetectedFormula(ctx context.Context, r retryContext, originalExit int) int {
	retryReq, ok := r.reg.DetectFromOutput(r.stderrOutput)
	if !ok {
		return originalExit
	}

	installed, err := listInstalledHostFormulas(ctx, r.cwd)
	if err != nil {
		return originalExit
	}

	retryFormula, err := r.reg.ResolveFormula(*retryReq, installed)
	if err != nil || retryFormula == r.shimmedFormula {
		return originalExit
	}

	if _, writeErr := fmt.Fprintf(r.out.stderr, "brewbox: detected %s %s requirement from stderr; using %s\n", retryReq.Runtime, retryReq.Constraint, retryFormula); writeErr != nil {
		return 1
	}

	retryShimsDir, err := prepareFormulaShims(ctx, r.mgr, formulaEnsureOptions{
		formula:    retryFormula,
		nonTTYHint: fmt.Sprintf(`run "brew install %s" or use "brewbox with --yes %s -- ..."`, retryFormula, retryFormula),
		stderr:     r.out.stderr,
	})
	if err != nil {
		return reportFormulaError("brewbox", err, r.out.stderr)
	}
	defer cleanupTempDir(retryShimsDir, r.out.stderr)

	retryCode, retryErr := runCommandWithEnv(execSpec{
		name:   r.args[0],
		args:   r.args[1:],
		env:    prefix.PrependShimsEnv(r.baseEnv, retryShimsDir),
		stdout: r.out.stdout,
		stderr: r.out.stderr,
	})
	if retryErr != nil {
		return reportFormulaError("brewbox", retryErr, r.out.stderr)
	}
	return retryCode
}

func prepareFormulaShims(ctx context.Context, mgr hostFormulaEnsurer, opts formulaEnsureOptions) (string, error) {
	if err := ensureHostFormulaReady(ctx, mgr, opts); err != nil {
		return "", err
	}

	shimsDir, err := os.MkdirTemp("", "brewbox-with-*")
	if err != nil {
		return "", fmt.Errorf("creating temp shims directory: %w", err)
	}
	if err := mgr.LinkHostFormulas(ctx, []string{opts.formula}, shimsDir); err != nil {
		if rmErr := os.RemoveAll(shimsDir); rmErr != nil {
			return "", errors.Join(err, rmErr)
		}
		return "", err
	}
	return shimsDir, nil
}

func runCommandWithEnv(spec execSpec) (int, error) {
	execPath, err := prefix.LookPath(spec.name, spec.env)
	if err != nil {
		return 1, err
	}

	cmd := exec.Command(execPath, spec.args...)
	cmd.Env = spec.env
	cmd.Stdin = os.Stdin
	cmd.Stdout = spec.stdout
	cmd.Stderr = spec.stderr

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), nil
		}
		return 1, err
	}
	return 0, nil
}
