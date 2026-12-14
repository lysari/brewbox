package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"brewbox/internal/manifest"
	"brewbox/internal/prefix"
)

type fakeHostFormulaEnsurer struct {
	installed      map[string]bool
	installCalls   []string
	linkCalls      [][]string
	linkedDirs     []string
	shimBinContent map[string]map[string]string // formula -> binName -> script content
	onInstall      func(formula string, out io.Writer) error
}

func (f *fakeHostFormulaEnsurer) IsHostFormulaInstalled(_ context.Context, formula string) (bool, error) {
	return f.installed[formula], nil
}

func (f *fakeHostFormulaEnsurer) InstallHostFormula(_ context.Context, formula string, out io.Writer) error {
	f.installCalls = append(f.installCalls, formula)
	if f.onInstall != nil {
		if err := f.onInstall(formula, out); err != nil {
			return err
		}
	}
	if f.installed == nil {
		f.installed = make(map[string]bool)
	}
	f.installed[formula] = true
	return nil
}

func (f *fakeHostFormulaEnsurer) LinkHostFormulas(_ context.Context, formulas []string, shimsDir string) error {
	f.linkCalls = append(f.linkCalls, slices.Clone(formulas))
	f.linkedDirs = append(f.linkedDirs, shimsDir)
	for _, formula := range formulas {
		bins := f.shimBinContent[formula]
		for name, content := range bins {
			path := filepath.Join(shimsDir, name)
			if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
				return err
			}
		}
	}
	return nil
}

func stubHostFormulaHooks(t *testing.T, fake *fakeHostFormulaEnsurer, installedList []string, interactive bool, stdinContent string) {
	t.Helper()
	origEnsurer := newHostFormulaEnsurer
	origLister := listInstalledHostFormulas
	origInteractive := isInteractiveInput
	origStdin := promptStdin

	newHostFormulaEnsurer = func(string) hostFormulaEnsurer {
		return fake
	}
	listInstalledHostFormulas = func(context.Context, string) ([]string, error) {
		return slices.Clone(installedList), nil
	}
	isInteractiveInput = func() bool {
		return interactive
	}
	promptStdin = strings.NewReader(stdinContent)

	t.Cleanup(func() {
		newHostFormulaEnsurer = origEnsurer
		listInstalledHostFormulas = origLister
		isInteractiveInput = origInteractive
		promptStdin = origStdin
	})
}

func writeExecutableScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("WriteFile(%s) failed: %v", path, err)
	}
	return path
}

func assertNoProjectArtifacts(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, prefix.DirName)); !os.IsNotExist(err) {
		t.Errorf("unexpected %s/ created in %s", prefix.DirName, dir)
	}
	if _, err := os.Stat(filepath.Join(dir, manifest.FileName)); !os.IsNotExist(err) {
		t.Errorf("unexpected %s created in %s", manifest.FileName, dir)
	}
}

func assertWithInvalidArgs(t *testing.T, args []string, wantErr string) {
	t.Helper()
	stdout, stderr := assertRun(t, args, 2)
	if stdout != "" {
		t.Errorf("Run(%v) wrote unexpected stdout: %q", args, stdout)
	}
	if !strings.Contains(stderr, wantErr) || !strings.Contains(stderr, "brewbox with --help") {
		t.Errorf("Run(%v) stderr = %q, want %q and help hint", args, stderr, wantErr)
	}
}

func TestRunWithHelpAndInvalidArgs(t *testing.T) {
	helpOut, helpErr := assertRun(t, []string{"with", "--help"}, 0)
	if helpErr != "" || helpOut != withUsageText {
		t.Errorf("with --help = (%q, %q), want (%q, \"\")", helpOut, helpErr, withUsageText)
	}

	shortOut, shortErr := assertRun(t, []string{"with", "-h"}, 0)
	if shortErr != "" || shortOut != withUsageText {
		t.Errorf("with -h = (%q, %q), want (%q, \"\")", shortOut, shortErr, withUsageText)
	}

	assertWithInvalidArgs(t, []string{"with"}, "missing packages and command")
	assertWithInvalidArgs(t, []string{"with", "php@8.3"}, `missing "--" before command`)
	assertWithInvalidArgs(t, []string{"with", "--", "php"}, "missing package name")
	assertWithInvalidArgs(t, []string{"with", "php@8.3", "--"}, `missing command after "--"`)
	assertWithInvalidArgs(t, []string{"with", "--bogus", "php@8.3", "--", "php"}, `unknown flag "--bogus"`)
	assertWithInvalidArgs(t, []string{"with", "php@8.3,", "--", "php"}, "invalid empty package name")
}

func TestRunWithInstalledFormulasExitCodeAndTempDirCleanup(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{
			"php@8.3": true,
			"node@22": true,
		},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {
				"fake-php": "#!/bin/sh\necho \"php83:$*\"\nexit 42\n",
			},
			"node@22": {
				"fake-node": "#!/bin/sh\necho node22\n",
			},
		},
	}
	stubHostFormulaHooks(t, fake, []string{"php@8.3", "node@22"}, false, "")

	stdout, stderr := assertRun(t, []string{"with", "php@8.3,node@22", "--", "fake-php", "--help"}, 42)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if stdout != "php83:--help\n" {
		t.Errorf("stdout = %q, want %q", stdout, "php83:--help\n")
	}
	if len(fake.installCalls) != 0 {
		t.Errorf("installCalls = %v, want none", fake.installCalls)
	}
	if len(fake.linkCalls) != 1 || !slices.Equal(fake.linkCalls[0], []string{"php@8.3", "node@22"}) {
		t.Errorf("linkCalls = %v, want [[php@8.3 node@22]]", fake.linkCalls)
	}
	if len(fake.linkedDirs) != 1 {
		t.Fatalf("linkedDirs = %v, want 1 dir", fake.linkedDirs)
	}
	if _, err := os.Stat(fake.linkedDirs[0]); !os.IsNotExist(err) {
		t.Errorf("temp shims dir %s was not cleaned up", fake.linkedDirs[0])
	}
	assertNoProjectArtifacts(t, dir)
}

func TestRunWithSpaceSeparatedPackages(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{"php@8.3": true, "jq": true},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {"tool-a": "#!/bin/sh\necho ok\n"},
		},
	}
	stubHostFormulaHooks(t, fake, nil, false, "")

	stdout, stderr := assertRun(t, []string{"with", "php@8.3", "jq", "php@8.3", "--", "tool-a"}, 0)
	if stderr != "" || stdout != "ok\n" {
		t.Fatalf("output = (%q, %q), want (\"ok\\n\", \"\")", stdout, stderr)
	}
	if len(fake.linkCalls) != 1 || !slices.Equal(fake.linkCalls[0], []string{"php@8.3", "jq"}) {
		t.Errorf("linkCalls = %v, want deduplicated [[php@8.3 jq]]", fake.linkCalls)
	}
}

func assertWithPromptAccepted(t *testing.T, input string) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {"fake-php": "#!/bin/sh\necho installed-ok\n"},
		},
	}
	stubHostFormulaHooks(t, fake, nil, true, input)

	stdout, stderr := assertRun(t, []string{"with", "php@8.3", "--", "fake-php"}, 0)
	if stdout != "installed-ok\n" {
		t.Errorf("input=%q stdout = %q, want %q", input, stdout, "installed-ok\n")
	}
	if !strings.Contains(stderr, "Formula php@8.3 is not installed. Install prebuilt bottle via Homebrew? [Y/n] ") {
		t.Errorf("input=%q stderr = %q, want install prompt", input, stderr)
	}
	if !slices.Equal(fake.installCalls, []string{"php@8.3"}) {
		t.Errorf("input=%q installCalls = %v, want [php@8.3]", input, fake.installCalls)
	}
	assertNoProjectArtifacts(t, dir)
}

func assertWithPromptDeclined(t *testing.T, input string) {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)

	fake := &fakeHostFormulaEnsurer{installed: map[string]bool{}}
	stubHostFormulaHooks(t, fake, nil, true, input)

	stdout, stderr := assertRun(t, []string{"with", "php@8.3", "--", "fake-php"}, 1)
	if stdout != "" {
		t.Errorf("input=%q unexpected stdout: %q", input, stdout)
	}
	if !strings.Contains(stderr, "cancelled installing php@8.3") {
		t.Errorf("input=%q stderr = %q, want cancelled message", input, stderr)
	}
	if len(fake.installCalls) != 0 {
		t.Errorf("input=%q installCalls = %v, want none", input, fake.installCalls)
	}
}

func TestRunWithMissingFormulaPromptAcceptedAndDeclined(t *testing.T) {
	assertWithPromptAccepted(t, "\n")
	assertWithPromptAccepted(t, "y\n")
	assertWithPromptAccepted(t, "yes\n")

	assertWithPromptDeclined(t, "n\n")
	assertWithPromptDeclined(t, "no\n")
	assertWithPromptDeclined(t, "")
}

func TestRunWithMissingFormulaYesFlagAndNonTTY(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	fakeYes := &fakeHostFormulaEnsurer{
		installed: map[string]bool{},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {"fake-php": "#!/bin/sh\necho auto-installed\n"},
		},
	}
	stubHostFormulaHooks(t, fakeYes, nil, false, "")

	stdout, stderr := assertRun(t, []string{"with", "--yes", "php@8.3", "--", "fake-php"}, 0)
	if stdout != "auto-installed\n" || strings.Contains(stderr, "[Y/n]") {
		t.Errorf("with --yes = (%q, %q), want auto-installed without prompt", stdout, stderr)
	}
	if !slices.Equal(fakeYes.installCalls, []string{"php@8.3"}) {
		t.Errorf("installCalls = %v, want [php@8.3]", fakeYes.installCalls)
	}

	fakeNoTTY := &fakeHostFormulaEnsurer{installed: map[string]bool{}}
	stubHostFormulaHooks(t, fakeNoTTY, nil, false, "")

	noTTYOut, noTTYErr := assertRun(t, []string{"with", "php@8.3", "--", "fake-php"}, 1)
	if noTTYOut != "" {
		t.Errorf("non-TTY stdout = %q, want empty", noTTYOut)
	}
	if !strings.Contains(noTTYErr, `formula "php@8.3" is not installed`) ||
		!strings.Contains(noTTYErr, `brew install php@8.3`) ||
		!strings.Contains(noTTYErr, "--yes") {
		t.Errorf("non-TTY stderr = %q, want actionable brew install and --yes hint", noTTYErr)
	}
	if len(fakeNoTTY.installCalls) != 0 {
		t.Errorf("non-TTY installCalls = %v, want none", fakeNoTTY.installCalls)
	}
}

func TestRunPassthroughPreflightDetection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.WriteFile(filepath.Join(dir, ".php-version"), []byte("8.3\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.php-version) failed: %v", err)
	}

	hostBinDir := t.TempDir()
	writeExecutableScript(t, hostBinDir, "php", "echo host-php-8.1\n")
	t.Setenv("PATH", hostBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{"php@8.3": true},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {"php": "#!/bin/sh\necho shimmed-php-8.3:$*\n"},
		},
	}
	stubHostFormulaHooks(t, fake, []string{"php@8.3"}, false, "")

	stdout, stderr := assertRun(t, []string{"php", "-v"}, 0)
	if stderr != "" {
		t.Fatalf("unexpected stderr: %q", stderr)
	}
	if stdout != "shimmed-php-8.3:-v\n" {
		t.Errorf("stdout = %q, want %q", stdout, "shimmed-php-8.3:-v\n")
	}
	if len(fake.linkCalls) != 1 || !slices.Equal(fake.linkCalls[0], []string{"php@8.3"}) {
		t.Errorf("linkCalls = %v, want [[php@8.3]]", fake.linkCalls)
	}
	assertNoProjectArtifacts(t, dir)
}

func TestRunPassthroughPreflightMissingNonTTY(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.WriteFile(filepath.Join(dir, ".php-version"), []byte("8.3\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.php-version) failed: %v", err)
	}

	hostBinDir := t.TempDir()
	writeExecutableScript(t, hostBinDir, "php", "echo host-php\n")
	t.Setenv("PATH", hostBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	fake := &fakeHostFormulaEnsurer{installed: map[string]bool{}}
	stubHostFormulaHooks(t, fake, []string{}, false, "")

	stdout, stderr := assertRun(t, []string{"php", "-v"}, 1)
	if stdout != "" {
		t.Errorf("unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, `formula "php@8.3" is not installed`) ||
		!strings.Contains(stderr, `brew install php@8.3`) ||
		!strings.Contains(stderr, ".php-version") {
		t.Errorf("stderr = %q, want reason + actionable brew install error", stderr)
	}
}

func TestRunPassthroughReactiveRetryOnStderrMismatch(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	hostBinDir := t.TempDir()
	// Host php prints 8.1; laravel checks `php` on PATH and fails with Composer-style stderr if not 8.3.
	writeExecutableScript(t, hostBinDir, "php", "echo 8.1\n")
	writeExecutableScript(t, hostBinDir, "laravel", `
ver="$(php)"
if [ "$ver" != "8.4" ]; then
  echo "  - Root composer.json requires php ^8.3 -> your php version (8.1.27) does not satisfy that requirement." >&2
  exit 1
fi
echo "created:$*"
`)
	t.Setenv("PATH", hostBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{},
		shimBinContent: map[string]map[string]string{
			"php@8.4": {"php": "#!/bin/sh\necho 8.4\n"},
		},
	}
	stubHostFormulaHooks(t, fake, []string{}, true, "y\n")

	stdout, stderr := assertRun(t, []string{"laravel", "new", "example-app", "--go"}, 0)
	if stdout != "created:new example-app --go\n" {
		t.Errorf("stdout = %q, want %q", stdout, "created:new example-app --go\n")
	}
	if !strings.Contains(stderr, "requires php ^8.3") ||
		!strings.Contains(stderr, "using php@8.4") ||
		!strings.Contains(stderr, "Install prebuilt bottle via Homebrew? [Y/n]") {
		t.Errorf("stderr = %q, want live attempt-1 stderr, switch notice, and install prompt", stderr)
	}
	if !slices.Equal(fake.installCalls, []string{"php@8.4"}) {
		t.Errorf("installCalls = %v, want [php@8.4]", fake.installCalls)
	}
	assertNoProjectArtifacts(t, dir)
}

func TestRunPassthroughReactiveRetryCappedAtOne(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	counterFile := filepath.Join(dir, "runs.txt")
	hostBinDir := t.TempDir()
	writeExecutableScript(t, hostBinDir, "composer", `
echo x >> "`+counterFile+`"
echo "Your Composer dependencies require a PHP version \"^8.3\"." >&2
exit 7
`)
	t.Setenv("PATH", hostBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{"php@8.3": true},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {"php": "#!/bin/sh\necho 8.3\n"},
		},
	}
	stubHostFormulaHooks(t, fake, []string{"php@8.3"}, false, "")

	_, stderr := assertRun(t, []string{"composer", "install"}, 7)
	if !strings.Contains(stderr, "using php@8.3") {
		t.Errorf("stderr = %q, want retry notice", stderr)
	}

	raw, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatalf("ReadFile(runs.txt) failed: %v", err)
	}
	runs := strings.Count(string(raw), "x")
	if runs != 2 {
		t.Errorf("command ran %d times, want exactly 2 (initial + 1 retry)", runs)
	}
}

func TestRunPassthroughReactiveRetryMissingBottleNonTTY(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	hostBinDir := t.TempDir()
	writeExecutableScript(t, hostBinDir, "laravel", `
echo "  - Root composer.json requires php ^8.3 -> your php version (8.1.27) does not satisfy that requirement." >&2
exit 1
`)
	t.Setenv("PATH", hostBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	fake := &fakeHostFormulaEnsurer{installed: map[string]bool{}}
	stubHostFormulaHooks(t, fake, []string{}, false, "")

	stdout, stderr := assertRun(t, []string{"laravel", "new", "app"}, 1)
	if stdout != "" {
		t.Errorf("unexpected stdout: %q", stdout)
	}
	if !strings.Contains(stderr, `formula "php@8.4" is not installed`) ||
		!strings.Contains(stderr, `brew install php@8.4`) {
		t.Errorf("stderr = %q, want actionable missing-formula error on non-TTY", stderr)
	}
	if len(fake.installCalls) != 0 {
		t.Errorf("installCalls = %v, want none", fake.installCalls)
	}
}

func TestRunPassthroughDoesNotRetrySameFormula(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)

	if err := os.WriteFile(filepath.Join(dir, ".php-version"), []byte("8.3\n"), 0o644); err != nil {
		t.Fatalf("WriteFile(.php-version) failed: %v", err)
	}

	counterFile := filepath.Join(dir, "runs.txt")
	hostBinDir := t.TempDir()
	writeExecutableScript(t, hostBinDir, "composer", `
echo x >> "`+counterFile+`"
echo "Your Composer dependencies require a PHP version \"^8.3\"." >&2
exit 3
`)
	t.Setenv("PATH", hostBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	fake := &fakeHostFormulaEnsurer{
		installed: map[string]bool{"php@8.3": true},
		shimBinContent: map[string]map[string]string{
			"php@8.3": {"php": "#!/bin/sh\necho 8.3\n"},
		},
	}
	stubHostFormulaHooks(t, fake, []string{"php@8.3"}, false, "")

	assertRun(t, []string{"composer", "install"}, 3)

	raw, err := os.ReadFile(counterFile)
	if err != nil {
		t.Fatalf("ReadFile(runs.txt) failed: %v", err)
	}
	if runs := strings.Count(string(raw), "x"); runs != 1 {
		t.Errorf("command ran %d times, want 1 (should not retry already-shimmed php@8.3)", runs)
	}
}
