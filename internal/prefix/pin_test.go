package prefix

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"brewbox/internal/manifest"
)

func TestPinBootstrapsExtractsAndInstalls(t *testing.T) {
	projectDir := t.TempDir()
	var out bytes.Buffer
	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "git" && slices.Equal(cmd.Args, []string{"-C", filepath.Join(projectDir, DirName, TapDirName), "init"}) {
				if err := os.MkdirAll(filepath.Join(projectDir, DirName, TapDirName, ".git"), 0o755); err != nil {
					t.Fatalf("MkdirAll(.git) failed: %v", err)
				}
				return []byte("Initialized empty Git repository\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	if err := p.Pin(context.Background(), "jq", "1.7.1", &out); err != nil {
		t.Fatalf("Pin failed: %v", err)
	}

	if len(runner.pipes) != 1 {
		t.Fatalf("got %d Pipe calls, want 1 (bootstrap)", len(runner.pipes))
	}

	formulaDir := filepath.Join(p.TapDir(), "Formula")
	if info, err := os.Stat(formulaDir); err != nil || !info.IsDir() {
		t.Fatalf("Formula dir %s missing: err=%v", formulaDir, err)
	}

	tapLink := filepath.Join(p.Dir(), "Library", "Taps", "brewbox", "homebrew-pinned")
	target, err := os.Readlink(tapLink)
	if err != nil {
		t.Fatalf("Readlink(%s) failed: %v", tapLink, err)
	}
	if target != p.TapDir() {
		t.Errorf("tap symlink target = %q, want %q", target, p.TapDir())
	}

	if len(runner.streams) != 2 {
		t.Fatalf("got %d RunStream calls, want 2 (extract + install): %+v", len(runner.streams), runner.streams)
	}
	extractCmd := runner.streams[0]
	wantExtractArgs := []string{"extract", "--version=1.7.1", "jq", PinnedTapName}
	if extractCmd.Name != p.BrewPath() || !slices.Equal(extractCmd.Args, wantExtractArgs) {
		t.Errorf("extract cmd = %+v, want %s %v", extractCmd, p.BrewPath(), wantExtractArgs)
	}
	if !slices.Contains(extractCmd.Env, "HOMEBREW_CACHE=/Users/dev/Library/Caches/Homebrew") || !slices.Contains(extractCmd.Env, "HOMEBREW_NO_AUTO_UPDATE=1") {
		t.Errorf("extract env missing managed Homebrew vars: %v", extractCmd.Env)
	}

	installCmd := runner.streams[1]
	wantInstallArgs := []string{"install", "--formula", "--yes", "brewbox/pinned/jq@1.7.1"}
	if installCmd.Name != p.BrewPath() || !slices.Equal(installCmd.Args, wantInstallArgs) {
		t.Errorf("install cmd = %+v, want %s %v", installCmd, p.BrewPath(), wantInstallArgs)
	}

	if !strings.Contains(out.String(), "Extracting jq@1.7.1 into .brewbox/tap/...") {
		t.Errorf("stdout missing extraction message: %q", out.String())
	}

	// Second call should reuse the existing git repo and tap symlink without re-running git init.
	if err := os.MkdirAll(filepath.Dir(p.BrewPath()), 0o755); err != nil {
		t.Fatalf("MkdirAll(bin) failed: %v", err)
	}
	if err := os.WriteFile(p.BrewPath(), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(brew) failed: %v", err)
	}
	runsBefore := len(runner.runs)
	if err := p.Pin(context.Background(), "jq", "1.7.1", &out); err != nil {
		t.Fatalf("second Pin failed: %v", err)
	}
	if len(runner.runs) != runsBefore {
		t.Errorf("second Pin ran unexpected Run commands: %+v", runner.runs[runsBefore:])
	}
}

func TestPinExtractFailureReturnsCoreTapHint(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "git" {
				return []byte("ok\n"), nil
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
		onStream: func(cmd Command, _ io.Writer) error {
			if len(cmd.Args) > 0 && cmd.Args[0] == "extract" {
				return errors.New("exit status 1")
			}
			t.Fatalf("install should not run after extract failure: %+v", cmd)
			return nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	var out bytes.Buffer
	err := p.Pin(context.Background(), "jq", "1.7.1", &out)
	if err == nil {
		t.Fatalf("expected Pin to fail when brew extract fails")
	}
	wantHint := `brew tap homebrew/core --force`
	if !strings.Contains(err.Error(), wantHint) {
		t.Errorf("Pin error = %q, want hint %q", err.Error(), wantHint)
	}
	if len(runner.streams) != 1 {
		t.Errorf("got %d RunStream calls, want 1 (extract only)", len(runner.streams))
	}
}

func TestInstallIsolatedUsesPinnedTapWhenExtractedFormulaExists(t *testing.T) {
	projectDir := t.TempDir()
	brewPath := filepath.Join(projectDir, DirName, "bin", "brew")
	if err := os.MkdirAll(filepath.Dir(brewPath), 0o755); err != nil {
		t.Fatalf("MkdirAll(bin) failed: %v", err)
	}
	if err := os.WriteFile(brewPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(brew) failed: %v", err)
	}

	pinnedFormulaPath := filepath.Join(projectDir, DirName, TapDirName, "Formula", "jq@1.7.1.rb")
	if err := os.MkdirAll(filepath.Dir(pinnedFormulaPath), 0o755); err != nil {
		t.Fatalf("MkdirAll(Formula) failed: %v", err)
	}
	if err := os.WriteFile(pinnedFormulaPath, []byte("class JqAT171 < Formula\nend\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(formula) failed: %v", err)
	}

	runner := &fakeRunner{
		onRun: func(cmd Command) ([]byte, error) {
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--repository"}) {
				return []byte("/opt/homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"--cache"}) {
				return []byte("/Users/dev/Library/Caches/Homebrew\n"), nil
			}
			if cmd.Name == "/opt/homebrew/bin/brew" && slices.Equal(cmd.Args, []string{"deps", "jq@1.7.1"}) {
				return nil, errors.New("not in core")
			}
			if cmd.Name == brewPath && slices.Equal(cmd.Args, []string{"list", "--formula", "jq@1.7.1"}) {
				return nil, errors.New("not installed")
			}
			t.Fatalf("unexpected Run command: %+v", cmd)
			return nil, nil
		},
	}

	p := newTestPrefix(projectDir, runner)
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated, Version: "1.7.1"}

	var out bytes.Buffer
	if err := p.Install(context.Background(), m, false, &out); err != nil {
		t.Fatalf("Install failed: %v", err)
	}

	if len(runner.streams) != 1 {
		t.Fatalf("got %d RunStream calls, want 1", len(runner.streams))
	}
	wantArgs := []string{"install", "--formula", "--yes", "brewbox/pinned/jq@1.7.1"}
	if runner.streams[0].Name != brewPath || !slices.Equal(runner.streams[0].Args, wantArgs) {
		t.Errorf("install cmd = %+v, want %s %v", runner.streams[0], brewPath, wantArgs)
	}
}
