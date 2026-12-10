package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

func assertRun(t *testing.T, args []string, wantCode int) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(args, &stdout, &stderr)
	if code != wantCode {
		t.Fatalf("Run(%v) exited with %d, want %d (stdout=%q stderr=%q)", args, code, wantCode, stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func assertHelpOutput(t *testing.T, args []string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 0)
	if stderr != "" {
		t.Fatalf("Run(%v) wrote unexpected stderr: %q", args, stderr)
	}
	if stdout != usageText {
		t.Errorf("Run(%v) stdout = %q, want usageText", args, stdout)
	}
}

func assertVersionOutput(t *testing.T, args []string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 0)
	if stderr != "" {
		t.Fatalf("Run(%v) wrote unexpected stderr: %q", args, stderr)
	}
	want := "brewbox " + Version + "\n"
	if stdout != want {
		t.Errorf("Run(%v) stdout = %q, want %q", args, stdout, want)
	}
}

func TestRunHelp(t *testing.T) {
	assertHelpOutput(t, nil)
	assertHelpOutput(t, []string{"--help"})
	assertHelpOutput(t, []string{"-h"})
	assertHelpOutput(t, []string{"help"})
}

func TestRunVersion(t *testing.T) {
	assertVersionOutput(t, []string{"--version"})
	assertVersionOutput(t, []string{"-v"})
	assertVersionOutput(t, []string{"version"})
}

func TestRunInitFreshDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sample-app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"init"}, 0)
	if stderr != "" {
		t.Fatalf("init wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "created brewbox.json") || !strings.Contains(stdout, "brewbox add") {
		t.Errorf("init stdout = %q, want summary and next-step hint", stdout)
	}

	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.json) failed: %v", err)
	}
	if m.Version != manifest.CurrentVersion || m.Name != "sample-app" || len(m.Packages) != 0 {
		t.Errorf("loaded manifest = %+v, want v%d name=sample-app empty packages", m, manifest.CurrentVersion)
	}

	prefixStat, err := os.Stat(filepath.Join(dir, prefix.DirName))
	if err != nil || !prefixStat.IsDir() {
		t.Fatalf(".brewbox/ directory missing or not a directory: err=%v", err)
	}

	gitignoreBytes, err := os.ReadFile(filepath.Join(dir, gitignoreFileName))
	if err != nil {
		t.Fatalf("ReadFile(.gitignore) failed: %v", err)
	}
	if string(gitignoreBytes) != ".brewbox/\n" {
		t.Errorf(".gitignore = %q, want %q", string(gitignoreBytes), ".brewbox/\n")
	}
}

func TestRunInitAppendsGitignoreWithTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	gitignorePath := filepath.Join(dir, gitignoreFileName)
	if err := os.WriteFile(gitignorePath, []byte("node_modules/\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"init"}, 0)
	if stderr != "" {
		t.Fatalf("init wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "updated .gitignore") {
		t.Errorf("init stdout = %q, want updated .gitignore", stdout)
	}

	got, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("ReadFile(.gitignore) failed: %v", err)
	}
	want := "node_modules/\n.brewbox/\n"
	if string(got) != want {
		t.Errorf(".gitignore = %q, want %q", string(got), want)
	}
}

func TestRunInitAppendsGitignoreWithoutTrailingNewline(t *testing.T) {
	dir := t.TempDir()
	gitignorePath := filepath.Join(dir, gitignoreFileName)
	if err := os.WriteFile(gitignorePath, []byte("node_modules/"), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"init"}, 0)
	if stderr != "" {
		t.Fatalf("init wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "updated .gitignore") {
		t.Errorf("init stdout = %q, want updated .gitignore", stdout)
	}

	got, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("ReadFile(.gitignore) failed: %v", err)
	}
	want := "node_modules/\n.brewbox/\n"
	if string(got) != want {
		t.Errorf(".gitignore = %q, want %q", string(got), want)
	}
}

func TestRunInitPreservesExistingGitignoreEntry(t *testing.T) {
	dir := t.TempDir()
	initial := "dist/\n.brewbox/\n"
	gitignorePath := filepath.Join(dir, gitignoreFileName)
	if err := os.WriteFile(gitignorePath, []byte(initial), 0o644); err != nil {
		t.Fatalf("WriteFile(.gitignore) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"init"}, 0)
	if stderr != "" {
		t.Fatalf("init wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "kept .gitignore") {
		t.Errorf("init stdout = %q, want kept .gitignore", stdout)
	}

	got, err := os.ReadFile(gitignorePath)
	if err != nil {
		t.Fatalf("ReadFile(.gitignore) failed: %v", err)
	}
	if string(got) != initial {
		t.Errorf(".gitignore = %q, want unchanged %q", string(got), initial)
	}
}

func TestRunInitRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	existing := "{\n  \"version\": 1,\n  \"packages\": {}\n}\n"
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := os.WriteFile(manifestPath, []byte(existing), 0o644); err != nil {
		t.Fatalf("WriteFile(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"init"}, 1)
	if stdout != "" {
		t.Fatalf("init wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "already exists") {
		t.Errorf("init stderr = %q, want already exists message", stderr)
	}

	got, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.json) failed: %v", err)
	}
	if string(got) != existing {
		t.Errorf("brewbox.json was modified: got %q, want %q", string(got), existing)
	}
}

func TestRunInitHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"init", "--help"}, 0)
	if helpErr != "" || helpOut != initUsageText {
		t.Errorf("init --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, initUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"init", "-h"}, 0)
	if shortErr != "" || shortOut != initUsageText {
		t.Errorf("init -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, initUsageText)
	}

	flagOut, flagErr := assertRun(t, []string{"init", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unexpected argument") || !strings.Contains(flagErr, "brewbox init --help") {
		t.Errorf("init --unknown = (%q, %q), want unexpected argument and help hint", flagOut, flagErr)
	}

	argOut, argErr := assertRun(t, []string{"init", "extra"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox init --help") {
		t.Errorf("init extra = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}
}

func TestRunInstallHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"install", "--help"}, 0)
	if helpErr != "" || helpOut != installUsageText {
		t.Errorf("install --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, installUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"install", "-h"}, 0)
	if shortErr != "" || shortOut != installUsageText {
		t.Errorf("install -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, installUsageText)
	}

	flagOut, flagErr := assertRun(t, []string{"install", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unexpected argument") || !strings.Contains(flagErr, "brewbox install --help") {
		t.Errorf("install --unknown = (%q, %q), want unexpected argument and help hint", flagOut, flagErr)
	}

	argOut, argErr := assertRun(t, []string{"install", "extra"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox install --help") {
		t.Errorf("install extra = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}
}

func TestRunInstallMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"install"}, 1)
	if stdout != "" {
		t.Fatalf("install wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("install stderr = %q, want %q", stderr, want)
	}
}

func TestRunInstallEmptyPackages(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("empty-app")); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"install"}, 0)
	if stderr != "" {
		t.Fatalf("install wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "No packages declared") {
		t.Errorf("install stdout = %q, want empty-packages message", stdout)
	}
	if _, err := os.Stat(filepath.Join(dir, prefix.DirName)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".brewbox/ should not be created for empty packages, stat err=%v", err)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	stdout, stderr := assertRun(t, []string{"bogus"}, 2)
	if stdout != "" {
		t.Fatalf("Run(bogus) wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "unknown command") || !strings.Contains(stderr, "brewbox --help") {
		t.Errorf("Run(bogus) stderr = %q, want unknown command message and help hint", stderr)
	}

	flagOut, flagErr := assertRun(t, []string{"--unknown"}, 2)
	if flagOut != "" {
		t.Fatalf("Run(--unknown) wrote unexpected stdout: %q", flagOut)
	}
	if !strings.Contains(flagErr, "unknown command") || !strings.Contains(flagErr, "brewbox --help") {
		t.Errorf("Run(--unknown) stderr = %q, want unknown command message and help hint", flagErr)
	}
}

type fakePackageManager struct {
	onAdd    func(name string, pkg manifest.Package, out io.Writer) error
	onRemove func(name string, pkg manifest.Package, out io.Writer) error
}

func (f *fakePackageManager) Add(_ context.Context, name string, pkg manifest.Package, out io.Writer) error {
	if f.onAdd != nil {
		return f.onAdd(name, pkg, out)
	}
	return nil
}

func (f *fakePackageManager) Remove(_ context.Context, name string, pkg manifest.Package, out io.Writer) error {
	if f.onRemove != nil {
		return f.onRemove(name, pkg, out)
	}
	return nil
}

func assertAddInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox add --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func assertAddSuccess(t *testing.T, args []string, wantPkgName string, wantPkg manifest.Package) {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := manifest.Save(manifestPath, manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	var gotName string
	var gotPkg manifest.Package
	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onAdd: func(name string, pkg manifest.Package, _ io.Writer) error {
				gotName = name
				gotPkg = pkg
				return nil
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	stdout, stderr := assertRun(t, args, 0)
	if stderr != "" {
		t.Fatalf("Run(%v) unexpected stderr: %q", args, stderr)
	}
	if !strings.Contains(stdout, "Added ") {
		t.Errorf("Run(%v) stdout = %q, want confirmation", args, stdout)
	}
	if gotName != wantPkgName || gotPkg != wantPkg {
		t.Errorf("Run(%v) Add called with (%q, %+v), want (%q, %+v)", args, gotName, gotPkg, wantPkgName, wantPkg)
	}

	loaded, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	savedPkg, ok := loaded.Packages[wantPkgName]
	if !ok || savedPkg != wantPkg {
		t.Errorf("Run(%v) saved manifest packages = %+v, want %q=%+v", args, loaded.Packages, wantPkgName, wantPkg)
	}
}

func assertRemoveInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox remove --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func TestRunAddHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"add", "--help"}, 0)
	if helpErr != "" || helpOut != addUsageText {
		t.Errorf("add --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, addUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"add", "-h"}, 0)
	if shortErr != "" || shortOut != addUsageText {
		t.Errorf("add -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, addUsageText)
	}

	assertAddInvalidArgs(t, []string{"add"}, "missing package name")
	assertAddInvalidArgs(t, []string{"add", "jq", "git"}, "unexpected argument")
	assertAddInvalidArgs(t, []string{"add", "jq", "--isolated", "--host"}, "cannot combine --isolated and --host")
	assertAddInvalidArgs(t, []string{"add", "jq", "--bogus"}, "unknown flag")
	assertAddInvalidArgs(t, []string{"add", "node", "--version"}, "missing value for --version")
	assertAddInvalidArgs(t, []string{"add", "node", "--version="}, "missing value for --version")
	assertAddInvalidArgs(t, []string{"add", "node", "--version", "--host"}, "missing value for --version")
}

func TestRunAddMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"add", "jq"}, 1)
	if stdout != "" {
		t.Fatalf("add wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("add stderr = %q, want %q", stderr, want)
	}
}

func TestRunAddFlagOrderAndManifestUpdate(t *testing.T) {
	assertAddSuccess(t, []string{"add", "jq"}, "jq", manifest.Package{Source: manifest.SourceIsolated})
	assertAddSuccess(t, []string{"add", "jq", "--isolated"}, "jq", manifest.Package{Source: manifest.SourceIsolated})
	assertAddSuccess(t, []string{"add", "--host", "git"}, "git", manifest.Package{Source: manifest.SourceHost})
	assertAddSuccess(t, []string{"add", "node", "--version", "22"}, "node", manifest.Package{Source: manifest.SourceIsolated, Version: "22"})
	assertAddSuccess(t, []string{"add", "--version=22", "node"}, "node", manifest.Package{Source: manifest.SourceIsolated, Version: "22"})
}

func TestRunAddLeavesManifestUnchangedOnFailure(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := manifest.Save(manifestPath, manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	t.Chdir(dir)

	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onAdd: func(name string, _ manifest.Package, _ io.Writer) error {
				return &prefix.MissingHostPackagesError{Packages: []string{name}}
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	_, stderr := assertRun(t, []string{"add", "--host", "ripgrep"}, 1)
	if !strings.Contains(stderr, "brew install ripgrep") {
		t.Errorf("stderr = %q, want brew install ripgrep hint", stderr)
	}

	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("brewbox.json was modified on failed add:\nbefore: %s\nafter:  %s", before, after)
	}
}

func TestRunRemoveHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"remove", "--help"}, 0)
	if helpErr != "" || helpOut != removeUsageText {
		t.Errorf("remove --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, removeUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"remove", "-h"}, 0)
	if shortErr != "" || shortOut != removeUsageText {
		t.Errorf("remove -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, removeUsageText)
	}

	assertRemoveInvalidArgs(t, []string{"remove"}, "missing package name")
	assertRemoveInvalidArgs(t, []string{"remove", "jq", "git"}, "unexpected argument")
	assertRemoveInvalidArgs(t, []string{"remove", "--host", "git"}, "unknown flag")
}

func TestRunRemoveMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"remove", "jq"}, 1)
	if stdout != "" {
		t.Fatalf("remove wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("remove stderr = %q, want %q", stderr, want)
	}
}

func TestRunRemovePackageNotInManifest(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"remove", "missing"}, 1)
	if stdout != "" {
		t.Fatalf("remove wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, `package "missing" is not in brewbox.json`) {
		t.Errorf("remove stderr = %q, want not-in-manifest message", stderr)
	}

	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("brewbox.json was modified when removing unknown package")
	}
}

func TestRunRemoveHostPackageLeavesHostUntouched(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	m := manifest.Default("app")
	m.Packages["git"] = manifest.Package{Source: manifest.SourceHost}
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"remove", "git"}, 0)
	if stderr != "" {
		t.Fatalf("remove wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "untouched") || !strings.Contains(stdout, "Removed git from brewbox.json") {
		t.Errorf("remove stdout = %q, want untouched note and confirmation", stdout)
	}

	loaded, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if _, exists := loaded.Packages["git"]; exists {
		t.Errorf("git still present in manifest: %+v", loaded.Packages)
	}
	if _, exists := loaded.Packages["jq"]; !exists {
		t.Errorf("unrelated package jq was removed: %+v", loaded.Packages)
	}
}

func TestRunRemoveIsolatedPackageWithoutPrefix(t *testing.T) {
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	m := manifest.Default("app")
	m.Packages["node"] = manifest.Package{Source: manifest.SourceIsolated, Version: "22"}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"remove", "node"}, 0)
	if stderr != "" {
		t.Fatalf("remove wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "Removed node@22 from brewbox.json") {
		t.Errorf("remove stdout = %q, want removal confirmation", stdout)
	}

	loaded, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded.Packages) != 0 {
		t.Errorf("expected empty packages after remove, got %+v", loaded.Packages)
	}
}

func TestRunShellHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"shell", "--help"}, 0)
	if helpErr != "" || helpOut != shellUsageText {
		t.Errorf("shell --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, shellUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"shell", "-h"}, 0)
	if shortErr != "" || shortOut != shellUsageText {
		t.Errorf("shell -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, shellUsageText)
	}

	flagOut, flagErr := assertRun(t, []string{"shell", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unexpected argument") || !strings.Contains(flagErr, "brewbox shell --help") {
		t.Errorf("shell --unknown = (%q, %q), want unexpected argument and help hint", flagOut, flagErr)
	}

	argOut, argErr := assertRun(t, []string{"shell", "extra"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox shell --help") {
		t.Errorf("shell extra = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}
}

func TestRunShellMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"shell"}, 1)
	if stdout != "" {
		t.Fatalf("shell wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("shell stderr = %q, want %q", stderr, want)
	}
}

func TestRunShellNestedGuard(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	t.Setenv(prefix.EnvActiveVar, "1")
	t.Setenv(prefix.EnvRootVar, cwd)
	t.Setenv("SHELL", filepath.Join(dir, "must-not-run"))

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}
	want := "already inside brewbox shell for " + cwd + "\n"
	if stdout != want {
		t.Errorf("shell stdout = %q, want %q", stdout, want)
	}
}

func TestRunShellExecutesWithEnvAndPropagatesExitCode(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	fakeShell := filepath.Join(dir, "fake-shell.sh")
	script := "#!/bin/sh\n" +
		"printf 'PATH=%s\\n' \"$PATH\"\n" +
		"printf 'ACTIVE=%s\\n' \"$BREWBOX_ACTIVE\"\n" +
		"printf 'ROOT=%s\\n' \"$BREWBOX_ROOT\"\n" +
		"exit \"${FAKE_SHELL_EXIT:-0}\"\n"
	if err := os.WriteFile(fakeShell, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("SHELL", fakeShell)
	t.Setenv("FAKE_SHELL_EXIT", "7")

	stdout, stderr := assertRun(t, []string{"shell"}, 7)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}

	p := prefix.New(cwd)
	wantHint := "Entering brewbox shell (app). Type 'exit' to leave.\n"
	if !strings.HasPrefix(stdout, wantHint) {
		t.Errorf("shell stdout = %q, want prefix %q", stdout, wantHint)
	}
	wantPathPrefix := "PATH=" + p.BinDir() + string(os.PathListSeparator) + p.SbinDir()
	if !strings.Contains(stdout, wantPathPrefix) {
		t.Errorf("shell stdout = %q, want PATH starting with %q", stdout, wantPathPrefix)
	}
	if !strings.Contains(stdout, "ACTIVE=1\n") {
		t.Errorf("shell stdout = %q, want ACTIVE=1", stdout)
	}
	if !strings.Contains(stdout, "ROOT="+cwd+"\n") {
		t.Errorf("shell stdout = %q, want ROOT=%s", stdout, cwd)
	}
}

func TestRunShellZshWrapper(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "my project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), manifest.Default("")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	homeDir := filepath.Join(baseDir, "fake home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(homeDir, ".zshenv"), []byte("FROM_ZSHENV=yes\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.zshenv) failed: %v", err)
	}
	userZshrc := "FROM_ZSHRC=yes\n" +
		"export PATH=\"/opt/homebrew/bin:$PATH\"\n" +
		"PROMPT='➜ %c '\n"
	if err := os.WriteFile(filepath.Join(homeDir, ".zshrc"), []byte(userZshrc), 0o644); err != nil {
		t.Fatalf("WriteFile(.zshrc) failed: %v", err)
	}

	fakeZsh := filepath.Join(baseDir, "zsh")
	fakeZshScript := "#!/bin/sh\n" +
		"printf 'TMP_ZDOTDIR=%s\\n' \"$ZDOTDIR\"\n" +
		"exec /bin/zsh -f -c 'source \"$ZDOTDIR/.zshenv\"; source \"$ZDOTDIR/.zshrc\"; " +
		"printf \"FROM_ZSHENV=%s\\n\" \"$FROM_ZSHENV\"; " +
		"printf \"FROM_ZSHRC=%s\\n\" \"$FROM_ZSHRC\"; " +
		"printf \"RESTORED_ZDOTDIR=%s\\n\" \"${ZDOTDIR-<unset>}\"; " +
		"printf \"PATH=%s\\n\" \"$PATH\"; " +
		"printf \"PROMPT=%s\\n\" \"$PROMPT\"'\n"
	if err := os.WriteFile(fakeZsh, []byte(fakeZshScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake zsh) failed: %v", err)
	}

	t.Chdir(projectDir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("HOME", homeDir)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("SHELL", fakeZsh)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}

	wantHint := "Entering brewbox shell (my project). Type 'exit' to leave.\n"
	if !strings.HasPrefix(stdout, wantHint) {
		t.Errorf("stdout = %q, want prefix %q", stdout, wantHint)
	}
	if !strings.Contains(stdout, "FROM_ZSHENV=yes\n") {
		t.Errorf("stdout = %q, want FROM_ZSHENV=yes", stdout)
	}
	if !strings.Contains(stdout, "FROM_ZSHRC=yes\n") {
		t.Errorf("stdout = %q, want FROM_ZSHRC=yes", stdout)
	}
	if !strings.Contains(stdout, "RESTORED_ZDOTDIR=<unset>\n") {
		t.Errorf("stdout = %q, want RESTORED_ZDOTDIR=<unset>", stdout)
	}

	p := prefix.New(cwd)
	wantPathPrefix := "PATH=" + p.BinDir() + string(os.PathListSeparator) + p.SbinDir() + string(os.PathListSeparator) + "/opt/homebrew/bin"
	if !strings.Contains(stdout, wantPathPrefix) {
		t.Errorf("stdout = %q, want PATH starting with %q", stdout, wantPathPrefix)
	}
	if !strings.Contains(stdout, "PROMPT=[brewbox] ➜ %c \n") {
		t.Errorf("stdout = %q, want PROMPT prefixed with [brewbox] ", stdout)
	}

	var tmpDir string
	for _, line := range strings.Split(stdout, "\n") {
		if val, ok := strings.CutPrefix(line, "TMP_ZDOTDIR="); ok {
			tmpDir = val
			break
		}
	}
	if tmpDir == "" {
		t.Fatalf("stdout %q missing TMP_ZDOTDIR=", stdout)
	}
	if _, err := os.Stat(tmpDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp ZDOTDIR %q should be removed after exit, stat err=%v", tmpDir, err)
	}
}

func TestRunShellZshRestoresOriginalZdotdir(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "app")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	origZdotdir := filepath.Join(baseDir, "custom zsh")
	if err := os.MkdirAll(origZdotdir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(origZdotdir, ".zshrc"), []byte("SEEN_ZDOTDIR=\"$ZDOTDIR\"\nPROMPT='[brewbox] custom '\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.zshrc) failed: %v", err)
	}

	fakeZsh := filepath.Join(baseDir, "zsh")
	fakeZshScript := "#!/bin/sh\n" +
		"exec /bin/zsh -f -c 'source \"$ZDOTDIR/.zshrc\"; " +
		"printf \"SEEN_ZDOTDIR=%s\\n\" \"$SEEN_ZDOTDIR\"; " +
		"printf \"PROMPT=%s\\n\" \"$PROMPT\"'\n"
	if err := os.WriteFile(fakeZsh, []byte(fakeZshScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake zsh) failed: %v", err)
	}

	t.Chdir(projectDir)
	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("ZDOTDIR", origZdotdir)
	t.Setenv("SHELL", fakeZsh)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "SEEN_ZDOTDIR="+origZdotdir+"\n") {
		t.Errorf("stdout = %q, want SEEN_ZDOTDIR=%s", stdout, origZdotdir)
	}
	if !strings.Contains(stdout, "PROMPT=[brewbox] custom \n") {
		t.Errorf("stdout = %q, want already-prefixed PROMPT not duplicated", stdout)
	}
}

func TestRunShellBashWrapper(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "my bash app")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), manifest.Default("bash-app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	homeDir := filepath.Join(baseDir, "fake home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	userBashrc := "FROM_BASHRC=yes\n" +
		"export PATH=\"/opt/homebrew/bin:$PATH\"\n" +
		"PS1='dev$ '\n"
	if err := os.WriteFile(filepath.Join(homeDir, ".bashrc"), []byte(userBashrc), 0o644); err != nil {
		t.Fatalf("WriteFile(.bashrc) failed: %v", err)
	}

	fakeBash := filepath.Join(baseDir, "bash")
	fakeBashScript := "#!/bin/sh\n" +
		"printf 'ARG1=%s\\n' \"$1\"\n" +
		"printf 'TMP_RCFILE=%s\\n' \"$2\"\n" +
		"exec /bin/bash -c 'source \"$1\"; " +
		"printf \"FROM_BASHRC=%s\\n\" \"$FROM_BASHRC\"; " +
		"printf \"PATH=%s\\n\" \"$PATH\"; " +
		"printf \"PS1=%s\\n\" \"$PS1\"' _ \"$2\"\n"
	if err := os.WriteFile(fakeBash, []byte(fakeBashScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake bash) failed: %v", err)
	}

	t.Chdir(projectDir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("HOME", homeDir)
	t.Setenv("SHELL", fakeBash)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}

	wantHint := "Entering brewbox shell (bash-app). Type 'exit' to leave.\n"
	if !strings.HasPrefix(stdout, wantHint) {
		t.Errorf("stdout = %q, want prefix %q", stdout, wantHint)
	}
	if !strings.Contains(stdout, "ARG1=--rcfile\n") {
		t.Errorf("stdout = %q, want --rcfile flag", stdout)
	}
	if !strings.Contains(stdout, "FROM_BASHRC=yes\n") {
		t.Errorf("stdout = %q, want FROM_BASHRC=yes", stdout)
	}

	p := prefix.New(cwd)
	wantPathPrefix := "PATH=" + p.BinDir() + string(os.PathListSeparator) + p.SbinDir() + string(os.PathListSeparator) + "/opt/homebrew/bin"
	if !strings.Contains(stdout, wantPathPrefix) {
		t.Errorf("stdout = %q, want PATH starting with %q", stdout, wantPathPrefix)
	}
	if !strings.Contains(stdout, "PS1=[brewbox] dev$ \n") {
		t.Errorf("stdout = %q, want PS1 prefixed with [brewbox] ", stdout)
	}

	var tmpFile string
	for _, line := range strings.Split(stdout, "\n") {
		if val, ok := strings.CutPrefix(line, "TMP_RCFILE="); ok {
			tmpFile = val
			break
		}
	}
	if tmpFile == "" {
		t.Fatalf("stdout %q missing TMP_RCFILE=", stdout)
	}
	if _, err := os.Stat(tmpFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("temp bash rcfile %q should be removed after exit, stat err=%v", tmpFile, err)
	}
}

func TestQuoteShellArg(t *testing.T) {
	if got := quoteShellArg("/tmp/my project"); got != "'/tmp/my project'" {
		t.Errorf("quoteShellArg(spaces) = %q, want %q", got, "'/tmp/my project'")
	}
	if got := quoteShellArg("/tmp/it's here"); got != `'/tmp/it'\''s here'` {
		t.Errorf("quoteShellArg(single quote) = %q, want %q", got, `'/tmp/it'\''s here'`)
	}
}

func TestAddPromptPrefix(t *testing.T) {
	fromEmpty := addPromptPrefix([]string{"PATH=/usr/bin"})
	if !strings.Contains(strings.Join(fromEmpty, "\n"), "PS1="+defaultPS1) {
		t.Errorf("addPromptPrefix(no PS1) = %v, want PS1=%q", fromEmpty, defaultPS1)
	}

	fromExisting := addPromptPrefix([]string{"PS1=$ "})
	if !strings.Contains(strings.Join(fromExisting, "\n"), "PS1=[brewbox] $ ") {
		t.Errorf("addPromptPrefix(PS1=$ ) = %v, want PS1=[brewbox] $ ", fromExisting)
	}

	alreadyPrefixed := addPromptPrefix([]string{"PS1=[brewbox] $ "})
	if strings.Join(alreadyPrefixed, "\n") != "PS1=[brewbox] $ " {
		t.Errorf("addPromptPrefix(already prefixed) = %v, want unchanged", alreadyPrefixed)
	}
}

func assertRunCmdInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox run --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func TestRunCmdHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"run", "--help"}, 0)
	if helpErr != "" || helpOut != runUsageText {
		t.Errorf("run --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, runUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"run", "-h"}, 0)
	if shortErr != "" || shortOut != runUsageText {
		t.Errorf("run -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, runUsageText)
	}

	assertRunCmdInvalidArgs(t, []string{"run"}, "missing command")
	assertRunCmdInvalidArgs(t, []string{"run", "--"}, "missing command")
	assertRunCmdInvalidArgs(t, []string{"run", "--unknown", "echo"}, "unknown flag")
}

func TestRunCmdMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"run", "--", "echo", "hi"}, 1)
	if stdout != "" {
		t.Fatalf("run wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("run stderr = %q, want %q", stderr, want)
	}
}

func TestRunCmdResolvesIsolatedBinPassesFlagsAndPropagatesExitCode(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	binDir := filepath.Join(dir, prefix.DirName, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	toolPath := filepath.Join(binDir, "hello-tool")
	script := "#!/bin/sh\n" +
		"printf 'args=%s active=%s\\n' \"$*\" \"$BREWBOX_ACTIVE\"\n" +
		"if [ \"$1\" = \"--fail\" ]; then exit 42; fi\n"
	if err := os.WriteFile(toolPath, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"run", "--", "hello-tool", "--help"}, 0)
	if stderr != "" {
		t.Fatalf("run -- hello-tool --help wrote unexpected stderr: %q", stderr)
	}
	if stdout != "args=--help active=1\n" {
		t.Errorf("stdout = %q, want %q", stdout, "args=--help active=1\n")
	}

	noDashOut, noDashErr := assertRun(t, []string{"run", "hello-tool", "hi"}, 0)
	if noDashErr != "" {
		t.Fatalf("run hello-tool hi wrote unexpected stderr: %q", noDashErr)
	}
	if noDashOut != "args=hi active=1\n" {
		t.Errorf("stdout = %q, want %q", noDashOut, "args=hi active=1\n")
	}

	failOut, failErr := assertRun(t, []string{"run", "--", "hello-tool", "--fail"}, 42)
	if failErr != "" {
		t.Fatalf("run -- hello-tool --fail wrote unexpected stderr wrapper noise: %q", failErr)
	}
	if failOut != "args=--fail active=1\n" {
		t.Errorf("stdout = %q, want %q", failOut, "args=--fail active=1\n")
	}
}
