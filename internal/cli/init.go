package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

const (
	gitignoreFileName = ".gitignore"
	gitignoreEntry    = prefix.DirName + "/"
)

const initUsageText = `Usage: brewbox init

Create brewbox.json, initialize .brewbox/, and update .gitignore
`

func runInit(args []string, out outputStreams) int {
	if len(args) > 0 {
		if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
			if _, err := io.WriteString(out.stdout, initUsageText); err != nil {
				return 1
			}
			return 0
		}
		if _, err := fmt.Fprintf(out.stderr, "brewbox init: unexpected argument %q\nRun 'brewbox init --help' for usage.\n", args[0]); err != nil {
			return 1
		}
		return 2
	}

	dir, err := os.Getwd()
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox init: getting working directory: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	gitignoreNote, err := initProject(dir)
	if err != nil {
		if _, writeErr := fmt.Fprintf(out.stderr, "brewbox init: %v\n", err); writeErr != nil {
			return 1
		}
		return 1
	}

	summary := fmt.Sprintf(
		"Initialized brewbox in %s\n  created %s\n  created %s/\n  %s\n\nNext step: run 'brewbox add <pkg>' to add your first package.\n",
		dir,
		manifest.FileName,
		prefix.DirName,
		gitignoreNote,
	)
	if _, err := io.WriteString(out.stdout, summary); err != nil {
		return 1
	}
	return 0
}

func initProject(dir string) (string, error) {
	manifestPath := filepath.Join(dir, manifest.FileName)
	if _, err := os.Stat(manifestPath); err == nil {
		return "", fmt.Errorf("%s already exists", manifest.FileName)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("checking %s: %w", manifest.FileName, err)
	}

	m := manifest.Default(filepath.Base(dir))
	if err := manifest.Save(manifestPath, m); err != nil {
		return "", err
	}

	prefixPath := filepath.Join(dir, prefix.DirName)
	if err := os.MkdirAll(prefixPath, 0o755); err != nil {
		return "", fmt.Errorf("creating %s/: %w", prefix.DirName, err)
	}

	return ensureGitignore(dir)
}

func ensureGitignore(dir string) (string, error) {
	path := filepath.Join(dir, gitignoreFileName)
	stat, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(path, []byte(gitignoreEntry+"\n"), 0o644); err != nil {
			return "", fmt.Errorf("creating %s: %w", gitignoreFileName, err)
		}
		return "created .gitignore (added .brewbox/)", nil
	}
	if err != nil {
		return "", fmt.Errorf("checking %s: %w", gitignoreFileName, err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", gitignoreFileName, err)
	}

	content := string(raw)
	if hasGitignoreEntry(content) {
		return "kept .gitignore (.brewbox/ already ignored)", nil
	}

	updated := content + "\n" + gitignoreEntry + "\n"
	if content == "" {
		updated = gitignoreEntry + "\n"
	} else if strings.HasSuffix(content, "\n") {
		updated = content + gitignoreEntry + "\n"
	}
	if err := os.WriteFile(path, []byte(updated), stat.Mode().Perm()); err != nil {
		return "", fmt.Errorf("updating %s: %w", gitignoreFileName, err)
	}
	return "updated .gitignore (added .brewbox/)", nil
}

func hasGitignoreEntry(content string) bool {
	for _, line := range strings.Split(content, "\n") {
		switch strings.TrimSpace(line) {
		case ".brewbox", ".brewbox/", "/.brewbox", "/.brewbox/":
			return true
		}
	}
	return false
}
