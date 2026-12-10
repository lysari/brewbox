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

const (
	defaultShell = "/bin/zsh"
	promptPrefix = "[brewbox] "
	defaultPS1   = "[brewbox] $ "
)

const shellUsageText = `Usage: brewbox shell

Start an interactive subshell with the project environment
`

func runShell(args []string, out outputStreams) int {
	if len(args) > 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			if _, err := io.WriteString(out.stdout, shellUsageText); err != nil {
				return 1
			}
			return 0
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox shell: unexpected argument %q\nRun 'brewbox shell --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shell: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = fmt.Errorf("%s not found; run \"brewbox init\" first", manifest.FileName)
		}
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shell: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	if isActiveShellForDir(dir) {
		if _, err := fmt.Fprintf(out.stdout, "already inside brewbox shell for %s\n", dir); err != nil {
			return 1
		}
		return 0
	}

	projectName := strings.TrimSpace(m.Name)
	if projectName == "" {
		projectName = filepath.Base(dir)
	}

	return execProjectShell(dir, projectName, out)
}

func execProjectShell(dir, projectName string, out outputStreams) int {
	shellPath := strings.TrimSpace(os.Getenv("SHELL"))
	if shellPath == "" {
		shellPath = defaultShell
	}

	p := prefix.New(dir)
	cmd, cleanup, err := buildShellCommand(shellPath, p)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shell: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	if cleanup != nil {
		defer cleanup()
	}

	if _, err := fmt.Fprintf(out.stdout, "Entering brewbox shell (%s). Type 'exit' to leave.\n", projectName); err != nil {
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
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shell: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func buildShellCommand(shellPath string, p *prefix.Prefix) (*exec.Cmd, func(), error) {
	baseEnv := p.Env(os.Environ())
	pathPrefix := p.BinDir() + string(os.PathListSeparator) + p.SbinDir()

	switch filepath.Base(shellPath) {
	case "zsh":
		return buildZshCommand(shellPath, baseEnv, pathPrefix)
	case "bash":
		return buildBashCommand(shellPath, baseEnv, pathPrefix)
	default:
		cmd := exec.Command(shellPath)
		cmd.Env = addPromptPrefix(baseEnv)
		return cmd, nil, nil
	}
}

func buildZshCommand(shellPath string, baseEnv []string, pathPrefix string) (*exec.Cmd, func(), error) {
	tmpDir, err := os.MkdirTemp("", "brewbox-zsh-*")
	if err != nil {
		return nil, nil, fmt.Errorf("creating temporary zsh config dir: %w", err)
	}

	origZdotdir := os.Getenv("ZDOTDIR")
	sourceDir := origZdotdir
	if sourceDir == "" {
		sourceDir = os.Getenv("HOME")
	}

	var zshenv strings.Builder
	if sourceDir != "" {
		origEnvFile := quoteShellArg(filepath.Join(sourceDir, ".zshenv"))
		fmt.Fprintf(&zshenv, "if [ -f %s ]; then\n  . %s\nfi\n", origEnvFile, origEnvFile)
	}
	if err := os.WriteFile(filepath.Join(tmpDir, ".zshenv"), []byte(zshenv.String()), 0o600); err != nil {
		return nil, nil, fmt.Errorf("writing temporary .zshenv: %w", errors.Join(err, os.RemoveAll(tmpDir)))
	}

	var zshrc strings.Builder
	if origZdotdir != "" {
		fmt.Fprintf(&zshrc, "export ZDOTDIR=%s\n", quoteShellArg(origZdotdir))
	} else {
		zshrc.WriteString("unset ZDOTDIR\n")
	}
	if sourceDir != "" {
		origRCFile := quoteShellArg(filepath.Join(sourceDir, ".zshrc"))
		fmt.Fprintf(&zshrc, "if [ -f %s ]; then\n  . %s\nfi\n", origRCFile, origRCFile)
	}
	fmt.Fprintf(&zshrc, "export PATH=%s\"${PATH:+:$PATH}\"\n", quoteShellArg(pathPrefix))
	zshrc.WriteString("case \"${PROMPT:-}\" in\n")
	zshrc.WriteString("  \"[brewbox]\"*) ;;\n")
	zshrc.WriteString("  *) PROMPT=\"[brewbox] ${PROMPT:-%# }\" ;;\n")
	zshrc.WriteString("esac\n")

	if err := os.WriteFile(filepath.Join(tmpDir, ".zshrc"), []byte(zshrc.String()), 0o600); err != nil {
		return nil, nil, fmt.Errorf("writing temporary .zshrc: %w", errors.Join(err, os.RemoveAll(tmpDir)))
	}

	cmd := exec.Command(shellPath)
	cmd.Env = setEnvVar(baseEnv, "ZDOTDIR", tmpDir)
	return cmd, func() { os.RemoveAll(tmpDir) }, nil
}

func buildBashCommand(shellPath string, baseEnv []string, pathPrefix string) (*exec.Cmd, func(), error) {
	tmpFile, err := os.CreateTemp("", "brewbox-bash-*.rc")
	if err != nil {
		return nil, nil, fmt.Errorf("creating temporary bash rcfile: %w", err)
	}
	tmpPath := tmpFile.Name()

	var rc strings.Builder
	if home := os.Getenv("HOME"); home != "" {
		origRCFile := quoteShellArg(filepath.Join(home, ".bashrc"))
		fmt.Fprintf(&rc, "if [ -f %s ]; then\n  . %s\nfi\n", origRCFile, origRCFile)
	}
	fmt.Fprintf(&rc, "export PATH=%s\"${PATH:+:$PATH}\"\n", quoteShellArg(pathPrefix))
	rc.WriteString("case \"${PS1:-}\" in\n")
	rc.WriteString("  \"[brewbox]\"*) ;;\n")
	rc.WriteString("  *) PS1=\"[brewbox] ${PS1:-\\$ }\" ;;\n")
	rc.WriteString("esac\n")

	if _, err := io.WriteString(tmpFile, rc.String()); err != nil {
		return nil, nil, fmt.Errorf("writing temporary bash rcfile: %w", errors.Join(err, tmpFile.Close(), os.Remove(tmpPath)))
	}
	if err := tmpFile.Close(); err != nil {
		return nil, nil, fmt.Errorf("closing temporary bash rcfile: %w", errors.Join(err, os.Remove(tmpPath)))
	}

	cmd := exec.Command(shellPath, "--rcfile", tmpPath)
	cmd.Env = baseEnv
	return cmd, func() { os.Remove(tmpPath) }, nil
}

func quoteShellArg(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func setEnvVar(env []string, key, value string) []string {
	updated := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		k, _, hasSep := strings.Cut(entry, "=")
		if hasSep && k == key {
			if !replaced {
				updated = append(updated, key+"="+value)
				replaced = true
			}
			continue
		}
		updated = append(updated, entry)
	}
	if !replaced {
		updated = append(updated, key+"="+value)
	}
	return updated
}

func isActiveShellForDir(dir string) bool {
	if os.Getenv(prefix.EnvActiveVar) != "1" {
		return false
	}
	root := os.Getenv(prefix.EnvRootVar)
	if root == "" {
		return false
	}
	return filepath.Clean(root) == filepath.Clean(dir)
}

func addPromptPrefix(env []string) []string {
	updated := make([]string, 0, len(env)+1)
	foundPS1 := false
	for _, entry := range env {
		key, val, hasSep := strings.Cut(entry, "=")
		if hasSep && key == "PS1" {
			foundPS1 = true
			if !strings.HasPrefix(val, promptPrefix) {
				entry = "PS1=" + promptPrefix + val
			}
		}
		updated = append(updated, entry)
	}
	if !foundPS1 {
		updated = append(updated, "PS1="+defaultPS1)
	}
	return updated
}
