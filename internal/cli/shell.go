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

	m, err := loadEffectiveManifest(dir)
	if err != nil {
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

	return execProjectShell(dir, m, out)
}

type shellConfig struct {
	shellPath  string
	baseEnv    []string
	pathLine   string
	rcPathLine string
	strict     bool
	initHook   manifest.Script
}

func execProjectShell(dir string, m *manifest.Manifest, out outputStreams) int {
	shellPath := strings.TrimSpace(os.Getenv("SHELL"))
	if shellPath == "" {
		shellPath = defaultShell
	}

	projectName := strings.TrimSpace(m.Name)
	if projectName == "" {
		projectName = filepath.Base(dir)
	}

	mode := m.EffectiveMode()
	initHook := m.Scripts["init_hook"]
	p := prefix.New(dir)
	projectEnv := p.EnvForManifest(os.Environ(), m)
	cfg := shellConfig{
		shellPath: shellPath,
		baseEnv:   projectEnv,
		initHook:  initHook,
	}

	cmd, cleanup, err := buildShellCommand(p, cfg, mode)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shell: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	if cleanup != nil {
		defer cleanup()
	}

	entryHint := fmt.Sprintf("Entering brewbox shell (%s, %s mode). Type 'exit' to leave.\n", projectName, mode)
	if _, err := io.WriteString(out.stdout, entryHint); err != nil {
		return 1
	}

	shellName := filepath.Base(shellPath)
	needsExternalInitHook := len(initHook) > 0 && shellName != "zsh" && shellName != "bash"
	if needsExternalInitHook {
		if code := runInitHook(initHook, projectEnv, out); code != 0 {
			return code
		}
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

func runInitHook(initHook manifest.Script, env []string, out outputStreams) int {
	var cmd *exec.Cmd
	if len(initHook) > 1 {
		cmd = exec.Command("/bin/sh", "-e", "-c", strings.Join(initHook, "\n"))
	} else {
		cmd = exec.Command("/bin/sh", "-c", initHook[0])
	}
	cmd.Env = env
	cmd.Stdin = os.Stdin
	cmd.Stdout = out.stdout
	cmd.Stderr = out.stderr

	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode()
		}
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox shell: running init_hook: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}
	return 0
}

func buildShellCommand(p *prefix.Prefix, cfg shellConfig, mode string) (*exec.Cmd, func(), error) {
	pathPrefix := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir()}, string(os.PathListSeparator))
	cfg.pathLine = fmt.Sprintf("export PATH=%s\"${PATH:+:$PATH}\"\n", quoteShellArg(pathPrefix))
	if mode == manifest.ModeStrict {
		cfg.strict = true
		var strictPath string
		for _, entry := range cfg.baseEnv {
			if k, v, ok := strings.Cut(entry, "="); ok && k == "PATH" {
				strictPath = v
			}
		}
		cfg.pathLine = fmt.Sprintf("export PATH=%s\n", quoteShellArg(strictPath))
		if parentPath := os.Getenv("PATH"); parentPath != "" {
			// Temporarily expose the parent PATH only while sourcing user rc files
			// so host tools invoked during startup do not fail with command not found.
			cfg.rcPathLine = fmt.Sprintf("  export PATH=%s\n", quoteShellArg(parentPath))
		}
	}

	switch filepath.Base(cfg.shellPath) {
	case "zsh":
		return buildZshCommand(cfg)
	case "bash":
		return buildBashCommand(cfg)
	default:
		cmd := exec.Command(cfg.shellPath)
		cmd.Env = addPromptPrefix(cfg.baseEnv)
		return cmd, nil, nil
	}
}

func buildZshCommand(cfg shellConfig) (*exec.Cmd, func(), error) {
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
		fmt.Fprintf(&zshenv, "if [ -f %s ]; then\n%s  . %s\nfi\n", origEnvFile, cfg.rcPathLine, origEnvFile)
		if cfg.strict {
			zshenv.WriteString(cfg.pathLine)
		}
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
		fmt.Fprintf(&zshrc, "if [ -f %s ]; then\n%s  . %s\nfi\n", origRCFile, cfg.rcPathLine, origRCFile)
	}
	zshrc.WriteString(cfg.pathLine)
	zshrc.WriteString("case \"${PROMPT:-}\" in\n")
	zshrc.WriteString("  \"[brewbox]\"*) ;;\n")
	zshrc.WriteString("  *) PROMPT=\"[brewbox] ${PROMPT:-%# }\" ;;\n")
	zshrc.WriteString("esac\n")
	writeInitHook(&zshrc, cfg.initHook)

	if err := os.WriteFile(filepath.Join(tmpDir, ".zshrc"), []byte(zshrc.String()), 0o600); err != nil {
		return nil, nil, fmt.Errorf("writing temporary .zshrc: %w", errors.Join(err, os.RemoveAll(tmpDir)))
	}

	cmd := exec.Command(cfg.shellPath)
	cmd.Env = setEnvVar(cfg.baseEnv, "ZDOTDIR", tmpDir)
	return cmd, func() { os.RemoveAll(tmpDir) }, nil
}

func buildBashCommand(cfg shellConfig) (*exec.Cmd, func(), error) {
	tmpFile, err := os.CreateTemp("", "brewbox-bash-*.rc")
	if err != nil {
		return nil, nil, fmt.Errorf("creating temporary bash rcfile: %w", err)
	}
	tmpPath := tmpFile.Name()

	var rc strings.Builder
	if home := os.Getenv("HOME"); home != "" {
		origRCFile := quoteShellArg(filepath.Join(home, ".bashrc"))
		fmt.Fprintf(&rc, "if [ -f %s ]; then\n%s  . %s\nfi\n", origRCFile, cfg.rcPathLine, origRCFile)
	}
	rc.WriteString(cfg.pathLine)
	rc.WriteString("case \"${PS1:-}\" in\n")
	rc.WriteString("  \"[brewbox]\"*) ;;\n")
	rc.WriteString("  *) PS1=\"[brewbox] ${PS1:-\\$ }\" ;;\n")
	rc.WriteString("esac\n")
	writeInitHook(&rc, cfg.initHook)

	if _, err := io.WriteString(tmpFile, rc.String()); err != nil {
		return nil, nil, fmt.Errorf("writing temporary bash rcfile: %w", errors.Join(err, tmpFile.Close(), os.Remove(tmpPath)))
	}
	if err := tmpFile.Close(); err != nil {
		return nil, nil, fmt.Errorf("closing temporary bash rcfile: %w", errors.Join(err, os.Remove(tmpPath)))
	}

	cmd := exec.Command(cfg.shellPath, "--rcfile", tmpPath)
	cmd.Env = cfg.baseEnv
	return cmd, func() { os.Remove(tmpPath) }, nil
}

func writeInitHook(b *strings.Builder, hook manifest.Script) {
	if len(hook) == 0 {
		return
	}
	if len(hook) == 1 {
		b.WriteString(hook[0])
		if !strings.HasSuffix(hook[0], "\n") {
			b.WriteByte('\n')
		}
		return
	}
	// Chain steps in brace groups so env/cd changes persist in the interactive shell without leaving set -e enabled.
	for i, cmd := range hook {
		if i > 0 {
			b.WriteString(" && ")
		}
		b.WriteString("{\n")
		b.WriteString(cmd)
		if !strings.HasSuffix(cmd, "\n") {
			b.WriteByte('\n')
		}
		b.WriteByte('}')
	}
	b.WriteByte('\n')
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
