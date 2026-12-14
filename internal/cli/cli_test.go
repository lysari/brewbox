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

	"brewbox/internal/lockfile"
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

	if !strings.Contains(usageText, "bbox") || !strings.Contains(usageText, "  pin ") || !strings.Contains(usageText, "  update ") || !strings.Contains(usageText, "  shellenv ") || !strings.Contains(usageText, "  with ") || !strings.Contains(usageText, "brewbox <cmd> [args...]") || !strings.Contains(usageText, "  generate ") || !strings.Contains(usageText, "  import ") || !strings.Contains(usageText, "  export ") || !strings.Contains(usageText, "  status ") || !strings.Contains(usageText, "  doctor ") || !strings.Contains(usageText, "  clean ") || !strings.Contains(usageText, "  global ") || !strings.Contains(usageText, "  completion ") {
		t.Errorf("usageText missing expected commands, alias, or passthrough usage:\n%s", usageText)
	}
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
	if !strings.Contains(helpOut, "--frozen") {
		t.Errorf("install --help missing --frozen:\n%s", helpOut)
	}

	shortOut, shortErr := assertRun(t, []string{"install", "-h"}, 0)
	if shortErr != "" || shortOut != installUsageText {
		t.Errorf("install -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, installUsageText)
	}

	flagOut, flagErr := assertRun(t, []string{"install", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unknown flag") || !strings.Contains(flagErr, "brewbox install --help") {
		t.Errorf("install --unknown = (%q, %q), want unknown flag and help hint", flagOut, flagErr)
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

type fakePrefixInstaller struct {
	installCalls     int
	resolveCalls     int
	verifyCalls      int
	allowSourceBuild bool
	onInstall        func(m *manifest.Manifest, allowSourceBuild bool, out io.Writer) error
	onResolve        func(m *manifest.Manifest) (*lockfile.Lockfile, error)
	onVerify         func(lf *lockfile.Lockfile) error
}

func (f *fakePrefixInstaller) Install(_ context.Context, m *manifest.Manifest, allowSourceBuild bool, out io.Writer) error {
	f.installCalls++
	f.allowSourceBuild = allowSourceBuild
	if f.onInstall != nil {
		return f.onInstall(m, allowSourceBuild, out)
	}
	return nil
}

func (f *fakePrefixInstaller) ResolveLock(_ context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error) {
	f.resolveCalls++
	if f.onResolve != nil {
		return f.onResolve(m)
	}
	return &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}, nil
}

func (f *fakePrefixInstaller) VerifyLockedBottles(_ context.Context, lf *lockfile.Lockfile) error {
	f.verifyCalls++
	if f.onVerify != nil {
		return f.onVerify(lf)
	}
	return nil
}

func stubPrefixInstaller(t *testing.T, fake prefixInstaller) {
	t.Helper()
	orig := newPrefixInstaller
	newPrefixInstaller = func(string) prefixInstaller { return fake }
	t.Cleanup(func() { newPrefixInstaller = orig })
}

func TestRunInstallWritesLockfile(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixInstaller{
		onResolve: func(_ *manifest.Manifest) (*lockfile.Lockfile, error) {
			return &lockfile.Lockfile{
				Version: lockfile.CurrentVersion,
				Packages: map[string]lockfile.LockedPackage{
					"jq": {
						Formula:         "jq",
						Source:          manifest.SourceIsolated,
						ResolvedVersion: "1.7.1",
						Tap:             "homebrew/core",
					},
				},
			}, nil
		},
	}
	stubPrefixInstaller(t, fake)

	stdout, stderr := assertRun(t, []string{"install"}, 0)
	if stderr != "" {
		t.Fatalf("install wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "Updated brewbox.lock.") || !strings.Contains(stdout, "All packages reconciled.") {
		t.Errorf("install stdout = %q, want Updated brewbox.lock. and All packages reconciled.", stdout)
	}
	if fake.installCalls != 1 || fake.resolveCalls != 1 || fake.allowSourceBuild {
		t.Errorf("calls = (install=%d resolve=%d allowSourceBuild=%v), want (1, 1, false)", fake.installCalls, fake.resolveCalls, fake.allowSourceBuild)
	}

	_, stderr = assertRun(t, []string{"install", "--allow-source-build"}, 0)
	if stderr != "" {
		t.Fatalf("install --allow-source-build wrote unexpected stderr: %q", stderr)
	}
	if !fake.allowSourceBuild {
		t.Errorf("install --allow-source-build did not forward allowSourceBuild=true")
	}

	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if lf.Packages["jq"].ResolvedVersion != "1.7.1" {
		t.Errorf("locked jq = %+v, want resolved_version=1.7.1", lf.Packages["jq"])
	}
}

func TestRunInstallVersionDriftWarnings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	m.Packages["git"] = manifest.Package{Source: manifest.SourceHost}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	jqVer := "1.7.0"
	gitVer := "2.48.0"
	fake := &fakePrefixInstaller{
		onResolve: func(_ *manifest.Manifest) (*lockfile.Lockfile, error) {
			return &lockfile.Lockfile{
				Version: lockfile.CurrentVersion,
				Packages: map[string]lockfile.LockedPackage{
					"jq": {
						Formula:         "jq",
						Source:          manifest.SourceIsolated,
						ResolvedVersion: jqVer,
						Tap:             "homebrew/core",
					},
					"git": {
						Formula:         "git",
						Source:          manifest.SourceHost,
						ResolvedVersion: gitVer,
						Tap:             "homebrew/core",
					},
				},
			}, nil
		},
	}
	stubPrefixInstaller(t, fake)

	stdout, stderr := assertRun(t, []string{"install"}, 0)
	if stderr != "" {
		t.Fatalf("initial install stderr = %q", stderr)
	}
	if strings.Contains(stdout, "Warning:") {
		t.Errorf("initial install emitted unexpected warning: %q", stdout)
	}

	stdout, stderr = assertRun(t, []string{"install"}, 0)
	if stderr != "" {
		t.Fatalf("unchanged install stderr = %q", stderr)
	}
	if strings.Contains(stdout, "Warning:") {
		t.Errorf("unchanged install emitted unexpected warning: %q", stdout)
	}

	jqVer = "1.7.1"
	stdout, stderr = assertRun(t, []string{"install"}, 0)
	if stderr != "" {
		t.Fatalf("drifted install stderr = %q", stderr)
	}
	wantWarn := "Warning: jq version changed from 1.7.0 to 1.7.1 (updating brewbox.lock)"
	if !strings.Contains(stdout, wantWarn) {
		t.Errorf("drifted install stdout = %q, want %q", stdout, wantWarn)
	}
	if strings.Contains(stdout, "Warning: git") {
		t.Errorf("unchanged package git should not trigger warning: %q", stdout)
	}

	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if lf.Packages["jq"].ResolvedVersion != "1.7.1" {
		t.Errorf("updated lockfile jq version = %q, want 1.7.1", lf.Packages["jq"].ResolvedVersion)
	}
}

func TestRunInstallFrozenMissingLockfile(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixInstaller{}
	stubPrefixInstaller(t, fake)

	stdout, stderr := assertRun(t, []string{"install", "--frozen"}, 1)
	if stdout != "" {
		t.Fatalf("install --frozen wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.lock not found; run "brewbox install" to generate it`
	if !strings.Contains(stderr, want) {
		t.Errorf("install --frozen stderr = %q, want %q", stderr, want)
	}
	if fake.installCalls != 0 || fake.resolveCalls != 0 {
		t.Errorf("calls = (install=%d resolve=%d), want (0, 0)", fake.installCalls, fake.resolveCalls)
	}
}

func TestRunInstallFrozenOutOfSyncDoesNotInstall(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	m.Packages["node"] = manifest.Package{Source: manifest.SourceIsolated, Version: "22"}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	staleLock := &lockfile.Lockfile{
		Version: lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{
			"jq": {Formula: "jq", Source: manifest.SourceIsolated},
		},
	}
	if err := lockfile.Save(filepath.Join(dir, lockfile.FileName), staleLock); err != nil {
		t.Fatalf("Save(brewbox.lock) failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixInstaller{}
	stubPrefixInstaller(t, fake)

	stdout, stderr := assertRun(t, []string{"install", "--frozen"}, 1)
	if stdout != "" {
		t.Fatalf("install --frozen wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "out of sync") || !strings.Contains(stderr, "node") {
		t.Errorf("install --frozen stderr = %q, want out of sync error mentioning node", stderr)
	}
	if fake.installCalls != 0 || fake.resolveCalls != 0 {
		t.Errorf("calls = (install=%d resolve=%d), want (0, 0)", fake.installCalls, fake.resolveCalls)
	}
}

func TestRunInstallFrozenInSyncDoesNotRewriteLockfile(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	lockPath := filepath.Join(dir, lockfile.FileName)
	initialLock := &lockfile.Lockfile{
		Version: lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{
			"jq": {
				Formula:         "jq",
				Source:          manifest.SourceIsolated,
				ResolvedVersion: "1.7.0",
				Tap:             "homebrew/core",
			},
		},
	}
	if err := lockfile.Save(lockPath, initialLock); err != nil {
		t.Fatalf("Save(brewbox.lock) failed: %v", err)
	}
	beforeBytes, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixInstaller{}
	stubPrefixInstaller(t, fake)

	stdout, stderr := assertRun(t, []string{"install", "--frozen"}, 0)
	if stderr != "" {
		t.Fatalf("install --frozen wrote unexpected stderr: %q", stderr)
	}
	if strings.Contains(stdout, "Updated brewbox.lock.") {
		t.Errorf("install --frozen should not print Updated brewbox.lock.: %q", stdout)
	}
	if !strings.Contains(stdout, "All packages reconciled.") {
		t.Errorf("install --frozen stdout = %q, want All packages reconciled.", stdout)
	}
	if fake.verifyCalls != 1 || fake.installCalls != 1 || fake.resolveCalls != 0 || fake.allowSourceBuild {
		t.Errorf("calls = (verify=%d install=%d resolve=%d allowSourceBuild=%v), want (1, 1, 0, false)", fake.verifyCalls, fake.installCalls, fake.resolveCalls, fake.allowSourceBuild)
	}

	_, stderr = assertRun(t, []string{"install", "--frozen", "--allow-source-build"}, 0)
	if stderr != "" {
		t.Fatalf("install --frozen --allow-source-build wrote unexpected stderr: %q", stderr)
	}
	if !fake.allowSourceBuild {
		t.Errorf("install --frozen --allow-source-build did not forward allowSourceBuild=true")
	}

	afterBytes, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	if string(afterBytes) != string(beforeBytes) {
		t.Errorf("brewbox.lock was modified in --frozen mode")
	}
}

func TestRunInstallFrozenChecksumMismatchDoesNotInstall(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	lf := &lockfile.Lockfile{
		Version: lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{
			"jq": {
				Formula: "jq",
				Source:  manifest.SourceIsolated,
				Bottles: map[string]lockfile.Bottle{
					"arm64_sonoma": {URL: "https://ghcr.io/jq-arm64", SHA256: "expected-sha"},
					"sonoma":       {URL: "https://ghcr.io/jq-intel", SHA256: "expected-sha"},
				},
			},
		},
	}
	if err := lockfile.Save(filepath.Join(dir, lockfile.FileName), lf); err != nil {
		t.Fatalf("Save(brewbox.lock) failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixInstaller{
		onVerify: func(_ *lockfile.Lockfile) error {
			return errors.New(`bottle checksum mismatch for jq (arm64_sonoma): expected expected-sha, got live-sha; run "brewbox update jq" to refresh brewbox.lock`)
		},
	}
	stubPrefixInstaller(t, fake)

	stdout, stderr := assertRun(t, []string{"install", "--frozen"}, 1)
	if stdout != "" {
		t.Fatalf("install --frozen wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "bottle checksum mismatch for jq") || !strings.Contains(stderr, `brewbox update jq`) {
		t.Errorf("install --frozen stderr = %q, want checksum mismatch error", stderr)
	}
	if fake.verifyCalls != 1 || fake.installCalls != 0 || fake.resolveCalls != 0 {
		t.Errorf("calls = (verify=%d install=%d resolve=%d), want (1, 0, 0)", fake.verifyCalls, fake.installCalls, fake.resolveCalls)
	}
}

type fakePrefixUpdater struct {
	updateCalls int
	lastTargets []string
	onUpdate    func(m *manifest.Manifest, targets []string, out io.Writer) (*lockfile.Lockfile, error)
}

func (f *fakePrefixUpdater) Update(_ context.Context, m *manifest.Manifest, targets []string, out io.Writer) (*lockfile.Lockfile, error) {
	f.updateCalls++
	f.lastTargets = append([]string(nil), targets...)
	if f.onUpdate != nil {
		return f.onUpdate(m, targets, out)
	}
	return &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}, nil
}

func stubPrefixUpdater(t *testing.T, fake prefixUpdater) {
	t.Helper()
	orig := newPrefixUpdater
	newPrefixUpdater = func(string) prefixUpdater { return fake }
	t.Cleanup(func() { newPrefixUpdater = orig })
}

func TestRunUpdateHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"update", "--help"}, 0)
	if helpErr != "" || helpOut != updateUsageText {
		t.Errorf("update --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, updateUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"update", "-h"}, 0)
	if shortErr != "" || shortOut != updateUsageText {
		t.Errorf("update -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, updateUsageText)
	}

	flagOut, flagErr := assertRun(t, []string{"update", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unknown flag") || !strings.Contains(flagErr, "brewbox update --help") {
		t.Errorf("update --unknown = (%q, %q), want unknown flag and help hint", flagOut, flagErr)
	}
}

func TestRunUpdateMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"update"}, 1)
	if stdout != "" {
		t.Fatalf("update wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("update stderr = %q, want %q", stderr, want)
	}
}

func TestRunUpdateAllAndSingleTargetWritesLockfile(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	m.Packages["git"] = manifest.Package{Source: manifest.SourceHost}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixUpdater{
		onUpdate: func(_ *manifest.Manifest, _ []string, _ io.Writer) (*lockfile.Lockfile, error) {
			return &lockfile.Lockfile{
				Version: lockfile.CurrentVersion,
				Packages: map[string]lockfile.LockedPackage{
					"jq":  {Formula: "jq", Source: manifest.SourceIsolated, ResolvedVersion: "1.7.2", Tap: "homebrew/core"},
					"git": {Formula: "git", Source: manifest.SourceHost, ResolvedVersion: "2.49.0", Tap: "homebrew/core"},
				},
			}, nil
		},
	}
	stubPrefixUpdater(t, fake)

	stdout, stderr := assertRun(t, []string{"update"}, 0)
	if stderr != "" {
		t.Fatalf("update wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "Updated brewbox.lock.") {
		t.Errorf("update stdout = %q, want Updated brewbox.lock.", stdout)
	}
	if fake.updateCalls != 1 || len(fake.lastTargets) != 0 {
		t.Errorf("update all = (calls=%d targets=%v), want (1, [])", fake.updateCalls, fake.lastTargets)
	}

	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if lf.Packages["jq"].ResolvedVersion != "1.7.2" {
		t.Errorf("locked jq = %+v, want resolved_version=1.7.2", lf.Packages["jq"])
	}

	singleOut, singleErr := assertRun(t, []string{"update", "jq"}, 0)
	if singleErr != "" {
		t.Fatalf("update jq wrote unexpected stderr: %q", singleErr)
	}
	if !strings.Contains(singleOut, "Updated brewbox.lock.") {
		t.Errorf("update jq stdout = %q, want Updated brewbox.lock.", singleOut)
	}
	if fake.updateCalls != 2 || len(fake.lastTargets) != 1 || fake.lastTargets[0] != "jq" {
		t.Errorf("update jq = (calls=%d targets=%v), want (2, [jq])", fake.updateCalls, fake.lastTargets)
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
	onAdd           func(name string, pkg manifest.Package, allowSourceBuild bool, out io.Writer) error
	onRemove        func(name string, pkg manifest.Package, out io.Writer) error
	onSyncHostShims func(m *manifest.Manifest) error
	onResolveLock   func(m *manifest.Manifest) (*lockfile.Lockfile, error)
}

func (f *fakePackageManager) Add(_ context.Context, name string, pkg manifest.Package, allowSourceBuild bool, out io.Writer) error {
	if f.onAdd != nil {
		return f.onAdd(name, pkg, allowSourceBuild, out)
	}
	return nil
}

func (f *fakePackageManager) Remove(_ context.Context, name string, pkg manifest.Package, out io.Writer) error {
	if f.onRemove != nil {
		return f.onRemove(name, pkg, out)
	}
	return nil
}

func (f *fakePackageManager) SyncHostShims(_ context.Context, m *manifest.Manifest) error {
	if f.onSyncHostShims != nil {
		return f.onSyncHostShims(m)
	}
	return nil
}

func (f *fakePackageManager) ResolveLock(_ context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error) {
	if f.onResolveLock != nil {
		return f.onResolveLock(m)
	}
	return &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}, nil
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

func assertAddSuccess(t *testing.T, args []string, wantPkgName string, wantPkg manifest.Package, wantAllowSourceBuild bool) {
	t.Helper()
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := manifest.Save(manifestPath, manifest.Default("app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	var gotName string
	var gotPkg manifest.Package
	var gotAllowSourceBuild bool
	var resolvedManifest *manifest.Manifest
	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onAdd: func(name string, pkg manifest.Package, allowSourceBuild bool, _ io.Writer) error {
				gotName = name
				gotPkg = pkg
				gotAllowSourceBuild = allowSourceBuild
				return nil
			},
			onResolveLock: func(m *manifest.Manifest) (*lockfile.Lockfile, error) {
				resolvedManifest = m
				return &lockfile.Lockfile{
					Version: lockfile.CurrentVersion,
					Packages: map[string]lockfile.LockedPackage{
						wantPkgName: {
							Formula:         prefix.FormulaName(wantPkgName, wantPkg.Version),
							Source:          wantPkg.Source,
							ResolvedVersion: "1.0.0",
							Tap:             "homebrew/core",
						},
					},
				}, nil
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	stdout, stderr := assertRun(t, args, 0)
	if stderr != "" {
		t.Fatalf("Run(%v) unexpected stderr: %q", args, stderr)
	}
	if !strings.Contains(stdout, "Added ") || !strings.Contains(stdout, "Updated brewbox.lock.") {
		t.Errorf("Run(%v) stdout = %q, want Added and Updated brewbox.lock.", args, stdout)
	}
	if gotName != wantPkgName || gotPkg != wantPkg || gotAllowSourceBuild != wantAllowSourceBuild {
		t.Errorf("Run(%v) Add called with (%q, %+v, allowSourceBuild=%v), want (%q, %+v, allowSourceBuild=%v)", args, gotName, gotPkg, gotAllowSourceBuild, wantPkgName, wantPkg, wantAllowSourceBuild)
	}
	if resolvedManifest == nil || resolvedManifest.Packages[wantPkgName] != wantPkg {
		t.Errorf("Run(%v) ResolveLock manifest = %+v, want %q=%+v", args, resolvedManifest, wantPkgName, wantPkg)
	}

	loaded, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	savedPkg, ok := loaded.Packages[wantPkgName]
	if !ok || savedPkg != wantPkg {
		t.Errorf("Run(%v) saved manifest packages = %+v, want %q=%+v", args, loaded.Packages, wantPkgName, wantPkg)
	}
	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if lf.Packages[wantPkgName].Formula != prefix.FormulaName(wantPkgName, wantPkg.Version) {
		t.Errorf("Run(%v) saved lockfile = %+v, want formula %q", args, lf.Packages, prefix.FormulaName(wantPkgName, wantPkg.Version))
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
	assertAddInvalidArgs(t, []string{"add", "jq", "--allow-source-build"}, "--allow-source-build requires --isolated")
	assertAddInvalidArgs(t, []string{"add", "jq", "--host", "--allow-source-build"}, "--allow-source-build cannot be combined with --host")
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
	assertAddSuccess(t, []string{"add", "jq"}, "jq", manifest.Package{Source: manifest.SourceHost}, false)
	assertAddSuccess(t, []string{"add", "jq", "--isolated"}, "jq", manifest.Package{Source: manifest.SourceIsolated}, false)
	assertAddSuccess(t, []string{"add", "git", "--isolated", "--allow-source-build"}, "git", manifest.Package{Source: manifest.SourceIsolated}, true)
	assertAddSuccess(t, []string{"add", "--host", "git"}, "git", manifest.Package{Source: manifest.SourceHost}, false)
	assertAddSuccess(t, []string{"add", "node", "--version", "22"}, "node", manifest.Package{Source: manifest.SourceHost, Version: "22"}, false)
	assertAddSuccess(t, []string{"add", "--version=22", "node"}, "node", manifest.Package{Source: manifest.SourceHost, Version: "22"}, false)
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
	lockPath := filepath.Join(dir, lockfile.FileName)
	initialLock := &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}
	if err := lockfile.Save(lockPath, initialLock); err != nil {
		t.Fatalf("Save(brewbox.lock) failed: %v", err)
	}
	beforeLock, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	t.Chdir(dir)

	resolveCalled := false
	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onAdd: func(name string, _ manifest.Package, _ bool, _ io.Writer) error {
				return &prefix.NonRelocatableFormulaError{Formula: name, NonRelocatable: []string{name}}
			},
			onResolveLock: func(_ *manifest.Manifest) (*lockfile.Lockfile, error) {
				resolveCalled = true
				return nil, nil
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	_, stderr := assertRun(t, []string{"add", "--isolated", "git"}, 1)
	if !strings.Contains(stderr, "--allow-source-build") {
		t.Errorf("stderr = %q, want --allow-source-build hint", stderr)
	}
	if resolveCalled {
		t.Errorf("ResolveLock should not be called when add fails")
	}

	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("brewbox.json was modified on failed add:\nbefore: %s\nafter:  %s", before, after)
	}
	afterLock, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	if string(afterLock) != string(beforeLock) {
		t.Errorf("brewbox.lock was modified on failed add:\nbefore: %s\nafter:  %s", beforeLock, afterLock)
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
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	manifestPath := filepath.Join(dir, manifest.FileName)
	m := manifest.Default("app")
	m.Packages["git"] = manifest.Package{Source: manifest.SourceHost}
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	realPrefix := prefix.New(dir)
	var resolvedManifest *manifest.Manifest
	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onRemove: func(name string, pkg manifest.Package, out io.Writer) error {
				return realPrefix.Remove(context.Background(), name, pkg, out)
			},
			onSyncHostShims: func(m *manifest.Manifest) error {
				return realPrefix.SyncHostShims(context.Background(), m)
			},
			onResolveLock: func(m *manifest.Manifest) (*lockfile.Lockfile, error) {
				resolvedManifest = m
				return &lockfile.Lockfile{
					Version: lockfile.CurrentVersion,
					Packages: map[string]lockfile.LockedPackage{
						"jq": {
							Formula:         "jq",
							Source:          manifest.SourceIsolated,
							ResolvedVersion: "1.7.1",
							Tap:             "homebrew/core",
						},
					},
				}, nil
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	stdout, stderr := assertRun(t, []string{"remove", "git"}, 0)
	if stderr != "" {
		t.Fatalf("remove wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "untouched") || !strings.Contains(stdout, "Removed git from brewbox.json") || !strings.Contains(stdout, "Updated brewbox.lock.") {
		t.Errorf("remove stdout = %q, want untouched note, removal confirmation, and Updated brewbox.lock.", stdout)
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
	if resolvedManifest == nil {
		t.Fatalf("ResolveLock was not called on remove")
	}
	if _, exists := resolvedManifest.Packages["git"]; exists {
		t.Errorf("ResolveLock received removed package git: %+v", resolvedManifest.Packages)
	}
	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if _, exists := lf.Packages["git"]; exists {
		t.Errorf("removed package git still in brewbox.lock: %+v", lf.Packages)
	}
	if lf.Packages["jq"].ResolvedVersion != "1.7.1" {
		t.Errorf("lockfile jq = %+v, want 1.7.1", lf.Packages["jq"])
	}
}

func TestRunRemoveLeavesLockfileUnchangedOnFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	manifestPath := filepath.Join(dir, manifest.FileName)
	m := manifest.Default("app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	lockPath := filepath.Join(dir, lockfile.FileName)
	initialLock := &lockfile.Lockfile{
		Version: lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{
			"jq": {Formula: "jq", Source: manifest.SourceIsolated, ResolvedVersion: "1.7.1"},
		},
	}
	if err := lockfile.Save(lockPath, initialLock); err != nil {
		t.Fatalf("Save(brewbox.lock) failed: %v", err)
	}
	beforeLock, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	t.Chdir(dir)

	resolveCalled := false
	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onRemove: func(_ string, _ manifest.Package, _ io.Writer) error {
				return errors.New("uninstall failed")
			},
			onResolveLock: func(_ *manifest.Manifest) (*lockfile.Lockfile, error) {
				resolveCalled = true
				return nil, nil
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	_, stderr := assertRun(t, []string{"remove", "jq"}, 1)
	if !strings.Contains(stderr, "uninstall failed") {
		t.Errorf("remove stderr = %q, want uninstall failed", stderr)
	}
	if resolveCalled {
		t.Errorf("ResolveLock should not be called when remove fails")
	}
	afterLock, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	if string(afterLock) != string(beforeLock) {
		t.Errorf("brewbox.lock was modified on failed remove")
	}
}

func TestRunRemoveIsolatedPackageWithoutPrefix(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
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
	if !strings.Contains(stdout, "Removed node@22 from brewbox.json") || !strings.Contains(stdout, "Updated brewbox.lock.") {
		t.Errorf("remove stdout = %q, want removal confirmation and Updated brewbox.lock.", stdout)
	}

	loaded, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded.Packages) != 0 {
		t.Errorf("expected empty packages after remove, got %+v", loaded.Packages)
	}
	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if len(lf.Packages) != 0 {
		t.Errorf("expected empty lockfile after removing last package, got %+v", lf.Packages)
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
	wantHint := "Entering brewbox shell (app, strict mode). Type 'exit' to leave.\n"
	if !strings.HasPrefix(stdout, wantHint) {
		t.Errorf("shell stdout = %q, want prefix %q", stdout, wantHint)
	}
	wantPathPrefix := "PATH=" + p.BinDir() + string(os.PathListSeparator) + p.SbinDir() + string(os.PathListSeparator) + p.HostShimsDir()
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
	m := manifest.Default("")
	m.Mode = manifest.ModeRelaxed
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), m); err != nil {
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

	wantHint := "Entering brewbox shell (my project, relaxed mode). Type 'exit' to leave.\n"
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
	wantPathPrefix := "PATH=" + strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/opt/homebrew/bin"}, string(os.PathListSeparator))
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
	m := manifest.Default("bash-app")
	m.Mode = manifest.ModeRelaxed
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), m); err != nil {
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

	wantHint := "Entering brewbox shell (bash-app, relaxed mode). Type 'exit' to leave.\n"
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
	wantPathPrefix := "PATH=" + strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/opt/homebrew/bin"}, string(os.PathListSeparator))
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

func TestRunCmdStrictModeResolvesHostShimsAndBlocksGlobalHomebrew(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("strict-app")
	m.Mode = manifest.ModeStrict
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	shimsDir := filepath.Join(dir, prefix.DirName, prefix.HostShimsDirName)
	if err := os.MkdirAll(shimsDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	shimTool := filepath.Join(shimsDir, "shimmed-host-tool")
	script := "#!/bin/sh\nprintf 'mode=%s\\npath=%s\\n' \"$BREWBOX_MODE\" \"$PATH\"\n"
	if err := os.WriteFile(shimTool, []byte(script), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	t.Chdir(dir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	t.Setenv("PATH", "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin")

	stdout, stderr := assertRun(t, []string{"run", "--", "shimmed-host-tool"}, 0)
	if stderr != "" {
		t.Fatalf("run shimmed-host-tool wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "mode=strict\n") {
		t.Errorf("stdout = %q, want mode=strict", stdout)
	}
	p := prefix.New(cwd)
	wantPathPrefix := "path=" + p.BinDir() + string(os.PathListSeparator) + p.SbinDir() + string(os.PathListSeparator) + p.HostShimsDir()
	if !strings.Contains(stdout, wantPathPrefix) {
		t.Errorf("stdout = %q, want PATH starting with %q", stdout, wantPathPrefix)
	}
	if strings.Contains(stdout, "/opt/homebrew/bin") || strings.Contains(stdout, "/usr/local/bin") {
		t.Errorf("strict mode PATH leaked global Homebrew dir: %q", stdout)
	}

	// Verify an undeclared tool that only exists in global Homebrew is blocked.
	if _, err := os.Stat("/opt/homebrew/bin/brew"); err == nil {
		_, brewErr := assertRun(t, []string{"run", "--", "brew", "--version"}, 1)
		if !strings.Contains(brewErr, "executable file not found") {
			t.Errorf("run brew in strict mode stderr = %q, want executable file not found", brewErr)
		}
	} else if _, err := os.Stat("/usr/local/bin/brew"); err == nil {
		_, brewErr := assertRun(t, []string{"run", "--", "brew", "--version"}, 1)
		if !strings.Contains(brewErr, "executable file not found") {
			t.Errorf("run brew in strict mode stderr = %q, want executable file not found", brewErr)
		}
	}
}

func TestRunShellZshWrapperStrictMode(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "strict-project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	m := manifest.Default("strict-app")
	m.Mode = manifest.ModeStrict
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	homeDir := filepath.Join(baseDir, "fake-home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	// Simulate user ~/.zshrc running brew shellenv and re-injecting /opt/homebrew/bin.
	userZshrc := "export PATH=\"/opt/homebrew/bin:/usr/local/bin:$PATH\"\n"
	if err := os.WriteFile(filepath.Join(homeDir, ".zshrc"), []byte(userZshrc), 0o644); err != nil {
		t.Fatalf("WriteFile(.zshrc) failed: %v", err)
	}

	fakeZsh := filepath.Join(baseDir, "zsh")
	fakeZshScript := "#!/bin/sh\n" +
		"exec /bin/zsh -f -c 'source \"$ZDOTDIR/.zshenv\"; source \"$ZDOTDIR/.zshrc\"; " +
		"printf \"MODE=%s\\n\" \"$BREWBOX_MODE\"; " +
		"printf \"PATH=%s\\n\" \"$PATH\"'\n"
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
	t.Setenv("PATH", "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin")
	t.Setenv("SHELL", fakeZsh)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}

	wantHint := "Entering brewbox shell (strict-app, strict mode). Type 'exit' to leave.\n"
	if !strings.HasPrefix(stdout, wantHint) {
		t.Errorf("stdout = %q, want prefix %q", stdout, wantHint)
	}
	if !strings.Contains(stdout, "MODE=strict\n") {
		t.Errorf("stdout = %q, want MODE=strict", stdout)
	}

	p := prefix.New(cwd)
	wantPathLine := "PATH=" + strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin"}, string(os.PathListSeparator)) + "\n"
	if !strings.Contains(stdout, wantPathLine) {
		t.Errorf("stdout = %q, want strict PATH line %q", stdout, wantPathLine)
	}
	if strings.Contains(stdout, "/opt/homebrew/bin") || strings.Contains(stdout, "/usr/local/bin") {
		t.Errorf("strict shell PATH leaked global Homebrew dir after sourcing .zshrc: %q", stdout)
	}
}

func TestRunShellZshStrictModeExposesParentPathDuringRCAndEnforcesStrictPath(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "strict-zsh-rc")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	m := manifest.Default("strict-zsh")
	m.Mode = manifest.ModeStrict
	m.Scripts = map[string]manifest.Script{
		"init_hook": {`printf 'HOOK_PATH=%s\n' "$PATH"`},
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	homeDir := filepath.Join(baseDir, "fake-home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	_, optBrewErr := os.Stat("/opt/homebrew/bin/brew")
	_, usrLocalBrewErr := os.Stat("/usr/local/bin/brew")
	hasHostBrew := optBrewErr == nil || usrLocalBrewErr == nil

	userZshenv := "ZSHENV_PATH=\"$PATH\"\nexport PATH=\"/opt/homebrew/bin:$PATH\"\n"
	userZshrc := "ZSHRC_PATH=\"$PATH\"\nexport PATH=\"/opt/homebrew/bin:/usr/local/bin:$PATH\"\n"
	if hasHostBrew {
		userZshenv += "brew --version >/dev/null && ZSHENV_BREW=ok\n"
		userZshrc += "brew --version >/dev/null && ZSHRC_BREW=ok\n"
	}
	if err := os.WriteFile(filepath.Join(homeDir, ".zshenv"), []byte(userZshenv), 0o644); err != nil {
		t.Fatalf("WriteFile(.zshenv) failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(homeDir, ".zshrc"), []byte(userZshrc), 0o644); err != nil {
		t.Fatalf("WriteFile(.zshrc) failed: %v", err)
	}

	fakeZsh := filepath.Join(baseDir, "zsh")
	fakeZshScript := "#!/bin/sh\n" +
		"exec /bin/zsh -f -c '" +
		"printf \"ENV_PATH=%s\\n\" \"$PATH\"; " +
		"source \"$ZDOTDIR/.zshenv\"; " +
		"printf \"AFTER_ZSHENV_PATH=%s\\n\" \"$PATH\"; " +
		"source \"$ZDOTDIR/.zshrc\"; " +
		"printf \"ZSHENV_PATH=%s\\n\" \"$ZSHENV_PATH\"; " +
		"printf \"ZSHRC_PATH=%s\\n\" \"$ZSHRC_PATH\"; " +
		"printf \"FINAL_PATH=%s\\n\" \"$PATH\"; " +
		"printf \"ZSHENV_BREW=%s\\n\" \"${ZSHENV_BREW:-}\"; " +
		"printf \"ZSHRC_BREW=%s\\n\" \"${ZSHRC_BREW:-}\"; " +
		"printf \"FINAL_BREW=%s\\n\" \"$(command -v brew 2>/dev/null || echo missing)\"'\n"
	if err := os.WriteFile(fakeZsh, []byte(fakeZshScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake zsh) failed: %v", err)
	}

	t.Chdir(projectDir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	parentPath := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("HOME", homeDir)
	t.Setenv("ZDOTDIR", "")
	t.Setenv("PATH", parentPath)
	t.Setenv("SHELL", fakeZsh)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("strict zsh shell wrote unexpected stderr: %q", stderr)
	}

	p := prefix.New(cwd)
	strictPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if !strings.Contains(stdout, "ENV_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing ENV_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if !strings.Contains(stdout, "ZSHENV_PATH="+parentPath+"\n") {
		t.Errorf("stdout missing ZSHENV_PATH=%s\ngot:\n%s", parentPath, stdout)
	}
	if !strings.Contains(stdout, "AFTER_ZSHENV_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing AFTER_ZSHENV_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if !strings.Contains(stdout, "ZSHRC_PATH="+parentPath+"\n") {
		t.Errorf("stdout missing ZSHRC_PATH=%s\ngot:\n%s", parentPath, stdout)
	}
	if !strings.Contains(stdout, "HOOK_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing HOOK_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if !strings.Contains(stdout, "FINAL_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing FINAL_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if hasHostBrew {
		if !strings.Contains(stdout, "ZSHENV_BREW=ok\n") {
			t.Errorf("stdout missing ZSHENV_BREW=ok\ngot:\n%s", stdout)
		}
		if !strings.Contains(stdout, "ZSHRC_BREW=ok\n") {
			t.Errorf("stdout missing ZSHRC_BREW=ok\ngot:\n%s", stdout)
		}
		if !strings.Contains(stdout, "FINAL_BREW=missing\n") {
			t.Errorf("stdout missing FINAL_BREW=missing\ngot:\n%s", stdout)
		}
	}
}

func TestRunShellBashStrictModeExposesParentPathDuringRCAndEnforcesStrictPath(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "strict-bash-rc")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	m := manifest.Default("strict-bash")
	m.Mode = manifest.ModeStrict
	m.Scripts = map[string]manifest.Script{
		"init_hook": {`printf 'HOOK_PATH=%s\n' "$PATH"`},
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	homeDir := filepath.Join(baseDir, "fake-home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	_, optBrewErr := os.Stat("/opt/homebrew/bin/brew")
	_, usrLocalBrewErr := os.Stat("/usr/local/bin/brew")
	hasHostBrew := optBrewErr == nil || usrLocalBrewErr == nil

	userBashrc := "BASHRC_PATH=\"$PATH\"\nexport PATH=\"/opt/homebrew/bin:/usr/local/bin:$PATH\"\n"
	if hasHostBrew {
		userBashrc += "brew --version >/dev/null && BASHRC_BREW=ok\n"
	}
	if err := os.WriteFile(filepath.Join(homeDir, ".bashrc"), []byte(userBashrc), 0o644); err != nil {
		t.Fatalf("WriteFile(.bashrc) failed: %v", err)
	}

	fakeBash := filepath.Join(baseDir, "bash")
	fakeBashScript := "#!/bin/sh\n" +
		"exec /bin/bash -c '" +
		"printf \"ENV_PATH=%s\\n\" \"$PATH\"; " +
		"source \"$1\"; " +
		"printf \"BASHRC_PATH=%s\\n\" \"$BASHRC_PATH\"; " +
		"printf \"FINAL_PATH=%s\\n\" \"$PATH\"; " +
		"printf \"BASHRC_BREW=%s\\n\" \"${BASHRC_BREW:-}\"; " +
		"printf \"FINAL_BREW=%s\\n\" \"$(command -v brew 2>/dev/null || echo missing)\"' _ \"$2\"\n"
	if err := os.WriteFile(fakeBash, []byte(fakeBashScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake bash) failed: %v", err)
	}

	t.Chdir(projectDir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	parentPath := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("HOME", homeDir)
	t.Setenv("PATH", parentPath)
	t.Setenv("SHELL", fakeBash)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("strict bash shell wrote unexpected stderr: %q", stderr)
	}

	p := prefix.New(cwd)
	strictPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin"}, string(os.PathListSeparator))
	if !strings.Contains(stdout, "ENV_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing ENV_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if !strings.Contains(stdout, "BASHRC_PATH="+parentPath+"\n") {
		t.Errorf("stdout missing BASHRC_PATH=%s\ngot:\n%s", parentPath, stdout)
	}
	if !strings.Contains(stdout, "HOOK_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing HOOK_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if !strings.Contains(stdout, "FINAL_PATH="+strictPath+"\n") {
		t.Errorf("stdout missing FINAL_PATH=%s\ngot:\n%s", strictPath, stdout)
	}
	if hasHostBrew {
		if !strings.Contains(stdout, "BASHRC_BREW=ok\n") {
			t.Errorf("stdout missing BASHRC_BREW=ok\ngot:\n%s", stdout)
		}
		if !strings.Contains(stdout, "FINAL_BREW=missing\n") {
			t.Errorf("stdout missing FINAL_BREW=missing\ngot:\n%s", stdout)
		}
	}
}

func TestRunAddAndRemoveStrictAndRelaxedSyncEffectiveHostShims(t *testing.T) {
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	globalPath := filepath.Join(xdgDir, "brewbox", manifest.FileName)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o755); err != nil {
		t.Fatalf("MkdirAll(global) failed: %v", err)
	}
	globalManifest := manifest.Default("")
	globalManifest.Packages["rg"] = manifest.Package{Source: manifest.SourceHost}
	if err := manifest.Save(globalPath, globalManifest); err != nil {
		t.Fatalf("Save(global) failed: %v", err)
	}

	dir := t.TempDir()
	manifestPath := filepath.Join(dir, manifest.FileName)
	m := manifest.Default("relaxed-app")
	m.Mode = manifest.ModeRelaxed
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	type syncSnapshot struct {
		hasGit bool
		hasRG  bool
	}
	var syncedSnapshots []syncSnapshot
	prev := newPackageManager
	newPackageManager = func(string) packageManager {
		return &fakePackageManager{
			onSyncHostShims: func(got *manifest.Manifest) error {
				_, hasGit := got.Packages["git"]
				_, hasRG := got.Packages["rg"]
				syncedSnapshots = append(syncedSnapshots, syncSnapshot{hasGit: hasGit, hasRG: hasRG})
				return nil
			},
		}
	}
	t.Cleanup(func() { newPackageManager = prev })

	if _, stderr := assertRun(t, []string{"add", "git"}, 0); stderr != "" {
		t.Fatalf("add git wrote unexpected stderr: %q", stderr)
	}
	if _, stderr := assertRun(t, []string{"remove", "git"}, 0); stderr != "" {
		t.Fatalf("remove git wrote unexpected stderr: %q", stderr)
	}

	if len(syncedSnapshots) != 2 {
		t.Fatalf("SyncHostShims called %d times, want 2", len(syncedSnapshots))
	}
	if !syncedSnapshots[0].hasGit || !syncedSnapshots[0].hasRG {
		t.Errorf("first SyncHostShims (after add) = %+v, want git and global rg", syncedSnapshots[0])
	}
	if syncedSnapshots[1].hasGit || !syncedSnapshots[1].hasRG {
		t.Errorf("second SyncHostShims (after remove) = %+v, want no git and global rg preserved", syncedSnapshots[1])
	}
}

func TestRunCmdNamedScriptWithEnvArgsAndExitCode(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, prefix.DirName, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	toolPath := filepath.Join(binDir, "greet-bin")
	if err := os.WriteFile(toolPath, []byte("#!/bin/sh\nprintf 'bin:%s\\n' \"$*\"\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	m := manifest.Default("script-app")
	m.Env = map[string]string{
		"APP_ENV":  "staging",
		"GREETING": "hello",
	}
	m.Scripts = map[string]manifest.Script{
		"greet": {`printf 'env=%s:%s args=%s\n' "$APP_ENV" "$GREETING" "$*"; greet-bin "$@"`},
		"fail":  {`echo failing >&2; exit 19`},
	}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"run", "greet", "world", "--flag"}, 0)
	if stderr != "" {
		t.Fatalf("run greet wrote unexpected stderr: %q", stderr)
	}
	wantOut := "env=staging:hello args=world --flag\nbin:world --flag\n"
	if stdout != wantOut {
		t.Errorf("stdout = %q, want %q", stdout, wantOut)
	}

	failOut, failErr := assertRun(t, []string{"run", "fail"}, 19)
	if failOut != "" {
		t.Errorf("run fail wrote unexpected stdout: %q", failOut)
	}
	if failErr != "failing\n" {
		t.Errorf("run fail stderr = %q, want %q", failErr, "failing\n")
	}
}

func TestRunCmdExecutesArrayScriptSequentiallyAndStopsOnFailure(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, prefix.DirName, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "step-bin"), []byte("#!/bin/sh\nprintf 'bin:%s\\n' \"$*\"\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	rawManifest := `{
  "version": 1,
  "name": "array-script-app",
  "packages": {},
  "env": {
    "APP_ENV": "local"
  },
  "scripts": {
    "lan": [
      "STEP_VAR=from-step-1",
      "printf 'step2:%s:%s:%s\\n' \"$APP_ENV\" \"$STEP_VAR\" \"$*\"",
      "step-bin \"$@\""
    ],
    "stop_early": [
      "echo first-step",
      "echo boom >&2; exit 17",
      "echo should-not-run"
    ]
  }
}`
	if err := os.WriteFile(filepath.Join(dir, manifest.FileName), []byte(rawManifest), 0o644); err != nil {
		t.Fatalf("WriteFile(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"run", "lan", "arg1", "arg2"}, 0)
	if stderr != "" {
		t.Fatalf("run lan wrote unexpected stderr: %q", stderr)
	}
	wantOut := "step2:local:from-step-1:arg1 arg2\nbin:arg1 arg2\n"
	if stdout != wantOut {
		t.Errorf("run lan stdout = %q, want %q", stdout, wantOut)
	}

	failOut, failErr := assertRun(t, []string{"run", "stop_early"}, 17)
	if failOut != "first-step\n" {
		t.Errorf("run stop_early stdout = %q, want %q", failOut, "first-step\n")
	}
	if failErr != "boom\n" {
		t.Errorf("run stop_early stderr = %q, want %q", failErr, "boom\n")
	}
}

func TestRunCmdDoubleDashBypassesMatchingScript(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, prefix.DirName, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	toolPath := filepath.Join(binDir, "mytool")
	if err := os.WriteFile(toolPath, []byte("#!/bin/sh\nprintf 'direct:%s env=%s\\n' \"$*\" \"$APP_ENV\"\n"), 0o755); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}

	m := manifest.Default("shadow-app")
	m.Env = map[string]string{"APP_ENV": "dev"}
	m.Scripts = map[string]manifest.Script{
		"mytool": {`printf 'script:%s\n' "$*"`},
	}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	scriptOut, scriptErr := assertRun(t, []string{"run", "mytool", "a", "b"}, 0)
	if scriptErr != "" || scriptOut != "script:a b\n" {
		t.Errorf("run mytool = (%q, %q), want (%q, \"\")", scriptOut, scriptErr, "script:a b\n")
	}

	directOut, directErr := assertRun(t, []string{"run", "--", "mytool", "a", "b"}, 0)
	if directErr != "" || directOut != "direct:a b env=dev\n" {
		t.Errorf("run -- mytool = (%q, %q), want (%q, \"\")", directOut, directErr, "direct:a b env=dev\n")
	}
}

func TestRunShellZshAndBashRunInitHookWithEnvAndPrefix(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "hook-app")
	binDir := filepath.Join(projectDir, prefix.DirName, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "hook-tool"), []byte("#!/bin/sh\necho hook-tool-ok\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(hook-tool) failed: %v", err)
	}

	m := manifest.Default("hook-app")
	m.Env = map[string]string{"PROJECT_ENV": "from-manifest"}
	m.Scripts = map[string]manifest.Script{
		"init_hook": {`HOOK_RAN=yes; printf 'HOOK_ENV=%s HOOK_TOOL=%s\n' "$PROJECT_ENV" "$(hook-tool)"`},
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	homeDir := filepath.Join(baseDir, "home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	fakeZsh := filepath.Join(baseDir, "zsh")
	fakeZshScript := "#!/bin/sh\n" +
		"exec /bin/zsh -f -c 'source \"$ZDOTDIR/.zshenv\"; source \"$ZDOTDIR/.zshrc\"; " +
		"printf \"SHELL_HOOK_RAN=%s\\n\" \"$HOOK_RAN\"'\n"
	if err := os.WriteFile(fakeZsh, []byte(fakeZshScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake zsh) failed: %v", err)
	}

	fakeBash := filepath.Join(baseDir, "bash")
	fakeBashScript := "#!/bin/sh\n" +
		"exec /bin/bash -c 'source \"$1\"; " +
		"printf \"SHELL_HOOK_RAN=%s\\n\" \"$HOOK_RAN\"' _ \"$2\"\n"
	if err := os.WriteFile(fakeBash, []byte(fakeBashScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake bash) failed: %v", err)
	}

	t.Chdir(projectDir)
	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("HOME", homeDir)
	t.Setenv("ZDOTDIR", "")

	t.Setenv("SHELL", fakeZsh)
	zshOut, zshErr := assertRun(t, []string{"shell"}, 0)
	if zshErr != "" {
		t.Fatalf("zsh shell wrote unexpected stderr: %q", zshErr)
	}
	if !strings.Contains(zshOut, "HOOK_ENV=from-manifest HOOK_TOOL=hook-tool-ok\n") {
		t.Errorf("zsh stdout = %q, want init_hook output with manifest env and isolated tool", zshOut)
	}
	if !strings.Contains(zshOut, "SHELL_HOOK_RAN=yes\n") {
		t.Errorf("zsh stdout = %q, want init_hook to run inside interactive zsh context", zshOut)
	}

	t.Setenv("SHELL", fakeBash)
	bashOut, bashErr := assertRun(t, []string{"shell"}, 0)
	if bashErr != "" {
		t.Fatalf("bash shell wrote unexpected stderr: %q", bashErr)
	}
	if !strings.Contains(bashOut, "HOOK_ENV=from-manifest HOOK_TOOL=hook-tool-ok\n") {
		t.Errorf("bash stdout = %q, want init_hook output with manifest env and isolated tool", bashOut)
	}
	if !strings.Contains(bashOut, "SHELL_HOOK_RAN=yes\n") {
		t.Errorf("bash stdout = %q, want init_hook to run inside interactive bash context", bashOut)
	}
}

func TestRunShellArrayInitHookPersistsStateAndStopsOnFailure(t *testing.T) {
	baseDir := t.TempDir()
	projectDir := filepath.Join(baseDir, "array-hook-app")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	homeDir := filepath.Join(baseDir, "home")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}

	manifestPath := filepath.Join(projectDir, manifest.FileName)
	m := manifest.Default("array-hook-app")
	m.Scripts = map[string]manifest.Script{
		"init_hook": {
			"STEP_ONE=ok",
			"false",
			"STEP_THREE=ran",
		},
	}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	fakeZsh := filepath.Join(baseDir, "zsh")
	fakeZshScript := "#!/bin/sh\n" +
		"exec /bin/zsh -f -c 'source \"$ZDOTDIR/.zshenv\"; source \"$ZDOTDIR/.zshrc\"; " +
		"printf \"ONE=%s THREE=%s\\n\" \"$STEP_ONE\" \"$STEP_THREE\"'\n"
	if err := os.WriteFile(fakeZsh, []byte(fakeZshScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake zsh) failed: %v", err)
	}

	fakeBash := filepath.Join(baseDir, "bash")
	fakeBashScript := "#!/bin/sh\n" +
		"exec /bin/bash -c 'source \"$1\"; " +
		"printf \"ONE=%s THREE=%s\\n\" \"$STEP_ONE\" \"$STEP_THREE\"' _ \"$2\"\n"
	if err := os.WriteFile(fakeBash, []byte(fakeBashScript), 0o755); err != nil {
		t.Fatalf("WriteFile(fake bash) failed: %v", err)
	}

	t.Chdir(projectDir)
	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("HOME", homeDir)
	t.Setenv("ZDOTDIR", "")

	t.Setenv("SHELL", fakeZsh)
	zshOut, zshErr := assertRun(t, []string{"shell"}, 0)
	if zshErr != "" {
		t.Fatalf("zsh shell wrote unexpected stderr: %q", zshErr)
	}
	if !strings.Contains(zshOut, "ONE=ok THREE=\n") {
		t.Errorf("zsh stdout = %q, want STEP_ONE=ok and STEP_THREE empty after failure", zshOut)
	}

	t.Setenv("SHELL", fakeBash)
	bashOut, bashErr := assertRun(t, []string{"shell"}, 0)
	if bashErr != "" {
		t.Fatalf("bash shell wrote unexpected stderr: %q", bashErr)
	}
	if !strings.Contains(bashOut, "ONE=ok THREE=\n") {
		t.Errorf("bash stdout = %q, want STEP_ONE=ok and STEP_THREE empty after failure", bashOut)
	}

	fakeFish := filepath.Join(baseDir, "fish")
	if err := os.WriteFile(fakeFish, []byte("#!/bin/sh\necho FISH_STARTED\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(fake fish) failed: %v", err)
	}
	m.Scripts["init_hook"] = manifest.Script{
		"echo hook-step-1",
		"echo hook-boom >&2; exit 29",
		"echo hook-step-3",
	}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	t.Setenv("SHELL", fakeFish)
	fishOut, fishErr := assertRun(t, []string{"shell"}, 29)
	if !strings.Contains(fishOut, "hook-step-1\n") || strings.Contains(fishOut, "hook-step-3") || strings.Contains(fishOut, "FISH_STARTED") {
		t.Errorf("fish stdout = %q, want only hook-step-1 before aborting", fishOut)
	}
	if fishErr != "hook-boom\n" {
		t.Errorf("fish stderr = %q, want %q", fishErr, "hook-boom\n")
	}
}

func TestRunShellOtherShellRunsInitHookBeforeLaunchAndAbortsOnFailure(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, prefix.DirName, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(binDir, "hook-tool"), []byte("#!/bin/sh\necho isolated-ok\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(hook-tool) failed: %v", err)
	}

	fakeShell := filepath.Join(dir, "fish")
	if err := os.WriteFile(fakeShell, []byte("#!/bin/sh\nprintf 'SHELL_STARTED env=%s\\n' \"$PROJECT_ENV\"\n"), 0o755); err != nil {
		t.Fatalf("WriteFile(fakeShell) failed: %v", err)
	}

	m := manifest.Default("fish-app")
	m.Env = map[string]string{"PROJECT_ENV": "fish-env"}
	m.Scripts = map[string]manifest.Script{
		"init_hook": {`printf 'INIT_HOOK env=%s tool=%s\n' "$PROJECT_ENV" "$(hook-tool)"`},
	}
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	t.Chdir(dir)
	t.Setenv(prefix.EnvActiveVar, "")
	t.Setenv(prefix.EnvRootVar, "")
	t.Setenv("SHELL", fakeShell)

	stdout, stderr := assertRun(t, []string{"shell"}, 0)
	if stderr != "" {
		t.Fatalf("shell wrote unexpected stderr: %q", stderr)
	}
	initIdx := strings.Index(stdout, "INIT_HOOK env=fish-env tool=isolated-ok\n")
	shellIdx := strings.Index(stdout, "SHELL_STARTED env=fish-env\n")
	if initIdx < 0 || shellIdx < 0 || initIdx > shellIdx {
		t.Errorf("stdout = %q, want INIT_HOOK before SHELL_STARTED", stdout)
	}

	m.Scripts["init_hook"] = manifest.Script{`echo hook-failed >&2; exit 23`}
	if err := manifest.Save(manifestPath, m); err != nil {
		t.Fatalf("Save(failing hook) failed: %v", err)
	}

	failOut, failErr := assertRun(t, []string{"shell"}, 23)
	if failErr != "hook-failed\n" {
		t.Errorf("failing init_hook stderr = %q, want %q", failErr, "hook-failed\n")
	}
	if strings.Contains(failOut, "SHELL_STARTED") {
		t.Errorf("shell launched despite failing init_hook: stdout=%q", failOut)
	}
}

type fakePrefixInspector struct {
	statusReport *prefix.StatusReport
	statusErr    error
	doctorReport *prefix.DoctorReport
	doctorErr    error
	cleanErr     error
	cleanCalls   []bool
	cleanOutput  string
}

func (f *fakePrefixInspector) Status(_ context.Context, _ *manifest.Manifest) (*prefix.StatusReport, error) {
	return f.statusReport, f.statusErr
}

func (f *fakePrefixInspector) Doctor(_ context.Context, _ *manifest.Manifest) (*prefix.DoctorReport, error) {
	return f.doctorReport, f.doctorErr
}

func (f *fakePrefixInspector) Clean(_ context.Context, _ *manifest.Manifest, reset bool, out io.Writer) error {
	f.cleanCalls = append(f.cleanCalls, reset)
	if f.cleanOutput != "" && out != nil {
		if _, err := io.WriteString(out, f.cleanOutput); err != nil {
			return err
		}
	}
	return f.cleanErr
}

func stubPrefixInspector(t *testing.T, inspector prefixInspector) {
	t.Helper()
	orig := newPrefixInspector
	newPrefixInspector = func(string) prefixInspector {
		return inspector
	}
	t.Cleanup(func() {
		newPrefixInspector = orig
	})
}

func TestRunStatusHelpInvalidArgsAndMissingManifest(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"status", "--help"}, 0)
	if helpErr != "" || helpOut != statusUsageText {
		t.Errorf("status --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, statusUsageText)
	}
	shortOut, shortErr := assertRun(t, []string{"status", "-h"}, 0)
	if shortErr != "" || shortOut != statusUsageText {
		t.Errorf("status -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, statusUsageText)
	}

	argOut, argErr := assertRun(t, []string{"status", "extra"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox status --help") {
		t.Errorf("status extra = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}

	t.Chdir(t.TempDir())
	missingOut, missingErr := assertRun(t, []string{"status"}, 1)
	if missingOut != "" || !strings.Contains(missingErr, "brewbox init") {
		t.Errorf("status missing manifest = (%q, %q), want brewbox init hint", missingOut, missingErr)
	}
}

func TestRunStatusFormatting(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("status-app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	stubPrefixInspector(t, &fakePrefixInspector{
		statusReport: &prefix.StatusReport{
			ProjectDir:     dir,
			PrefixDir:      filepath.Join(dir, prefix.DirName),
			Bootstrapped:   true,
			Mode:           manifest.ModeStrict,
			HostShimsExist: true,
			Packages: []prefix.PackageStatus{
				{Name: "jq", Formula: "jq", Source: manifest.SourceIsolated, Installed: true},
				{Name: "node", Formula: "node@22", Source: manifest.SourceIsolated, Installed: false},
				{Name: "ripgrep", Formula: "ripgrep", Source: manifest.SourceHost, Installed: true},
			},
			DriftedIsolated: []string{"tree"},
		},
	})

	stdout, stderr := assertRun(t, []string{"status"}, 0)
	if stderr != "" {
		t.Fatalf("status wrote unexpected stderr: %q", stderr)
	}
	want := "Project: " + dir + "\n" +
		"Prefix:  " + filepath.Join(dir, prefix.DirName) + " (bootstrapped)\n" +
		"Mode:    strict\n" +
		"Shims:   present\n" +
		"Packages:\n" +
		"  jq (isolated): installed\n" +
		"  node@22 (isolated): missing\n" +
		"  ripgrep (host): installed\n" +
		"Drifted isolated packages:\n" +
		"  tree\n" +
		"Run \"brewbox clean\" to prune unused isolated packages.\n"
	if stdout != want {
		t.Errorf("status stdout =\n%s\nwant:\n%s", stdout, want)
	}

	stubPrefixInspector(t, &fakePrefixInspector{
		statusReport: &prefix.StatusReport{
			ProjectDir:     dir,
			PrefixDir:      filepath.Join(dir, prefix.DirName),
			Bootstrapped:   false,
			Mode:           manifest.ModeStrict,
			HostShimsExist: true,
			Packages: []prefix.PackageStatus{
				{Name: "ripgrep", Formula: "ripgrep", Source: manifest.SourceHost, Installed: true},
			},
		},
	})

	hostOnlyOut, hostOnlyErr := assertRun(t, []string{"status"}, 0)
	if hostOnlyErr != "" {
		t.Fatalf("host-only status wrote unexpected stderr: %q", hostOnlyErr)
	}
	if !strings.Contains(hostOnlyOut, "(host-only)\n") {
		t.Errorf("host-only status stdout =\n%s\nwant (host-only)", hostOnlyOut)
	}

	stubPrefixInspector(t, &fakePrefixInspector{
		statusReport: &prefix.StatusReport{
			ProjectDir:     dir,
			PrefixDir:      filepath.Join(dir, prefix.DirName),
			Bootstrapped:   false,
			Mode:           manifest.ModeStrict,
			HostShimsExist: false,
			Packages: []prefix.PackageStatus{
				{Name: "jq", Formula: "jq", Source: manifest.SourceIsolated, Installed: false},
			},
		},
	})

	unbootOut, unbootErr := assertRun(t, []string{"status"}, 0)
	if unbootErr != "" {
		t.Fatalf("unbootstrapped status wrote unexpected stderr: %q", unbootErr)
	}
	if !strings.Contains(unbootOut, "(not bootstrapped)\n") {
		t.Errorf("unbootstrapped isolated status stdout =\n%s\nwant (not bootstrapped)", unbootOut)
	}
}

func TestRunDoctorHelpInvalidArgsAndMissingManifest(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"doctor", "--help"}, 0)
	if helpErr != "" || helpOut != doctorUsageText {
		t.Errorf("doctor --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, doctorUsageText)
	}
	shortOut, shortErr := assertRun(t, []string{"doctor", "-h"}, 0)
	if shortErr != "" || shortOut != doctorUsageText {
		t.Errorf("doctor -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, doctorUsageText)
	}

	argOut, argErr := assertRun(t, []string{"doctor", "--unknown"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox doctor --help") {
		t.Errorf("doctor --unknown = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}

	t.Chdir(t.TempDir())
	missingOut, missingErr := assertRun(t, []string{"doctor"}, 1)
	if missingOut != "" || !strings.Contains(missingErr, "brewbox init") {
		t.Errorf("doctor missing manifest = (%q, %q), want brewbox init hint", missingOut, missingErr)
	}
}

func TestRunDoctorExitCodesAndOutput(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("doctor-app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	baseStatus := &prefix.StatusReport{
		ProjectDir:   dir,
		PrefixDir:    filepath.Join(dir, prefix.DirName),
		Bootstrapped: true,
		Mode:         manifest.ModeRelaxed,
		Packages: []prefix.PackageStatus{
			{Name: "jq", Formula: "jq", Source: manifest.SourceIsolated, Installed: true},
		},
	}

	stubPrefixInspector(t, &fakePrefixInspector{
		doctorReport: &prefix.DoctorReport{
			Host:   &prefix.HostHomebrew{BrewPath: "/opt/homebrew/bin/brew"},
			Status: baseStatus,
		},
	})
	okOut, okErr := assertRun(t, []string{"doctor"}, 0)
	if okErr != "" || !strings.Contains(okOut, "[ok] host Homebrew: /opt/homebrew/bin/brew") || !strings.Contains(okOut, "Doctor found no issues.") {
		t.Errorf("healthy doctor = (%q, %q), want [ok] and no issues", okOut, okErr)
	}

	stubPrefixInspector(t, &fakePrefixInspector{
		doctorReport: &prefix.DoctorReport{
			Host:     &prefix.HostHomebrew{BrewPath: "/opt/homebrew/bin/brew"},
			Status:   baseStatus,
			Warnings: []string{"drifted isolated packages not in brewbox.json: tree (run \"brewbox clean\")"},
		},
	})
	warnOut, warnErr := assertRun(t, []string{"doctor"}, 0)
	if warnErr != "" || !strings.Contains(warnOut, "[warn] drifted isolated packages") || !strings.Contains(warnOut, "Doctor found 0 issues and 1 warning(s).") {
		t.Errorf("warnings-only doctor = (%q, %q), want exit 0 with [warn]", warnOut, warnErr)
	}

	stubPrefixInspector(t, &fakePrefixInspector{
		doctorReport: &prefix.DoctorReport{
			Host:     &prefix.HostHomebrew{BrewPath: "/opt/homebrew/bin/brew"},
			Status:   baseStatus,
			Issues:   []string{"isolated package node@22 is not installed (run \"brewbox install\")"},
			Warnings: []string{"isolated package python@3.12 has non-relocatable bottle(s): python@3.12 (consider switching to host source / omitting --isolated)"},
		},
	})
	failOut, failErr := assertRun(t, []string{"doctor"}, 1)
	if failErr != "" || !strings.Contains(failOut, "[fail] isolated package node@22") || !strings.Contains(failOut, "Doctor found 1 issue(s) and 1 warning(s).") {
		t.Errorf("failing doctor = (%q, %q), want exit 1 with [fail]", failOut, failErr)
	}

	stubPrefixInspector(t, &fakePrefixInspector{
		doctorReport: &prefix.DoctorReport{
			Host: &prefix.HostHomebrew{BrewPath: "/opt/homebrew/bin/brew"},
			Status: &prefix.StatusReport{
				ProjectDir:     dir,
				PrefixDir:      filepath.Join(dir, prefix.DirName),
				Bootstrapped:   false,
				Mode:           manifest.ModeRelaxed,
				HostShimsExist: true,
				Packages: []prefix.PackageStatus{
					{Name: "node", Formula: "node@22", Source: manifest.SourceHost, Installed: true},
				},
			},
		},
	})
	hostOnlyOut, hostOnlyErr := assertRun(t, []string{"doctor"}, 0)
	if hostOnlyErr != "" || !strings.Contains(hostOnlyOut, "(host-only, mode: relaxed)") || !strings.Contains(hostOnlyOut, "[ok] host shims:") {
		t.Errorf("host-only relaxed doctor = (%q, %q), want host-only status and [ok] host shims", hostOnlyOut, hostOnlyErr)
	}
}

func TestRunCleanHelpInvalidArgsAndMissingManifest(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"clean", "--help"}, 0)
	if helpErr != "" || helpOut != cleanUsageText {
		t.Errorf("clean --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, cleanUsageText)
	}
	shortOut, shortErr := assertRun(t, []string{"clean", "-h"}, 0)
	if shortErr != "" || shortOut != cleanUsageText {
		t.Errorf("clean -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, cleanUsageText)
	}

	flagOut, flagErr := assertRun(t, []string{"clean", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unknown flag") || !strings.Contains(flagErr, "brewbox clean --help") {
		t.Errorf("clean --unknown = (%q, %q), want unknown flag and help hint", flagOut, flagErr)
	}

	argOut, argErr := assertRun(t, []string{"clean", "extra"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox clean --help") {
		t.Errorf("clean extra = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}

	t.Chdir(t.TempDir())
	missingOut, missingErr := assertRun(t, []string{"clean"}, 1)
	if missingOut != "" || !strings.Contains(missingErr, "brewbox init") {
		t.Errorf("clean missing manifest = (%q, %q), want brewbox init hint", missingOut, missingErr)
	}
}

func TestRunCleanPruneAndReset(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("clean-app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	t.Chdir(dir)

	fake := &fakePrefixInspector{cleanOutput: "Cleaned .brewbox/ (removed 1 drifted package(s)).\n"}
	stubPrefixInspector(t, fake)

	pruneOut, pruneErr := assertRun(t, []string{"clean"}, 0)
	if pruneErr != "" || !strings.Contains(pruneOut, "Cleaned .brewbox/") {
		t.Errorf("clean = (%q, %q), want Cleaned .brewbox/", pruneOut, pruneErr)
	}
	if len(fake.cleanCalls) != 1 || fake.cleanCalls[0] {
		t.Errorf("cleanCalls = %v, want [false]", fake.cleanCalls)
	}

	resetDir := t.TempDir()
	if err := manifest.Save(filepath.Join(resetDir, manifest.FileName), manifest.Default("reset-app")); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	prefixDir := filepath.Join(resetDir, prefix.DirName)
	if err := os.MkdirAll(filepath.Join(prefixDir, "Cellar"), 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	t.Chdir(resetDir)

	orig := newPrefixInspector
	newPrefixInspector = func(d string) prefixInspector { return prefix.New(d) }
	t.Cleanup(func() { newPrefixInspector = orig })

	resetOut, resetErr := assertRun(t, []string{"clean", "--reset"}, 0)
	if resetErr != "" || !strings.Contains(resetOut, `Removed .brewbox/. Run "brewbox install" to recreate it.`) {
		t.Errorf("clean --reset = (%q, %q), want removal confirmation", resetOut, resetErr)
	}
	if _, err := os.Stat(prefixDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".brewbox/ still exists after clean --reset: err=%v", err)
	}
}

func assertCompletionInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox completion --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func assertCompletionCommonTokens(t *testing.T, shell, stdout string) {
	t.Helper()
	if strings.TrimSpace(stdout) == "" {
		t.Fatalf("completion %s produced empty output", shell)
	}
	hasAllCommands := strings.Contains(stdout, "init") &&
		strings.Contains(stdout, "add") &&
		strings.Contains(stdout, "pin") &&
		strings.Contains(stdout, "remove") &&
		strings.Contains(stdout, "install") &&
		strings.Contains(stdout, "update") &&
		strings.Contains(stdout, "shell") &&
		strings.Contains(stdout, "shellenv") &&
		strings.Contains(stdout, "run") &&
		strings.Contains(stdout, "with") &&
		strings.Contains(stdout, "generate") &&
		strings.Contains(stdout, "direnv") &&
		strings.Contains(stdout, "import") &&
		strings.Contains(stdout, "export") &&
		strings.Contains(stdout, "status") &&
		strings.Contains(stdout, "doctor") &&
		strings.Contains(stdout, "clean") &&
		strings.Contains(stdout, "global") &&
		strings.Contains(stdout, "list") &&
		strings.Contains(stdout, "path") &&
		strings.Contains(stdout, "completion")
	if !hasAllCommands {
		t.Errorf("completion %s missing one or more subcommands", shell)
	}
	hasAllShells := strings.Contains(stdout, "zsh") &&
		strings.Contains(stdout, "bash") &&
		strings.Contains(stdout, "fish")
	if !hasAllShells {
		t.Errorf("completion %s missing shell choices", shell)
	}
}

func TestRunCompletionHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"completion", "--help"}, 0)
	if helpErr != "" || helpOut != completionUsageText {
		t.Errorf("completion --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, completionUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"completion", "-h"}, 0)
	if shortErr != "" || shortOut != completionUsageText {
		t.Errorf("completion -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, completionUsageText)
	}

	assertCompletionInvalidArgs(t, []string{"completion"}, "supported: zsh, bash, fish")
	assertCompletionInvalidArgs(t, []string{"completion", "tcsh"}, "supported: zsh, bash, fish")
	assertCompletionInvalidArgs(t, []string{"completion", "zsh", "extra"}, "unexpected argument")
	assertCompletionInvalidArgs(t, []string{"completion", "--unknown"}, "unknown flag")
}

func TestRunCompletionScripts(t *testing.T) {
	zshOut, zshErr := assertRun(t, []string{"completion", "zsh"}, 0)
	if zshErr != "" {
		t.Fatalf("completion zsh wrote unexpected stderr: %q", zshErr)
	}
	assertCompletionCommonTokens(t, "zsh", zshOut)
	hasZshTokens := strings.Contains(zshOut, "#compdef brewbox bbox") &&
		strings.Contains(zshOut, "_arguments") &&
		strings.Contains(zshOut, "_describe") &&
		strings.Contains(zshOut, "compdef _brewbox brewbox bbox") &&
		strings.Contains(zshOut, "--isolated") &&
		strings.Contains(zshOut, "--host") &&
		strings.Contains(zshOut, "--allow-source-build") &&
		strings.Contains(zshOut, "--version") &&
		strings.Contains(zshOut, "--frozen") &&
		strings.Contains(zshOut, "--force") &&
		strings.Contains(zshOut, "--brewfile") &&
		strings.Contains(zshOut, "--output") &&
		strings.Contains(zshOut, "-o") &&
		strings.Contains(zshOut, "--reset") &&
		strings.Contains(zshOut, "--yes") &&
		strings.Contains(zshOut, "-y") &&
		strings.Contains(zshOut, "--help") &&
		strings.Contains(zshOut, "-h") &&
		strings.Contains(zshOut, "-v")
	if !hasZshTokens {
		t.Errorf("completion zsh missing expected zsh syntax or flags")
	}
	if strings.Contains(zshOut, "--isolated[Install into .brewbox/ (default)]") || strings.Contains(zshOut, "as isolated (default)") {
		t.Errorf("completion zsh still marks --isolated as default")
	}

	bashOut, bashErr := assertRun(t, []string{"completion", "bash"}, 0)
	if bashErr != "" {
		t.Fatalf("completion bash wrote unexpected stderr: %q", bashErr)
	}
	assertCompletionCommonTokens(t, "bash", bashOut)
	hasBashTokens := strings.Contains(bashOut, "_brewbox_completions") &&
		strings.Contains(bashOut, "complete -F _brewbox_completions brewbox bbox") &&
		strings.Contains(bashOut, "--isolated") &&
		strings.Contains(bashOut, "--host") &&
		strings.Contains(bashOut, "--allow-source-build") &&
		strings.Contains(bashOut, "--version") &&
		strings.Contains(bashOut, "--frozen") &&
		strings.Contains(bashOut, "--force") &&
		strings.Contains(bashOut, "--brewfile") &&
		strings.Contains(bashOut, "--output") &&
		strings.Contains(bashOut, "-o") &&
		strings.Contains(bashOut, "--reset") &&
		strings.Contains(bashOut, "--yes") &&
		strings.Contains(bashOut, "-y") &&
		strings.Contains(bashOut, "--help") &&
		strings.Contains(bashOut, "-h") &&
		strings.Contains(bashOut, "-v")
	if !hasBashTokens {
		t.Errorf("completion bash missing expected bash syntax or flags")
	}

	fishOut, fishErr := assertRun(t, []string{"completion", "fish"}, 0)
	if fishErr != "" {
		t.Fatalf("completion fish wrote unexpected stderr: %q", fishErr)
	}
	assertCompletionCommonTokens(t, "fish", fishOut)
	hasFishTokens := strings.Contains(fishOut, "complete -c brewbox") &&
		strings.Contains(fishOut, "complete -c bbox -w brewbox") &&
		strings.Contains(fishOut, "__fish_use_subcommand") &&
		strings.Contains(fishOut, "__fish_seen_subcommand_from") &&
		strings.Contains(fishOut, "-l isolated") &&
		strings.Contains(fishOut, "-l host") &&
		strings.Contains(fishOut, "-l allow-source-build") &&
		strings.Contains(fishOut, "-l version") &&
		strings.Contains(fishOut, "-l frozen") &&
		strings.Contains(fishOut, "-l force") &&
		strings.Contains(fishOut, "-l brewfile") &&
		strings.Contains(fishOut, "-l output") &&
		strings.Contains(fishOut, "-s o") &&
		strings.Contains(fishOut, "-l reset") &&
		strings.Contains(fishOut, "-l yes") &&
		strings.Contains(fishOut, "-s y") &&
		strings.Contains(fishOut, "-l help") &&
		strings.Contains(fishOut, "-s h") &&
		strings.Contains(fishOut, "-s v")
	if !hasFishTokens {
		t.Errorf("completion fish missing expected fish syntax or flags")
	}
	if strings.Contains(fishOut, "-l isolated -d 'Install into .brewbox/ (default)'") || strings.Contains(fishOut, "as isolated (default)") {
		t.Errorf("completion fish still marks --isolated as default")
	}
}

type fakePrefixPinner struct {
	calls []struct {
		name    string
		version string
	}
	onPin         func(name, version string, out io.Writer) error
	onResolveLock func(m *manifest.Manifest) (*lockfile.Lockfile, error)
}

func (f *fakePrefixPinner) Pin(_ context.Context, name, version string, out io.Writer) error {
	f.calls = append(f.calls, struct {
		name    string
		version string
	}{name: name, version: version})
	if f.onPin != nil {
		return f.onPin(name, version, out)
	}
	return nil
}

func (f *fakePrefixPinner) ResolveLock(_ context.Context, m *manifest.Manifest) (*lockfile.Lockfile, error) {
	if f.onResolveLock != nil {
		return f.onResolveLock(m)
	}
	return &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}, nil
}

func stubPrefixPinner(t *testing.T, fake prefixPinner) {
	t.Helper()
	orig := newPrefixPinner
	newPrefixPinner = func(string) prefixPinner { return fake }
	t.Cleanup(func() { newPrefixPinner = orig })
}

func assertPinInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox pin --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func TestRunPinHelpInvalidArgsAndMissingManifest(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"pin", "--help"}, 0)
	if helpErr != "" || helpOut != pinUsageText {
		t.Errorf("pin --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, pinUsageText)
	}
	shortOut, shortErr := assertRun(t, []string{"pin", "-h"}, 0)
	if shortErr != "" || shortOut != pinUsageText {
		t.Errorf("pin -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, pinUsageText)
	}

	assertPinInvalidArgs(t, []string{"pin"}, "missing package specification")
	assertPinInvalidArgs(t, []string{"pin", "jq"}, "invalid package specification")
	assertPinInvalidArgs(t, []string{"pin", "@1.7.1"}, "invalid package specification")
	assertPinInvalidArgs(t, []string{"pin", "jq@"}, "invalid package specification")
	assertPinInvalidArgs(t, []string{"pin", "jq@1.7.1", "extra"}, "unexpected argument")
	assertPinInvalidArgs(t, []string{"pin", "--unknown"}, "unknown flag")

	t.Chdir(t.TempDir())
	stdout, stderr := assertRun(t, []string{"pin", "jq@1.7.1"}, 1)
	if stdout != "" {
		t.Fatalf("pin wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("pin stderr = %q, want %q", stderr, want)
	}
}

func TestRunPinSuccessUpdatesManifest(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := manifest.Save(manifestPath, manifest.Default("app")); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	var resolvedManifest *manifest.Manifest
	fake := &fakePrefixPinner{
		onResolveLock: func(m *manifest.Manifest) (*lockfile.Lockfile, error) {
			resolvedManifest = m
			return &lockfile.Lockfile{
				Version: lockfile.CurrentVersion,
				Packages: map[string]lockfile.LockedPackage{
					"jq": {
						Formula:         "jq@1.7.1",
						Source:          manifest.SourceIsolated,
						ResolvedVersion: "1.7.1",
						Tap:             prefix.PinnedTapName,
					},
				},
			}, nil
		},
	}
	stubPrefixPinner(t, fake)

	stdout, stderr := assertRun(t, []string{"pin", "jq@1.7.1"}, 0)
	if stderr != "" {
		t.Fatalf("pin wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "Pinned jq@1.7.1 in brewbox.json.") || !strings.Contains(stdout, "Updated brewbox.lock.") {
		t.Errorf("pin stdout = %q, want confirmation and Updated brewbox.lock.", stdout)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("Pin calls = %+v, want 1 call", fake.calls)
	}
	if fake.calls[0].name != "jq" || fake.calls[0].version != "1.7.1" {
		t.Errorf("Pin call = %+v, want {jq 1.7.1}", fake.calls[0])
	}

	loaded, err := manifest.Load(manifestPath)
	if err != nil {
		t.Fatalf("Load(brewbox.json) failed: %v", err)
	}
	wantPkg := manifest.Package{Source: manifest.SourceIsolated, Version: "1.7.1"}
	if got := loaded.Packages["jq"]; got != wantPkg {
		t.Errorf("manifest packages[jq] = %+v, want %+v", got, wantPkg)
	}
	if resolvedManifest == nil || resolvedManifest.Packages["jq"] != wantPkg {
		t.Errorf("ResolveLock manifest = %+v, want jq=%+v", resolvedManifest, wantPkg)
	}
	lf, err := lockfile.Load(filepath.Join(dir, lockfile.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.lock) failed: %v", err)
	}
	if got := lf.Packages["jq"]; got.Formula != "jq@1.7.1" || got.ResolvedVersion != "1.7.1" || got.Tap != prefix.PinnedTapName {
		t.Errorf("lockfile packages[jq] = %+v", got)
	}
}

func TestRunPinFailureLeavesManifestUnchanged(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	manifestPath := filepath.Join(dir, manifest.FileName)
	if err := manifest.Save(manifestPath, manifest.Default("app")); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	before, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.json) failed: %v", err)
	}
	lockPath := filepath.Join(dir, lockfile.FileName)
	initialLock := &lockfile.Lockfile{
		Version:  lockfile.CurrentVersion,
		Packages: map[string]lockfile.LockedPackage{},
	}
	if err := lockfile.Save(lockPath, initialLock); err != nil {
		t.Fatalf("Save(brewbox.lock) failed: %v", err)
	}
	beforeLock, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	t.Chdir(dir)

	resolveCalled := false
	fake := &fakePrefixPinner{
		onPin: func(_, _ string, _ io.Writer) error {
			return errors.New("extract failed")
		},
		onResolveLock: func(_ *manifest.Manifest) (*lockfile.Lockfile, error) {
			resolveCalled = true
			return nil, nil
		},
	}
	stubPrefixPinner(t, fake)

	stdout, stderr := assertRun(t, []string{"pin", "jq@1.7.1"}, 1)
	if stdout != "" {
		t.Fatalf("pin wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "extract failed") {
		t.Errorf("pin stderr = %q, want extract failed", stderr)
	}
	if resolveCalled {
		t.Errorf("ResolveLock should not be called on Pin failure")
	}

	after, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.json) failed: %v", err)
	}
	if string(after) != string(before) {
		t.Errorf("brewbox.json was modified on Pin failure:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	afterLock, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("ReadFile(brewbox.lock) failed: %v", err)
	}
	if string(afterLock) != string(beforeLock) {
		t.Errorf("brewbox.lock was modified on Pin failure:\nbefore:\n%s\nafter:\n%s", beforeLock, afterLock)
	}
}

func TestRunShellenvHelpInvalidArgsAndMissingManifest(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"shellenv", "--help"}, 0)
	if helpErr != "" || helpOut != shellenvUsageText {
		t.Errorf("shellenv --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, shellenvUsageText)
	}
	shortOut, shortErr := assertRun(t, []string{"shellenv", "-h"}, 0)
	if shortErr != "" || shortOut != shellenvUsageText {
		t.Errorf("shellenv -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, shellenvUsageText)
	}

	argOut, argErr := assertRun(t, []string{"shellenv", "extra"}, 2)
	if argOut != "" || !strings.Contains(argErr, "unexpected argument") || !strings.Contains(argErr, "brewbox shellenv --help") {
		t.Errorf("shellenv extra = (%q, %q), want unexpected argument and help hint", argOut, argErr)
	}

	flagOut, flagErr := assertRun(t, []string{"shellenv", "--unknown"}, 2)
	if flagOut != "" || !strings.Contains(flagErr, "unexpected argument") || !strings.Contains(flagErr, "brewbox shellenv --help") {
		t.Errorf("shellenv --unknown = (%q, %q), want unexpected argument and help hint", flagOut, flagErr)
	}

	t.Chdir(t.TempDir())
	missingOut, missingErr := assertRun(t, []string{"shellenv"}, 1)
	if missingOut != "" || !strings.Contains(missingErr, `brewbox.json not found; run "brewbox init" first`) {
		t.Errorf("shellenv missing manifest = (%q, %q), want brewbox init hint", missingOut, missingErr)
	}
}

func TestRunShellenvRelaxedAndProjectEnvEscaping(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("shellenv-app")
	m.Mode = manifest.ModeRelaxed
	m.Env = map[string]string{
		"Z_GREETING":     "it's a 'quoted' value",
		"A_APP_NAME":     "my cool app",
		"PATH":           "/should/be/ignored",
		"BREWBOX_ACTIVE": "0",
		"BREWBOX_ROOT":   "/ignored",
		"BREWBOX_MODE":   "strict",
	}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	t.Setenv("PATH", "/opt/homebrew/bin:/usr/bin:/bin")

	stdout, stderr := assertRun(t, []string{"shellenv"}, 0)
	if stderr != "" {
		t.Fatalf("shellenv wrote unexpected stderr: %q", stderr)
	}

	p := prefix.New(cwd)
	wantPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/opt/homebrew/bin", "/usr/bin", "/bin"}, string(os.PathListSeparator))
	want := strings.Join([]string{
		"export BREWBOX_ACTIVE='1'",
		"export BREWBOX_ROOT=" + quoteShellArg(cwd),
		"export BREWBOX_MODE='relaxed'",
		"export PATH=" + quoteShellArg(wantPath),
		"export A_APP_NAME='my cool app'",
		`export Z_GREETING='it'\''s a '\''quoted'\'' value'`,
	}, "\n") + "\n"
	if stdout != want {
		t.Errorf("shellenv stdout =\n%s\nwant:\n%s", stdout, want)
	}
}

func TestRunShellenvStrictMode(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("strict-app")
	m.Mode = manifest.ModeStrict
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}
	t.Setenv("PATH", "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin")

	stdout, stderr := assertRun(t, []string{"shellenv"}, 0)
	if stderr != "" {
		t.Fatalf("shellenv strict wrote unexpected stderr: %q", stderr)
	}

	p := prefix.New(cwd)
	wantPath := strings.Join([]string{p.BinDir(), p.SbinDir(), p.HostShimsDir(), "/usr/bin", "/bin"}, string(os.PathListSeparator))
	want := strings.Join([]string{
		"export BREWBOX_ACTIVE='1'",
		"export BREWBOX_ROOT=" + quoteShellArg(cwd),
		"export BREWBOX_MODE='strict'",
		"export PATH=" + quoteShellArg(wantPath),
	}, "\n") + "\n"
	if stdout != want {
		t.Errorf("shellenv strict stdout =\n%s\nwant:\n%s", stdout, want)
	}
	if strings.Contains(stdout, "/opt/homebrew/bin") {
		t.Errorf("shellenv strict stdout should strip /opt/homebrew/bin:\n%s", stdout)
	}
}

func assertGenerateInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox generate --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func TestRunGenerateHelpInvalidArgsAndMissingManifest(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"generate", "--help"}, 0)
	if helpErr != "" || helpOut != generateUsageText {
		t.Errorf("generate --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, generateUsageText)
	}
	shortOut, shortErr := assertRun(t, []string{"generate", "-h"}, 0)
	if shortErr != "" || shortOut != generateUsageText {
		t.Errorf("generate -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, generateUsageText)
	}

	assertGenerateInvalidArgs(t, []string{"generate"}, "supported: direnv")
	assertGenerateInvalidArgs(t, []string{"generate", "nix"}, "supported: direnv")
	assertGenerateInvalidArgs(t, []string{"generate", "direnv", "extra"}, "unexpected argument")
	assertGenerateInvalidArgs(t, []string{"generate", "--unknown"}, "unknown flag")

	t.Chdir(t.TempDir())
	missingOut, missingErr := assertRun(t, []string{"generate", "direnv"}, 1)
	if missingOut != "" || !strings.Contains(missingErr, `brewbox.json not found; run "brewbox init" first`) {
		t.Errorf("generate missing manifest = (%q, %q), want brewbox init hint", missingOut, missingErr)
	}
}

func TestRunGenerateDirenvCreateRefuseAndForceOverwrite(t *testing.T) {
	dir := t.TempDir()
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), manifest.Default("direnv-app")); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	createOut, createErr := assertRun(t, []string{"generate", "direnv"}, 0)
	if createErr != "" {
		t.Fatalf("generate direnv wrote unexpected stderr: %q", createErr)
	}
	wantCreateMsg := "Created .envrc. Run \"direnv allow\" to activate it.\n"
	if createOut != wantCreateMsg {
		t.Errorf("generate direnv stdout = %q, want %q", createOut, wantCreateMsg)
	}

	envrcPath := filepath.Join(dir, direnvFileName)
	got, err := os.ReadFile(envrcPath)
	if err != nil {
		t.Fatalf("ReadFile(.envrc) failed: %v", err)
	}
	if string(got) != direnvFileContent {
		t.Errorf(".envrc content = %q, want %q", string(got), direnvFileContent)
	}

	customContent := "# custom envrc\n"
	if err := os.WriteFile(envrcPath, []byte(customContent), 0o644); err != nil {
		t.Fatalf("WriteFile(.envrc) failed: %v", err)
	}

	refuseOut, refuseErr := assertRun(t, []string{"generate", "direnv"}, 1)
	if refuseOut != "" || !strings.Contains(refuseErr, "--force") {
		t.Errorf("generate direnv overwrite = (%q, %q), want --force hint", refuseOut, refuseErr)
	}
	afterRefuse, err := os.ReadFile(envrcPath)
	if err != nil {
		t.Fatalf("ReadFile(.envrc) failed: %v", err)
	}
	if string(afterRefuse) != customContent {
		t.Errorf(".envrc was overwritten without --force: got %q, want %q", string(afterRefuse), customContent)
	}

	forceOut, forceErr := assertRun(t, []string{"generate", "direnv", "--force"}, 0)
	if forceErr != "" {
		t.Fatalf("generate direnv --force wrote unexpected stderr: %q", forceErr)
	}
	wantUpdateMsg := "Updated .envrc. Run \"direnv allow\" to activate it.\n"
	if forceOut != wantUpdateMsg {
		t.Errorf("generate direnv --force stdout = %q, want %q", forceOut, wantUpdateMsg)
	}
	afterForce, err := os.ReadFile(envrcPath)
	if err != nil {
		t.Fatalf("ReadFile(.envrc) failed: %v", err)
	}
	if string(afterForce) != direnvFileContent {
		t.Errorf(".envrc after --force = %q, want %q", string(afterForce), direnvFileContent)
	}

	flagFirstOut, flagFirstErr := assertRun(t, []string{"generate", "--force", "direnv"}, 0)
	if flagFirstErr != "" || flagFirstOut != wantUpdateMsg {
		t.Errorf("generate --force direnv = (%q, %q), want (%q, \"\")", flagFirstOut, flagFirstErr, wantUpdateMsg)
	}
}

func assertGlobalInvalidArgs(t *testing.T, args []string, wantErr, wantHelp string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, wantHelp) {
		t.Errorf("Run(%v) stderr = %q, want %q and %q", args, stderr, wantErr, wantHelp)
	}
}

func assertGlobalHelpOutput(t *testing.T, args []string, want string) {
	t.Helper()
	out, errOut := assertRun(t, args, 0)
	if errOut != "" || out != want {
		t.Errorf("Run(%v) = (%q, %q), want (%q, \"\")", args, out, errOut, want)
	}
}

func TestRunGlobalHelpAndInvalidArgs(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	assertGlobalHelpOutput(t, []string{"global", "--help"}, globalUsageText)
	assertGlobalHelpOutput(t, []string{"global", "-h"}, globalUsageText)
	assertGlobalHelpOutput(t, []string{"global", "help"}, globalUsageText)
	assertGlobalHelpOutput(t, []string{"global", "init", "--help"}, globalInitUsageText)
	assertGlobalHelpOutput(t, []string{"global", "add", "--help"}, globalAddUsageText)
	assertGlobalHelpOutput(t, []string{"global", "remove", "--help"}, globalRemoveUsageText)
	assertGlobalHelpOutput(t, []string{"global", "list", "--help"}, globalListUsageText)
	assertGlobalHelpOutput(t, []string{"global", "path", "--help"}, globalPathUsageText)

	assertGlobalInvalidArgs(t, []string{"global"}, "missing subcommand", "brewbox global --help")
	assertGlobalInvalidArgs(t, []string{"global", "unknown"}, "unknown subcommand", "brewbox global --help")
	assertGlobalInvalidArgs(t, []string{"global", "--unknown"}, "unknown flag", "brewbox global --help")
	assertGlobalInvalidArgs(t, []string{"global", "init", "extra"}, "unexpected argument", "brewbox global init --help")
	assertGlobalInvalidArgs(t, []string{"global", "list", "--bad"}, "unknown flag", "brewbox global list --help")
	assertGlobalInvalidArgs(t, []string{"global", "path", "extra"}, "unexpected argument", "brewbox global path --help")
	assertGlobalInvalidArgs(t, []string{"global", "add"}, "missing package name", "brewbox global add --help")
	assertGlobalInvalidArgs(t, []string{"global", "add", "jq", "--isolated", "--host"}, "cannot combine --isolated and --host", "brewbox global add --help")
	assertGlobalInvalidArgs(t, []string{"global", "add", "jq", "--isolated", "--allow-source-build"}, "--allow-source-build is not supported for global add", "brewbox global add --help")
	assertGlobalInvalidArgs(t, []string{"global", "add", "jq", "--allow-source-build"}, "--allow-source-build is not supported for global add", "brewbox global add --help")
	assertGlobalInvalidArgs(t, []string{"global", "remove"}, "missing package name", "brewbox global remove --help")
}

func TestRunGlobalLifecycle(t *testing.T) {
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	wantPath := filepath.Join(xdgDir, "brewbox", manifest.FileName)

	pathOut, pathErr := assertRun(t, []string{"global", "path"}, 0)
	if pathErr != "" || pathOut != wantPath+"\n" {
		t.Fatalf("global path = (%q, %q), want (%q, \"\")", pathOut, pathErr, wantPath+"\n")
	}

	emptyListOut, emptyListErr := assertRun(t, []string{"global", "list"}, 0)
	if emptyListErr != "" || !strings.Contains(emptyListOut, wantPath) || !strings.Contains(emptyListOut, "brewbox global init") {
		t.Fatalf("global list (uninitialized) = (%q, %q), want path and init hint", emptyListOut, emptyListErr)
	}

	missingRmOut, missingRmErr := assertRun(t, []string{"global", "remove", "jq"}, 1)
	if missingRmOut != "" || !strings.Contains(missingRmErr, "brewbox global init") {
		t.Fatalf("global remove (uninitialized) = (%q, %q), want init hint", missingRmOut, missingRmErr)
	}

	initOut, initErr := assertRun(t, []string{"global", "init"}, 0)
	if initErr != "" || !strings.Contains(initOut, wantPath) {
		t.Fatalf("global init = (%q, %q), want path confirmation", initOut, initErr)
	}

	dupOut, dupErr := assertRun(t, []string{"global", "init"}, 1)
	if dupOut != "" || !strings.Contains(dupErr, "already exists") {
		t.Fatalf("second global init = (%q, %q), want already exists error", dupOut, dupErr)
	}

	addIsoOut, addIsoErr := assertRun(t, []string{"global", "add", "jq", "--isolated"}, 0)
	if addIsoErr != "" || !strings.Contains(addIsoOut, "Added jq (isolated)") {
		t.Fatalf("global add jq = (%q, %q), want confirmation", addIsoOut, addIsoErr)
	}

	addHostOut, addHostErr := assertRun(t, []string{"global", "add", "git", "--host"}, 0)
	if addHostErr != "" || !strings.Contains(addHostOut, "Added git (host)") {
		t.Fatalf("global add git --host = (%q, %q), want confirmation", addHostOut, addHostErr)
	}

	addVerOut, addVerErr := assertRun(t, []string{"global", "add", "node", "--version", "22"}, 0)
	if addVerErr != "" || !strings.Contains(addVerOut, "Added node@22 (host)") {
		t.Fatalf("global add node --version 22 = (%q, %q), want confirmation", addVerOut, addVerErr)
	}

	listOut, listErr := assertRun(t, []string{"global", "list"}, 0)
	if listErr != "" {
		t.Fatalf("global list wrote unexpected stderr: %q", listErr)
	}
	hasGlobalListEntries := strings.Contains(listOut, wantPath) &&
		strings.Contains(listOut, "Mode: strict") &&
		strings.Contains(listOut, "git (host)") &&
		strings.Contains(listOut, "jq (isolated)") &&
		strings.Contains(listOut, "node@22 (host)")
	if !hasGlobalListEntries {
		t.Errorf("global list missing expected entries:\n%s", listOut)
	}

	rmOut, rmErr := assertRun(t, []string{"global", "remove", "git"}, 0)
	if rmErr != "" || !strings.Contains(rmOut, "Removed git") {
		t.Fatalf("global remove git = (%q, %q), want confirmation", rmOut, rmErr)
	}

	rmMissingOut, rmMissingErr := assertRun(t, []string{"global", "remove", "git"}, 1)
	if rmMissingOut != "" || !strings.Contains(rmMissingErr, `package "git" is not in global config`) {
		t.Fatalf("global remove missing = (%q, %q), want missing package error", rmMissingOut, rmMissingErr)
	}

	loaded, err := manifest.Load(wantPath)
	if err != nil {
		t.Fatalf("Load(global manifest) failed: %v", err)
	}
	if len(loaded.Packages) != 2 ||
		loaded.Packages["jq"] != (manifest.Package{Source: manifest.SourceIsolated}) ||
		loaded.Packages["node"] != (manifest.Package{Source: manifest.SourceHost, Version: "22"}) {
		t.Errorf("global manifest packages = %+v, unexpected entries", loaded.Packages)
	}
}

func TestRunGlobalAddAutoCreatesConfig(t *testing.T) {
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)
	wantPath := filepath.Join(xdgDir, "brewbox", manifest.FileName)

	stdout, stderr := assertRun(t, []string{"global", "add", "ripgrep"}, 0)
	if stderr != "" || !strings.Contains(stdout, "Added ripgrep (host)") {
		t.Fatalf("global add ripgrep = (%q, %q), want confirmation", stdout, stderr)
	}

	loaded, err := manifest.Load(wantPath)
	if err != nil {
		t.Fatalf("Load(auto-created global manifest) failed: %v", err)
	}
	if loaded.Packages["ripgrep"] != (manifest.Package{Source: manifest.SourceHost}) {
		t.Errorf("ripgrep = %+v, want host", loaded.Packages["ripgrep"])
	}
}

func TestRunGlobalFallbackMergeShellenvAndRun(t *testing.T) {
	xdgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdgDir)

	globalPath := filepath.Join(xdgDir, "brewbox", manifest.FileName)
	if err := os.MkdirAll(filepath.Dir(globalPath), 0o755); err != nil {
		t.Fatalf("MkdirAll(global) failed: %v", err)
	}
	globalManifest := manifest.Default("")
	globalManifest.Env = map[string]string{
		"GLOBAL_ONLY": "from-global",
		"SHARED_VAR":  "global-default",
	}
	globalManifest.Scripts = map[string]manifest.Script{
		"global_greet":  {"printf 'hello-from-global'"},
		"shared_script": {"printf 'global-script'"},
	}
	if err := manifest.Save(globalPath, globalManifest); err != nil {
		t.Fatalf("Save(global) failed: %v", err)
	}

	projectDir := t.TempDir()
	projectManifest := manifest.Default("merge-app")
	projectManifest.Env = map[string]string{
		"SHARED_VAR":   "project-override",
		"PROJECT_ONLY": "from-project",
	}
	projectManifest.Scripts = map[string]manifest.Script{
		"shared_script": {"printf 'project-script'"},
	}
	if err := manifest.Save(filepath.Join(projectDir, manifest.FileName), projectManifest); err != nil {
		t.Fatalf("Save(project) failed: %v", err)
	}
	t.Chdir(projectDir)

	shellenvOut, shellenvErr := assertRun(t, []string{"shellenv"}, 0)
	if shellenvErr != "" {
		t.Fatalf("shellenv wrote unexpected stderr: %q", shellenvErr)
	}
	hasMergedEnv := strings.Contains(shellenvOut, "export GLOBAL_ONLY='from-global'") &&
		strings.Contains(shellenvOut, "export SHARED_VAR='project-override'") &&
		strings.Contains(shellenvOut, "export PROJECT_ONLY='from-project'")
	if !hasMergedEnv {
		t.Errorf("shellenv missing merged env exports:\n%s", shellenvOut)
	}

	globalScriptOut, globalScriptErr := assertRun(t, []string{"run", "global_greet"}, 0)
	if globalScriptErr != "" || globalScriptOut != "hello-from-global" {
		t.Errorf("run global_greet = (%q, %q), want (%q, \"\")", globalScriptOut, globalScriptErr, "hello-from-global")
	}

	sharedScriptOut, sharedScriptErr := assertRun(t, []string{"run", "shared_script"}, 0)
	if sharedScriptErr != "" || sharedScriptOut != "project-script" {
		t.Errorf("run shared_script = (%q, %q), want (%q, \"\")", sharedScriptOut, sharedScriptErr, "project-script")
	}

	envOut, envErr := assertRun(t, []string{"run", "--", "/bin/sh", "-c", `printf '%s|%s|%s' "$GLOBAL_ONLY" "$SHARED_VAR" "$PROJECT_ONLY"`}, 0)
	if envErr != "" || envOut != "from-global|project-override|from-project" {
		t.Errorf("run env check = (%q, %q), want (%q, \"\")", envOut, envErr, "from-global|project-override|from-project")
	}
}

func assertImportInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox import --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func assertExportInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox export --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func TestRunImportHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"import", "--help"}, 0)
	if helpErr != "" || helpOut != importUsageText {
		t.Errorf("import --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, importUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"import", "-h"}, 0)
	if shortErr != "" || shortOut != importUsageText {
		t.Errorf("import -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, importUsageText)
	}

	assertImportInvalidArgs(t, []string{"import"}, "missing Brewfile path")
	assertImportInvalidArgs(t, []string{"import", "Brewfile", "extra"}, "unexpected argument")
	assertImportInvalidArgs(t, []string{"import", "Brewfile", "--isolated", "--host"}, "cannot combine --isolated and --host")
	assertImportInvalidArgs(t, []string{"import", "Brewfile", "--unknown"}, "unknown flag")
}

func TestRunImportMissingBrewfile(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"import", "Brewfile"}, 1)
	if stdout != "" {
		t.Fatalf("import wrote unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, "reading Brewfile") {
		t.Errorf("import stderr = %q, want reading Brewfile error", stderr)
	}
}

func TestRunImportFreshAndExistingManifest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "brew-migrate")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	brewfilePath := filepath.Join(dir, "Brewfile")
	brewfileContent := strings.Join([]string{
		`brew "jq"`,
		`brew "node@22", link: true`,
		`cask "docker"`,
	}, "\n") + "\n"
	if err := os.WriteFile(brewfilePath, []byte(brewfileContent), 0o644); err != nil {
		t.Fatalf("WriteFile(Brewfile) failed: %v", err)
	}
	t.Chdir(dir)

	stdout, stderr := assertRun(t, []string{"import", "Brewfile"}, 0)
	if stderr != "" {
		t.Fatalf("import wrote unexpected stderr: %q", stderr)
	}
	if !strings.Contains(stdout, "cask") || !strings.Contains(stdout, `Imported 2 package(s) into brewbox.json. Run "brewbox install" to install them.`) {
		t.Errorf("import stdout = %q, want skipped cask warning and summary", stdout)
	}

	m, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		t.Fatalf("Load(brewbox.json) failed: %v", err)
	}
	if m.Name != "brew-migrate" {
		t.Errorf("Name = %q, want brew-migrate", m.Name)
	}
	if m.Packages["jq"] != (manifest.Package{Source: manifest.SourceHost}) ||
		m.Packages["node"] != (manifest.Package{Source: manifest.SourceHost, Version: "22"}) {
		t.Errorf("packages = %+v, unexpected entries", m.Packages)
	}

	secondBrewfile := filepath.Join(dir, "Brewfile.isolated")
	if err := os.WriteFile(secondBrewfile, []byte("brew \"jq\"\nbrew \"git\"\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(Brewfile.isolated) failed: %v", err)
	}

	isoOut, isoErr := assertRun(t, []string{"import", "--isolated", "Brewfile.isolated"}, 0)
	if isoErr != "" {
		t.Fatalf("import --isolated wrote unexpected stderr: %q", isoErr)
	}
	if !strings.Contains(isoOut, `Imported 1 package(s) into brewbox.json.`) {
		t.Errorf("import --isolated stdout = %q, want 1 imported package", isoOut)
	}

	updated, err := manifest.Load(filepath.Join(dir, manifest.FileName))
	if err != nil {
		t.Fatalf("Load(updated brewbox.json) failed: %v", err)
	}
	if updated.Packages["jq"] != (manifest.Package{Source: manifest.SourceHost}) {
		t.Errorf("existing jq entry was overwritten: %+v", updated.Packages["jq"])
	}
	if updated.Packages["git"] != (manifest.Package{Source: manifest.SourceIsolated}) {
		t.Errorf("git = %+v, want isolated", updated.Packages["git"])
	}
}

func TestRunExportHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"export", "--help"}, 0)
	if helpErr != "" || helpOut != exportUsageText {
		t.Errorf("export --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, exportUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"export", "-h"}, 0)
	if shortErr != "" || shortOut != exportUsageText {
		t.Errorf("export -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, exportUsageText)
	}

	assertExportInvalidArgs(t, []string{"export"}, "missing required flag --brewfile")
	assertExportInvalidArgs(t, []string{"export", "--brewfile", "--output"}, "missing value for --output")
	assertExportInvalidArgs(t, []string{"export", "--brewfile", "-o"}, "missing value for --output")
	assertExportInvalidArgs(t, []string{"export", "--brewfile", "--output="}, "missing value for --output")
	assertExportInvalidArgs(t, []string{"export", "--brewfile", "--unknown"}, "unknown flag")
	assertExportInvalidArgs(t, []string{"export", "--brewfile", "extra"}, "unexpected argument")
}

func TestRunExportMissingManifest(t *testing.T) {
	t.Chdir(t.TempDir())

	stdout, stderr := assertRun(t, []string{"export", "--brewfile"}, 1)
	if stdout != "" {
		t.Fatalf("export wrote unexpected stdout: %q", stdout)
	}
	want := `brewbox.json not found; run "brewbox init" first`
	if !strings.Contains(stderr, want) {
		t.Errorf("export stderr = %q, want %q", stderr, want)
	}
}

func TestRunExportStdoutAndOutputFile(t *testing.T) {
	dir := t.TempDir()
	m := manifest.Default("export-app")
	m.Packages["jq"] = manifest.Package{Source: manifest.SourceIsolated}
	m.Packages["node"] = manifest.Package{Source: manifest.SourceIsolated, Version: "22"}
	m.Packages["git"] = manifest.Package{Source: manifest.SourceHost}
	if err := manifest.Save(filepath.Join(dir, manifest.FileName), m); err != nil {
		t.Fatalf("Save(brewbox.json) failed: %v", err)
	}
	t.Chdir(dir)

	want := "# Generated by brewbox\nbrew \"git\"\nbrew \"jq\" # isolated\nbrew \"node@22\" # isolated\n"
	stdout, stderr := assertRun(t, []string{"export", "--brewfile"}, 0)
	if stderr != "" {
		t.Fatalf("export stdout wrote unexpected stderr: %q", stderr)
	}
	if stdout != want {
		t.Errorf("export stdout =\n%s\nwant:\n%s", stdout, want)
	}

	outPath := filepath.Join(dir, "Brewfile.out")
	fileOut, fileErr := assertRun(t, []string{"export", "--brewfile", "--output", outPath}, 0)
	if fileErr != "" {
		t.Fatalf("export --output wrote unexpected stderr: %q", fileErr)
	}
	if !strings.Contains(fileOut, "Exported Brewfile to "+outPath+".") {
		t.Errorf("export --output stdout = %q, want confirmation", fileOut)
	}

	written, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("ReadFile(%s) failed: %v", outPath, err)
	}
	if string(written) != want {
		t.Errorf("written Brewfile =\n%s\nwant:\n%s", string(written), want)
	}

	shortPath := filepath.Join(dir, "Brewfile.short")
	shortOut, shortErr := assertRun(t, []string{"export", "--brewfile", "-o", shortPath}, 0)
	if shortErr != "" || !strings.Contains(shortOut, "Exported Brewfile to "+shortPath+".") {
		t.Errorf("export -o = (%q, %q), want confirmation", shortOut, shortErr)
	}
	shortWritten, err := os.ReadFile(shortPath)
	if err != nil {
		t.Fatalf("ReadFile(%s) failed: %v", shortPath, err)
	}
	if string(shortWritten) != want {
		t.Errorf("written short Brewfile =\n%s\nwant:\n%s", string(shortWritten), want)
	}
}
